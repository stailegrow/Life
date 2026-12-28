package trafficlog

import (
	"fmt"
	"testing"
	"time"
)

func TestCategorizerPicksTheMostSpecificRule(t *testing.T) {
	c := NewCategorizer([]CategorySource{
		{Category: "ads", Rules: []CategoryRule{{Kind: "domain", Value: "doubleclick.net"}, {Kind: "keyword", Value: "adserver"}}},
		{Category: "social", Rules: []CategoryRule{{Kind: "domain", Value: "instagram.com"}, {Kind: "full", Value: "api.example.org"}}},
		{Category: "search", Rules: []CategoryRule{{Kind: "domain", Value: "google.com"}, {Kind: "domain", Value: "doubleclick.net"}}},
		{Category: "video", Rules: []CategoryRule{{Kind: "domain", Value: "youtube.google.com"}, {Kind: "regexp", Value: `^r\d+---sn-.*\.googlevideo\.com$`}}},
	})
	for host, want := range map[string]string{
		"i.instagram.com":                   "social",
		"instagram.com":                     "social",
		"notinstagram.com":                  "",
		"youtube.google.com":                "video",
		"m.youtube.google.com":              "video",
		"mail.google.com":                   "search",
		"ad.doubleclick.net":                "ads",
		"api.example.org":                   "social",
		"x.api.example.org":                 "",
		"eu-adserver1.net":                  "ads",
		"rr3---sn-4g5e6nsz.googlevideo.com": "",
		"r3---sn-4g5e6nsz.googlevideo.com":  "video",
		"149.154.167.41":                    CategoryIP,
		"2001:67c:4e8:f004::a":              CategoryIP,
		"unknown.example":                   "",
	} {
		if got := c.Category(host); got != want {
			t.Errorf("%s -> %q, want %q", host, got, want)
		}
	}
}

func TestStoreMarksHostCategories(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Now()
	appendLog(t, path, logLine(now, "anna", "i.instagram.com:443")+logLine(now, "anna", "unknown.example:443"))
	mustCollect(t, s, path, 2)
	social := NewCategorizer([]CategorySource{{Category: "social", Rules: []CategoryRule{{Kind: "domain", Value: "instagram.com"}}}})
	if err := s.SetCategorizer(t.Context(), social); err != nil {
		t.Fatal(err)
	}
	appendLog(t, path, logLine(now, "bob", "cdn.instagram.com:443"))
	mustCollect(t, s, path, 1)

	sum, err := s.Summary(t.Context(), TrafficFilter{}, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(sum.Categories); got != "[{social 2 2 2} { 1 1 1}]" {
		t.Fatalf("categories = %s", got)
	}
	page, err := s.Query(t.Context(), TrafficFilter{Category: "social"}, 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].Category != "social" || page.Items[1].Category != "social" {
		t.Fatalf("category filter = %+v", page.Items)
	}
	ownerTagged := NewCategorizer(nil).WithOwners(func(ip string) string { return map[string]string{"149.154.167.41": "Telegram Messenger Inc"}[ip] },
		[]OwnerRule{{Match: "telegram", Category: "messengers"}})
	appendLog(t, path, logLine(now, "anna", "149.154.167.41:443"))
	mustCollect(t, s, path, 1)
	if err := s.SetCategorizer(t.Context(), ownerTagged); err != nil {
		t.Fatal(err)
	}
	ip, err := s.Query(t.Context(), TrafficFilter{Host: "149.154"}, 1, 10)
	if err != nil || len(ip.Items) != 1 || ip.Items[0].Category != "messengers" || ip.Items[0].Owner != "Telegram Messenger Inc" {
		t.Fatalf("bare address after re-marking = %+v, %v", ip.Items, err)
	}
}

// A brand's own list outranks the ad list even for a deeper ad entry
// (graph.instagram.com is Instagram), while ad domains a search company
// owns stay ads because search lists rank below the ad list.
func TestCategorizerTiersPutBrandsAboveAdsAboveTheRest(t *testing.T) {
	c := NewCategorizer([]CategorySource{
		{Category: "search", Tier: 2, Rules: []CategoryRule{{Kind: "domain", Value: "google.com"}, {Kind: "domain", Value: "doubleclick.net"}}},
		{Category: "ads", Tier: 1, Rules: []CategoryRule{{Kind: "domain", Value: "graph.instagram.com"}, {Kind: "domain", Value: "doubleclick.net"}}},
		{Category: "social", Tier: 0, Rules: []CategoryRule{{Kind: "domain", Value: "instagram.com"}}},
	})
	for host, want := range map[string]string{
		"graph.instagram.com":         "social",
		"googleads.g.doubleclick.net": "ads",
		"mail.google.com":             "search",
	} {
		if got := c.Category(host); got != want {
			t.Errorf("%s -> %q, want %q", host, got, want)
		}
	}
}

func TestCategorizerNamesBareAddressesByRangeAndOwner(t *testing.T) {
	owners := map[string]string{
		"149.154.167.41": "Telegram Messenger Inc",
		"23.45.67.89":    "Akamai International B.V.",
		"17.248.150.7":   "Apple Inc.",
		"8.8.8.8":        "Google LLC",
		"203.0.113.9":    "Some Tiny ISP",
	}
	c := NewCategorizer([]CategorySource{
		{Category: "search", Tier: 0, Rules: []CategoryRule{{Kind: "cidr", Value: "8.8.0.0/16"}}},
		{Category: "dns", Tier: 0, Rules: []CategoryRule{{Kind: "cidr", Value: "8.8.8.8/32"}}},
		{Category: "messengers", Tier: 0, Rules: []CategoryRule{{Kind: "cidr", Value: "91.108.4.0/22"}}},
	}).WithOwners(func(ip string) string { return owners[ip] }, []OwnerRule{
		{Match: "telegram", Category: "messengers"},
		{Match: "akamai", Category: "cdn"},
		{Match: "apple", Category: "system"},
	})
	for host, want := range map[string]string{
		"8.8.8.8":        "dns",
		"8.8.4.4":        "search",
		"91.108.5.10":    "messengers",
		"149.154.167.41": "messengers",
		"23.45.67.89":    "cdn",
		"17.248.150.7":   "system",
		"203.0.113.9":    CategoryIP,
	} {
		if got := c.Category(host); got != want {
			t.Errorf("%s -> %q, want %q", host, got, want)
		}
	}
	if got := c.Owner("149.154.167.41"); got != "Telegram Messenger Inc" {
		t.Errorf("owner = %q", got)
	}
	if got := c.Owner("telegram.org"); got != "" {
		t.Errorf("a domain has no network owner, got %q", got)
	}
}
