package job

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/trafficlog"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func seedAccessLog(t *testing.T, hosts ...string) string {
	t.Helper()
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	accessLog := filepath.Join(t.TempDir(), "access.log")
	var b strings.Builder
	stamp := time.Now().Format("2006/01/02 15:04:05.000000")
	for _, h := range hosts {
		b.WriteString(stamp + " from 203.0.113.5:4444 accepted tcp:" + h + ":443 [in >> direct] email: anna\n")
	}
	if err := os.WriteFile(accessLog, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	writeLogConfig(t, accessLog, "none")
	return accessLog
}

func storedConnections(t *testing.T) int64 {
	t.Helper()
	page, err := service.TrafficLogService{}.Connections(t.Context(), service.TrafficLogPageRequest{TrafficFilter: trafficlog.TrafficFilter{}, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	return page.Total
}

// Truncating the access log before the collector read it would silently drop
// every connection written since its last tick.
func TestLogTruncationCollectsTrafficFirst(t *testing.T) {
	cases := map[string]func(){
		"prune oversized log": func() {
			oldMax := maxXrayLogBytes
			maxXrayLogBytes = 8
			defer func() { maxXrayLogBytes = oldMax }()
			NewPruneXrayLogsJob().Run()
		},
		"daily wipe": func() { NewClearLogsJob().Run() },
	}
	for name, truncate := range cases {
		t.Run(name, func(t *testing.T) {
			accessLog := seedAccessLog(t, "one.com", "two.com")
			t.Setenv("XUI_LOG_FOLDER", t.TempDir())

			truncate()

			if info, err := os.Stat(accessLog); err != nil || info.Size() != 0 {
				t.Fatalf("access log was not truncated: %v %v", info, err)
			}
			if got := storedConnections(t); got != 2 {
				t.Fatalf("stored %d connections before truncation, want 2", got)
			}
		})
	}
}

func TestCollectTrafficLogJobSkipsDisabledAccessLog(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	writeLogConfig(t, "none", "none")
	NewCollectTrafficLogJob().Run()
	if _, err := os.Stat("none"); err == nil {
		os.Remove("none")
		t.Fatal(`collector opened a file named "none"`)
	}
	if got := storedConnections(t); got != 0 {
		t.Fatalf("stored %d connections with the access log off", got)
	}
}
