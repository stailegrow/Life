package job

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/eventbus"
	"github.com/mhsanaei/3x-ui/v3/internal/reachcheck"
)

// checkHostStub answers like check-host.net: Moscow times out while Europe connects.
func checkHostStub(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/check-tcp"):
			fmt.Fprint(w, `{"ok":1,"request_id":"abc","nodes":{"ru2.node.check-host.net":["ru","Russia","Moscow"]}}`)
		case r.URL.Path == "/check-result/abc":
			fmt.Fprint(w, `{"ru2.node.check-host.net":[{"error":"Connection timed out"}],"nl1.node.check-host.net":[{"address":"x","time":0.01}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCheckReachJobAlertsOnceWhenANodeGetsBlocked(t *testing.T) {
	initPullMaster(t)
	node := &model.Node{Name: "Germany", Scheme: "https", Address: "198.51.100.20", Port: 2053, BasePath: "/", ApiToken: "t", Enable: true}
	if err := database.GetDB().Create(node).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Create(&model.Inbound{
		Tag: "de-443", Enable: true, Protocol: model.VLESS, Port: 443, NodeID: &node.Id, Settings: "{}",
	}).Error; err != nil {
		t.Fatal(err)
	}
	stub := checkHostStub(t)

	bus := eventbus.New(0)
	prev := EventBus
	EventBus = bus
	t.Cleanup(func() { EventBus = prev; bus.Stop() })
	got := make(chan string, 8)
	bus.Subscribe("test", func(e eventbus.Event) {
		if d, ok := e.Data.(*eventbus.ReachChangedData); ok && e.Type == eventbus.EventReachChanged {
			got <- fmt.Sprintf("%s:%d=%s %s", e.Source, d.Port, d.Server, d.Status)
		}
	})

	j := NewCheckReachJob()
	j.checker = &reachcheck.Checker{Client: stub.Client(), CheckHostURL: stub.URL, GlobalpingURL: stub.URL, Poll: time.Millisecond, PollAttempts: 3}
	j.Run()
	j.Run()
	select {
	case alert := <-got:
		if alert != "198.51.100.20:443=Germany blocked" {
			t.Fatalf("alert = %s", alert)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no alert for a node blocked from Russia")
	}
	select {
	case again := <-got:
		t.Fatalf("a still-blocked port alerted twice: %s", again)
	case <-time.After(300 * time.Millisecond):
	}
}
