package service

import (
	"cmp"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/ipinfo"
	"github.com/mhsanaei/3x-ui/v3/internal/trafficlog"
)

// IPInfoBaseURL serves DB-IP Lite monthly databases (CC BY 4.0, attribution shown in the panel).
const IPInfoBaseURL = "https://download.db-ip.com/free"

const maxReportSources = 500

type TrafficProvider struct {
	Provider    string  `json:"provider" example:"PJSC Rostelecom"`
	ASNs        []int64 `json:"asns" example:"[12389,42610]"`
	Country     string  `json:"country" example:"RU"`
	Private     bool    `json:"private" example:"false"`
	Clients     int64   `json:"clients" example:"6"`
	IPs         int64   `json:"ips" example:"9"`
	Connections int64   `json:"connections" example:"8400"`
}

type TrafficSource struct {
	IP          string   `json:"ip" example:"178.66.1.2"`
	Provider    string   `json:"provider" example:"PJSC Rostelecom"`
	ASN         int64    `json:"asn" example:"12389"`
	Country     string   `json:"country" example:"RU"`
	City        string   `json:"city" example:"Казань"`
	Private     bool     `json:"private" example:"false"`
	Clients     []string `json:"clients" example:"[\"alice\"]"`
	Connections int64    `json:"connections" example:"1200"`
	LastSeen    int64    `json:"lastSeen" example:"1735732800"`
}

// TrafficSourceReport tells where clients connect from: by provider and by address.
type TrafficSourceReport struct {
	Available bool              `json:"available" example:"true"`
	UpdatedAt int64             `json:"updatedAt" example:"1735732800"`
	Providers []TrafficProvider `json:"providers"`
	Sources   []TrafficSource   `json:"sources"`
}

type ipLookup interface {
	Lookup(ip string) ipinfo.Info
}

func sourceReport(rows []trafficlog.SourceRow, db ipLookup) TrafficSourceReport {
	out := TrafficSourceReport{Providers: []TrafficProvider{}, Sources: []TrafficSource{}}
	type acc struct {
		p       TrafficProvider
		clients map[string]bool
	}
	byKey := map[string]*acc{}
	var order []string
	for _, r := range rows {
		info := db.Lookup(r.IP)
		// Big providers announce several networks; their name joins them.
		key := "as:" + strings.ToLower(strings.TrimSpace(info.Provider))
		if info.Private {
			key = "private"
		} else if info.ASN == 0 {
			key = "unknown"
		}
		a := byKey[key]
		if a == nil {
			a = &acc{p: TrafficProvider{Provider: info.Provider, ASNs: []int64{}, Country: info.Country, Private: info.Private}, clients: map[string]bool{}}
			byKey[key] = a
			order = append(order, key)
		}
		if info.ASN != 0 && !slices.Contains(a.p.ASNs, int64(info.ASN)) {
			a.p.ASNs = append(a.p.ASNs, int64(info.ASN))
		}
		a.p.IPs++
		a.p.Connections += r.Connections
		for _, c := range r.Clients {
			a.clients[c] = true
		}
		if len(out.Sources) < maxReportSources {
			out.Sources = append(out.Sources, TrafficSource{
				IP: r.IP, Provider: info.Provider, ASN: int64(info.ASN), Country: info.Country, City: info.City,
				Private: info.Private, Clients: r.Clients, Connections: r.Connections, LastSeen: r.LastSeen,
			})
		}
	}
	for _, key := range order {
		a := byKey[key]
		a.p.Clients = int64(len(a.clients))
		slices.Sort(a.p.ASNs)
		out.Providers = append(out.Providers, a.p)
	}
	slices.SortStableFunc(out.Providers, func(a, b TrafficProvider) int { return cmp.Compare(b.Connections, a.Connections) })
	return out
}

var ipInfo struct {
	mu   sync.Mutex
	db   *ipinfo.DB
	dir  string
	when int64
}

func ipInfoDir() string { return filepath.Join(config.GetDBFolderPath(), "ipinfo") }

// ipInfoLocked opens the databases on first use; callers hold ipInfo.mu for as
// long as they look addresses up, since a refresh closes the mapped files.
func ipInfoLocked() *ipinfo.DB {
	dir := ipInfoDir()
	if ipInfo.db != nil && ipInfo.dir == dir {
		return ipInfo.db
	}
	ipInfo.db.Close()
	db, err := ipinfo.Open(dir)
	if err != nil {
		return nil
	}
	ipInfo.db, ipInfo.dir = db, dir
	if st, err := os.Stat(filepath.Join(dir, ipinfo.ASNFile)); err == nil {
		ipInfo.when = st.ModTime().Unix()
	}
	return db
}

func (TrafficLogService) Sources(ctx context.Context, f trafficlog.TrafficFilter) (TrafficSourceReport, error) {
	store, err := trafficLogStore()
	if err != nil {
		return TrafficSourceReport{}, err
	}
	rows, err := store.Sources(ctx, f)
	if err != nil {
		return TrafficSourceReport{}, err
	}
	ipInfo.mu.Lock()
	defer ipInfo.mu.Unlock()
	db := ipInfoLocked()
	report := sourceReport(rows, db)
	report.Available, report.UpdatedAt = db.Available(), ipInfo.when
	return report, nil
}

func downloadGunzip(ctx context.Context, client *http.Client, url, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, zr); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}

// RefreshIPInfo fetches this month's DB-IP Lite databases once a month,
// falling back to last month's while the new release is not out yet.
func (TrafficLogService) RefreshIPInfo(ctx context.Context, client *http.Client, base string, now time.Time) error {
	dir := ipInfoDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	marker := filepath.Join(dir, "month")
	have, _ := os.ReadFile(marker)
	months := []string{now.Format("2006-01"), now.AddDate(0, -1, 0).Format("2006-01")}
	if strings.TrimSpace(string(have)) == months[0] {
		return nil
	}
	var lastErr error
	for _, month := range months {
		if strings.TrimSpace(string(have)) == month {
			return nil
		}
		err := downloadGunzip(ctx, client, base+"/dbip-asn-lite-"+month+".mmdb.gz", filepath.Join(dir, ipinfo.ASNFile))
		if err == nil {
			err = downloadGunzip(ctx, client, base+"/dbip-city-lite-"+month+".mmdb.gz", filepath.Join(dir, ipinfo.CityFile))
		}
		if err != nil {
			lastErr = err
			continue
		}
		if err := os.WriteFile(marker, []byte(month), 0o640); err != nil {
			return err
		}
		ipInfo.mu.Lock()
		ipInfo.db.Close()
		ipInfo.db = nil
		ipInfo.mu.Unlock()
		return nil
	}
	return lastErr
}
