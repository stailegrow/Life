package trafficlog

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"time"
)

// Reach statuses of one check run, from the probes inside Russia and the
// control probes outside it.
const (
	ReachOK      = "ok"
	ReachPartial = "partial"
	ReachBlocked = "blocked"
	ReachDown    = "down"
	ReachUnknown = "unknown"
)

const (
	maxReachEvents = 60
	maxReachSpots  = 30
)

type ReachProbe struct {
	Source   string
	Location string
	Network  string
	Control  bool
	OK       bool
}

type TrafficReachPoint struct {
	T       int64 `json:"t" example:"1735732800"`
	Reached int64 `json:"reached" example:"10"`
	Probes  int64 `json:"probes" example:"12"`
}

// TrafficReachEvent is a stretch of consecutive checks with one status.
type TrafficReachEvent struct {
	Status string `json:"status" example:"blocked"`
	From   int64  `json:"from" example:"1735729200"`
	To     int64  `json:"to" example:"1735732800"`
}

type TrafficReachServer struct {
	Server    string              `json:"server" example:"node:6b1d2f3e"`
	Name      string              `json:"name" example:"Germany"`
	Port      int                 `json:"port" example:"443"`
	Status    string              `json:"status" example:"ok"`
	LastCheck int64               `json:"lastCheck" example:"1735732800"`
	Reached   int64               `json:"reached" example:"230"`
	Probes    int64               `json:"probes" example:"240"`
	Points    []TrafficReachPoint `json:"points"`
	Events    []TrafficReachEvent `json:"events"`
}

// TrafficReachSpot is a vantage point in Russia and how often it failed.
type TrafficReachSpot struct {
	Source   string `json:"source" example:"globalping"`
	Location string `json:"location" example:"Kazan"`
	Network  string `json:"network" example:"Rostelecom"`
	Checks   int64  `json:"checks" example:"48"`
	Failures int64  `json:"failures" example:"12"`
}

type TrafficReachReport struct {
	BucketSeconds int64                `json:"bucketSeconds" example:"3600"`
	Servers       []TrafficReachServer `json:"servers"`
	Spots         []TrafficReachSpot   `json:"spots"`
}

// ReachChange is a port's status before and after one check run. Previous
// skips runs that cannot tell a block apart (unknown, or down everywhere).
type ReachChange struct {
	Previous string
	Current  string
}

// Alert is "blocked" when a port just became blocked from Russia,
// "restored" when a blocked one became reachable again, else "".
func (c ReachChange) Alert() string {
	switch {
	case c.Current == ReachBlocked && c.Previous != ReachBlocked:
		return ReachBlocked
	case c.Previous == ReachBlocked && (c.Current == ReachOK || c.Current == ReachPartial):
		return "restored"
	}
	return ""
}

