package tgbot

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/eventbus"
)

func TestRegistryListedEventNamesTheServerAndIP(t *testing.T) {
	tb := initReportDB(t)
	localizeWithRealBundle(t)
	header := "<b>📡 " + getHostname() + "</b>\n"
	cases := []struct {
		name, server, want string
	}{
		{"node", "Germany", "⛔ IP 2.27.55.240 of server Germany is now in the RKN registry"},
		{"this panel", "", "⛔ IP 2.27.55.240 of server " + getHostname() + " is now in the RKN registry"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := tb.formatEventMessage(eventbus.Event{
				Type: eventbus.EventRegistryListed, Source: "2.27.55.240",
				Data: &eventbus.RegistryListedData{Server: c.server},
			})
			if got != header+c.want {
				t.Fatalf("message = %q, want %q", got, header+c.want)
			}
		})
	}
}

func TestReachChangedEventSaysWhichPortWasBlockedOrRestored(t *testing.T) {
	tb := initReportDB(t)
	localizeWithRealBundle(t)
	header := "<b>📡 " + getHostname() + "</b>\n"
	cases := []struct {
		name, server, status, want string
	}{
		{"blocked node", "Germany", "blocked", "🚫 Server Germany (2.26.108.78:443) is blocked from Russia"},
		{"restored panel", "", "restored", "✅ Server " + getHostname() + " (2.26.108.78:443) is reachable from Russia again"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := tb.formatEventMessage(eventbus.Event{
				Type: eventbus.EventReachChanged, Source: "2.26.108.78",
				Data: &eventbus.ReachChangedData{Server: c.server, Port: 443, Status: c.status},
			})
			if got != header+c.want {
				t.Fatalf("message = %q, want %q", got, header+c.want)
			}
		})
	}
}
