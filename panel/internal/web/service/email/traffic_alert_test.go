package email

import (
	"github.com/mhsanaei/3x-ui/v3/internal/eventbus"
	"strings"
	"testing"
)

func TestFormatTrafficAlertEmail(t *testing.T) {
	s := Subscriber{}
	subject, body := s.formatMessage(eventbus.Event{Type: eventbus.EventClientTrafficHigh, Data: &eventbus.ClientTrafficData{Clients: []eventbus.ClientTrafficUsage{{Email: "<fixture>", Bytes: 5242880}}, LimitMB: 4, Minutes: 30, More: 2}})
	if subject == "" || !strings.Contains(body, "&lt;fixture&gt;") || strings.Contains(body, "<fixture>") || !strings.Contains(body, "5.0 MiB") || !strings.Contains(body, "+2") {
		t.Fatalf("invalid email: %q %q", subject, body)
	}
}
