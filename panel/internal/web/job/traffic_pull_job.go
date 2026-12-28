package job

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

const trafficPullTimeout = 2 * time.Minute

// PullTrafficLogJob copies every online node's connection log into this
// panel's traffic log, so the analysis page covers the whole cluster.
type PullTrafficLogJob struct {
	svc            service.TrafficLogService
	nodeService    service.NodeService
	settingService service.SettingService
	running        sync.Mutex
	noEndpoint     sync.Map
}

func NewPullTrafficLogJob() *PullTrafficLogJob { return new(PullTrafficLogJob) }

func (j *PullTrafficLogJob) Run() {
	if !j.running.TryLock() {
		return
	}
	defer j.running.Unlock()
	mgr := runtime.GetManager()
	if mgr == nil {
		return
	}
	nodes, err := j.nodeService.GetAll()
	if err != nil {
		logger.Warning("traffic log: load nodes failed:", err)
		return
	}
	selfGuid, _ := j.settingService.GetPanelGuid()
	keys := service.TrafficServerKeys(nodes, selfGuid)
	for _, n := range nodes {
		if !n.Enable || n.Status != "online" {
			continue
		}
		rt, err := mgr.RemoteFor(n)
		if err != nil {
			logger.Warningf("traffic log: remote lookup for %s failed: %v", n.Name, err)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), trafficPullTimeout)
		_, err = j.svc.PullNode(ctx, keys[n.Id], n.Name, rt.FetchTrafficLog)
		cancel()
		switch {
		case err == nil:
			j.noEndpoint.Delete(n.Id)
		case strings.Contains(err.Error(), "HTTP 404"):
			if _, seen := j.noEndpoint.LoadOrStore(n.Id, true); !seen {
				logger.Infof("traffic log: node %s runs a build without traffic analysis", n.Name)
			}
		default:
			logger.Warningf("traffic log: pull from %s failed: %v", n.Name, err)
		}
	}
}

// RecordOnlineJob samples who is online on every server into sessions, the
// basis for how long each client stayed on each server.
type RecordOnlineJob struct{ svc service.TrafficLogService }

func NewRecordOnlineJob() *RecordOnlineJob { return new(RecordOnlineJob) }

func (j *RecordOnlineJob) Run() {
	if err := j.svc.RecordOnline(context.Background(), time.Now()); err != nil {
		logger.Warning("traffic log: record online failed:", err)
	}
}
