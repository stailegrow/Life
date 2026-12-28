package controller

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/crypto"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const mcpMonitorToken = "fake-monitor-secret-not-production"
const mcpAdminToken = "fake-admin-secret-not-production"
const mcpNodeToken = "fake-node-sync-secret-not-production"
const mcpExpiredToken = "fake-expired-secret-not-production"
const mcpDisabledToken = "fake-disabled-secret-not-production"
const mcpEndpoint = "/local-test/panel/api/mcp"

func mcpTestRouter(t *testing.T) (*gin.Engine, *mcpController, *[]string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dir)
	t.Setenv("XUI_DB_TYPE", "sqlite")
	t.Setenv("XUI_DB_DSN", "")
	dbtest.InitDB(t, filepath.Join(dir, "mcp.db"))
	db := database.GetDB()
	for _, item := range []struct {
		token, scope string
		exp          int64
	}{{mcpMonitorToken, model.ApiScopeMonitor, 0}, {mcpAdminToken, model.ApiScopeAdmin, 0}, {mcpNodeToken, model.ApiScopeNodeSync, 0}, {mcpExpiredToken, model.ApiScopeMonitor, time.Now().Add(-1 * time.Hour).UnixMilli()}, {mcpDisabledToken, model.ApiScopeMonitor, 0}} {
		row := model.ApiToken{Name: item.token, Token: crypto.HashTokenSHA256(item.token), Enabled: true, Scope: item.scope, ExpiresAt: item.exp}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		if item.token == mcpDisabledToken {
			if err := db.Model(&row).Update("enabled", false).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	s := &service.Status{PanelVersion: "1.4.0", Cpu: 12.5, Uptime: 100, T: time.Now(), PanelGuid: "do-not-expose-guid"}
	s.Xray.State = service.Running
	s.Xray.Version = "26.12.22"
	s.Xray.ErrorMsg = "do-not-expose-error"
	s.PublicIP.IPv4 = "192.0.2.1"
	m := newMCPController(func() *service.Status { return s })
	logs := []string{}
	m.audit = func(message string) { logs = append(logs, message) }
	engine := gin.New()
	engine.Use(sessions.Sessions("3x-ui", cookie.NewStore([]byte("mcp-test-cookie-only"))))
	g := engine.Group("/local-test")
	m.registerEndpoint(g)
	a := &APIController{}
	api := g.Group("/panel/api")
	api.Use(a.checkAPIAuth, a.enforceTokenScope, middleware.CSRFMiddleware(getRemoteIp))
	m.registerSettings(api)
	return engine, m, &logs
}
func mcpReq(r http.Handler, token, method, path, body string, headers ...[2]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, h := range headers {
		req.Header.Set(h[0], h[1])
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}
func mcpCall(name string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":{}}}`
}
func TestMCPOptInAuthAndBounds(t *testing.T) {
	r, m, _ := mcpTestRouter(t)
	if w := mcpReq(r, mcpAdminToken, "POST", mcpEndpoint, mcpCall("panel_status")); w.Code != 404 {
		t.Fatalf("default status %d", w.Code)
	}
	for _, verb := range []string{"GET", "DELETE", "HEAD", "PUT", "PATCH", "OPTIONS", "TRACE", "CONNECT"} {
		if w := mcpReq(r, mcpAdminToken, verb, mcpEndpoint, ""); w.Code != 404 {
			t.Fatalf("disabled %s status %d", verb, w.Code)
		}
	}
	cfgPath := "/local-test/panel/api/setting/mcp"
	if w := mcpReq(r, mcpMonitorToken, "POST", cfgPath, `{"enabled":true}`); w.Code != 403 {
		t.Fatalf("monitor enabled MCP: %d", w.Code)
	}
	if w := mcpReq(r, mcpAdminToken, "POST", cfgPath, `{"enabled":true}`); w.Code != 200 {
		t.Fatalf("admin enable %d %s", w.Code, w.Body.String())
	}
	if enabled, err := m.settings.MCPEnabled(); !enabled || err != nil {
		t.Fatalf("setting not saved %t %v", enabled, err)
	}
	for _, verb := range []string{"GET", "DELETE", "HEAD", "PUT", "PATCH", "OPTIONS", "TRACE", "CONNECT"} {
		if w := mcpReq(r, mcpAdminToken, verb, mcpEndpoint, ""); w.Code != 405 || w.Header().Get("Allow") != "POST" {
			t.Fatalf("enabled %s status %d; allow %q", verb, w.Code, w.Header().Get("Allow"))
		}
	}
	for _, tc := range []struct {
		token string
		want  int
	}{{"", 401}, {"wrong-token", 401}, {mcpDisabledToken, 401}, {mcpExpiredToken, 401}, {mcpNodeToken, 403}, {mcpMonitorToken, 200}} {
		if w := mcpReq(r, tc.token, "POST", mcpEndpoint, mcpCall("panel_status")); w.Code != tc.want {
			t.Fatalf("wrong auth result %d want %d", w.Code, tc.want)
		}
	}
	for _, tc := range []struct {
		method, body string
		headers      [][2]string
		want         int
	}{
		{"GET", "", nil, 405}, {"POST", `{`, nil, 400}, {"POST", `[]`, nil, 400}, {"POST", `{"jsonrpc":"2.0","id":{},"method":"ping"}`, nil, 400}, {"POST", strings.Repeat("a", mcpMaxBody+1), nil, 413}, {"POST", mcpCall("panel_status"), [][2]string{{"Origin", "https://evil.invalid"}}, 403}, {"POST", mcpCall("panel_status"), [][2]string{{"Origin", "null"}}, 403}, {"POST", mcpCall("panel_status"), [][2]string{{"Content-Type", "text/plain"}}, 415}, {"POST", mcpCall("panel_status"), [][2]string{{"Accept", "text/event-stream"}}, 406}, {"POST", mcpCall("panel_status"), [][2]string{{"MCP-Protocol-Version", "unsupported"}}, 400},
	} {
		if w := mcpReq(r, mcpMonitorToken, tc.method, mcpEndpoint, tc.body, tc.headers...); w.Code != tc.want {
			t.Fatalf("bounds %d want %d: %s", w.Code, tc.want, w.Body.String())
		}
	}
	if w := mcpReq(r, mcpAdminToken, "POST", cfgPath, `{"enabled":false}`); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := mcpReq(r, mcpMonitorToken, "POST", mcpEndpoint, mcpCall("panel_status")); w.Code != 404 {
		t.Fatal("disable ineffective")
	}
}
func TestMCPHandshakeAndScopedReads(t *testing.T) {
	r, m, logs := mcpTestRouter(t)
	if err := m.settings.SetMCPEnabled(true); err != nil {
		t.Fatal(err)
	}
	db := database.GetDB()
	node := model.Node{Name: "secret-node-label", Address: "hidden.example.invalid", ApiToken: "hidden-secret", Status: "offline", Enable: true}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ClientRecord{Email: "hidden-client@example.invalid", Password: "hidden-password", Enable: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&xray.ClientTraffic{Email: "hidden-client@example.invalid", Enable: true, Up: 12, Down: 34}).Error; err != nil {
		t.Fatal(err)
	}
	// Real round trip through an ephemeral local HTTP listener, no production DB.
	server := httptest.NewServer(r)
	defer server.Close()
	client := server.Client()
	post := func(token, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequest("POST", server.URL+mcpEndpoint, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(data)
	}
	code, body := post(mcpMonitorToken, `{"jsonrpc":"2.0","id":"handshake","method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"local-test","version":"1"}}}`)
	if code != 200 || !strings.Contains(body, `"protocolVersion":"2025-11-25"`) || !strings.Contains(body, `"id":"handshake"`) {
		t.Fatalf("initialize %d %s", code, body)
	}
	code, body = post(mcpMonitorToken, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if code != 202 || body != "" {
		t.Fatalf("notification %d %s", code, body)
	}
	list := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	code, body = post(mcpMonitorToken, list)
	if code != 200 || strings.Contains(body, "client_traffic_summary") || !strings.Contains(body, "panel_status") || !strings.Contains(body, "readOnlyHint") {
		t.Fatalf("monitor list %d %s", code, body)
	}
	code, body = post(mcpMonitorToken, mcpCall("client_traffic_summary"))
	if code != 200 || !strings.Contains(body, "Tool unavailable for token scope") {
		t.Fatalf("scope denied %d %s", code, body)
	}
	for _, name := range []string{"panel_status", "node_status", "incident_summary", "client_traffic_summary"} {
		code, body = post(mcpAdminToken, mcpCall(name))
		if code != 200 || strings.Contains(body, `"isError":true`) {
			t.Fatalf("tool %s %d %s", name, code, body)
		}
		for _, secret := range []string{"hidden-", "do-not-expose", "192.0.2.1", mcpAdminToken, mcpMonitorToken} {
			if strings.Contains(body, secret) {
				t.Fatalf("tool %s leaked secret marker %s", name, secret)
			}
		}
		var envelope struct {
			Result struct{ Content []struct{ Text string } }
		}
		if err := json.Unmarshal([]byte(body), &envelope); err != nil || len(envelope.Result.Content) != 1 {
			t.Fatal("invalid tool content")
		}
		v := map[string]any{}
		if err := json.Unmarshal([]byte(envelope.Result.Content[0].Text), &v); err != nil {
			t.Fatal(err)
		}
		if name == "node_status" && v["offline"] != float64(1) {
			t.Fatalf("node aggregate: %v", v)
		}
		if name == "client_traffic_summary" && (v["storedUploadBytes"] != float64(12) || v["storedDownloadBytes"] != float64(34) || v["totalClients"] != float64(1)) {
			t.Fatalf("client aggregate: %v", v)
		}
	}
	code, body = post(mcpAdminToken, `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"panel_status","arguments":{"command":"id"}}}`)
	if code != 200 || !strings.Contains(body, "Invalid tool arguments") {
		t.Fatalf("invalid args %d %s", code, body)
	}
	code, body = post(mcpAdminToken, mcpCall("unknown-"+mcpAdminToken))
	if code != 200 || !strings.Contains(body, "Unknown tool") {
		t.Fatalf("unknown tool %d %s", code, body)
	}
	trace := strings.Join(*logs, "\n")
	if !strings.Contains(trace, "MCP tool read") || !strings.Contains(trace, "MCP tool denied") || strings.Contains(trace, mcpAdminToken) || strings.Contains(trace, mcpMonitorToken) || strings.Contains(trace, "hidden-") {
		t.Fatalf("bad audit %s", trace)
	}
	// Revocation is checked again for each call; there is no session bypass.
	if err := db.Model(&model.ApiToken{}).Where("token=?", crypto.HashTokenSHA256(mcpMonitorToken)).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if code, _ = post(mcpMonitorToken, mcpCall("panel_status")); code != 401 {
		t.Fatalf("revocation ignored: %d", code)
	}
}
