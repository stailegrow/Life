package service

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/ipinfo"
	"github.com/mhsanaei/3x-ui/v3/internal/ipinfo/ipinfotest"
	"github.com/mhsanaei/3x-ui/v3/internal/trafficlog"
)

func TestSourceReportGroupsAddressesByProvider(t *testing.T) {
	dir := t.TempDir()
	ipinfotest.Write(t, dir)
	db, err := ipinfo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	report := sourceReport([]trafficlog.SourceRow{
		{IP: "95.24.10.1", Connections: 50, Clients: []string{"anna", "bob"}},
		{IP: "178.66.1.2", Connections: 70, Clients: []string{"anna"}},
		{IP: "95.24.99.9", Connections: 40, Clients: []string{"bob", "cid"}},
		{IP: "127.0.0.1", Connections: 5, Clients: []string{"router"}},
		{IP: "8.8.8.8", Connections: 3, Clients: []string{"cid"}},
		{IP: "95.25.1.1", Connections: 20, Clients: []string{"dan"}},
	}, db)
	var got []string
	for _, p := range report.Providers {
		got = append(got, fmt.Sprintf("%s/%v private=%v ips=%d clients=%d conns=%d", p.Provider, p.ASNs, p.Private, p.IPs, p.Clients, p.Connections))
	}
	// One company announcing two networks is one provider row listing both ASNs.
	want := "[PJSC Vimpelcom/[8402 16345] private=false ips=3 clients=4 conns=110 Rostelecom/[12389] private=false ips=1 clients=1 conns=70 /[] private=true ips=1 clients=1 conns=5 /[] private=false ips=1 clients=1 conns=3]"
	if fmt.Sprint(got) != want {
		t.Fatalf("providers\n got %v\nwant %s", got, want)
	}
	if s := report.Sources[1]; s.City != "Kazan" || s.Provider != "Rostelecom" {
		t.Fatalf("address details = %+v", s)
	}
}

func gzipFile(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	_, _ = zw.Write(raw)
	_ = zw.Close()
	return b.Bytes()
}

// DB-IP publishes a month's release some days into it: until then last
// month's must be used, and a month already fetched is not fetched again.
func TestRefreshIPInfoFallsBackAndFetchesOncePerMonth(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	src := t.TempDir()
	ipinfotest.Write(t, src)
	asn, city := gzipFile(t, filepath.Join(src, ipinfo.ASNFile)), gzipFile(t, filepath.Join(src, ipinfo.CityFile))
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch {
		case !strings.Contains(r.URL.Path, "-2026-10."):
			http.NotFound(w, r)
		case strings.Contains(r.URL.Path, "asn"):
			_, _ = w.Write(asn)
		default:
			_, _ = w.Write(city)
		}
	}))
	defer srv.Close()
	svc := TrafficLogService{}
	ipInfo.mu.Lock()
	if ipInfoLocked().Available() {
		t.Fatal("databases present before the first download")
	}
	ipInfo.mu.Unlock()
	now := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	if err := svc.RefreshIPInfo(t.Context(), srv.Client(), srv.URL, now); err != nil {
		t.Fatal(err)
	}
	ipInfo.mu.Lock()
	info := ipInfoLocked().Lookup("95.24.10.1")
	ipInfo.mu.Unlock()
	if info.Provider != "PJSC Vimpelcom" || info.City != "Москва" {
		t.Fatalf("after refresh 95.24.10.1 = %+v", info)
	}
	before := hits.Load()
	if err := svc.RefreshIPInfo(t.Context(), srv.Client(), srv.URL, now.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load() - before; got != 1 {
		t.Fatalf("next day made %d requests; want one probe for the new month and no re-download", got)
	}
}
