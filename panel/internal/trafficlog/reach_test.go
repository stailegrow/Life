package trafficlog

import (
	"fmt"
	"testing"
	"time"
)

func ruProbes(reached, total int, controlOK bool) []ReachProbe {
	out := []ReachProbe{{Source: "checkhost", Location: "Amsterdam", Control: true, OK: controlOK}}
	for i := range total {
		out = append(out, ReachProbe{Source: "globalping", Location: fmt.Sprintf("City%d", i), Network: "MTS", OK: i < reached})
	}
	return out
}

func TestReachabilityTracksBlocksOverTime(t *testing.T) {
	s, _ := openTestStore(t)
	t0 := time.Date(2026, 11, 17, 10, 0, 0, 0, testLoc)
	runs := []struct {
		at        time.Duration
		reached   int
		controlOK bool
	}{
		{0, 4, true},             // 10:00 open
		{time.Hour, 0, true},     // 11:00 blocked: Moscow fails, Europe connects
		{2 * time.Hour, 0, true}, // 12:00 still blocked
		{3 * time.Hour, 2, true}, // 13:00 partial
		{4 * time.Hour, 0, false},
	}
	for _, r := range runs {
		if _, err := s.RecordReach(t.Context(), t0.Add(r.at), "node:de", "Germany", 443, ruProbes(r.reached, 4, r.controlOK)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.RecordReach(t.Context(), t0, LocalServer, "", 443, ruProbes(4, 4, true)); err != nil {
		t.Fatal(err)
	}
	rep, err := s.Reachability(t.Context(), TrafficFilter{From: t0.Unix(), To: t0.Add(6 * time.Hour).Unix()}, t0.Add(5*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Servers) != 2 || rep.Servers[0].Server != LocalServer {
		t.Fatalf("servers = %+v", rep.Servers)
	}
	de := rep.Servers[1]
	if got := fmt.Sprintf("%s %s port=%d status=%s last=%s reached=%d/%d", de.Server, de.Name, de.Port, de.Status,
		time.Unix(de.LastCheck, 0).In(testLoc).Format("15:04"), de.Reached, de.Probes); got != "node:de Germany port=443 status=down last=14:00 reached=6/20" {
		t.Fatalf("germany: %s", got)
	}
	var events []string
	for _, e := range de.Events {
		events = append(events, fmt.Sprintf("%s %s-%s", e.Status, time.Unix(e.From, 0).In(testLoc).Format("15:04"), time.Unix(e.To, 0).In(testLoc).Format("15:04")))
	}
	if fmt.Sprint(events) != "[down 14:00-14:00 partial 13:00-13:00 blocked 11:00-12:00 ok 10:00-10:00]" {
		t.Fatalf("events newest first: %v", events)
	}
	pts := map[string]string{}
	for _, p := range de.Points {
		if p.Probes > 0 {
			pts[time.Unix(p.T, 0).In(testLoc).Format("15:04")] = fmt.Sprintf("%d/%d", p.Reached, p.Probes)
		}
	}
	if fmt.Sprint(pts) != "map[10:00:4/4 11:00:0/4 12:00:0/4 13:00:2/4 14:00:0/4]" {
		t.Fatalf("points: %v", pts)
	}
	if len(rep.Spots) == 0 || rep.Spots[0].Location != "City2" || rep.Spots[0].Failures != 4 || rep.Spots[0].Checks != 6 {
		t.Fatalf("worst spot = %+v", rep.Spots)
	}

	only, err := s.Reachability(t.Context(), TrafficFilter{From: t0.Unix(), To: t0.Add(6 * time.Hour).Unix(), Server: LocalServer}, t0.Add(5*time.Hour))
	if err != nil || len(only.Servers) != 1 || only.Servers[0].Status != "ok" {
		t.Fatalf("server filter: %+v, %v", only.Servers, err)
	}
}

func TestPruneDropsReachChecksPastHistory(t *testing.T) {
	s, _ := openTestStore(t)
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, testLoc)
	for _, at := range []time.Time{now.Add(-HistoryRetention - time.Hour), now.Add(-30 * 24 * time.Hour)} {
		if _, err := s.RecordReach(t.Context(), at, LocalServer, "", 443, ruProbes(1, 1, true)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Prune(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	rep, err := s.Reachability(t.Context(), TrafficFilter{From: now.Add(-365 * 24 * time.Hour).Unix(), To: now.Unix()}, now)
	if err != nil || len(rep.Servers) != 1 || rep.Servers[0].Probes != 1 {
		t.Fatalf("after prune: %+v, %v", rep.Servers, err)
	}
}

func TestRecordReachReportsBlockAndRecoveryOnce(t *testing.T) {
	s, _ := openTestStore(t)
	t0 := time.Date(2026, 11, 17, 10, 0, 0, 0, testLoc)
	runs := []struct {
		reached, total int
		controlOK      bool
	}{
		{4, 4, true},  // open
		{0, 4, true},  // blocked: alert
		{0, 4, true},  // still blocked
		{0, 4, false}, // server down too: says nothing about the block
		{0, 0, true},  // no Russian probe answered
		{0, 4, true},  // blocked again after the gap: no second alert
		{3, 4, true},  // partly reachable: recovered
		{0, 4, true},  // blocked again
	}
	var alerts []string
	for i, r := range runs {
		change, err := s.RecordReach(t.Context(), t0.Add(time.Duration(i)*time.Hour), "node:de", "Germany", 443, ruProbes(r.reached, r.total, r.controlOK))
		if err != nil {
			t.Fatal(err)
		}
		if a := change.Alert(); a != "" {
			alerts = append(alerts, fmt.Sprintf("%d:%s", i, a))
		}
	}
	other, err := s.RecordReach(t.Context(), t0.Add(2*time.Hour), "node:de", "Germany", 8443, ruProbes(4, 4, true))
	if err != nil || other.Alert() != "" {
		t.Fatalf("another port of a blocked server: %q, %v", other.Alert(), err)
	}
	if fmt.Sprint(alerts) != "[1:blocked 6:restored 7:blocked]" {
		t.Fatalf("alerts = %v", alerts)
	}
}
