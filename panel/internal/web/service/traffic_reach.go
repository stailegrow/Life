package service

import (
	"cmp"
	"context"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/reachcheck"
	"github.com/mhsanaei/3x-ui/v3/internal/trafficlog"
)

// reachTarget is one server port to test from Russia.
type reachTarget struct {
	Server string
	Name   string
	IP     string
	Port   int
}

// tcpProtocols are the inbounds a TCP probe can tell about; UDP ones
// (WireGuard, Hysteria, TUIC) would always read as closed.
var tcpProtocols = map[model.Protocol]bool{
	model.VLESS: true, model.VMESS: true, model.Trojan: true, model.Shadowsocks: true, model.MTProto: true,
}

func localListen(listen string) bool {
	if listen == "" || listen == "0.0.0.0" || listen == "::" {
		return false
	}
	ip := net.ParseIP(listen)
	return ip == nil || ip.IsLoopback() || ip.IsPrivate()
}

// reachTargets lists every enabled TCP inbound reachable from outside, as
// address and port of the server it runs on, once per server and port.
func reachTargets(ctx context.Context, inbounds []*model.Inbound, nodes []*model.Node, keys map[int]string,
	localIP string, lookup hostLookup,
) []reachTarget {
	byID := make(map[int]*model.Node, len(nodes))
	for _, n := range nodes {
		byID[n.Id] = n
	}
	seen := map[string]bool{}
	var out []reachTarget
	for _, in := range inbounds {
		if !in.Enable || !tcpProtocols[in.Protocol] || localListen(in.Listen) || in.Port <= 0 {
			continue
		}
		t := reachTarget{Server: trafficlog.LocalServer, IP: localIP, Port: in.Port}
		if in.NodeID != nil {
			n := byID[*in.NodeID]
			if n == nil || !n.Enable {
				continue
			}
			t.Server, t.Name, t.IP = keys[n.Id], n.Name, n.Address
			if net.ParseIP(n.Address) == nil {
				t.IP = ""
				if addrs, err := lookup(ctx, n.Address); err == nil {
					for _, a := range addrs {
						if a.IP.To4() != nil {
							t.IP = a.IP.String()
							break
						}
					}
				}
			}
		}
		key := t.Server + "|" + strings.ToLower(t.IP) + "|" + strconv.Itoa(t.Port)
		if t.IP == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b reachTarget) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Port, b.Port))
	})
	return out
}

func publicIPv4(addrs []net.Addr) string {
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && publicIP(n.IP) {
			return n.IP.String()
		}
	}
	return ""
}

// ReachAlert is a server port that just got blocked from Russia or recovered.
type ReachAlert struct {
	Name   string
	IP     string
	Port   int
	Status string
}

// CheckReach probes every server port from Russia, records the answers and
// returns the ports whose block status changed. A failing probe service
// leaves only its own half of the check out.
func (TrafficLogService) CheckReach(ctx context.Context, checker *reachcheck.Checker, now time.Time) ([]ReachAlert, error) {
	nodes, err := (&NodeService{}).GetAll()
	if err != nil {
		return nil, err
	}
	var inbounds []*model.Inbound
	if err := database.GetDB().Model(model.Inbound{}).Find(&inbounds).Error; err != nil {
		return nil, err
	}
	local, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	self := (&InboundService{}).panelGuid()
	targets := reachTargets(ctx, inbounds, nodes, TrafficServerKeys(nodes, self), publicIPv4(local), net.DefaultResolver.LookupIPAddr)
	store, err := trafficLogStore()
	if err != nil {
		return nil, err
	}
	var alerts []ReachAlert
	for _, t := range targets {
		var probes []trafficlog.ReachProbe
		for _, check := range []func(context.Context, string, int) ([]reachcheck.Probe, error){checker.CheckHost, checker.Globalping} {
			got, err := check(ctx, t.IP, t.Port)
			if err != nil {
				logger.Warning("traffic log: reachability check of", t.IP, t.Port, "failed:", err)
				continue
			}
			for _, p := range got {
				probes = append(probes, trafficlog.ReachProbe(p))
			}
		}
		if len(probes) == 0 {
			continue
		}
		change, err := store.RecordReach(ctx, now, t.Server, t.Name, t.Port, probes)
		if err != nil {
			return alerts, err
		}
		if a := change.Alert(); a != "" {
			alerts = append(alerts, ReachAlert{Name: t.Name, IP: t.IP, Port: t.Port, Status: a})
		}
	}
	return alerts, nil
}

func (TrafficLogService) Reachability(ctx context.Context, f trafficlog.TrafficFilter) (trafficlog.TrafficReachReport, error) {
	store, err := trafficLogStore()
	if err != nil {
		return trafficlog.TrafficReachReport{}, err
	}
	return store.Reachability(ctx, f, time.Now())
}
