package trafficlog

import (
	"fmt"
	"testing"
	"time"
)

func touch(t *testing.T, s *Store, at time.Time, online map[string][]string) {
	t.Helper()
	snap := OnlineSnapshot{}
	for key, emails := range online {
		name := "Germany"
		if key == LocalServer {
			name = ""
		}
		snap[key] = OnlineServer{Name: name, Emails: emails}
	}
	if err := s.TouchSessions(t.Context(), at, snap); err != nil {
		t.Fatal(err)
	}
}

func TestTouchSessionsExtendsWithinGraceAndSplitsAfter(t *testing.T) {
	s, _ := openTestStore(t)
	t0 := time.Date(2026, 11, 17, 10, 0, 0, 0, testLoc)
	for i := range 5 {
		touch(t, s, t0.Add(time.Duration(i)*30*time.Second), map[string][]string{LocalServer: {"anna"}, "node:de": {"anna", "bob"}})
	}
	// anna leaves Germany for longer than the grace window, then returns.
	touch(t, s, t0.Add(150*time.Second), map[string][]string{LocalServer: {"anna"}, "node:de": {"bob"}})
	touch(t, s, t0.Add(10*time.Minute), map[string][]string{"node:de": {"anna"}})

	page, err := s.Sessions(t.Context(), TrafficFilter{}, t0.Add(10*time.Minute), 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range page.Items {
		got = append(got, fmt.Sprintf("%s@%s %ds active=%v", it.Email, serverLabel(it.Server), it.Seconds, it.Active))
	}
	want := "[anna@Germany 0s active=true anna@local 150s active=false anna@Germany 120s active=false bob@Germany 150s active=false]"
	if fmt.Sprint(got) != want {
		t.Fatalf("sessions\n got %v\nwant %s", got, want)
	}
}

func TestPresenceSumsTimeClippedToRange(t *testing.T) {
	s, _ := openTestStore(t)
	t0 := time.Date(2026, 11, 17, 10, 0, 0, 0, testLoc)
	for i := 0; i <= 20; i++ { // 10 minutes online on Germany
		touch(t, s, t0.Add(time.Duration(i)*30*time.Second), map[string][]string{"node:de": {"anna"}})
	}
	for i := 0; i <= 4; i++ { // 2 minutes on this server
		touch(t, s, t0.Add(time.Hour+time.Duration(i)*30*time.Second), map[string][]string{LocalServer: {"anna"}})
	}
	rows, err := s.Presence(t.Context(), TrafficFilter{From: t0.Add(4 * time.Minute).Unix(), To: t0.Add(2 * time.Hour).Unix()}, t0.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, fmt.Sprintf("%s@%s %ds x%d", r.Email, serverLabel(r.Name), r.Seconds, r.Sessions))
	}
	if fmt.Sprint(got) != "[anna@Germany 360s x1 anna@local 120s x1]" {
		t.Fatalf("presence = %v", got)
	}
	if only, _ := s.Presence(t.Context(), TrafficFilter{Server: LocalServer}, t0.Add(2*time.Hour)); len(only) != 1 || only[0].Server != LocalServer {
		t.Fatalf("server filter = %+v", only)
	}
}