// RecordReach stores one check run of a server's port.
func (s *Store) RecordReach(ctx context.Context, at time.Time, serverKey, name string, port int, probes []ReachProbe) (ReachChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ReachChange{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var serverID int64
	if serverKey != LocalServer {
		if serverID, err = upsertServer(ctx, tx, serverKey, name); err != nil {
			return ReachChange{}, err
		}
	}
	change := ReachChange{Current: runOf(probes).status()}
	if change.Previous, err = lastDecisiveReach(ctx, tx, serverID, port, at.Unix()); err != nil {
		return ReachChange{}, err
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO reach (ts, server_id, port, source, location, network, control, ok)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return ReachChange{}, err
	}
	defer stmt.Close()
	for _, p := range probes {
		if _, err := stmt.ExecContext(ctx, at.Unix(), serverID, port, p.Source, p.Location, p.Network, p.Control, p.OK); err != nil {
			return ReachChange{}, err
		}
	}
	return change, tx.Commit()
}

func runOf(probes []ReachProbe) reachRun {
	var r reachRun
	for _, p := range probes {
		switch {
		case p.Control:
			r.ctl++
			if p.OK {
				r.ctlOK++
			}
		default:
			r.ru++
			if p.OK {
				r.ruOK++
			}
		}
	}
	return r
}

func lastDecisiveReach(ctx context.Context, tx *sql.Tx, serverID int64, port int, before int64) (string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT sum(NOT control), sum(NOT control AND ok), sum(control), sum(control AND ok)
		FROM reach WHERE server_id = ? AND port = ? AND ts <= ? GROUP BY ts ORDER BY ts DESC LIMIT 48`, serverID, port, before)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var r reachRun
		if err := rows.Scan(&r.ru, &r.ruOK, &r.ctl, &r.ctlOK); err != nil {
			return "", err
		}
		if st := r.status(); st != ReachUnknown && st != ReachDown {
			return st, nil
		}
	}
	return "", rows.Err()
}

type reachRun struct {
	ts, server int64
	key, name  string
	port       int
	ru, ruOK   int64
	ctl, ctlOK int64
}

func (r reachRun) status() string {
	switch {
	case r.ru == 0:
		return ReachUnknown
	case r.ruOK == r.ru:
		return ReachOK
	case r.ruOK > 0:
		return ReachPartial
	case r.ctlOK > 0:
		return ReachBlocked
	default:
		return ReachDown
	}
}

func (f TrafficFilter) reachWhere() (string, []any) {
	var conds []string
	var args []any
	if f.From > 0 {
		conds, args = append(conds, "reach.ts >= ?"), append(args, f.From)
	}
	if f.To > 0 {
		conds, args = append(conds, "reach.ts < ?"), append(args, f.To)
	}
	switch f.Server {
	case "":
	case LocalServer:
		conds = append(conds, "reach.server_id = 0")
	default:
		conds, args = append(conds, "reach.server_id = (SELECT id FROM servers WHERE key = ?)"), append(args, f.Server)
	}
	return joinWhere(conds), args
}

func (s *Store) reachRuns(ctx context.Context, where string, args []any) ([]reachRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT reach.ts, reach.server_id, coalesce(servers.key, ''), coalesce(servers.name, ''), reach.port,
		sum(NOT reach.control), sum(NOT reach.control AND reach.ok), sum(reach.control), sum(reach.control AND reach.ok)
		FROM reach LEFT JOIN servers ON servers.id = reach.server_id`+where+`
		GROUP BY reach.ts, reach.server_id, reach.port ORDER BY reach.ts`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []reachRun
	for rows.Next() {
		var r reachRun
		if err := rows.Scan(&r.ts, &r.server, &r.key, &r.name, &r.port, &r.ru, &r.ruOK, &r.ctl, &r.ctlOK); err != nil {
			return nil, err
		}
		if r.server == 0 {
			r.key = LocalServer
		}
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

// Reachability charts how reachable each server was from Russia: status of
// the latest check, share of Russian probes that connected per interval,
// stretches of one status, and the vantage points that failed most.
func (s *Store) Reachability(ctx context.Context, f TrafficFilter, now time.Time) (TrafficReachReport, error) {
	if f.To <= 0 {
		f.To = now.Unix() + 1
	}
	if f.From <= 0 {
		f.From = now.Add(-Retention).Unix()
	}
	out := TrafficReachReport{BucketSeconds: bucketFor(f.To - f.From), Servers: []TrafficReachServer{}, Spots: []TrafficReachSpot{}}
	where, args := f.reachWhere()
	runs, err := s.reachRuns(ctx, where, args)
	if err != nil {
		return out, err
	}

	first := (f.From / out.BucketSeconds) * out.BucketSeconds
	n := int((f.To - first + out.BucketSeconds - 1) / out.BucketSeconds)
	byKey := map[string]int{}
	for _, r := range runs {
		i, ok := byKey[r.key]
		if !ok {
			i = len(out.Servers)
			byKey[r.key] = i
			sv := TrafficReachServer{Server: r.key, Name: r.name, Points: make([]TrafficReachPoint, n), Events: []TrafficReachEvent{}}
			for b := range sv.Points {
				sv.Points[b].T = first + int64(b)*out.BucketSeconds
			}
			out.Servers = append(out.Servers, sv)
		}
		sv := &out.Servers[i]
		st := r.status()
		sv.Port, sv.Status, sv.LastCheck = r.port, st, r.ts
		sv.Reached += r.ruOK
		sv.Probes += r.ru
		if b := int((r.ts - first) / out.BucketSeconds); b >= 0 && b < n {
			sv.Points[b].Reached += r.ruOK
			sv.Points[b].Probes += r.ru
		}
		if last := len(sv.Events) - 1; last >= 0 && sv.Events[last].Status == st {
			sv.Events[last].To = r.ts
		} else {
			sv.Events = append(sv.Events, TrafficReachEvent{Status: st, From: r.ts, To: r.ts})
		}
	}
	for i := range out.Servers {
		ev := out.Servers[i].Events
		slices.Reverse(ev)
		if len(ev) > maxReachEvents {
			ev = ev[:maxReachEvents]
		}
		out.Servers[i].Events = ev
	}
	slices.SortFunc(out.Servers, func(a, b TrafficReachServer) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Server, b.Server))
	})

	spots, err := s.db.QueryContext(ctx, `SELECT reach.source, reach.location, reach.network, count(*), sum(NOT reach.ok)
		FROM reach`+where+` AND NOT reach.control GROUP BY 1, 2, 3 HAVING sum(NOT reach.ok) > 0
		ORDER BY 5 * 1.0 / count(*) DESC, 5 DESC, 2 LIMIT ?`, append(args, maxReachSpots)...)
	if err != nil {
		return out, err
	}
	defer spots.Close()
	for spots.Next() {
		var sp TrafficReachSpot
		if err := spots.Scan(&sp.Source, &sp.Location, &sp.Network, &sp.Checks, &sp.Failures); err != nil {
			return out, err
		}
		out.Spots = append(out.Spots, sp)
	}
	return out, spots.Err()
}
