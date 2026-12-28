package trafficlog

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// legacySchema is the single-server layout NL already runs; Open must lift it
// without losing a stored connection.
const legacySchema = `
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE clients (id INTEGER PRIMARY KEY, email TEXT NOT NULL UNIQUE);
CREATE TABLE hosts (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, flagged INTEGER NOT NULL DEFAULT 0);
CREATE TABLE tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE);
CREATE TABLE conns (ts INTEGER NOT NULL, client_id INTEGER NOT NULL, host_id INTEGER NOT NULL, port INTEGER NOT NULL,
	network INTEGER NOT NULL, source TEXT NOT NULL, inbound_id INTEGER NOT NULL, outbound_id INTEGER NOT NULL);
CREATE TABLE hourly (hour INTEGER NOT NULL, client_id INTEGER NOT NULL, host_id INTEGER NOT NULL, n INTEGER NOT NULL,
	PRIMARY KEY (hour, client_id, host_id)) WITHOUT ROWID;
CREATE TABLE blocklist (pattern TEXT PRIMARY KEY);
INSERT INTO clients VALUES (1, 'anna');
INSERT INTO hosts VALUES (1, 'vk.com', 0);
INSERT INTO tags VALUES (1, 'in'), (2, 'direct');
`

func TestOpenLiftsSingleServerStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "traffic.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 11, 17, 10, 0, 0, 0, testLoc).Unix()
	if _, err := raw.Exec(legacySchema + fmt.Sprintf(
		`INSERT INTO conns VALUES (%d, 1, 1, 443, 0, '203.0.113.5', 1, 2), (%d, 1, 1, 443, 0, '203.0.113.5', 1, 2);
		INSERT INTO hourly VALUES (%d, 1, 1, 2);`, ts, ts+60, ts)); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	s, err := Open(t.Context(), path, testLoc)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Unix(ts, 0).Add(2 * 24 * time.Hour)
	sum, err := s.Summary(t.Context(), TrafficFilter{Server: LocalServer, From: ts - 3*86400, To: now.Unix()}, now)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Connections != 2 || len(sum.TopServers) != 1 || sum.TopServers[0].Server != LocalServer {
		t.Fatalf("lifted store: %d conns, servers %+v; want 2 local", sum.Connections, sum.TopServers)
	}
}

func remotePage(epoch string, from int64, at time.Time, hosts ...string) TrafficPullPage {
	page := TrafficPullPage{Epoch: epoch, Items: []TrafficPullRow{}}
	for i, h := range hosts {
		page.Items = append(page.Items, TrafficPullRow{
			ID: from + int64(i) + 1, TS: at.Unix() + from + int64(i), Email: "bob", Host: h, Port: 443,
			Source: "198.51.100.7", Inbound: "in-de", Outbound: "direct",
		})
	}
	page.Next = from + int64(len(hosts))
	return page
}