func TestPruneDropsEndedSessionsPastRetention(t *testing.T) {
	s, _ := openTestStore(t)
	now := time.Now()
	touch(t, s, now.Add(-HistoryRetention-time.Hour), map[string][]string{LocalServer: {"old"}})
	touch(t, s, now.Add(-30*24*time.Hour), map[string][]string{LocalServer: {"month"}})
	touch(t, s, now.Add(-time.Hour), map[string][]string{LocalServer: {"new"}})
	if err := s.Prune(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	page, _ := s.Sessions(t.Context(), TrafficFilter{}, now, 1, 10)
	if page.Total != 2 || page.Items[0].Email != "new" || page.Items[1].Email != "month" {
		t.Fatalf("after prune = %+v", page.Items)
	}
}

func TestPresenceStatsChartsOnlineAndHistory(t *testing.T) {
	s, _ := openTestStore(t)
	t0 := time.Date(2026, 11, 17, 10, 0, 0, 0, testLoc)
	for i := 0; i <= 40; i++ { // anna on Germany 10:00-10:10, bob 10:05-10:20
		var de []string
		at := t0.Add(time.Duration(i) * 30 * time.Second)
		if i <= 20 {
			de = append(de, "anna")
		}
		if i >= 10 {
			de = append(de, "bob")
		}
		touch(t, s, at, map[string][]string{"node:de": de})
	}
	// carl drops out for longer than the grace window inside one 5-minute bucket.
	for _, sec := range []int{1800, 1830, 1860, 1980, 2010, 2040} {
		touch(t, s, t0.Add(time.Duration(sec)*time.Second), map[string][]string{"node:de": {"carl"}})
	}
	now := t0.Add(62 * time.Minute)
	for i := 0; i <= 4; i++ { // anna on this server 11:00-11:02, still online
		touch(t, s, t0.Add(time.Hour+time.Duration(i)*30*time.Second), map[string][]string{LocalServer: {"anna"}})
	}
	st, err := s.PresenceStats(t.Context(), TrafficFilter{From: t0.Unix(), To: t0.Add(2 * time.Hour).Unix()}, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("now=%d clients=%d sessions=%d secs=%d longest=%d bucket=%d",
		st.OnlineNow, st.Clients, st.Sessions, st.Seconds, st.LongestSeconds, st.BucketSeconds); got != "now=1 clients=3 sessions=5 secs=1740 longest=900 bucket=300" {
		t.Fatalf("totals: %s", got)
	}
	var servers []string
	for _, sv := range st.Servers {
		servers = append(servers, fmt.Sprintf("%s/%s now=%d clients=%d sessions=%d secs=%d",
			sv.Server, sv.Name, sv.OnlineNow, sv.Clients, sv.Sessions, sv.Seconds))
	}
	if fmt.Sprint(servers) != "[local/ now=1 clients=1 sessions=1 secs=120 node:de/Germany now=0 clients=3 sessions=4 secs=1620]" {
		t.Fatalf("servers: %v", servers)
	}
	online := map[string]string{}
	for _, p := range st.Timeline {
		online[time.Unix(p.T, 0).In(testLoc).Format("15:04")] = fmt.Sprint(p.Online)
	}
	if len(st.Timeline) != 24 || online["10:00"] != "[0 1]" || online["10:05"] != "[0 2]" ||
		online["10:10"] != "[0 1]" || online["10:20"] != "[0 0]" || online["10:30"] != "[0 1]" || online["11:00"] != "[1 0]" {
		t.Fatalf("online per bucket (%d points): %v", len(st.Timeline), online)
	}
	var lanes []string
	for _, l := range st.Lanes {
		line := fmt.Sprintf("%s %ds:", l.Email, l.Seconds)
		for _, sp := range l.Spans {
			line += fmt.Sprintf(" %s %s-%s active=%v", sp.Server, time.Unix(sp.Start, 0).In(testLoc).Format("15:04"),
				time.Unix(sp.End, 0).In(testLoc).Format("15:04"), sp.Active)
		}
		lanes = append(lanes, line)
	}
	want := "[bob 900s: node:de 10:05-10:20 active=false anna 720s: node:de 10:00-10:10 active=false local 11:00-11:02 active=true carl 120s: node:de 10:30-10:31 active=false node:de 10:33-10:34 active=false]"
	if fmt.Sprint(lanes) != want {
		t.Fatalf("history lanes\n got %v\nwant %s", lanes, want)
	}
}

func TestPresenceStatsClipsStaysToTheRange(t *testing.T) {
	s, _ := openTestStore(t)
	t0 := time.Date(2026, 11, 17, 10, 0, 0, 0, testLoc)
	for i := 0; i <= 20; i++ {
		touch(t, s, t0.Add(time.Duration(i)*30*time.Second), map[string][]string{"node:de": {"anna"}})
	}
	from := t0.Add(8 * time.Minute)
	st, err := s.PresenceStats(t.Context(), TrafficFilter{From: from.Unix(), To: t0.Add(time.Hour).Unix()}, t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if st.Seconds != 120 || st.Lanes[0].Spans[0].Start != from.Unix() {
		t.Fatalf("a stay begun before the range must count only its part inside: %ds, span from %d", st.Seconds, st.Lanes[0].Spans[0].Start)
	}
}
