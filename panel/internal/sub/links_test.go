package sub

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"gorm.io/gorm"
)

func TestSplitLinkLines(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"single_line", "vless://abc", []string{"vless://abc"}},
		{"two_lines", "vless://abc\nvmess://xyz", []string{"vless://abc", "vmess://xyz"}},
		{"trims_each_line", "  vless://abc  \n\tvmess://xyz\t", []string{"vless://abc", "vmess://xyz"}},
		{"skips_blank_lines", "vless://abc\n\n\nvmess://xyz\n", []string{"vless://abc", "vmess://xyz"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := splitLinkLines(c.in)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("splitLinkLines(%q) = %#v, want %#v", c.in, got, c.want)
			}
		})
	}
}

func TestSplitLinkLines_EmptyInputIsNil(t *testing.T) {
	if got := splitLinkLines(""); got != nil {
		t.Fatalf("splitLinkLines(\"\") = %#v, want nil", got)
	}
}

func TestSplitLinkLines_WhitespaceOnlyHasNoEntries(t *testing.T) {
	got := splitLinkLines("   \n\t  \n")
	if len(got) != 0 {
		t.Fatalf("splitLinkLines(whitespace) = %#v, want empty slice", got)
	}
}

func TestLinksForClient_UsesHostEndpoints(t *testing.T) {
	seedSubDB(t)
	inbound := seedSubInbound(t, "s-gate", "gate", 4431, 1, `{"network":"tcp","security":"none"}`)
	seedHost(t, &model.Host{
		InboundId: inbound.Id, Remark: "public", Address: "proxy.example.com",
		Port: 443, Security: "same",
	})

	links := NewLinkProvider().LinksForClient("req.example.com", inbound, "gate@e")

	if len(links) != 1 {
		t.Fatalf("links = %d, want 1: %v", len(links), links)
	}
	if !strings.Contains(links[0], "proxy.example.com:443") {
		t.Fatalf("link = %q, want the host endpoint proxy.example.com:443", links[0])
	}
}

// LinksForClient (per-client QR / links API) must use the clients-table UUID
// when the inbound settings JSON still embeds a stale id — same source as
// /inbounds/list and allLinks (#6436).
func TestLinksForClient_UsesClientsTableUUIDWhenSettingsStale(t *testing.T) {
	seedSubDB(t)
	db := database.GetDB()
	stale := "11111111-1111-1111-1111-111111111111"
	fresh := "22222222-2222-2222-2222-222222222222"
	settings := `{"clients":[{"id":"` + stale + `","email":"stale@e","subId":"subStale","enable":true}],"decryption":"none"}`
	ib := &model.Inbound{
		UserId: 1, Tag: "stale-uuid-qr", Enable: true, Listen: "203.0.113.5", Port: 4433,
		Protocol: model.VLESS, Remark: "StaleQR", Settings: settings,
		StreamSettings: `{"network":"tcp","security":"none","tcpSettings":{"header":{"type":"none"}}}`,
	}
	if err := db.Create(ib).Error; err != nil {
		t.Fatalf("seed inbound: %v", err)
	}
	client := &model.ClientRecord{Email: "stale@e", SubID: "subStale", UUID: fresh, Enable: true}
	if err := db.Create(client).Error; err != nil {
		t.Fatalf("seed client: %v", err)
	}
	if err := db.Create(&model.ClientInbound{ClientId: client.Id, InboundId: ib.Id}).Error; err != nil {
		t.Fatalf("seed client_inbound: %v", err)
	}

	links := NewLinkProvider().LinksForClient("req.example.com", ib, "stale@e")
	if len(links) != 1 {
		t.Fatalf("links = %d, want 1: %v", len(links), links)
	}
	if !strings.Contains(links[0], fresh) {
		t.Fatalf("link missing fresh UUID %q: %s", fresh, links[0])
	}
	if strings.Contains(links[0], stale) {
		t.Fatalf("link still carries stale settings UUID %q: %s", stale, links[0])
	}
}

// QR/export for a single normalized client must not materialize the other
// credentials attached to the same inbound. Missing membership must not
// resurrect a removed client from stale embedded settings.
func TestLinksForClient_SelectsOnlyRequestedRecord(t *testing.T) {
	seedSubDB(t)
	db := database.GetDB()
	ib := seedSubInbound(t, "shared", "target", 4439, 1, `{"network":"tcp","security":"none"}`)
	for i := 0; i < 200; i++ {
		row := model.ClientRecord{Email: fmt.Sprintf("peer-%d@e", i), SubID: "shared", Enable: true, UUID: fmt.Sprintf("11111111-2222-4333-8444-%012d", i)}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.ClientInbound{ClientId: row.Id, InboundId: ib.Id}).Error; err != nil {
			t.Fatal(err)
		}
	}
	var rows int64
	cb := "test:single_client_link_rows"
	if err := db.Callback().Query().After("gorm:query").Register(cb, func(tx *gorm.DB) {
		if tx.Statement.Table == "clients" {
			rows += tx.RowsAffected
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer db.Callback().Query().Remove(cb)
	links := NewLinkProvider().LinksForClient("req.example.com", ib, "target@e")
	if len(links) != 1 || !strings.Contains(links[0], "11111111-2222-4333-8444-000000004439") {
		t.Fatalf("unexpected target link: %v", links)
	}
	if rows != 1 {
		t.Fatalf("materialized %d client rows, want 1", rows)
	}
	if err := db.Exec("DELETE FROM client_inbounds WHERE inbound_id = ? AND client_id = (SELECT id FROM clients WHERE email = ?)", ib.Id, "target@e").Error; err != nil {
		t.Fatal(err)
	}
	if got := NewLinkProvider().LinksForClient("req.example.com", ib, "target@e"); len(got) != 0 {
		t.Fatalf("stale removed member got links: %v", got)
	}
	if err := db.Exec("DELETE FROM client_inbounds WHERE inbound_id = ?", ib.Id).Error; err != nil {
		t.Fatal(err)
	}
	// An entirely unnormalized (legacy import) inbound still works from JSON.
	if got := NewLinkProvider().LinksForClient("req.example.com", ib, "target@e"); len(got) != 1 || got[0] != links[0] {
		t.Fatalf("settings-only fallback link = %v, want %v", got, links)
	}
}
