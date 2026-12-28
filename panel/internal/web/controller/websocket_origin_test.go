package controller

import (
	"net/http/httptest"
	"testing"
)

func TestWebSocketSameOriginIncludesSchemePort(t *testing.T) {
	for _, tc := range []struct {
		name, request, origin, remote, forwarded string
		want                                     bool
	}{
		{"matching", "https://panel.example:8443/ws", "https://panel.example:8443", "203.0.113.9:1234", "", true},
		{"other port", "https://panel.example:8443/ws", "https://panel.example:9443", "203.0.113.9:1234", "", false},
		{"other scheme", "https://panel.example/ws", "http://panel.example", "203.0.113.9:1234", "", false},
		{"default port", "https://panel.example/ws", "https://panel.example:443", "203.0.113.9:1234", "", true},
		{"trusted TLS termination", "http://panel.example/ws", "https://panel.example", "127.0.0.1:1234", "https", true},
		{"untrusted forwarded protocol", "http://panel.example/ws", "https://panel.example", "203.0.113.9:1234", "https", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", tc.request, nil)
			r.RemoteAddr = tc.remote
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("X-Forwarded-Proto", tc.forwarded)
			if got := checkSameOrigin(r); got != tc.want {
				t.Fatalf("origin accepted = %v; want %v", got, tc.want)
			}
		})
	}
}
