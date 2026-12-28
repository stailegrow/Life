package job

import (
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/eventbus"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
	"path/filepath"
	"testing"
	"time"
)

func TestTrafficAlertDetectorRollingWindow(t *testing.T) {
	var d trafficAlertDetector
	rule := service.ClientTrafficAlertRule{LimitMB: 100, Minutes: 3, CooldownMinutes: 2}
	now := time.Unix(1000, 0)
	row := service.ClientTrafficAlertCounter{ID: 1, Email: "fixture", Up: 200 << 20, Down: 400 << 20}
	tick := func(up, down int64) int {
		now = now.Add(time.Minute)
		row.Up += up << 20
		row.Down += down << 20
		return len(d.Observe(now, rule, []service.ClientTrafficAlertCounter{row}))
	}
	if tick(0, 0) != 0 {
		t.Fatal("baseline reported")
	}
	if tick(40, 20) != 0 {
		t.Fatal("below limit")
	}
	if tick(20, 30) != 1 {
		t.Fatal("sum across samples not detected")
	}
	if tick(50, 10) != 0 {
		t.Fatal("cooldown ignored")
	}
	if tick(60, 0) != 1 {
		t.Fatal("continued burst not reported after cooldown")
	}
	if tick(-200, -200) != 0 {
		t.Fatal("counter reset reported")
	}
	if tick(0, 0) != 0 {
		t.Fatal("history survived reset")
	}
	if tick(101, 0) != 1 {
		t.Fatal("new burst after reset")
	}
	now = now.Add(10 * time.Minute)
	if tick(300, 0) != 0 {
		t.Fatal("missing sample falsely reported")
	}
	if len(d.Observe(now.Add(time.Minute), rule, nil)) != 0 || len(d.tracks) != 0 {
		t.Fatal("removed clients retained")
	}
}
func TestTrafficAlertDetectorExpiresAndTracksClientsSeparately(t *testing.T) {
	var d trafficAlertDetector
	rule := service.ClientTrafficAlertRule{LimitMB: 100, Minutes: 2, CooldownMinutes: 5}
	now := time.Unix(1000, 0)
	rows := []service.ClientTrafficAlertCounter{{ID: 1, Email: "one"}, {ID: 2, Email: "two"}}
	d.Observe(now, rule, rows)
	rows[0].Up = 60 << 20
	rows[1].Down = 60 << 20
	if n := len(d.Observe(now.Add(time.Minute), rule, rows)); n != 0 {
		t.Fatal("combined clients")
	}
	d.Observe(now.Add(2*time.Minute), rule, rows)
	rows[0].Down = 60 << 20
	if n := len(d.Observe(now.Add(3*time.Minute), rule, rows)); n != 0 {
		t.Fatal("expired bytes included")
	}
	rows[1].Down += 101 << 20
	out := d.Observe(now.Add(4*time.Minute), rule, rows)
	if len(out) != 1 || out[0].Email != "two" {
		t.Fatalf("incorrect client: %+v", out)
	}
	rule.LimitMB = 50
	if n := len(d.Observe(now.Add(5*time.Minute), rule, rows)); n != 0 {
		t.Fatal("settings change must rebaseline")
	}
}

func TestTrafficAlertDetectorMockNotificationsOptIn(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	setting := service.SettingService{}
	if err := setting.SetSmtpEnabledEvents("client.traffic.high"); err != nil {
		t.Fatal(err)
	}
	// No real subscriber: capture messages from the in-process bus only.
	bus := eventbus.New(0)
	oldBus := EventBus
	EventBus = bus
	t.Cleanup(func() { EventBus = oldBus; bus.Stop() })
	events := make(chan eventbus.Event, 8)
	bus.Subscribe("fixture-notifier", func(e eventbus.Event) { events <- e })
	row := xray.ClientTraffic{Enable: true, Email: "synthetic-client", Up: 200 << 20, Down: 400 << 20}
	if err := database.GetDB().Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	j := NewClientTrafficAlertJob()
	now := time.Unix(1000, 0)
	j.now = func() time.Time { return now }
	tick := func() *eventbus.ClientTrafficData {
		now = now.Add(time.Minute)
		j.Run()
		bus.Publish(eventbus.Event{Type: eventbus.EventXrayCrash, Source: "sentinel"})
		var got *eventbus.ClientTrafficData
		for {
			select {
			case e := <-events:
				if e.Source == "sentinel" {
					return got
				}
				var ok bool
				got, ok = e.Data.(*eventbus.ClientTrafficData)
				if !ok || e.Type != eventbus.EventClientTrafficHigh {
					t.Fatalf("unexpected event: %+v", e)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("mock subscriber did not receive sentinel")
			}
		}
	}
	use := func(mb int64) {
		if err := database.GetDB().Exec("UPDATE client_traffics SET up=up+? WHERE id=?", mb<<20, row.Id).Error; err != nil {
			t.Fatal(err)
		}
	}
	if tick() != nil || len(j.detector.tracks) != 0 {
		t.Fatal("disabled channel activated alert")
	}
	if err := setting.SetSmtpEnable(true); err != nil {
		t.Fatal(err)
	}
	if tick() != nil {
		t.Fatal("baseline reported")
	}
	use(3000)
	if tick() != nil {
		t.Fatal("below threshold")
	}
	use(2200)
	got := tick()
	if got == nil || len(got.Clients) != 1 || got.Clients[0].Email != row.Email || got.Clients[0].Bytes != 5200<<20 {
		t.Fatalf("wrong alert: %+v", got)
	}
	use(6000)
	if tick() != nil {
		t.Fatal("cooldown ignored")
	}
	if err := setting.SetSmtpEnabledEvents("cpu.high"); err != nil {
		t.Fatal(err)
	}
	if tick() != nil || len(j.detector.tracks) != 0 {
		t.Fatal("disabled event not cleared")
	}
	var stored xray.ClientTraffic
	if err := database.GetDB().First(&stored, row.Id).Error; err != nil {
		t.Fatal(err)
	}
	if !stored.Enable {
		t.Fatal("reporting-only rule disabled client")
	}
}
