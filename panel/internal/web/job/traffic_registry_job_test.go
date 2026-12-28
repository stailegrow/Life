package job

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/eventbus"
)

func TestRefreshRegistryJobSkipsAPanelWithoutNodes(t *testing.T) {
	initPullMaster(t)
	requests := 0
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		fmt.Fprint(w, `[]`)
	}))
	t.Cleanup(registry.Close)
	j := NewRefreshRegistryJob()
	j.client, j.baseURL = registry.Client(), registry.URL
	j.Run()
	if requests != 0 {
		t.Fatalf("a node panel downloaded the registry (%d requests)", requests)
	}
}

func TestRefreshRegistryJobAlertsOnceWhenANodeIPIsListed(t *testing.T) {
	initPullMaster(t)
	if err := database.GetDB().Create(&model.Node{
		Name: "Germany", Scheme: "https", Address: "198.51.100.20", Port: 2053, BasePath: "/", ApiToken: "t", Enable: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/domains/":
			fmt.Fprint(w, `["instagram.com"]`)
		case "/ips/":
			fmt.Fprint(w, `["198.51.100.0/24"]`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(registry.Close)

	bus := eventbus.New(0)
	prev := EventBus
	EventBus = bus
	t.Cleanup(func() { EventBus = prev; bus.Stop() })
	got := make(chan string, 8)
	bus.Subscribe("test", func(e eventbus.Event) {
		if d, ok := e.Data.(*eventbus.RegistryListedData); ok && e.Type == eventbus.EventRegistryListed {
			got <- e.Source + "=" + d.Server
		}
	})

	j := NewRefreshRegistryJob()
	j.client, j.baseURL = registry.Client(), registry.URL
	j.Run()
	j.Run()
	select {
	case alert := <-got:
		if alert != "198.51.100.20=Germany" {
			t.Fatalf("alert = %s", alert)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no alert for a node whose IP entered the registry")
	}
	select {
	case again := <-got:
		t.Fatalf("a still-listed IP alerted twice: %s", again)
	case <-time.After(300 * time.Millisecond):
	}
}
