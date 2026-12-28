package trafficlog

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

func flaggedHosts(t *testing.T, s *Store) string {
	t.Helper()
	page, err := s.Query(t.Context(), TrafficFilter{FlaggedOnly: true}, 1, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range page.Items {
		out = append(out, it.Host)
	}
	return fmt.Sprint(out)
}

func TestBlocklistFlagsSiteAndSubdomainsOnly(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Now()
	appendLog(t, path, logLine(now, "a", "youtube.com:443")+
		logLine(now.Add(time.Second), "a", "m.youtube.com:443")+
		logLine(now.Add(2*time.Second), "a", "notyoutube.com:443")+
		logLine(now.Add(3*time.Second), "a", "youtube.com.evil.net:443"))
	mustCollect(t, s, path, 4)

	saved, err := s.SetBlocklist(t.Context(), []string{"https://YouTube.com/watch?v=1", "  ", "# comment", "*.youtube.com"})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(saved); got != "[youtube.com]" {
		t.Fatalf("saved patterns = %s", got)
	}
	if got := flaggedHosts(t, s); got != "[m.youtube.com youtube.com]" {
		t.Fatalf("flagged after listing = %s", got)
	}

	appendLog(t, path, logLine(now.Add(4*time.Second), "b", "www.youtube.com:443"))
	mustCollect(t, s, path, 1)
	if got := flaggedHosts(t, s); got != "[www.youtube.com m.youtube.com youtube.com]" {
		t.Fatalf("host first seen after listing is not flagged: %s", got)
	}

	if _, err := s.SetBlocklist(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if got := flaggedHosts(t, s); got != "[]" {
		t.Fatalf("flags survive an emptied blocklist: %s", got)
	}
}

func TestQueryFilters(t *testing.T) {
	s, path := openTestStore(t)
	base := time.Date(2026, 11, 17, 10, 0, 0, 0, testLoc)
	appendLog(t, path, logLine(base, "anna", "mail.ru:443")+
		logLine(base.Add(time.Hour), "anna", "my_site.com:443")+
		logLine(base.Add(2*time.Hour), "bob", "myxsite.com:443")+
		logLine(base.Add(3*time.Hour), "annabel", "vk.com:443"))
	mustCollect(t, s, path, 4)
	if _, err := s.SetBlocklist(t.Context(), []string{"vk.com"}); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		filter TrafficFilter
		want   string
	}{
		{"email is exact, not a prefix", TrafficFilter{Email: "anna"}, "[my_site.com mail.ru]"},
		{"underscore in host search is literal", TrafficFilter{Host: "MY_SITE"}, "[my_site.com]"},
		{"time range is half-open", TrafficFilter{From: base.Add(time.Hour).Unix(), To: base.Add(3 * time.Hour).Unix()}, "[myxsite.com my_site.com]"},
		{"flagged only", TrafficFilter{FlaggedOnly: true}, "[vk.com]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			page, err := s.Query(t.Context(), tc.filter, 1, 100)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, it := range page.Items {
				got = append(got, it.Host)
			}
			if fmt.Sprint(got) != tc.want || page.Total != int64(len(got)) {
				t.Fatalf("got %v (total %d), want %s", got, page.Total, tc.want)
			}
		})
	}
}

