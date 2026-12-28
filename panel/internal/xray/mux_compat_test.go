package xray

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
)

const muxFixtureID = "c3bec6e9-75d7-48d3-adaa-4bace05345c5"

func TestLegacyMuxNativeMapping(t *testing.T) {
	raw := []byte(`{"protocol":"vless","settings":{"vnext":[{"address":"127.0.0.1","port":443,"users":[{"id":"c3bec6e9-75d7-48d3-adaa-4bace05345c5","encryption":"none"}]}]},"mux":{"enabled":true,"concurrency":8,"xudpConcurrency":16,"xudpProxyUDP443":"reject"},"streamSettings":{"network":"xhttp","xhttpSettings":{"xmux":{"maxConcurrency":3}}}}`)
	dual, err := json_util.FlattenXrayOutbound(raw)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Mux      json.RawMessage
		Settings struct {
			Multiplex struct {
				TCP    int    `json:"maxInnerConns"`
				UDP    int    `json:"xudpMaxInnerConns"`
				Policy string `json:"xudpProxyUDP443"`
				Reuse  int    `json:"maxReuseTimes"`
			}
		}
	}
	if err = json.Unmarshal(dual, &out); err != nil {
		t.Fatal(err)
	}
	m := out.Settings.Multiplex
	if len(out.Mux) == 0 || m.TCP != 128 || m.UDP != 16 || m.Policy != "reject" || m.Reuse != 1024 || !strings.Contains(string(dual), `"xmux":{"maxConcurrency":3}`) {
		t.Fatalf("bad dual mapping %s", dual)
	}
	current, err := json_util.FlattenXrayOutboundForCurrentCore(raw)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(current), `"mux":`) || !strings.Contains(string(current), `"multiplex":`) {
		t.Fatalf("invalid current core %s", current)
	}
	native := []byte(`{"protocol":"vmess","settings":{"address":"127.0.0.1","port":443,"id":"c3bec6e9-75d7-48d3-adaa-4bace05345c5","multiplex":{"maxInnerConns":7}},"mux":{"enabled":true,"concurrency":8,"xudpConcurrency":-1}}`)
	converted, err := json_util.FlattenXrayOutboundForCurrentCore(native)
	if err != nil || !strings.Contains(string(converted), `"maxInnerConns":7`) {
		t.Fatalf("explicit native lost: %s %v", converted, err)
	}
	vision := []byte(`{"protocol":"vless","settings":{"address":"127.0.0.1","port":443,"id":"c3bec6e9-75d7-48d3-adaa-4bace05345c5","flow":"xtls-rprx-vision"},"mux":{"enabled":true,"concurrency":-1,"xudpConcurrency":16}}`)
	converted, err = json_util.FlattenXrayOutboundForCurrentCore(vision)
	if err != nil || !strings.Contains(string(converted), `"maxInnerConns":0`) {
		t.Fatalf("Vision TCP mux enabled: %s %v", converted, err)
	}
	for _, bad := range []string{
		`{"protocol":"vless","settings":{},"mux":{"enabled":true,"concurrency":8,"xudpConcurrency":-1}}`,
		`{"protocol":"trojan","settings":{},"mux":{"enabled":true,"concurrency":8,"xudpConcurrency":16}}`,
		`{"protocol":"freedom","settings":{"multiplex":{"maxInnerConns":8}},"mux":{"enabled":true}}`,
		`{"protocol":"vmess","settings":{},"mux":{"enabled":true,"concurrency":-1,"xudpConcurrency":0,"xudpProxyUDP443":"reject"}}`,
		`{"protocol":"vless","settings":{"flow":"xtls-rprx-vision"},"mux":{"enabled":true,"concurrency":8,"xudpConcurrency":16}}`,
	} {
		if _, err := json_util.FlattenXrayOutbound([]byte(bad)); err == nil {
			t.Fatalf("unrepresentable mux accepted: %s", bad)
		}
	}
}

func startMuxFixture(t *testing.T, bin, config string, port int) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command(bin, "run", "-test", "-config", path).CombinedOutput(); err != nil {
		t.Fatalf("config rejected: %v %s", err, output)
	}
	log, err := os.Create(filepath.Join(dir, "core.log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "run", "-config", path)
	cmd.Stdout = log
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		log.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait(); _ = log.Close() })
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 100*time.Millisecond)
		if err == nil {
			conn.Close()
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	output, _ := os.ReadFile(log.Name())
	t.Fatalf("fixture listener not ready: %s", output)
}

