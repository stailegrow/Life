package service

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/trafficlog"
)

// RegistryBaseURL serves blockedin.org's copy of the RKN registry as JSON arrays.
const RegistryBaseURL = "https://blockedin.org/api/v3"

func registryList(ctx context.Context, client *http.Client, url string) trafficlog.RegistrySource {
	return func(add func(string) error) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "LifePanel (+traffic analysis)")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
		}
		return trafficlog.DecodeRegistryList(resp.Body, add)
	}
}

// RefreshRegistry downloads both registry lists; a failure part-way leaves the
// previous copy in place, since the swap is a single transaction.
func (TrafficLogService) RefreshRegistry(ctx context.Context, client *http.Client, base string) (trafficlog.RegistryCounts, error) {
	store, err := trafficLogStore()
	if err != nil {
		return trafficlog.RegistryCounts{}, err
	}
	return store.ReplaceRegistry(ctx, registryList(ctx, client, base+"/domains/"),
		registryList(ctx, client, base+"/ips/"), time.Now())
}

type hostLookup func(ctx context.Context, host string) ([]net.IPAddr, error)

func publicIP(ip net.IP) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate()
}

// serverAddresses maps every public IP of this panel ("" as name) and of its
// nodes to the server's name, resolving node hostnames.
func serverAddresses(ctx context.Context, nodes []*model.Node, local []net.Addr, lookup hostLookup) map[string]string {
	out := map[string]string{}
	for _, a := range local {
		if n, ok := a.(*net.IPNet); ok && publicIP(n.IP) {
			out[n.IP.String()] = ""
		}
	}
	for _, n := range nodes {
		if ip := net.ParseIP(n.Address); ip != nil {
			if publicIP(ip) {
				out[ip.String()] = n.Name
			}
			continue
		}
		addrs, err := lookup(ctx, n.Address)
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if publicIP(a.IP) {
				out[a.IP.String()] = n.Name
			}
		}
	}
	return out
}

// ListedServer is one of the cluster's own addresses that entered the registry.
type ListedServer struct {
	IP   string
	Name string
}

// NewlyListedServers reports the cluster addresses that entered the registry
// since the previous check.
func (TrafficLogService) NewlyListedServers(ctx context.Context) ([]ListedServer, error) {
	nodes, err := (&NodeService{}).GetAll()
	if err != nil {
		return nil, err
	}
	local, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	own := serverAddresses(ctx, nodes, local, net.DefaultResolver.LookupIPAddr)
	ips := make([]string, 0, len(own))
	for ip := range own {
		ips = append(ips, ip)
	}
	store, err := trafficLogStore()
	if err != nil {
		return nil, err
	}
	fresh, err := store.NewlyListed(ctx, ips)
	if err != nil {
		return nil, err
	}
	out := make([]ListedServer, 0, len(fresh))
	for _, ip := range fresh {
		out = append(out, ListedServer{IP: ip, Name: own[ip]})
	}
	return out, nil
}
