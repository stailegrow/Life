package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/xray"
	command "github.com/xtls/xray-core/app/proxyman/command"
	statsCommand "github.com/xtls/xray-core/app/stats/command"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"net"
)

var (
	// Bounded cancelable readiness budget covering large configs/geodata while canceling
	// immediately on child exit, manual stop, session cutoff, revocation, or DB restore.
	xrayStartupReadinessTimeout = 15 * time.Second
	xrayStartupPollInitial      = 15 * time.Millisecond
	xrayStartupPollMax          = 100 * time.Millisecond
	processListeningSocketsFn   = xray.ProcessListeningSockets
)

type xrayExpectedListener struct {
	tag        string
	listen     string
	port       uint16
	tcp        bool
	udp        bool
	v6Only     bool
	unixPath   string
	unixPadded bool
}

type xrayAPISpec struct {
	tag        string
	port       int
	hasStats   bool
	hasHandler bool
	handlerTag string
}

func parseXrayAPISpec(cfg *xray.Config) xrayAPISpec {
	if cfg == nil || len(cfg.API) == 0 {
		return xrayAPISpec{}
	}
	var parsed struct {
		Tag      string   `json:"tag"`
		Services []string `json:"services"`
	}
	if json.Unmarshal(cfg.API, &parsed) != nil {
		return xrayAPISpec{}
	}
	spec := xrayAPISpec{tag: parsed.Tag}
	if spec.tag == "" {
		spec.tag = "api"
	}
	for _, svc := range parsed.Services {
		switch svc {
		case "StatsService":
			spec.hasStats = true
		case "HandlerService":
			spec.hasHandler = true
		}
	}
	for i := range cfg.InboundConfigs {
		ib := &cfg.InboundConfigs[i]
		if ib.Tag == spec.tag && ib.Port > 0 {
			spec.port = ib.Port
		} else if spec.handlerTag == "" && ib.Tag != "" {
			spec.handlerTag = ib.Tag
		}
	}
	if spec.handlerTag == "" {
		spec.handlerTag = spec.tag
	}
	return spec
}

func expectedXrayListeners(cfg *xray.Config) []xrayExpectedListener {
	if cfg == nil {
		return nil
	}
	seen := make(map[string]int, len(cfg.InboundConfigs))
	out := make([]xrayExpectedListener, 0, len(cfg.InboundConfigs))
	for i := range cfg.InboundConfigs {
		ib := &cfg.InboundConfigs[i]
		if isNonListeningHandler(ib.Protocol) || isNonListeningStream(string(ib.StreamSettings)) {
			continue
		}
		listen := strings.TrimSpace(configListen(ib.Listen))
		if unixPath, padded, isUnix := normalizeExpectedUnixListen(listen); isUnix {
			key := fmt.Sprintf("unix:%t:%s", padded, unixPath)
			if _, ok := seen[key]; !ok {
				seen[key] = len(out)
				out = append(out, xrayExpectedListener{tag: ib.Tag, unixPath: unixPath, unixPadded: padded})
			}
			continue
		}
		if ib.Port <= 0 || ib.Port > 65535 {
			continue
		}
		bits := expectedStartupTransports(ib)
		if bits == 0 {
			continue
		}
		v6Only := streamV6Only(string(ib.StreamSettings))
		normListen := normalizeExpectedListen(listen)
		key := fmt.Sprintf("%s:%d:%t", normListen, ib.Port, v6Only)
		if idx, ok := seen[key]; ok {
			out[idx].tcp = out[idx].tcp || (bits&transportTCP != 0)
			out[idx].udp = out[idx].udp || (bits&transportUDP != 0)
			continue
		}
		seen[key] = len(out)
		out = append(out, xrayExpectedListener{
			tag:    ib.Tag,
			listen: normListen,
			port:   uint16(ib.Port),
			tcp:    bits&transportTCP != 0,
			udp:    bits&transportUDP != 0,
			v6Only: v6Only,
		})
	}
	return out
}

func isNonListeningHandler(protocol string) bool {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "tun", "freedom", "blackhole", "dns", "loopback":
		return true
	default:
		return false
	}
}

// isNonListeningStream reports transports like XDRIVE that poll external storage
// rather than binding a local TCP, UDP, or Unix listening socket.
func isNonListeningStream(streamSettings string) bool {
	if !containsFoldASCII(streamSettings, "xdrive") {
		return false
	}
	var ss struct {
		Network string  `json:"network"`
		Method  *string `json:"method"`
	}
	if json.Unmarshal([]byte(streamSettings), &ss) != nil {
		return false
	}
	// Mirror xray-core infra/conf/transport_internet.go: method overrides network.
	network := ss.Network
	if ss.Method != nil {
		network = *ss.Method
	}
	return strings.EqualFold(strings.TrimSpace(network), "xdrive")
}

