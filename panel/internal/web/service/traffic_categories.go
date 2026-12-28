package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/mhsanaei/3x-ui/v3/internal/ipinfo"
	"github.com/mhsanaei/3x-ui/v3/internal/trafficlog"
	"github.com/mhsanaei/3x-ui/v3/internal/xray/geodata"
)

type categoryList struct {
	category string
	tier     int
	sites    []string
	ips      []string
	extra    []string
}

// Tiers: services by brand first, so their own API and CDN hosts keep their
// category; then ads and trackers; then broad owners and generic lists, so a
// search company's ad domains still read as ads.
const (
	tierBrands = iota
	tierAds
	tierRest
)

// trafficCategoryLists feeds each category from geosite (sites), geoip
// (ips) and a few hosts those lists miss (extra domains or address ranges).
var trafficCategoryLists = []categoryList{
	{category: "dns", tier: tierBrands, sites: []string{"category-doh"}, extra: publicResolvers},
	{category: "messengers", tier: tierBrands, sites: []string{"telegram", "whatsapp", "discord", "viber", "category-voip"}, ips: []string{"telegram"}},
	{category: "social", tier: tierBrands, sites: []string{"vk", "instagram", "facebook", "tiktok", "twitter", "category-social-media-!cn"}, ips: []string{"facebook", "twitter"}},
	{category: "games", tier: tierBrands, sites: []string{"steam", "nintendo", "category-games-!cn", "category-games", "category-game-platforms-download"}},
	{
		category: "video", tier: tierBrands,
		sites: []string{"youtube", "netflix", "twitch", "spotify", "bytedance", "kinopoisk", "okko", "wink", "category-media-ru", "category-media", "category-entertainment-ru", "category-entertainment"},
		ips:   []string{"netflix"}, extra: []string{"capcutapi.com", "capcut.com"},
	},
	{category: "ai", tier: tierBrands, sites: []string{"openai", "anthropic", "category-ai-ru", "category-ai-chat-!cn", "category-ai-!cn"}},
	{category: "shopping", tier: tierBrands, sites: []string{"ozon", "wildberries", "avito", "category-ecommerce-ru", "category-retail-ru", "category-ecommerce"}},
	{category: "finance", tier: tierBrands, sites: []string{"sberbank", "category-bank-ru", "category-finance", "category-cryptocurrency"}},
	{category: "gov", tier: tierBrands, sites: []string{"category-gov-ru"}},
	{category: "education", tier: tierBrands, sites: []string{"category-education-ru", "category-scholar-!cn"}, extra: []string{"duolingo.com"}},
	{
		category: "ads", tier: tierAds, sites: []string{"category-ads-all"},
		extra: []string{"appsflyersdk.com", "appsflyer.com", "adjust.com", "adjust.net.in", "singular.net", "branch.io", "applovin.com"},
	},
	{category: "adult", tier: tierRest, sites: []string{"category-porn", "category-betting-ru"}},
	{category: "vpn", tier: tierRest, sites: []string{"category-vpnservices", "category-proxy-tunnels", "category-anticensorship"}},
	{category: "search", tier: tierRest, sites: []string{"yandex", "google", "mailru"}, ips: []string{"google"}, extra: []string{"proton.me", "protonmail.com", "tutanota.com"}},
	{
		category: "work", tier: tierRest, sites: []string{"adobe", "github", "category-dev", "category-remote-control", "category-password-management"},
		extra: []string{"datadoghq.com", "sentry.io", "split.io"},
	},
	{category: "news", tier: tierRest, sites: []string{"category-tech-media-ru", "category-tech-media", "category-forums-ru", "category-forums"}},
	{
		category: "cdn", tier: tierRest, sites: []string{"aws", "akamai", "cloudflare", "fastly", "category-cdn-!cn"},
		ips:   []string{"cloudflare", "cloudfront", "fastly"},
		extra: []string{"amazonaws.com", "cloudfront.net", "akamaized.net", "akamaihd.net", "edgekey.net", "edgesuite.net", "b-cdn.net", "fastly.net"},
	},
	{
		category: "system", tier: tierRest,
		sites: []string{"apple", "microsoft", "samsung", "xiaomi", "huawei", "honor", "mozilla", "category-telemetry", "category-ntp", "category-ip-geo-detect", "category-speedtest"},
		extra: []string{
			"dbankcloud.com", "dbankcloud.cn", "dbankcloud.asia", "dbankcdn.com", "dbankcdn.ru", "hicloud.com", "hihonorcloud.com", "samsungcloud.com", "samsungapps.com",
			"samsungosp.com", "samsungiotcloud.com", "samsungdm.com", "detectportal.firefox.com", "firefox-portal-detection.com", "istatmenus.app",
		},
	},
}

// publicResolvers are the DNS services clients query by bare address.
var publicResolvers = []string{
	"8.8.8.8/32", "8.8.4.4/32", "1.1.1.1/32", "1.0.0.1/32", "9.9.9.9/32", "149.112.112.112/32",
	"77.88.8.8/32", "77.88.8.1/32", "77.88.8.88/32", "94.140.14.14/32", "94.140.15.15/32",
	"208.67.222.222/32", "208.67.220.220/32", "76.76.2.0/32", "76.76.10.0/32",
	"2001:4860:4860::8888/128", "2001:4860:4860::8844/128", "2606:4700:4700::1111/128", "2606:4700:4700::1001/128",
	"2620:fe::fe/128", "2620:fe::9/128", "2a10:50c0::ad1:ff/128", "2a10:50c0::ad2:ff/128",
}

