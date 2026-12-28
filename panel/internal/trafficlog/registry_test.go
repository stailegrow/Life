package trafficlog

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestDecodeRegistryListStreamsAndCleans(t *testing.T) {
	var got []string
	err := DecodeRegistryList(strings.NewReader(`["\"certr.ru", "Instagram.COM", "", "  vk.com "]`), func(v string) error {
		got = append(got, v)
		return nil
	})
	if err != nil || fmt.Sprint(got) != "[certr.ru instagram.com vk.com]" {
		t.Fatalf("decoded %v, %v", got, err)
	}
	if err := DecodeRegistryList(strings.NewReader(`{"detail":"throttled"}`), func(string) error { return nil }); err == nil {
		t.Fatal("a non-array answer must fail rather than empty the registry")
	}
}

func registryHosts(t *testing.T, s *Store, f TrafficFilter) string {
	t.Helper()
	f.FlaggedOnly = true
	page, err := s.Query(t.Context(), f, 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range page.Items {
		if !it.Registry {
			t.Fatalf("%s counts as forbidden but carries no registry mark", it.Host)
		}
		out = append(out, it.Host)
	}
	return fmt.Sprint(out)
}

func TestRegistryMarksDomainsSubdomainsAndIPs(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Now()
	var log strings.Builder
	for i, h := range []string{"instagram.com", "cdn.instagram.com", "notinstagram.com", "youtube.com", "68.171.230.1", "1.2.3.4", "9.9.9.9"} {
		log.WriteString(logLine(now.Add(time.Duration(i)*time.Second), "anna", h+":443"))
	}
	appendLog(t, path, log.String())
	mustCollect(t, s, path, 7)

	n, err := s.ReplaceRegistry(t.Context(), listOf("instagram.com"), listOf("1.2.3.4", "68.171.224.0/19"), now)
	if err != nil || n.Domains != 1 || n.IPs != 2 {
		t.Fatalf("replace = %+v, %v", n, err)
	}
	if got := registryHosts(t, s, TrafficFilter{}); got != "[1.2.3.4 68.171.230.1 cdn.instagram.com instagram.com]" {
		t.Fatalf("registry hosts = %s", got)
	}

	appendLog(t, path, logLine(now.Add(time.Minute), "bob", "m.instagram.com:443"))
	mustCollect(t, s, path, 1)
	if got := registryHosts(t, s, TrafficFilter{Email: "bob"}); got != "[m.instagram.com]" {
		t.Fatalf("host first seen after the refresh is not marked: %s", got)
	}

	// Registry sites are forbidden with an empty blocklist: the operator must not
	// have to retype them. The blocklist only adds to them.
	if _, err := s.SetBlocklist(t.Context(), []string{"notinstagram.com"}); err != nil {
		t.Fatal(err)
	}
	sum, err := s.Summary(t.Context(), TrafficFilter{}, now.Add(2*time.Minute))
	if err != nil || sum.Flagged != 6 {
		t.Fatalf("summary forbidden = %d, %v; want 6", sum.Flagged, err)
	}
	var charted int64
	for _, pt := range sum.Timeline {
		charted += pt.Flagged
	}
	if charted != 6 {
		t.Fatalf("activity chart shows %d forbidden visits, want 6", charted)
	}
	if got := fmt.Sprintf("%s=%d %s=%d", sum.TopClients[0].Email, sum.TopClients[0].Flagged,
		sum.TopClients[1].Email, sum.TopClients[1].Flagged); got != "anna=5 bob=1" {
		t.Fatalf("forbidden visits per client = %s", got)
	}
	var forbidden []string
	for _, h := range sum.ForbiddenHosts {
		forbidden = append(forbidden, h.Host)
	}
	if fmt.Sprint(forbidden) != "[1.2.3.4 68.171.230.1 cdn.instagram.com instagram.com m.instagram.com notinstagram.com]" {
		t.Fatalf("forbidden visits leave out registry sites: %v", forbidden)
	}
	if sum.TopServers[0].Flagged != 6 {
		t.Fatalf("forbidden visits on the server = %d, want 6", sum.TopServers[0].Flagged)
	}
	if _, err := s.SetBlocklist(t.Context(), nil); err != nil {
		t.Fatal(err)
	}

	if _, err := s.ReplaceRegistry(t.Context(), listOf("youtube.com"), listOf(), now); err != nil {
		t.Fatal(err)
	}
	if got := registryHosts(t, s, TrafficFilter{}); got != "[youtube.com]" {
		t.Fatalf("after a refresh that dropped them, stale marks remain: %s", got)
	}
	var csvOut strings.Builder
	if err := s.Export(t.Context(), &csvOut, TrafficFilter{FlaggedOnly: true}); err != nil {
		t.Fatal(err)
	}
	if rows := strings.Split(strings.TrimSpace(csvOut.String()), "\n"); len(rows) != 2 ||
		!strings.Contains(rows[1], ",youtube.com,") || !strings.HasSuffix(rows[1], ",yes") {
		t.Fatalf("export does not mark the registry column:\n%s", csvOut.String())
	}
	st, err := s.RegistryStatus(t.Context())
	if err != nil || st.Domains != 1 || st.IPs != 0 || st.UpdatedAt != now.Unix() {
		t.Fatalf("status = %+v, %v", st, err)
	}
}

func TestRegistryListsAddresses(t *testing.T) {
	s, _ := openTestStore(t)
	if _, err := s.ReplaceRegistry(t.Context(), listOf(), listOf("2.27.55.240", "10.0.0.0/8"), time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListedAddresses(t.Context(), []string{"2.27.55.240", "10.1.2.3", "48.102.177.172"})
	if err != nil || fmt.Sprint(got) != "[2.27.55.240 10.1.2.3]" {
		t.Fatalf("listed = %v, %v", got, err)
	}
}

func listOf(values ...string) RegistrySource {
	return func(add func(string) error) error {
		for _, v := range values {
			if err := add(v); err != nil {
				return err
			}
		}
		return nil
	}
}

func TestNewlyListedAlertsOncePerListing(t *testing.T) {
	s, _ := openTestStore(t)
	ctx, now := t.Context(), time.Now()
	own := []string{"2.27.55.240", "48.102.177.172"}
	step := func(ips RegistrySource, want string) {
		t.Helper()
		if _, err := s.ReplaceRegistry(ctx, listOf(), ips, now); err != nil {
			t.Fatal(err)
		}
		got, err := s.NewlyListed(ctx, own)
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(got) != want {
			t.Fatalf("newly listed = %v, want %s", got, want)
		}
	}
	step(listOf("2.27.55.240"), "[2.27.55.240]")
	step(listOf("2.27.55.240"), "[]")
	step(listOf("2.27.55.240", "48.102.0.0/16"), "[48.102.177.172]")
	step(listOf("48.102.0.0/16"), "[]")
	step(listOf("2.27.55.240", "48.102.0.0/16"), "[2.27.55.240]")
}