// containsFoldASCII checks whether s contains the lowercase ASCII needle without allocating.
func containsFoldASCII(s, needle string) bool {
	if len(needle) == 0 {
		return true
	}
	if len(s) < len(needle) {
		return false
	}
	for i := 0; i <= len(s)-len(needle); i++ {
		matched := true
		for j := 0; j < len(needle); j++ {
			c := s[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != needle[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// normalizeExpectedUnixListen mirrors xray-core system_listener.go unix path normalization.
func normalizeExpectedUnixListen(listen string) (path string, padded, ok bool) {
	if strings.HasPrefix(listen, "@@") {
		return listen[1:], true, true
	}
	if strings.HasPrefix(listen, "@") {
		return listen, false, true
	}
	if strings.HasPrefix(listen, "/") {
		if base, _, hasPerm := strings.Cut(listen, ","); hasPerm {
			listen = base
		}
		return filepath.Clean(listen), false, true
	}
	return "", false, false
}

// expectedStartupTransports derives sockets Xray binds at startup, excluding on-demand UDP.
func expectedStartupTransports(ib *xray.InboundConfig) transportBits {
	if isXHTTP3Only(string(ib.StreamSettings)) {
		return transportUDP
	}
	switch strings.ToLower(strings.TrimSpace(ib.Protocol)) {
	case "socks", "mixed":
		// Xray binds only TCP at startup for socks/mixed; UDP ASSOCIATE sockets open on demand.
		return transportTCP
	case "dokodemo-door":
		return parseCSVTransports(startupSettingsField(string(ib.Settings), "network"), transportTCP)
	case "tunnel":
		if n := startupSettingsField(string(ib.Settings), "allowedNetwork"); n != nil {
			return parseCSVTransports(n, transportTCP)
		}
		return parseCSVTransports(startupSettingsField(string(ib.Settings), "network"), transportTCP)
	default:
		return configTransports(ib)
	}
}

// isXHTTP3Only mirrors xray-core splithttp/hub.go: TLS ALPN ["h3"] binds UDP only.
func isXHTTP3Only(streamSettings string) bool {
	if streamSettings == "" {
		return false
	}
	var ss struct {
		Network     string `json:"network"`
		Security    string `json:"security"`
		TLSSettings struct {
			ALPN []string `json:"alpn"`
		} `json:"tlsSettings"`
	}
	if json.Unmarshal([]byte(streamSettings), &ss) != nil {
		return false
	}
	netName := strings.ToLower(strings.TrimSpace(ss.Network))
	if netName != "xhttp" && netName != "splithttp" {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(ss.Security), "tls") {
		return false
	}
	return len(ss.TLSSettings.ALPN) == 1 && ss.TLSSettings.ALPN[0] == "h3"
}

func parseCSVTransports(raw any, fallback transportBits) transportBits {
	n, ok := raw.(string)
	if !ok || strings.TrimSpace(n) == "" {
		return fallback
	}
	var bits transportBits
	for part := range strings.SplitSeq(n, ",") {
		switch strings.TrimSpace(strings.ToLower(part)) {
		case "tcp":
			bits |= transportTCP
		case "udp":
			bits |= transportUDP
		}
	}
	if bits == 0 {
		return fallback
	}
	return bits
}

func normalizeExpectedListen(listen string) string {
	switch strings.ToLower(strings.TrimSpace(listen)) {
	case "", "0.0.0.0":
		return "0.0.0.0"
	case "::", "[::]":
		return "::"
	case "localhost":
		return "127.0.0.1"
	default:
		trimmed := strings.Trim(listen, "[]")
		if ip, err := netip.ParseAddr(trimmed); err == nil {
			return ip.Unmap().String()
		}
		return trimmed
	}
}

func missingExpectedListener(owned []xray.OwnedSocket, expected []xrayExpectedListener) string {
	for _, want := range expected {
		if want.unixPath != "" {
			if !hasOwnedUnixListener(owned, want) {
				return fmt.Sprintf("unix listener %s (%s) not bound by child", want.unixPath, want.tag)
			}
			continue
		}
		if want.tcp && !hasOwnedInetListener(owned, want, false) {
			return fmt.Sprintf("tcp listener %s:%d (%s) not bound by child", want.listen, want.port, want.tag)
		}
		if want.udp && !hasOwnedInetListener(owned, want, true) {
			return fmt.Sprintf("udp listener %s:%d (%s) not bound by child", want.listen, want.port, want.tag)
		}
	}
	return ""
}

func hasOwnedUnixListener(owned []xray.OwnedSocket, want xrayExpectedListener) bool {
	for _, s := range owned {
		if s.Network != "unix" || !s.Listening {
			continue
		}
		if want.unixPadded {
			if s.UnixPath == want.unixPath {
				return true
			}
			if strings.HasPrefix(s.UnixPath, want.unixPath) &&
				strings.Trim(s.UnixPath[len(want.unixPath):], "@") == "" {
				return true
			}
			continue
		}
		if s.UnixPath == want.unixPath {
			return true
		}
		if strings.HasPrefix(want.unixPath, "/") && filepath.Clean(s.UnixPath) == want.unixPath {
			return true
		}
	}
	return false
}

func hasOwnedInetListener(owned []xray.OwnedSocket, want xrayExpectedListener, udp bool) bool {
	wantIP, wantIPErr := netip.ParseAddr(want.listen)
	wantIPValid := wantIPErr == nil
	for _, s := range owned {
		if !s.Listening || s.LocalPort != want.port {
			continue
		}
		if udp {
			if s.Network != "udp" && s.Network != "udp6" {
				continue
			}
		} else {
			if s.Network != "tcp" && s.Network != "tcp6" {
				continue
			}
		}
		lip := s.LocalIP.Unmap()
		switch want.listen {
		case "0.0.0.0":
			if lip.IsUnspecified() && (lip.Is4() || !want.v6Only) {
				return true
			}
		case "::":
			if lip.IsUnspecified() && lip.Is6() {
				return true
			}
		default:
			if wantIPValid && lip == wantIP.Unmap() {
				return true
			}
		}
	}
	return false
}

// startupSettingsField reads an optional config setting without modifying the snapshot.
func startupSettingsField(raw, key string) any {
	var fields map[string]any
	_ = json.Unmarshal([]byte(raw), &fields)
	return fields[key]
}

// verifyPreparedStartup validates the actual child, not merely a successful
// exec. A listener owned by some other process cannot satisfy readiness.
func verifyPreparedStartup(ctx context.Context, p *xray.Process) error {
	if p == nil || p.PID() <= 0 {
		return errors.New("Xray child did not start")
	}
	ctx, cancel := context.WithTimeout(ctx, xrayStartupReadinessTimeout)
	defer cancel()
	expected := expectedXrayListeners(p.GetConfig())
	spec := parseXrayAPISpec(p.GetConfig())
	pid := p.PID()
	done := p.Done()
	delay := xrayStartupPollInitial
	reason := "waiting for child listeners"
	for {
		select {
		case <-done:
			return errors.New(p.StartupDiagnostic())
		case <-ctx.Done():
			return fmt.Errorf("Xray startup timeout: %s: %w", reason, ctx.Err())
		default:
		}
		if !p.IsRunning() || p.PID() != pid {
			return errors.New("Xray child exited during startup")
		}
		sockets, err := processListeningSocketsFn(pid)
		if err != nil {
			reason = "unable to verify Xray socket ownership"
		} else if missing := missingExpectedListener(sockets, expected); missing != "" {
			reason = missing
		} else if spec.port > 0 && (spec.hasHandler || spec.hasStats) {
			if err := probePreparedAPI(ctx, pid, spec); err == nil {
				if p.IsRunning() && p.PID() == pid {
					return nil
				}
				return errors.New("Xray child exited during startup")
			} else {
				reason = "waiting for child-owned Xray gRPC API"
			}
		} else if len(expected) > 0 {
			if p.IsRunning() && p.PID() == pid {
				return nil
			}
		} else {
			// Outbound-only custom configurations have no listeners. Give a brief
			// bounded liveness window to catch early exits; do not claim API readiness.
			timer := time.NewTimer(250 * time.Millisecond)
			select {
			case <-done:
				timer.Stop()
				return errors.New(p.StartupDiagnostic())
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
				return nil
			}
		}
		timer := time.NewTimer(delay)
		select {
		case <-done:
			timer.Stop()
			return errors.New(p.StartupDiagnostic())
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("Xray startup timeout: %s: %w", reason, ctx.Err())
		case <-timer.C:
		}
		delay = min(delay*2, xrayStartupPollMax)
	}
}

func probePreparedAPI(parent context.Context, pid int, spec xrayAPISpec) error {
	ctx, cancel := context.WithTimeout(parent, 500*time.Millisecond)
	defer cancel()
	conn, err := grpc.NewClient(fmt.Sprintf("127.0.0.1:%d", spec.port), grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			var d net.Dialer
			c, err := d.DialContext(ctx, "tcp", addr)
			if err != nil {
				return nil, err
			}
			local, lok := c.LocalAddr().(*net.TCPAddr)
			remote, rok := c.RemoteAddr().(*net.TCPAddr)
			if !lok || !rok {
				c.Close()
				return nil, errors.New("invalid Xray TCP peer")
			}
			if err := xray.VerifyConnectedTCPPeer(pid, local, remote); err != nil {
				c.Close()
				return nil, err
			}
			return c, nil
		}))
	if err != nil {
		return err
	}
	defer conn.Close()
	if spec.hasHandler {
		if _, err = command.NewHandlerServiceClient(conn).ListInbounds(ctx, &command.ListInboundsRequest{}); err != nil {
			return err
		}
	}
	if spec.hasStats {
		if _, err = statsCommand.NewStatsServiceClient(conn).QueryStats(ctx, &statsCommand.QueryStatsRequest{Pattern: "", Reset_: false}); err != nil {
			return err
		}
	}
	return nil
}
