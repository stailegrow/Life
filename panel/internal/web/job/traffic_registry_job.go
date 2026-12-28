package job

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/eventbus"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/reachcheck"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

const registryRefreshTimeout = 10 * time.Minute

// RefreshRegistryJob keeps a local copy of the RKN registry for the traffic
// journal and alerts when one of the cluster's own IPs gets listed.
type RefreshRegistryJob struct {
	svc         service.TrafficLogService
	nodeService service.NodeService
	client      *http.Client
	baseURL     string
	running     sync.Mutex
}

func NewRefreshRegistryJob() *RefreshRegistryJob {
	return &RefreshRegistryJob{client: &http.Client{Timeout: registryRefreshTimeout}, baseURL: service.RegistryBaseURL}
}

func (j *RefreshRegistryJob) Run() {
	if !j.running.TryLock() {
		return
	}
	defer j.running.Unlock()
	// Only the master analyses traffic; each node fetching ~40 MB would be waste.
	if nodes, err := j.nodeService.GetAll(); err != nil || len(nodes) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), registryRefreshTimeout)
	defer cancel()
	counts, err := j.svc.RefreshRegistry(ctx, j.client, j.baseURL)
	if err != nil {
		logger.Warning("traffic log: registry refresh failed:", err)
		return
	}
	logger.Infof("traffic log: registry refreshed, %d domains, %d ips", counts.Domains, counts.IPs)
	listed, err := j.svc.NewlyListedServers(ctx)
	if err != nil {
		logger.Warning("traffic log: registry check of own addresses failed:", err)
		return
	}
	for _, l := range listed {
		logger.Warningf("traffic log: server address %s (%s) entered the RKN registry", l.IP, l.Name)
		if EventBus != nil {
			EventBus.Publish(eventbus.Event{
				Type: eventbus.EventRegistryListed, Source: l.IP,
				Data: &eventbus.RegistryListedData{Server: l.Name}, Timestamp: time.Now(),
			})
		}
	}
}

// RefreshIPInfoJob keeps the provider and city databases current on the panel
// that analyses the cluster's traffic.
type RefreshIPInfoJob struct {
	svc         service.TrafficLogService
	nodeService service.NodeService
	client      *http.Client
}

func NewRefreshIPInfoJob() *RefreshIPInfoJob {
	return &RefreshIPInfoJob{client: &http.Client{Timeout: registryRefreshTimeout}}
}

func (j *RefreshIPInfoJob) Run() {
	if nodes, err := j.nodeService.GetAll(); err != nil || len(nodes) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), registryRefreshTimeout)
	defer cancel()
	if err := j.svc.RefreshIPInfo(ctx, j.client, service.IPInfoBaseURL, time.Now()); err != nil {
		logger.Warning("traffic log: provider database refresh failed:", err)
	}
}

// CheckReachJob tests every server port from Russia once an hour on the panel
// that manages the cluster; a run takes minutes, so overlapping ticks skip.
type CheckReachJob struct {
	svc         service.TrafficLogService
	nodeService service.NodeService
	checker     *reachcheck.Checker
	running     sync.Mutex
}

func NewCheckReachJob() *CheckReachJob { return &CheckReachJob{checker: reachcheck.New()} }

func (j *CheckReachJob) Run() {
	if !j.running.TryLock() {
		return
	}
	defer j.running.Unlock()
	if nodes, err := j.nodeService.GetAll(); err != nil || len(nodes) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	alerts, err := j.svc.CheckReach(ctx, j.checker, time.Now())
	if err != nil {
		logger.Warning("traffic log: reachability checks failed:", err)
	}
	for _, a := range alerts {
		logger.Warningf("traffic log: %s:%d (%s) is now %s from Russia", a.IP, a.Port, a.Name, a.Status)
		if EventBus != nil {
			EventBus.Publish(eventbus.Event{
				Type: eventbus.EventReachChanged, Source: a.IP,
				Data: &eventbus.ReachChangedData{Server: a.Name, Port: a.Port, Status: a.Status}, Timestamp: time.Now(),
			})
		}
	}
}
