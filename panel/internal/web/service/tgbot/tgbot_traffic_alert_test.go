package tgbot

import (
	"github.com/mhsanaei/3x-ui/v3/internal/eventbus"
	"strings"
	"testing"
)

func TestFormatTrafficAlertTelegram(t *testing.T) {
	tb := initReportDB(t)
	localizeWithRealBundle(t)
	msg := tb.formatEventMessage(eventbus.Event{Type: eventbus.EventClientTrafficHigh, Data: &eventbus.ClientTrafficData{Clients: []eventbus.ClientTrafficUsage{{Email: "<fixture>", Bytes: 5242880}}, LimitMB: 4, Minutes: 30, More: 2}})
	for _, want := range []string{"4 MiB", "30 minutes", "&lt;fixture&gt;", "5.0 MiB", "+2"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("expected %q in %q", want, msg)
		}
	}
	if strings.Contains(msg, "<fixture>") {
		t.Fatal("unescaped HTML")
	}
}
