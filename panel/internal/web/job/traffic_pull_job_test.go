package job

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/trafficlog"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// fakeTrafficNode serves /panel/api/traffic/pull from its own store, as a
// node panel does; swap replaces the store to model a recreated node DB.
type fakeTrafficNode struct {
	t     *testing.T
	store *trafficlog.Store
	log   string
	srv   *httptest.Server
}

func newFakeTrafficNode(t *testing.T) *fakeTrafficNode {
	t.Helper()
	n := &fakeTrafficNode{t: t}
	n.swap()
	n.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/panel/api/traffic/pull" {
			http.NotFound(w, r)
			return
		}
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		page, err := n.store.Pull(r.Context(), after, limit)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": err == nil, "obj": page})
	}))
	t.Cleanup(n.srv.Close)
	return n
}

func (n *fakeTrafficNode) swap() {
	dir := n.t.TempDir()
	s, err := trafficlog.Open(n.t.Context(), filepath.Join(dir, "node.db"), time.Local)
	if err != nil {
		n.t.Fatal(err)
	}
	n.t.Cleanup(func() { s.Close() })
	n.store, n.log = s, filepath.Join(dir, "access.log")
}

func (n *fakeTrafficNode) visit(hosts ...string) {
	n.t.Helper()
	f, err := os.OpenFile(n.log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		n.t.Fatal(err)
	}
	stamp := time.Now().Add(-time.Minute).Format("2006/01/02 15:04:05.000000")
	for _, h := range hosts {
		fmt.Fprintf(f, "%s from 198.51.100.7:4000 accepted tcp:%s:443 [in-de >> direct] email: bob\n", stamp, h)
	}
	f.Close()
	if _, err := n.store.Collect(n.t.Context(), n.log); err != nil {
		n.t.Fatal(err)
	}
}

func seedTrafficNode(t *testing.T, n *fakeTrafficNode, status string) {
	t.Helper()
	u, _ := url.Parse(n.srv.URL)
	port, _ := strconv.Atoi(u.Port())
	if err := database.GetDB().Create(&model.Node{
		Name: "Germany", Scheme: "http", Address: u.Hostname(), Port: port, BasePath: "/", ApiToken: "t",
		Enable: true, AllowPrivateAddress: true, Status: status, Guid: "guid-de",
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func masterHosts(t *testing.T) string {
	t.Helper()
	page, err := service.TrafficLogService{}.Connections(t.Context(), service.TrafficLogPageRequest{
		TrafficFilter: trafficlog.TrafficFilter{Server: "node:guid-de"}, Page: 1, PageSize: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	var hosts []string
	for _, it := range page.Items {
		if it.Server != "Germany" {
			t.Fatalf("row from the node is labelled %q", it.Server)
		}
		hosts = append(hosts, it.Host)
	}
	return strings.Join(hosts, ",")
}

func initPullMaster(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dir)
	dbtest.InitDB(t, filepath.Join(dir, "x-ui.db"))
	prev := runtime.GetManager()
	runtime.SetManager(runtime.NewManager(runtime.LocalDeps{APIPort: func() int { return 0 }, SetNeedRestart: func() {}}))
	t.Cleanup(func() { runtime.SetManager(prev) })
}

func TestPullTrafficLogJobCollectsNodeConnections(t *testing.T) {
	initPullMaster(t)
	node := newFakeTrafficNode(t)
	seedTrafficNode(t, node, "online")
	job := NewPullTrafficLogJob()

	node.visit("a.com", "b.com")
	job.Run()
	if got := masterHosts(t); got != "b.com,a.com" {
		t.Fatalf("after first pull: %s", got)
	}

	node.visit("c.com")
	job.Run()
	job.Run()
	if got := masterHosts(t); got != "c.com,b.com,a.com" {
		t.Fatalf("second pull must add only the new row once: %s", got)
	}

	// Recreated node store: row ids restart, so the cursor must start over.
	node.swap()
	node.visit("d.com")
	job.Run()
	job.Run()
	if got := masterHosts(t); got != "d.com,c.com,b.com,a.com" {
		t.Fatalf("after node store reset: %s", got)
	}
}

func TestPullTrafficLogJobSkipsOfflineNodes(t *testing.T) {
	initPullMaster(t)
	node := newFakeTrafficNode(t)
	seedTrafficNode(t, node, "offline")
	node.visit("a.com")
	NewPullTrafficLogJob().Run()
	if got := masterHosts(t); got != "" {
		t.Fatalf("pulled from an offline node: %s", got)
	}
}
