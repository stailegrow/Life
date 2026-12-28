package job

import (
	"math"
	"slices"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/eventbus"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

type trafficAlertSample struct {
	at    time.Time
	bytes int64
}
type trafficAlertTrack struct {
	email     string
	up, down  int64
	lastAlert time.Time
	samples   []trafficAlertSample
}

type trafficAlertDetector struct {
	tracks map[int]*trafficAlertTrack
	last   time.Time
	rule   service.ClientTrafficAlertRule
}

func satAdd(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

// Observe detects deltas, not lifetime usage. Counter resets and missing samples
// rebaseline rather than interpreting historical traffic as a sudden burst.
func (d *trafficAlertDetector) Observe(now time.Time, rule service.ClientTrafficAlertRule, counters []service.ClientTrafficAlertCounter) []eventbus.ClientTrafficUsage {
	if d.tracks == nil || rule != d.rule || now.Sub(d.last) > 2*time.Minute || !now.After(d.last) {
		d.tracks = make(map[int]*trafficAlertTrack)
	}
	d.rule, d.last = rule, now
	cutoff := now.Add(-rule.Window())
	limit := int64(rule.LimitMB) << 20
	seen := make(map[int]bool, len(counters))
	var alerts []eventbus.ClientTrafficUsage
	for _, c := range counters {
		if c.Up < 0 || c.Down < 0 || seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		tr := d.tracks[c.ID]
		if tr == nil || tr.email != c.Email || c.Up < tr.up || c.Down < tr.down {
			old := time.Time{}
			if tr != nil && tr.email == c.Email {
				old = tr.lastAlert
			}
			d.tracks[c.ID] = &trafficAlertTrack{email: c.Email, up: c.Up, down: c.Down, lastAlert: old}
			continue
		}
		delta := satAdd(c.Up-tr.up, c.Down-tr.down)
		tr.up, tr.down = c.Up, c.Down
		i := 0
		for i < len(tr.samples) && !tr.samples[i].at.After(cutoff) {
			i++
		}
		tr.samples = slices.Delete(tr.samples, 0, i)
		if delta > 0 {
			tr.samples = append(tr.samples, trafficAlertSample{now, delta})
		}
		// Cron is once per minute; cap even if clock/ticks behave abnormally.
		if len(tr.samples) > rule.Minutes {
			tr.samples = slices.Delete(tr.samples, 0, len(tr.samples)-rule.Minutes)
		}
		var total int64
		for _, v := range tr.samples {
			total = satAdd(total, v.bytes)
		}
		if total > limit && (tr.lastAlert.IsZero() || now.Sub(tr.lastAlert) >= time.Duration(rule.CooldownMinutes)*time.Minute) {
			tr.lastAlert = now
			alerts = append(alerts, eventbus.ClientTrafficUsage{Email: c.Email, Bytes: total})
		}
	}
	for id := range d.tracks {
		if !seen[id] {
			delete(d.tracks, id)
		}
	}
	slices.SortFunc(alerts, func(a, b eventbus.ClientTrafficUsage) int {
		if a.Bytes > b.Bytes {
			return -1
		}
		if a.Bytes < b.Bytes {
			return 1
		}
		if a.Email < b.Email {
			return -1
		}
		if a.Email > b.Email {
			return 1
		}
		return 0
	})
	return alerts
}

type ClientTrafficAlertJob struct {
	mu             sync.Mutex
	settingService service.SettingService
	inboundService service.InboundService
	detector       trafficAlertDetector
	now            func() time.Time
}

func NewClientTrafficAlertJob() *ClientTrafficAlertJob { return &ClientTrafficAlertJob{now: time.Now} }
func (j *ClientTrafficAlertJob) Run() {
	if !j.mu.TryLock() {
		return
	}
	defer j.mu.Unlock()
	rule, on := j.settingService.GetClientTrafficAlertRule()
	if !on {
		j.detector = trafficAlertDetector{}
		return
	}
	counters, err := j.inboundService.ClientTrafficAlertCounters()
	if err != nil {
		logger.Warning("client traffic alert: usage snapshot failed")
		return
	}
	over := j.detector.Observe(j.now(), rule, counters)
	if len(over) == 0 || EventBus == nil {
		return
	}
	// One bounded, reporting-only event per poll, rather than one message per client.
	count := min(len(over), 10)
	EventBus.Publish(eventbus.Event{Type: eventbus.EventClientTrafficHigh, Source: "client-traffic-window",
		Data: &eventbus.ClientTrafficData{Clients: over[:count], More: len(over) - count, LimitMB: rule.LimitMB, Minutes: rule.Minutes}})
}
