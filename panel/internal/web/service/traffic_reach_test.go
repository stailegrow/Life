package service

import (
	"context"
	"fmt"
	"net"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestReachTargetsTakeExposedTCPInboundsPerServer(t *testing.T) {
	id := func(n int) *int { return &n }
	nodes := []*model.Node{
		{Id: 1, Name: "Germany", Address: "48.102.177.172", Enable: true},
		{Id: 2, Name: "Finland", Address: "fl.example", Enable: true},
		{Id: 3, Name: "Old", Address: "9.9.9.9", Enable: false},
	}
	keys := map[int]string{1: "node:de", 2: "node:fl", 3: "node:old"}
	inbounds := []*model.Inbound{
		{Enable: true, Protocol: model.VLESS, Port: 443, Listen: "0.0.0.0"},
		{Enable: false, Protocol: model.VLESS, Port: 2026},
		{Enable: true, Protocol: model.VLESS, Port: 62789, Listen: "127.0.0.1"},
		{Enable: true, Protocol: model.WireGuard, Port: 51820},
		{Enable: true, Protocol: model.VLESS, Port: 443, NodeID: id(1)},
		{Enable: true, Protocol: model.Trojan, Port: 443, NodeID: id(1)},
		{Enable: true, Protocol: model.VLESS, Port: 2028, NodeID: id(2)},
		{Enable: true, Protocol: model.VLESS, Port: 443, NodeID: id(3)},
	}
	lookup := func(_ context.Context, host string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("2a01::1")}, {IP: net.ParseIP("2.26.69.140")}}, nil
	}
	var got []string
	for _, t := range reachTargets(t.Context(), inbounds, nodes, keys, "2.27.55.240", lookup) {
		got = append(got, fmt.Sprintf("%s(%s) %s:%d", t.Server, t.Name, t.IP, t.Port))
	}
	want := "[local() 2.27.55.240:443 node:fl(Finland) 2.26.69.140:2028 node:de(Germany) 48.102.177.172:443]"
	if fmt.Sprint(got) != want {
		t.Fatalf("targets\n got %v\nwant %s", got, want)
	}
}
