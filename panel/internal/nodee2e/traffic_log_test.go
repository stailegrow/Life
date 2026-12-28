package nodee2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// pullTimeout covers the node's 5s collector plus the master's 30s pull tick.
const pullTimeout = 90 * time.Second

// enableAccessLog switches the Xray template's access log on before the panel
// starts: the one step an operator takes on each node to have it analysed.
func (p *panel) enableAccessLog() string {
	p.t.Helper()
	sharedDBMu.Lock()
	defer sharedDBMu.Unlock()
	if err := database.InitDB(filepath.Join(p.dir, "db", "x-ui.db")); err != nil {
		p.t.Fatalf("%s: open db: %v", p.name, err)
	}
	defer func() { _ = database.CloseDB() }()
	raw, err := (&service.SettingService{}).GetXrayConfigTemplate()
	if err != nil {
		p.t.Fatal(err)
	}
	tpl := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &tpl); err != nil {
		p.t.Fatal(err)
	}
	logCfg, _ := tpl["log"].(map[string]any)
	if logCfg == nil {
		logCfg = map[string]any{}
	}
	logCfg["access"] = "./access.log"
	tpl["log"] = logCfg
	b, _ := json.Marshal(tpl)
	db := database.GetDB()
	db.Exec("DELETE FROM settings WHERE key = ?", "xrayTemplateConfig")
	if err := db.Exec("INSERT INTO settings(key, value) VALUES (?, ?)", "xrayTemplateConfig", string(b)).Error; err != nil {
		p.t.Fatal(err)
	}
	return filepath.Join(p.dir, "log", "access.log")
}

func TestNodeTrafficLogReachesMaster(t *testing.T) {
	bin := panelBinary(t)
	master := newPanel(t, bin, "master")
	node := newPanel(t, bin, "node")
	link := node.mintToken("master-link", "node-sync")
	accessLog := node.enableAccessLog()
	master.start()
	node.start()

	master.call(http.MethodPost, "/panel/api/nodes/add", map[string]any{
		"name": "n1", "scheme": "http", "address": "127.0.0.1", "port": node.port, "basePath": "/",
		"apiToken": link, "enable": true, "allowPrivateAddress": true,
	})

	stamp := time.Now().Add(-time.Minute).Format("2006/01/02 15:04:05.000000")
	f, err := os.OpenFile(accessLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"node-one.example", "node-two.example"} {
		fmt.Fprintf(f, "%s from 198.51.100.7:4000 accepted tcp:%s:443 [in >> direct] email: e2e-client\n", stamp, host)
	}
	f.Close()

	eventually(t, pullTimeout, "master shows the node's connections under its name", func() (bool, string) {
		obj := master.call(http.MethodPost, "/panel/api/traffic/connections", map[string]any{"page": 1, "pageSize": 10})
		var page struct {
			Total int `json:"total"`
			Items []struct {
				Server string `json:"server"`
				Host   string `json:"host"`
			} `json:"items"`
		}
		_ = json.Unmarshal(obj, &page)
		got := []string{}
		for _, it := range page.Items {
			got = append(got, it.Server+"/"+it.Host)
		}
		joined := strings.Join(got, ",")
		return page.Total == 2 && strings.Contains(joined, "n1/node-one.example") && strings.Contains(joined, "n1/node-two.example"), joined
	})
}