func TestQueryPagesNewestFirst(t *testing.T) {
	s, path := openTestStore(t)
	base := time.Now().Add(-time.Hour)
	var text strings.Builder
	for i := range 5 {
		text.WriteString(logLine(base.Add(time.Duration(i)*time.Second), "a", fmt.Sprintf("h%d.com:443", i)))
	}
	appendLog(t, path, text.String())
	mustCollect(t, s, path, 5)

	page, err := s.Query(t.Context(), TrafficFilter{}, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 5 || len(page.Items) != 2 || page.Items[0].Host != "h2.com" || page.Items[1].Host != "h1.com" {
		t.Fatalf("page 2 of 2 = %+v (total %d)", page.Items, page.Total)
	}
}

func TestSummary(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Date(2026, 11, 17, 12, 30, 0, 0, testLoc)
	from := now.Add(-3 * time.Hour)
	appendLog(t, path,
		logLine(from.Add(10*time.Minute), "anna", "vk.com:443")+
			logLine(from.Add(20*time.Minute), "anna", "vk.com:443")+
			logLine(from.Add(30*time.Minute), "bob", "vk.com:443")+
			logLine(from.Add(2*time.Hour+5*time.Minute), "bob", "ya.ru:443"))
	mustCollect(t, s, path, 4)
	if _, err := s.SetBlocklist(t.Context(), []string{"vk.com"}); err != nil {
		t.Fatal(err)
	}

	sum, err := s.Summary(t.Context(), TrafficFilter{From: from.Unix(), To: now.Unix()}, now)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Connections != 4 || sum.Clients != 2 || sum.Hosts != 2 || sum.Flagged != 3 {
		t.Fatalf("totals = %d conns, %d clients, %d hosts, %d flagged", sum.Connections, sum.Clients, sum.Hosts, sum.Flagged)
	}
	if got := hostCountsString(sum.TopHosts); got != "[{vk.com 3 2 true} {ya.ru 1 1 false}]" {
		t.Fatalf("top hosts = %s", got)
	}
	if got := fmt.Sprint(sum.TopClients); got != "[{anna 2 1 2} {bob 2 2 1}]" {
		t.Fatalf("top clients = %s", got)
	}
	if got := hostCountsString(sum.ForbiddenHosts); got != "[{vk.com 3 2 true}]" {
		t.Fatalf("flagged hosts = %s", got)
	}

	if sum.BucketSeconds != 300 {
		t.Fatalf("a 3h range should chart in 5-minute buckets, got %d", sum.BucketSeconds)
	}
	if len(sum.Timeline) != 36 {
		t.Fatalf("timeline has %d points, want 36 zero-filled 5-minute buckets", len(sum.Timeline))
	}
	var total, flagged int64
	for _, p := range sum.Timeline {
		total += p.Connections
		flagged += p.Flagged
	}
	if total != 4 || flagged != 3 || sum.Timeline[2].Connections != 1 {
		t.Fatalf("timeline sums %d/%d, bucket[2]=%+v", total, flagged, sum.Timeline[2])
	}
}

func TestExportNeutralisesFormulaHosts(t *testing.T) {
	s, path := openTestStore(t)
	at := time.Date(2026, 11, 17, 9, 5, 7, 0, testLoc)
	appendLog(t, path, logLine(at, "anna", "=HYPERLINK(evil):443"))
	mustCollect(t, s, path, 1)

	var buf bytes.Buffer
	if err := s.Export(t.Context(), &buf, TrafficFilter{}); err != nil {
		t.Fatal(err)
	}
	want := "time,server,client,host,port,network,source,inbound,outbound,flagged,registry\n" +
		"2026-11-17 09:05:07,local,anna,'=hyperlink(evil),443,tcp,203.0.113.5,in-443,direct,,\n"
	if buf.String() != want {
		t.Fatalf("csv =\n%s\nwant\n%s", buf.String(), want)
	}
}

// Ranges charted in hourly buckets are answered from the hourly rollup, which
// must agree with the raw connections it summarises.
func TestSummaryOverDaysMatchesRawConnections(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, testLoc)
	from := now.Add(-72 * time.Hour)
	var text strings.Builder
	for i := range 60 {
		at := from.Add(time.Duration(i) * 70 * time.Minute)
		email := []string{"anna", "bob", "cid"}[i%3]
		host := []string{"vk.com", "ya.ru", "m.vk.com", "ok.ru"}[i%4]
		text.WriteString(logLine(at, email, host+":443") + logLine(at.Add(time.Minute), email, host+":443"))
	}
	appendLog(t, path, text.String())
	mustCollect(t, s, path, 120)
	if _, err := s.SetBlocklist(t.Context(), []string{"vk.com"}); err != nil {
		t.Fatal(err)
	}

	sum, err := s.Summary(t.Context(), TrafficFilter{From: from.Unix(), To: now.Unix()}, now)
	if err != nil {
		t.Fatal(err)
	}
	if sum.BucketSeconds != 3600 || len(sum.Timeline) != 72 {
		t.Fatalf("bucket %d, %d points; want hourly over 72h", sum.BucketSeconds, len(sum.Timeline))
	}
	if sum.Connections != 120 || sum.Clients != 3 || sum.Hosts != 4 || sum.Flagged != 60 {
		t.Fatalf("totals = %d conns, %d clients, %d hosts, %d flagged", sum.Connections, sum.Clients, sum.Hosts, sum.Flagged)
	}
	if got := hostCountsString(sum.TopHosts); got != "[{m.vk.com 30 3 true} {ok.ru 30 3 false} {vk.com 30 3 true} {ya.ru 30 3 false}]" {
		t.Fatalf("top hosts = %s", got)
	}
	if got := fmt.Sprint(sum.TopClients); got != "[{anna 40 4 20} {bob 40 4 20} {cid 40 4 20}]" {
		t.Fatalf("top clients = %s", got)
	}
	var total, flagged int64
	for _, p := range sum.Timeline {
		total += p.Connections
		flagged += p.Flagged
	}
	if total != 120 || flagged != 60 {
		t.Fatalf("timeline sums %d/%d, want 120/60", total, flagged)
	}

	// Partial edge hours must count exactly what the connection log lists, or
	// the dashboard and the CSV export disagree for the same filter.
	edges := TrafficFilter{From: from.Add(30 * time.Minute).Unix(), To: from.Add(68*time.Hour + 50*time.Minute + 30*time.Second).Unix()}
	midHour, err := s.Summary(t.Context(), edges, now)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := s.Query(t.Context(), edges, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if midHour.Connections != 117 || listed.Total != 117 {
		t.Fatalf("mid-hour range: summary %d, log %d, want both 117", midHour.Connections, listed.Total)
	}

	byClient, err := s.Summary(t.Context(), TrafficFilter{From: from.Unix(), To: now.Unix(), Email: "bob", Host: "vk"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if byClient.Connections != 20 || byClient.Hosts != 2 {
		t.Fatalf("bob on *vk* = %d conns over %d hosts, want 20 over 2", byClient.Connections, byClient.Hosts)
	}
}

func TestPruneKeepsHostNamesTheRollupStillUses(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Date(2026, 11, 17, 12, 30, 0, 0, testLoc)
	// Same hour as the cutoff: the raw row is pruned, its hourly bucket is not.
	stale := now.Add(-Retention - 10*time.Minute)
	appendLog(t, path, logLine(stale, "anna", "edge.com:443")+logLine(now, "anna", "fresh.com:443"))
	mustCollect(t, s, path, 2)
	if err := s.Prune(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	sum, err := s.Summary(t.Context(), TrafficFilter{From: now.Add(-Retention - time.Hour).Unix(), To: now.Unix() + 1}, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := hostCountsString(sum.TopHosts); got != "[{edge.com 1 1 false} {fresh.com 1 1 false}]" {
		t.Fatalf("pruning dropped a host its kept hourly bucket still counts: %s", got)
	}
}

// Identical connections in one second used to share a row key, so the log
// table kept stale rows on screen after the filter changed.
func TestQueryGivesIdenticalConnectionsDistinctIDs(t *testing.T) {
	s, path := openTestStore(t)
	at := time.Now()
	appendLog(t, path, logLine(at, "anna", "8.8.8.8:53")+logLine(at, "anna", "8.8.8.8:53")+logLine(at, "bob", "8.8.8.8:53"))
	mustCollect(t, s, path, 3)
	page, err := s.Query(t.Context(), TrafficFilter{}, 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[int64]bool{}
	for _, it := range page.Items {
		if it.ID == 0 || ids[it.ID] {
			t.Fatalf("connection ids are not unique: %+v", page.Items)
		}
		ids[it.ID] = true
	}
	if len(ids) != 3 {
		t.Fatalf("got %d distinct ids, want 3", len(ids))
	}
}

// Summaries over months come from the hourly rollup, which outlives the raw log.
func TestPruneKeepsHourlyHistoryForMonths(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Date(2026, 11, 17, 12, 30, 0, 0, testLoc)
	appendLog(t, path, logLine(now.Add(-HistoryRetention-24*time.Hour), "anna", "ancient.com:443")+
		logLine(now.Add(-30*24*time.Hour), "anna", "month.com:443")+logLine(now, "anna", "fresh.com:443"))
	mustCollect(t, s, path, 3)
	if err := s.Prune(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(hosts(t, s)); got != "[fresh.com]" {
		t.Fatalf("raw log after prune = %s; only the last week stays", got)
	}
	sum, err := s.Summary(t.Context(), TrafficFilter{From: now.Add(-HistoryRetention - 48*time.Hour).Unix(), To: now.Unix() + 1}, now)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, h := range sum.TopHosts {
		names = append(names, h.Host)
	}
	if fmt.Sprint(names) != "[fresh.com month.com]" || sum.Connections != 2 {
		t.Fatalf("long-range summary = %v (%d conns); want the month-old visit kept and the ancient one gone", names, sum.Connections)
	}
}

func TestSummaryComparesWithThePreviousPeriod(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Date(2026, 11, 17, 12, 30, 0, 0, testLoc)
	appendLog(t, path, logLine(now.Add(-50*time.Hour), "cid", "c.com:443")+logLine(now.Add(-36*time.Hour), "anna", "a.com:443")+
		logLine(now.Add(-30*time.Hour), "bob", "b.com:443")+logLine(now.Add(-2*time.Hour), "anna", "a.com:443"))
	mustCollect(t, s, path, 4)
	sum, err := s.Summary(t.Context(), TrafficFilter{From: now.Add(-24 * time.Hour).Unix(), To: now.Unix()}, now)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Connections != 1 || sum.Previous != (TrafficTotals{Connections: 2, Clients: 2, Hosts: 2}) || !sum.PreviousComplete {
		t.Fatalf("current %d, previous %+v complete=%v; want 1 now and the two visits of the day before",
			sum.Connections, sum.Previous, sum.PreviousComplete)
	}
	// A week back reaches before the first stored visit: the "previous" week is
	// mostly missing data, and comparing with it would show a fake jump.
	week, err := s.Summary(t.Context(), TrafficFilter{From: now.Add(-7 * 24 * time.Hour).Unix(), To: now.Unix()}, now)
	if err != nil || week.PreviousComplete {
		t.Fatalf("a previous period before the first data counts as complete: %v, %v", week.PreviousComplete, err)
	}
}

// The heatmap is laid out Monday first in the store's zone: a 23:30 visit in
// Moscow on a Monday lands in Monday's 23rd hour, not in Sunday's UTC 20th.
func TestSummaryHeatmapByWeekdayAndHour(t *testing.T) {
	s, path := openTestStore(t)
	mon := time.Date(2026, 11, 16, 23, 30, 0, 0, testLoc)
	sun := time.Date(2026, 11, 22, 9, 10, 0, 0, testLoc)
	appendLog(t, path, logLine(mon, "anna", "a.com:443")+logLine(mon.Add(time.Minute), "anna", "a.com:443")+logLine(sun, "anna", "b.com:443"))
	mustCollect(t, s, path, 3)
	sum, err := s.Summary(t.Context(), TrafficFilter{From: mon.Add(-time.Hour).Unix(), To: sun.Add(time.Hour).Unix()}, sun.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Heatmap) != 7 || len(sum.Heatmap[0]) != 24 {
		t.Fatalf("heatmap shape %dx%d", len(sum.Heatmap), len(sum.Heatmap[0]))
	}
	if sum.Heatmap[0][23] != 2 || sum.Heatmap[6][9] != 1 {
		t.Fatalf("monday 23h = %d, sunday 9h = %d", sum.Heatmap[0][23], sum.Heatmap[6][9])
	}
}

// hostCountsString keeps the fields these tests assert on, so a new field
// on TrafficHostCount does not rewrite every expectation.
func hostCountsString(hs []TrafficHostCount) string {
	parts := make([]string, 0, len(hs))
	for _, h := range hs {
		parts = append(parts, fmt.Sprintf("{%s %d %d %v}", h.Host, h.Connections, h.Clients, h.Flagged))
	}
	return "[" + strings.Join(parts, " ") + "]"
}
