package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/wirecodec"
)

func TestRevisionedSnapshotCacheAndLegacyFallback(t *testing.T) {
	var batched, legacy, unchanged, delta int
	var broken bool
	fixture := TrafficSnapshot{Inbounds: []*model.Inbound{{Tag: "keep", Up: 100}}, LastOnlineMap: map[string]int64{"client": 1}, OnlineTree: map[string][]string{"node": {"client"}}, ActiveInboundTree: map[string][]string{"node": {"keep"}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(wirecodec.CapsHeader, wirecodec.NodeCaps)
		var obj any
		switch r.URL.Path {
		case "/ping":
			obj = nil
		case "/panel/api/nodes/snapshot":
			batched++
			if broken {
				http.Error(w, "unsupported", http.StatusNotFound)
				return
			}
			batch, err := SnapshotBatch(&fixture, r.URL.Query().Get("revision"), r.URL.Query())
			if err != nil {
				t.Error(err)
				return
			}
			if batch.Unchanged {
				unchanged++
			}
			if len(batch.Delta) > 0 {
				delta++
			}
			obj = batch
		case "/panel/api/inbounds/list":
			legacy++
			obj = fixture.Inbounds
		case "/panel/api/clients/onlinesByGuid":
			legacy++
			obj = fixture.OnlineTree
		case "/panel/api/clients/lastOnline":
			legacy++
			obj = fixture.LastOnlineMap
		case "/panel/api/clients/activeInbounds":
			legacy++
			obj = fixture.ActiveInboundTree
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": obj})
	}))
	defer srv.Close()
	r := NewRemote(nodeForPlainServer(t, srv, "verify", "test-token"), nil)
	if _, err := r.do(context.Background(), http.MethodGet, "ping", nil); err != nil {
		t.Fatal(err)
	}
	first, err := r.FetchTrafficSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	first.Inbounds[0].Tag = "mutated"
	first.OnlineTree["node"][0] = "wrong"
	second, err := r.FetchTrafficSnapshot(context.Background())
	if err != nil || second.Inbounds[0].Tag != "keep" || second.OnlineTree["node"][0] != "client" || unchanged != 1 || legacy != 0 {
		t.Fatalf("cache mutated or no unchanged: %+v %v", second, err)
	}
	fixture.Inbounds[0].Up = 200
	third, err := r.FetchTrafficSnapshot(context.Background())
	if err != nil || third.Inbounds[0].Up != 200 || unchanged != 1 || delta != 1 {
		t.Fatal("counter update lost", err)
	}
	broken = true
	fourth, err := r.FetchTrafficSnapshot(context.Background())
	if err != nil || fourth.Inbounds[0].Up != 200 || legacy != 4 || batched != 4 {
		t.Fatalf("legacy fallback lost accounting: %+v %v legacy=%d", fourth, err, legacy)
	}
}

func TestLifeLegacyNodeWithoutSnapshotCapability(t *testing.T) {
	var legacy, batch int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			t.Errorf("unexpected legacy polling method: %s", r.Method)
		}
		var o any
		switch r.URL.Path {
		case "/ping":
			o = nil
		case "/panel/api/nodes/snapshot":
			batch++
			http.Error(w, "unsupported", 404)
			return
		case "/panel/api/inbounds/list":
			legacy++
			o = []*model.Inbound{{Tag: "legacy", Up: 42}}
		case "/panel/api/clients/onlinesByGuid":
			legacy++
			o = map[string][]string{"legacy": {"fixture"}}
		case "/panel/api/clients/lastOnline":
			legacy++
			o = map[string]int64{}
		case "/panel/api/clients/activeInbounds":
			legacy++
			o = map[string][]string{}
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": o})
	}))
	defer srv.Close()
	r := NewRemote(nodeForPlainServer(t, srv, "verify", "fixture-token"), nil)
	if _, err := r.do(context.Background(), http.MethodGet, "ping", nil); err != nil {
		t.Fatal(err)
	}
	out, err := r.FetchTrafficSnapshot(context.Background())
	if err != nil || len(out.Inbounds) != 1 || out.Inbounds[0].Up != 42 || batch != 0 || legacy != 4 {
		t.Fatalf("legacy snapshot failed: %v, batch=%d legacy=%d", err, batch, legacy)
	}
}
