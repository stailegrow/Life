package runtime

import (
	"net/http"
	"testing"
)

func TestNodeRedirectPolicy(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		allowed  bool
	}{
		{"https://edge.example/api", "http://edge.example/api", false},
		{"http://edge.example/api", "http://edge.example/other", true},
		{"http://edge.example/api", "https://edge.example/other", true},
		{"https://edge.example/api", "https://other.example/other", false},
		{"https://edge.example/api", "https://edge.example:9443/other", false},
		{"https://edge.example/api", "https://edge.example/other", true},
	} {
		from, _ := http.NewRequest("GET", tc.from, nil)
		to, _ := http.NewRequest("GET", tc.to, nil)
		if got := NodeRedirectPolicy(to, []*http.Request{from}) == nil; got != tc.allowed {
			t.Errorf("%s -> %s allowed=%v", tc.from, tc.to, got)
		}
	}
}
