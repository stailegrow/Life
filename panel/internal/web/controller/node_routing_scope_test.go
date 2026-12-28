package controller

import (
	"net/http"
	"testing"
)

func TestSharedRoutingPeerScope(t *testing.T) {
	if !scopeAllows(nodeSyncScopeAllow, "/nodes/sharedRouting/apply", http.MethodPost) || !scopeAllows(nodeSyncScopeAllow, "/nodes/snapshot", http.MethodGet) {
		t.Fatal("peer endpoint not allowed")
	}
	for _, path := range []string{"/nodes/sharedRouting", "/nodes/sharedRouting/apply", "/nodes/snapshot"} {
		if scopeAllows(nodeSyncScopeAllow, path, http.MethodDelete) {
			t.Fatalf("unexpected delete scope %s", path)
		}
	}
	if scopeAllows(nodeSyncScopeAllow, "/nodes/sharedRouting", http.MethodPost) || scopeAllows(nodeSyncScopeAllow, "/nodes/sharedRouting", http.MethodGet) {
		t.Fatal("peer can alter or read master's policy selection")
	}
	if _, ok := monitorScopeAllow["/nodes/sharedRouting/apply"]; ok {
		t.Fatal("monitor scope can apply policy")
	}
}