func muxSocksRequest(t *testing.T, socks, targetPort int, command byte) (net.Conn, *net.UDPAddr) {
	t.Helper()
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", socks), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err = c.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	resp := make([]byte, 2)
	if _, err = io.ReadFull(c, resp); err != nil || resp[1] != 0 {
		t.Fatalf("SOCKS negotiation: %v %v", resp, err)
	}
	req := []byte{5, command, 0, 1, 127, 0, 0, 1, 0, 0}
	binary.BigEndian.PutUint16(req[8:], uint16(targetPort))
	if command == 3 {
		copy(req[4:8], []byte{0, 0, 0, 0})
	}
	if _, err = c.Write(req); err != nil {
		t.Fatal(err)
	}
	header := make([]byte, 4)
	if _, err = io.ReadFull(c, header); err != nil || header[1] != 0 {
		t.Fatalf("SOCKS request failed: %v %v", header, err)
	}
	var addr net.IP
	switch header[3] {
	case 1:
		addr = make(net.IP, 4)
	case 4:
		addr = make(net.IP, 16)
	default:
		t.Fatalf("unexpected SOCKS reply type %d", header[3])
	}
	if _, err = io.ReadFull(c, addr); err != nil {
		t.Fatal(err)
	}
	port := make([]byte, 2)
	if _, err = io.ReadFull(c, port); err != nil {
		t.Fatal(err)
	}
	if addr.IsUnspecified() {
		addr = net.IPv4(127, 0, 0, 1)
	}
	return c, &net.UDPAddr{IP: addr, Port: int(binary.BigEndian.Uint16(port))}
}

func TestLegacyMuxDualCoreLoopback(t *testing.T) {
	current := os.Getenv("LIFE_TEST_XRAY_BINARY")
	prior := os.Getenv("LIFE_TEST_OLD_XRAY_BINARY")
	if current == "" || prior == "" {
		t.Skip("set current and previous Xray fixture binaries")
	}
	tcpEcho, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcpEcho.Close()
	go func() {
		for {
			c, err := tcpEcho.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	udpEcho, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer udpEcho.Close()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, addr, err := udpEcho.ReadFromUDP(buf)
			if err != nil {
				return
			}
			_, _ = udpEcho.WriteToUDP(buf[:n], addr)
		}
	}()
	for _, protocol := range []string{"vless", "vmess"} {
		for _, server := range []struct{ name, bin string }{{"old", prior}, {"new", current}} {
			t.Run(protocol+"/server-"+server.name, func(t *testing.T) {
				serverPort := freePort(t)
				serverConfig := fmt.Sprintf(`{"log":{"loglevel":"error"},"dns":{"servers":["localhost"]},"inbounds":[{"listen":"127.0.0.1","port":%d,"protocol":%q,"settings":{"clients":[{"id":%q}],"decryption":"none"}}],"outbounds":[{"protocol":"freedom","settings":{"finalRules":[{"action":"allow","ip":["127.0.0.1/32"]}]}}]}`, serverPort, protocol, muxFixtureID)
				startMuxFixture(t, server.bin, serverConfig, serverPort)
				for _, client := range []struct{ name, bin string }{{"old", prior}, {"new", current}} {
					t.Run("client-"+client.name, func(t *testing.T) {
						raw := fmt.Sprintf(`{"protocol":%q,"settings":{"address":"127.0.0.1","port":%d,"id":%q,"encryption":"none","security":"auto"},"mux":{"enabled":true,"concurrency":8,"xudpConcurrency":16,"xudpProxyUDP443":"reject"}}`, protocol, serverPort, muxFixtureID)
						normalized, err := json_util.FlattenXrayOutbound([]byte(raw))
						if err != nil {
							t.Fatal(err)
						}
						socksPort := freePort(t)
						clientConfig := fmt.Sprintf(`{"log":{"loglevel":"error"},"dns":{"servers":["localhost"]},"inbounds":[{"listen":"127.0.0.1","port":%d,"protocol":"socks","settings":{"auth":"noauth","udp":true}}],"outbounds":[%s]}`, socksPort, normalized)
						startMuxFixture(t, client.bin, clientConfig, socksPort)
						c, _ := muxSocksRequest(t, socksPort, tcpEcho.Addr().(*net.TCPAddr).Port, 1)
						if _, err := c.Write([]byte("tcp-mux-fixture")); err != nil {
							t.Fatal(err)
						}
						result := make([]byte, len("tcp-mux-fixture"))
						if _, err = io.ReadFull(c, result); err != nil || string(result) != "tcp-mux-fixture" {
							t.Fatalf("TCP mux echo: %q %v", result, err)
						}
						_, relay := muxSocksRequest(t, socksPort, 0, 3)
						udp, err := net.DialUDP("udp", nil, relay)
						if err != nil {
							t.Fatal(err)
						}
						defer udp.Close()
						_ = udp.SetDeadline(time.Now().Add(3 * time.Second))
						packet := []byte{0, 0, 0, 1, 127, 0, 0, 1, 0, 0}
						binary.BigEndian.PutUint16(packet[8:], uint16(udpEcho.LocalAddr().(*net.UDPAddr).Port))
						packet = append(packet, []byte("udp-mux-fixture")...)
						if _, err = udp.Write(packet); err != nil {
							t.Fatal(err)
						}
						response := make([]byte, 2048)
						n, err := udp.Read(response)
						if err != nil || !strings.HasSuffix(string(response[:n]), "udp-mux-fixture") {
							t.Fatalf("UDP mux echo: %q %v", response[:n], err)
						}
					})
				}
			})
		}
	}
}
