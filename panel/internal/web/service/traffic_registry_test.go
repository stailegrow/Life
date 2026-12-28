package service

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func registryServer(t *testing.T, ips string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/domains/":
			fmt.Fprint(w, `["instagram.com","vk.com"]`)
		case "/ips/":
			if ips == "" {
				w.WriteHeader(http.StatusTooManyRequests)
				fmt.Fprint(w, `{"detail":"throttled"}`)
				return
			}
			fmt.Fprint(w, ips)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRefreshRegistryKeepsOldCopyWhenADownloadFails(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	svc := TrafficLogService{}
	ok := registryServer(t, `["1.2.3.4","68.171.224.0/19"]`)
	counts, err := svc.RefreshRegistry(t.Context(), ok.Client(), ok.URL)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Domains != 2 || counts.IPs != 2 {
		t.Fatalf("refresh counts = %+v, want 2 domains and 2 ips", counts)
	}

	broken := registryServer(t, "")
	if _, err := svc.RefreshRegistry(t.Context(), broken.Client(), broken.URL); err == nil ||
		err.Error() != "registry ips: "+broken.URL+"/ips/: HTTP 429" {
		t.Fatalf("throttled refresh error = %v", err)
	}
	st, err := svc.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.RegistryDomains != 2 || st.RegistryIPs != 2 || st.RegistryUpdated == 0 {
		t.Fatalf("a failed refresh replaced the registry: %+v", st)
	}
}

func TestServerAddressesArePublicAndResolved(t *testing.T) {
	nodes := []*model.Node{
		{Name: "NA", Address: "2.26.108.78"},
		{Name: "Germany", Address: "de.example"},
		{Name: "Lab", Address: "192.168.1.10"},
	}
	_, nl, _ := net.ParseCIDR("2.27.55.240/24")
	nl.IP = net.ParseIP("2.27.55.240")
	_, lo, _ := net.ParseCIDR("127.0.0.1/8")
	_, ll, _ := net.ParseCIDR("fe80::1/64")
	lookup := func(_ context.Context, host string) ([]net.IPAddr, error) {
		if host != "de.example" {
			return nil, fmt.Errorf("unexpected lookup of %s", host)
		}
		return []net.IPAddr{{IP: net.ParseIP("48.102.177.172")}, {IP: net.ParseIP("10.0.0.5")}}, nil
	}
	got := serverAddresses(t.Context(), nodes, []net.Addr{lo, nl, ll}, lookup)
	var lines []string
	for ip, name := range got {
		lines = append(lines, ip+"="+name)
	}
	sort.Strings(lines)
	want := "[2.26.108.78=NA 2.27.55.240= 48.102.177.172=Germany]"
	if fmt.Sprint(lines) != want {
		t.Fatalf("server addresses = %v, want %s", lines, want)
	}
}
