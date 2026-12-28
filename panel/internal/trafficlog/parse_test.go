package trafficlog

import (
	"testing"
	"time"
)

func TestParseLine(t *testing.T) {
	loc := time.FixedZone("MSK", 3*3600)
	at := func(s string) int64 {
		t.Helper()
		v, err := time.ParseInLocation("2006/01/02 15:04:05", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v.Unix()
	}

	tests := []struct {
		name string
		line string
		want Conn
		ok   bool
	}{
		{
			name: "domain sent by client",
			line: "2026/11/17 10:54:54.760372 from 127.0.0.1:57470 accepted tcp:vk.com:443 [in-443-tcp >> direct] email: ivan@test",
			want: Conn{TS: at("2026/11/17 10:54:54"), Email: "ivan@test", Host: "vk.com", Port: 443, Network: NetworkTCP, Source: "127.0.0.1", Inbound: "in-443-tcp", Outbound: "direct"},
			ok:   true,
		},
		{
			name: "ip only, rule-routed arrow, udp",
			line: "2026/11/17 10:54:55.000001 from 203.0.113.9:4000 accepted udp:8.8.8.8:53 [in-443-tcp -> blocked] email: anna",
			want: Conn{TS: at("2026/11/17 10:54:55"), Email: "anna", Host: "8.8.8.8", Port: 53, Network: NetworkUDP, Source: "203.0.113.9", Inbound: "in-443-tcp", Outbound: "blocked"},
			ok:   true,
		},
		{
			name: "ipv6 target and source keep the address without brackets",
			line: "2026/11/17 10:54:56.1 from [2001:db8::1]:5000 accepted tcp:[2a00:1450::200e]:443 [in >> direct] email: Bob@X",
			want: Conn{TS: at("2026/11/17 10:54:56"), Email: "Bob@X", Host: "2a00:1450::200e", Port: 443, Network: NetworkTCP, Source: "2001:db8::1", Inbound: "in", Outbound: "direct"},
			ok:   true,
		},
		{
			name: "host is lower-cased so one site is one row",
			line: "2026/11/17 10:54:57.1 from tcp:198.51.100.7:1 accepted tcp:WWW.Example.COM:443 [in >> direct] email: e",
			want: Conn{TS: at("2026/11/17 10:54:57"), Email: "e", Host: "www.example.com", Port: 443, Network: NetworkTCP, Source: "198.51.100.7", Inbound: "in", Outbound: "direct"},
			ok:   true,
		},
		{name: "no email is not a client connection", line: "2026/11/17 10:54:58.1 from 127.0.0.1:1 accepted tcp:x.com:443 [api >> api]"},
		{name: "core DNS query is not user traffic", line: "2026/11/17 10:54:58.1 from DNS accepted udp:1.1.1.1:53 [direct]"},
		{name: "rejected line", line: "2026/11/17 10:54:58.1 from 1.2.3.4:1 rejected  proxy/vless/encoding: invalid request user id"},
		{name: "truncated line", line: "2026/11/17 10:54:58.1 from 1.2.3.4:1 accepted tcp:x.com"},
		{name: "garbage", line: "hello"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseLine(tc.line, loc)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (got %+v)", ok, tc.ok, got)
			}
			if ok && got != tc.want {
				t.Fatalf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}
