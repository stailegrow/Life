package service

import (
	"context"
	"io"
	"path/filepath"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/trafficlog"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// TrafficLogStatus tells the traffic analysis page whether data is flowing in.
type TrafficLogStatus struct {
	AccessLogEnabled bool   `json:"accessLogEnabled" example:"true"`
	AccessLogPath    string `json:"accessLogPath" example:"./access.log"`
	Connections      int64  `json:"connections" example:"2400000"`
	Oldest           int64  `json:"oldest" example:"1735128000"`
	Newest           int64  `json:"newest" example:"1735732800"`
	SizeBytes        int64  `json:"sizeBytes" example:"268435456"`
	RetentionDays    int    `json:"retentionDays" example:"7"`
	HistoryDays      int    `json:"historyDays" example:"180"`
	RegistryDomains  int64  `json:"registryDomains" example:"1829088"`
	RegistryIPs      int64  `json:"registryIps" example:"401072"`
	RegistryUpdated  int64  `json:"registryUpdated" example:"1735732800"`
}

type TrafficLogPageRequest struct {
	trafficlog.TrafficFilter
	Page     int `json:"page" example:"1"`
	PageSize int `json:"pageSize" example:"50"`
}

// TrafficLogService records client connections from the Xray access log and
// answers the traffic analysis page.
type TrafficLogService struct{}

var trafficLog struct {
	mu    sync.Mutex
	store *trafficlog.Store
	path  string
}

// trafficLogStore opens the store beside the panel database, reopening it if
// that folder changed (tests point XUI_DB_FOLDER at a fresh temp dir).
func trafficLogStore() (*trafficlog.Store, error) {
	path := filepath.Join(config.GetDBFolderPath(), "traffic-log.db")
	trafficLog.mu.Lock()
	defer trafficLog.mu.Unlock()
	if trafficLog.store != nil && trafficLog.path == path {
		return trafficLog.store, nil
	}
	if trafficLog.store != nil {
		trafficLog.store.Close()
		trafficLog.store = nil
	}
	store, err := trafficlog.Open(context.Background(), path, time.Local)
	if err != nil {
		return nil, err
	}
	trafficLog.store, trafficLog.path = store, path
	return store, nil
}

func accessLogPath() (string, bool) {
	path, err := xray.GetAccessLogPath()
	if err != nil || path == "" || path == "none" {
		return "", false
	}
	return path, true
}

// Collect ingests new access-log lines. It must run before anything truncates
// the access log, or the lines written since the last tick are lost.
func (TrafficLogService) Collect(ctx context.Context) error {
	path, ok := accessLogPath()
	if !ok {
		return nil
	}
	store, err := trafficLogStore()
	if err != nil {
		return err
	}
	_, err = store.Collect(ctx, path)
	return err
}

func (TrafficLogService) Prune(ctx context.Context, now time.Time) error {
	store, err := trafficLogStore()
	if err != nil {
		return err
	}
	return store.Prune(ctx, now)
}

func (TrafficLogService) Status(ctx context.Context) (TrafficLogStatus, error) {
	path, enabled := accessLogPath()
	st := TrafficLogStatus{
		AccessLogEnabled: enabled,
		AccessLogPath:    path,
		RetentionDays:    int(trafficlog.Retention / (24 * time.Hour)),
		HistoryDays:      int(trafficlog.HistoryRetention / (24 * time.Hour)),
	}

	store, err := trafficLogStore()
	if err != nil {
		return st, err
	}
	stats, err := store.Stats(ctx)
	if err != nil {
		return st, err
	}
	st.Connections, st.Oldest, st.Newest, st.SizeBytes = stats.Connections, stats.Oldest, stats.Newest, stats.SizeBytes
	reg, err := store.RegistryStatus(ctx)
	st.RegistryDomains, st.RegistryIPs, st.RegistryUpdated = reg.Domains, reg.IPs, reg.UpdatedAt
	return st, err
}

func (TrafficLogService) Summary(ctx context.Context, f trafficlog.TrafficFilter) (trafficlog.TrafficSummary, error) {
	store, err := trafficLogStore()
	if err != nil {
		return trafficlog.TrafficSummary{}, err
	}
	return store.Summary(ctx, f, time.Now())
}

func (TrafficLogService) Connections(ctx context.Context, req TrafficLogPageRequest) (trafficlog.TrafficConnectionPage, error) {
	store, err := trafficLogStore()
	if err != nil {
		return trafficlog.TrafficConnectionPage{}, err
	}
	return store.Query(ctx, req.TrafficFilter, req.Page, req.PageSize)
}

func (TrafficLogService) Export(ctx context.Context, w io.Writer, f trafficlog.TrafficFilter) error {
	store, err := trafficLogStore()
	if err != nil {
		return err
	}
	return store.Export(ctx, w, f)
}

func (TrafficLogService) Clients(ctx context.Context) ([]string, error) {
	store, err := trafficLogStore()
	if err != nil {
		return nil, err
	}
	return store.Clients(ctx)
}

func (TrafficLogService) Blocklist() ([]string, error) {
	store, err := trafficLogStore()
	if err != nil {
		return nil, err
	}
	return store.Blocklist(), nil
}

func (TrafficLogService) SetBlocklist(ctx context.Context, patterns []string) ([]string, error) {
	store, err := trafficLogStore()
	if err != nil {
		return nil, err
	}
	return store.SetBlocklist(ctx, patterns)
}

func (TrafficLogService) Servers(ctx context.Context) ([]trafficlog.TrafficServer, error) {
	store, err := trafficLogStore()
	if err != nil {
		return nil, err
	}
	return store.Servers(ctx)
}

func (TrafficLogService) Pull(ctx context.Context, after int64, limit int) (trafficlog.TrafficPullPage, error) {
	store, err := trafficLogStore()
	if err != nil {
		return trafficlog.TrafficPullPage{}, err
	}
	return store.Pull(ctx, after, limit)
}

// trafficPullFunc reads one page of a node's own connections.
type trafficPullFunc func(ctx context.Context, after int64, limit int) (*trafficlog.TrafficPullPage, error)

const (
	trafficPullPageSize   = 5000
	trafficPullMaxBatches = 20
)

// PullNode copies a node's new connections into this panel's store, page by
// page, until the node has nothing newer or one tick's batch budget is spent.
func (TrafficLogService) PullNode(ctx context.Context, key, name string, fetch trafficPullFunc) (int, error) {
	store, err := trafficLogStore()
	if err != nil {
		return 0, err
	}
	total := 0
	for range trafficPullMaxBatches {
		cur, err := store.PullCursor(ctx, key)
		if err != nil {
			return total, err
		}
		page, err := fetch(ctx, cur.After, trafficPullPageSize)
		if err != nil {
			return total, err
		}
		n, err := store.IngestRemote(ctx, key, name, cur, *page)
		if err != nil {
			return total, err
		}
		total += n
		if len(page.Items) < trafficPullPageSize {
			break
		}
	}
	return total, nil
}

// TrafficServerKeys maps each node id to the key its connections and sessions
// are stored under: the attribution GUID online lists are keyed by, so a
// node's traffic and its online time land on the same server row.
func TrafficServerKeys(nodes []*model.Node, selfGuid string) map[int]string {
	ambiguous := ambiguousNodeGuids(nodes, selfGuid)
	keys := make(map[int]string, len(nodes))
	for _, n := range nodes {
		keys[n.Id] = "node:" + effectiveNodeGuid(n, ambiguous)
	}
	return keys
}

func onlineSnapshot(online map[string][]string, selfGuid string, nodes []*model.Node, keys map[int]string) trafficlog.OnlineSnapshot {
	names := make(map[string]string, len(nodes))
	for _, n := range nodes {
		names[keys[n.Id]] = n.Name
	}
	snap := trafficlog.OnlineSnapshot{}
	for guid, emails := range online {
		if len(emails) == 0 {
			continue
		}
		if guid == selfGuid {
			snap[trafficlog.LocalServer] = trafficlog.OnlineServer{Emails: emails}
			continue
		}
		key := "node:" + guid
		name, ok := names[key]
		if !ok {
			name = guid
		}
		snap[key] = trafficlog.OnlineServer{Name: name, Emails: emails}
	}
	return snap
}

// RecordOnline samples who is online on every server into sessions.
func (TrafficLogService) RecordOnline(ctx context.Context, now time.Time) error {
	nodes, err := (&NodeService{}).GetAll()
	if err != nil {
		return err
	}
	inbounds := &InboundService{}
	self := inbounds.panelGuid()
	snap := onlineSnapshot(inbounds.GetOnlineClientsByGuid(), self, nodes, TrafficServerKeys(nodes, self))
	store, err := trafficLogStore()
	if err != nil {
		return err
	}
	return store.TouchSessions(ctx, now, snap)
}

func (TrafficLogService) Sessions(ctx context.Context, req TrafficLogPageRequest) (trafficlog.TrafficSessionPage, error) {
	store, err := trafficLogStore()
	if err != nil {
		return trafficlog.TrafficSessionPage{}, err
	}
	return store.Sessions(ctx, req.TrafficFilter, time.Now(), req.Page, req.PageSize)
}

func (TrafficLogService) Presence(ctx context.Context, f trafficlog.TrafficFilter) ([]trafficlog.TrafficPresence, error) {
	store, err := trafficLogStore()
	if err != nil {
		return nil, err
	}
	return store.Presence(ctx, f, time.Now())
}

func (TrafficLogService) PresenceStats(ctx context.Context, f trafficlog.TrafficFilter) (trafficlog.TrafficPresenceStats, error) {
	store, err := trafficLogStore()
	if err != nil {
		return trafficlog.TrafficPresenceStats{}, err
	}
	return store.PresenceStats(ctx, f, time.Now())
}

// CloseTrafficLog closes the journal so a panel exec leaves it consistent.
func CloseTrafficLog() {
	trafficLog.mu.Lock()
	defer trafficLog.mu.Unlock()
	if trafficLog.store != nil {
		_ = trafficLog.store.Close()
		trafficLog.store = nil
	}
}
