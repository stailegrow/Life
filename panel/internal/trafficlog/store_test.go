package trafficlog

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var testLoc = time.FixedZone("MSK", 3*3600)

func openTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(t.Context(), filepath.Join(dir, "traffic.db"), testLoc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, filepath.Join(dir, "access.log")
}

func logLine(at time.Time, email, target string) string {
	return fmt.Sprintf("%s from 203.0.113.5:4444 accepted tcp:%s [in-443 >> direct] email: %s\n",
		at.In(testLoc).Format("2006/01/02 15:04:05.000000"), target, email)
}

func appendLog(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func hosts(t *testing.T, s *Store) []string {
	t.Helper()
	page, err := s.Query(t.Context(), TrafficFilter{}, 1, 1000)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(page.Items))
	for _, it := range page.Items {
		out = append(out, it.Host)
	}
	return out
}

func mustCollect(t *testing.T, s *Store, path string, want int) {
	t.Helper()
	n, err := s.Collect(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if n != want {
		t.Fatalf("Collect ingested %d rows, want %d", n, want)
	}
}

func TestCollectReadsOnlyNewCompleteLines(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Now()
	appendLog(t, path, logLine(now, "a", "one.com:443")+logLine(now, "a", "two.com:443"))
	partial := logLine(now, "a", "three.com:443")
	appendLog(t, path, partial[:20])

	mustCollect(t, s, path, 2)
	mustCollect(t, s, path, 0)

	appendLog(t, path, partial[20:]+logLine(now, "b", "four.com:443"))
	mustCollect(t, s, path, 2)

	got := fmt.Sprint(hosts(t, s))
	if got != "[four.com three.com two.com one.com]" {
		t.Fatalf("stored hosts newest first = %s", got)
	}
}

func TestCollectRestartsAfterTruncation(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Now()
	appendLog(t, path, logLine(now, "a", "old-one.com:443")+logLine(now, "a", "old-two.com:443"))
	mustCollect(t, s, path, 2)

	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	appendLog(t, path, logLine(now, "a", "fresh.com:443"))
	mustCollect(t, s, path, 1)
}

func TestCollectRestartsWhenFileIsReplaced(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Now()
	appendLog(t, path, logLine(now, "a", "a-long-host-name.example.com:443")+logLine(now, "a", "b.com:443"))
	mustCollect(t, s, path, 2)

	// A replaced file can already be longer than the old offset, so size alone
	// cannot reveal it; the file identity must.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	appendLog(t, path, logLine(now, "a", "c.com:443")+logLine(now, "a", "d.com:443")+logLine(now, "a", "e.com:443"))
	mustCollect(t, s, path, 3)
}

func TestCollectResumesAfterReopen(t *testing.T) {
	dir := t.TempDir()
	dbPath, path := filepath.Join(dir, "traffic.db"), filepath.Join(dir, "access.log")
	now := time.Now()
	appendLog(t, path, logLine(now, "a", "one.com:443"))

	s, err := Open(t.Context(), dbPath, testLoc)
	if err != nil {
		t.Fatal(err)
	}
	mustCollect(t, s, path, 1)
	s.Close()

	appendLog(t, path, logLine(now, "a", "two.com:443"))
	s, err = Open(t.Context(), dbPath, testLoc)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mustCollect(t, s, path, 1)
	if got := fmt.Sprint(hosts(t, s)); got != "[two.com one.com]" {
		t.Fatalf("hosts after reopen = %s", got)
	}
}

func TestCollectWithoutLogFileIsNotAnError(t *testing.T) {
	s, path := openTestStore(t)
	mustCollect(t, s, path, 0)
}

func TestPruneDropsConnectionsOlderThanRetention(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Now()
	appendLog(t, path,
		logLine(now.Add(-Retention-time.Hour), "a", "stale.com:443")+
			logLine(now.Add(-Retention+time.Hour), "a", "kept.com:443"))
	mustCollect(t, s, path, 2)

	if err := s.Prune(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(hosts(t, s)); got != "[kept.com]" {
		t.Fatalf("hosts after prune = %s", got)
	}
}

func TestCollectSurvivesFileShrunkBelowOffset(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Now()
	first := logLine(now, "a", "kept-head.com:443")
	appendLog(t, path, first+logLine(now, "a", "cut.com:443"))
	mustCollect(t, s, path, 2)

	// An outside tool cut the file but left its first line, so only the size
	// shows that the saved offset now points past the end.
	if err := os.Truncate(path, int64(len(first))); err != nil {
		t.Fatal(err)
	}
	mustCollect(t, s, path, 1)
}
