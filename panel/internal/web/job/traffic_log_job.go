package job

import (
	"context"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// CollectTrafficLogJob moves new access-log lines into the traffic log.
type CollectTrafficLogJob struct{ svc service.TrafficLogService }

func NewCollectTrafficLogJob() *CollectTrafficLogJob { return new(CollectTrafficLogJob) }

func (j *CollectTrafficLogJob) Run() {
	if err := j.svc.Collect(context.Background()); err != nil {
		logger.Warning("traffic log: collect failed:", err)
	}
}

// PruneTrafficLogJob drops connections past the retention window.
type PruneTrafficLogJob struct{ svc service.TrafficLogService }

func NewPruneTrafficLogJob() *PruneTrafficLogJob { return new(PruneTrafficLogJob) }

func (j *PruneTrafficLogJob) Run() {
	if err := j.svc.Prune(context.Background(), time.Now()); err != nil {
		logger.Warning("traffic log: prune failed:", err)
	}
}

// collectTrafficBeforeTruncate reads what the collector has not yet seen, so
// truncating the access log never drops logged connections.
func collectTrafficBeforeTruncate() {
	NewCollectTrafficLogJob().Run()
}

// RefreshCategoriesJob keeps site categories in step with geosite.dat, which
// the panel's geodata updates replace in place.
type RefreshCategoriesJob struct{ svc service.TrafficLogService }

func NewRefreshCategoriesJob() *RefreshCategoriesJob { return new(RefreshCategoriesJob) }

func (j *RefreshCategoriesJob) Run() {
	if err := j.svc.RefreshCategories(context.Background()); err != nil {
		logger.Warning("traffic log: site categories refresh failed:", err)
	}
}