func TestPullExportsOnlyLocalRowsPastTheCursor(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Now()
	appendLog(t, path, logLine(now, "a", "one.com:443")+logLine(now, "a", "two.com:443")+logLine(now, "a", "three.com:443"))
	mustCollect(t, s, path, 3)
	if _, err := s.IngestRemote(t.Context(), "node:de", "Germany", PullCursor{}, remotePage("e1", 0, now, "remote.com")); err != nil {
		t.Fatal(err)
	}

	first, err := s.Pull(t.Context(), 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Pull(t.Context(), first.Next, 2)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range append(first.Items, second.Items...) {
		got = append(got, it.Host)
	}
	if fmt.Sprint(got) != "[one.com two.com three.com]" || first.Epoch == "" || first.Epoch != second.Epoch {
		t.Fatalf("pulled %v epochs %q/%q; want the three local rows, one epoch", got, first.Epoch, second.Epoch)
	}
	if done, _ := s.Pull(t.Context(), second.Next, 2); len(done.Items) != 0 || done.Next != second.Next {
		t.Fatalf("pull past the end = %+v, want empty at the same cursor", done)
	}
}

func TestIngestRemoteTagsServerAndAdvancesCursor(t *testing.T) {
	s, _ := openTestStore(t)
	now := time.Now()
	n, err := s.IngestRemote(t.Context(), "node:de", "Germany", PullCursor{}, remotePage("e1", 0, now, "a.com", "b.com"))
	if err != nil || n != 2 {
		t.Fatalf("ingest = %d, %v", n, err)
	}
	cur, err := s.PullCursor(t.Context(), "node:de")
	if err != nil || cur != (PullCursor{Epoch: "e1", After: 2}) {
		t.Fatalf("cursor = %+v, %v", cur, err)
	}
	if _, err := s.IngestRemote(t.Context(), "node:de", "Germany (DE)", cur, remotePage("e1", 2, now, "c.com")); err != nil {
		t.Fatal(err)
	}

	page, err := s.Query(t.Context(), TrafficFilter{Server: "node:de"}, 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || page.Items[0].Server != "Germany (DE)" || page.Items[0].Host != "c.com" {
		t.Fatalf("node rows = %+v", page)
	}
	if local, _ := s.Query(t.Context(), TrafficFilter{Server: LocalServer}, 1, 10); local.Total != 0 {
		t.Fatalf("remote rows leaked into the local server: %d", local.Total)
	}
	servers, err := s.Servers(t.Context())
	if err != nil || fmt.Sprint(servers) != "[{node:de Germany (DE)}]" {
		t.Fatalf("servers = %v, %v", servers, err)
	}
}

// A node whose store was recreated restarts its row ids; reading on from the
// old cursor would skip its first rows, so the cursor must start over.
func TestIngestRemoteRestartsOnNewEpoch(t *testing.T) {
	s, _ := openTestStore(t)
	now := time.Now()
	cur := PullCursor{}
	for _, page := range []TrafficPullPage{remotePage("old", 0, now, "a.com", "b.com", "c.com")} {
		if _, err := s.IngestRemote(t.Context(), "node:de", "Germany", cur, page); err != nil {
			t.Fatal(err)
		}
	}
	cur, _ = s.PullCursor(t.Context(), "node:de")
	stale := remotePage("new", 3, now, "x.com")
	if n, err := s.IngestRemote(t.Context(), "node:de", "Germany", cur, stale); err != nil || n != 0 {
		t.Fatalf("stale page ingested %d, %v", n, err)
	}
	if cur, _ = s.PullCursor(t.Context(), "node:de"); cur != (PullCursor{Epoch: "new"}) {
		t.Fatalf("cursor after epoch change = %+v, want new/0", cur)
	}
	if n, _ := s.IngestRemote(t.Context(), "node:de", "Germany", cur, remotePage("new", 0, now, "w.com", "x.com")); n != 2 {
		t.Fatalf("restart from 0 ingested %d, want 2", n)
	}
}

func TestEpochSurvivesReopen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "t.db")
	s, err := Open(t.Context(), path, testLoc)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.Pull(t.Context(), 0, 1)
	s.Close()
	s, err = Open(t.Context(), path, testLoc)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	b, _ := s.Pull(t.Context(), 0, 1)
	if a.Epoch == "" || a.Epoch != b.Epoch {
		t.Fatalf("epoch changed across reopen: %q -> %q", a.Epoch, b.Epoch)
	}
}

func TestSummaryCountsPerServer(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Now()
	// Hours old, so the week-long summary reads them from the hourly rollup.
	appendLog(t, path, logLine(now.Add(-3*time.Hour), "anna", "vk.com:443"))
	mustCollect(t, s, path, 1)
	if _, err := s.IngestRemote(t.Context(), "node:de", "Germany", PullCursor{}, remotePage("e", 0, now.Add(-3*time.Hour), "vk.com", "ya.ru")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetBlocklist(t.Context(), []string{"vk.com"}); err != nil {
		t.Fatal(err)
	}
	sum, err := s.Summary(t.Context(), TrafficFilter{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(sum.TopServers); got != "[{node:de Germany 2 1 1} {local  1 1 1}]" {
		t.Fatalf("top servers = %s", got)
	}
	if sum.Connections != 3 || sum.Flagged != 2 {
		t.Fatalf("totals %d/%d, want 3 conns, 2 flagged", sum.Connections, sum.Flagged)
	}
}
