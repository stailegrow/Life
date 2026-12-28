package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func newTrafficTestEngine(t *testing.T, lines ...string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	binDir := t.TempDir()
	t.Setenv("XUI_BIN_FOLDER", binDir)
	accessLog := filepath.Join(binDir, "access.log")
	cfg, _ := json.Marshal(map[string]any{"log": map[string]any{"access": accessLog, "error": "none"}})
	if err := os.WriteFile(filepath.Join(binDir, "config.json"), cfg, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(accessLog, []byte(strings.Join(lines, "")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (service.TrafficLogService{}).Collect(t.Context()); err != nil {
		t.Fatal(err)
	}
	engine := gin.New()
	NewTrafficController(engine.Group("/panel/api/traffic"))
	return engine
}

func trafficLine(at time.Time, email, host string) string {
	return at.Format("2006/01/02 15:04:05.000000") + " from 203.0.113.5:4444 accepted tcp:" + host + ":443 [in >> direct] email: " + email + "\n"
}

func TestTrafficExportAppliesQueryFilters(t *testing.T) {
	now := time.Now()
	engine := newTrafficTestEngine(t,
		trafficLine(now, "anna", "vk.com"),
		trafficLine(now, "anna", "ya.ru"),
		trafficLine(now, "bob", "vk.com"))
	doHostReq(t, engine, http.MethodPost, "/panel/api/traffic/blocklist", map[string]any{"patterns": []string{"vk.com"}})

	req := httptest.NewRequest(http.MethodGet, "/panel/api/traffic/export?email=anna&flaggedOnly=true", nil)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment; filename=traffic-") || !strings.HasSuffix(cd, ".csv") {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	body := strings.TrimPrefix(w.Body.String(), "\ufeff")
	if body == w.Body.String() {
		t.Fatal("CSV lacks the UTF-8 BOM Excel needs to read Cyrillic client names")
	}
	rows := strings.Split(strings.TrimSpace(body), "\n")
	if len(rows) != 2 || !strings.Contains(rows[1], ",anna,vk.com,") {
		t.Fatalf("export rows = %q", rows)
	}

	other := httptest.NewRecorder()
	engine.ServeHTTP(other, httptest.NewRequest(http.MethodGet, "/panel/api/traffic/export?server=node:elsewhere", nil))
	if rows := strings.Split(strings.TrimSpace(other.Body.String()), "\n"); len(rows) != 1 {
		t.Fatalf("export for another server = %q, want the header only", rows)
	}
}

func TestTrafficSummaryReadsJSONFilter(t *testing.T) {
	now := time.Now()
	engine := newTrafficTestEngine(t,
		trafficLine(now, "anna", "vk.com"),
		trafficLine(now, "bob", "ya.ru"))

	env := doHostReq(t, engine, http.MethodPost, "/panel/api/traffic/summary", map[string]any{"email": "bob"})
	var sum struct {
		Connections int64 `json:"connections"`
		TopHosts    []struct {
			Host string `json:"host"`
		} `json:"topHosts"`
	}
	if err := json.Unmarshal(env.Obj, &sum); err != nil {
		t.Fatal(err)
	}
	if !env.Success || sum.Connections != 1 || len(sum.TopHosts) != 1 || sum.TopHosts[0].Host != "ya.ru" {
		t.Fatalf("summary for bob = %+v (%s)", sum, env.Msg)
	}
}
