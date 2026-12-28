package service

import (
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/eventbus"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
	"strings"
	"time"
)

type ClientTrafficAlertRule struct{ LimitMB, Minutes, CooldownMinutes int }

func (s *SettingService) GetClientTrafficAlertRule() (ClientTrafficAlertRule, bool) {
	selected := func(enabled func() (bool, error), events func() (string, error)) bool {
		on, err := enabled()
		if err != nil || !on {
			return false
		}
		list, err := events()
		if err != nil {
			return false
		}
		for _, name := range strings.Split(list, ",") {
			if strings.TrimSpace(name) == string(eventbus.EventClientTrafficHigh) {
				return true
			}
		}
		return false
	}
	if !selected(s.GetTgbotEnabled, s.GetTgEnabledEvents) &&
		!selected(s.GetSmtpEnable, s.GetSmtpEnabledEvents) &&
		!selected(s.GetDiscordBotEnable, s.GetDiscordEnabledEvents) {
		return ClientTrafficAlertRule{}, false
	}
	mb, e1 := s.getInt("clientTrafficAlertMB")
	mins, e2 := s.getInt("clientTrafficAlertMinutes")
	cooldown, e3 := s.getInt("clientTrafficAlertCooldownMinutes")
	if e1 != nil || e2 != nil || e3 != nil || mb < 1 || mb > 1000000 || mins < 1 || mins > 120 || cooldown < 1 || cooldown > 1440 {
		return ClientTrafficAlertRule{}, false
	}
	return ClientTrafficAlertRule{mb, mins, cooldown}, true
}

// Bound memory and database traffic; only committed counters, never credentials.
// The local cumulative counters already include accepted node deltas. Do not
// overlay ancestor snapshots here: those can jump when masters reconnect.
const ClientTrafficAlertMaxClients = 50000

type ClientTrafficAlertCounter struct {
	ID       int
	Email    string
	Up, Down int64
}

func (s *InboundService) ClientTrafficAlertCounters() ([]ClientTrafficAlertCounter, error) {
	var counters []ClientTrafficAlertCounter
	err := database.GetDB().Model(&xray.ClientTraffic{}).
		Select("id, email, up, down").Where("enable = ?", true).
		Order("id ASC").Limit(ClientTrafficAlertMaxClients).Find(&counters).Error
	return counters, err
}

func (r ClientTrafficAlertRule) Window() time.Duration { return time.Duration(r.Minutes) * time.Minute }
