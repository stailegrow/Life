package discord

import (
	"github.com/mhsanaei/3x-ui/v3/internal/eventbus"
	"strings"
	"testing"
)

func TestFormatTrafficAlertDiscord(t *testing.T) {
	setting := setupTestDB(t)
	s := NewSubscriber(setting, nil)
	e := eventbus.Event{Type: eventbus.EventClientTrafficHigh, Data: &eventbus.ClientTrafficData{Clients: []eventbus.ClientTrafficUsage{{Email: "fixture", Bytes: 5242880}}, LimitMB: 4, Minutes: 30, More: 2}}
	embed, ok := s.FormatEmbed(e)
	if !ok || embed.Color != ColorOrange || len(embed.Fields) != 3 || !strings.Contains(embed.Fields[0].Value, "4 MiB / 30 min") || !strings.Contains(embed.Fields[1].Name, "fixture") || embed.Fields[1].Value != "5.0 MiB" {
		t.Fatalf("invalid Discord embed: %+v", embed)
	}
	if s.isEventEnabled(e.Type) {
		t.Fatal("notification enabled by default")
	}
	if err := setting.SetDiscordEnabledEvents(string(e.Type)); err != nil {
		t.Fatal(err)
	}
	if !s.isEventEnabled(e.Type) {
		t.Fatal("configured event not enabled")
	}
}