// ownerCategories name bare addresses no range covers by who owns the network.
var ownerCategories = []trafficlog.OwnerRule{
	{Match: "telegram", Category: "messengers"},
	{Match: "facebook", Category: "social"},
	{Match: "meta platforms", Category: "social"},
	{Match: "twitter", Category: "social"},
	{Match: "vkontakte", Category: "social"},
	{Match: "google", Category: "search"},
	{Match: "yandex", Category: "search"},
	{Match: "apple", Category: "system"},
	{Match: "microsoft", Category: "system"},
	{Match: "kaspersky", Category: "system"},
	{Match: "opera software", Category: "vpn"},
	{Match: "amazon", Category: "cdn"},
	{Match: "akamai", Category: "cdn"},
	{Match: "cloudflare", Category: "cdn"},
	{Match: "fastly", Category: "cdn"},
	{Match: "hetzner", Category: "cdn"},
	{Match: "ovh", Category: "cdn"},
	{Match: "digitalocean", Category: "cdn"},
	{Match: "netcup", Category: "cdn"},
	{Match: "ionos", Category: "cdn"},
	{Match: "m247", Category: "cdn"},
	{Match: "linode", Category: "cdn"},
	{Match: "vultr", Category: "cdn"},
	{Match: "contabo", Category: "cdn"},
	{Match: "leaseweb", Category: "cdn"},
	{Match: "hosting", Category: "cdn"},
	{Match: "data center", Category: "cdn"},
	{Match: "datacenter", Category: "cdn"},
}

type geoEntries func(file, code string, offset, limit int) (geodata.GeoEntryPage, error)

func readGeoList(entries geoEntries, file, code string, add func(geodata.GeoEntry)) error {
	for offset := 0; ; {
		page, err := entries(file, code, offset, geodata.MaxPageSize)
		if errors.Is(err, geodata.ErrUnknownCategory) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, e := range page.Items {
			add(e)
		}
		offset += len(page.Items)
		if len(page.Items) == 0 || offset >= page.Total {
			return nil
		}
	}
}

// categorySources reads every listed geosite and geoip list page by page; a
// code the installed file lacks is skipped rather than failing the rest.
func categorySources(entries geoEntries) ([]trafficlog.CategorySource, error) {
	out := make([]trafficlog.CategorySource, 0, len(trafficCategoryLists))
	for _, def := range trafficCategoryLists {
		src := trafficlog.CategorySource{Category: def.category, Tier: def.tier}
		add := func(e geodata.GeoEntry) {
			src.Rules = append(src.Rules, trafficlog.CategoryRule{Kind: e.Kind, Value: e.Value})
		}
		for _, code := range def.sites {
			if err := readGeoList(entries, "geosite.dat", code, add); err != nil {
				return nil, err
			}
		}
		for _, code := range def.ips {
			if err := readGeoList(entries, "geoip.dat", code, add); err != nil {
				return nil, err
			}
		}
		for _, v := range def.extra {
			kind := "domain"
			if strings.Contains(v, "/") {
				kind = "cidr"
			}
			src.Rules = append(src.Rules, trafficlog.CategoryRule{Kind: kind, Value: v})
		}
		out = append(out, src)
	}
	return out, nil
}

// ipOwner looks the network owner up under the lock a database refresh takes.
func ipOwner(ip string) string {
	ipInfo.mu.Lock()
	defer ipInfo.mu.Unlock()
	return ipInfoLocked().Lookup(ip).Provider
}

var trafficCategories struct {
	mu      sync.Mutex
	version string
}

// categoryInputsVersion changes whenever a file the categories come from is replaced.
func categoryInputsVersion() string {
	var b strings.Builder
	for _, path := range []string{
		filepath.Join(assetDir(), "geosite.dat"), filepath.Join(assetDir(), "geoip.dat"),
		filepath.Join(ipInfoDir(), ipinfo.ASNFile),
	} {
		if info, err := os.Stat(path); err == nil {
			fmt.Fprintf(&b, "%d:%d;", info.ModTime().UnixNano(), info.Size())
		} else {
			b.WriteString("-;")
		}
	}
	return b.String()
}

// RefreshCategories re-marks site categories when geosite.dat, geoip.dat or
// the provider database changed since the last load.
func (TrafficLogService) RefreshCategories(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(assetDir(), "geosite.dat")); err != nil {
		return nil
	}
	trafficCategories.mu.Lock()
	defer trafficCategories.mu.Unlock()
	version := categoryInputsVersion()
	if version == trafficCategories.version {
		return nil
	}
	geo := assetStore()
	sources, err := categorySources(func(file, code string, offset, limit int) (geodata.GeoEntryPage, error) {
		return geo.Entries(file, code, "", offset, limit)
	})
	if err != nil {
		return err
	}
	store, err := trafficLogStore()
	if err != nil {
		return err
	}
	if err := store.SetCategorizer(ctx, trafficlog.NewCategorizer(sources).WithOwners(ipOwner, ownerCategories)); err != nil {
		return err
	}
	trafficCategories.version = version
	return nil
}
