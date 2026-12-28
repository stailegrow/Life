package trafficlog

import (
	"cmp"
	"context"
	"slices"
	"time"
)

const (
	maxStatsSessions = 50000
	maxHistoryLanes  = 40
)

type TrafficServerStat struct {
	Server         string `json:"server" example:"node:6b1d2f3e"`
	Name           string `json:"name" example:"Germany"`
	OnlineNow      int64  `json:"onlineNow" example:"3"`
	Clients        int64  `json:"clients" example:"7"`
	Sessions       int64  `json:"sessions" example:"21"`
	Seconds        int64  `json:"seconds" example:"86400"`
	LongestSeconds int64  `json:"longestSeconds" example:"14400"`
}

// TrafficOnlinePoint holds, per server in TrafficPresenceStats.Servers order,
// how many clients were connected at some moment of the bucket starting at T.
type TrafficOnlinePoint struct {
	T      int64   `json:"t" example:"1735732800"`
	Online []int64 `json:"online"`
}

type TrafficHistorySpan struct {
	Server string `json:"server" example:"local"`
	Start  int64  `json:"start" example:"1735729200"`
	End    int64  `json:"end" example:"1735732800"`
	Active bool   `json:"active" example:"false"`
}

// TrafficHistoryLane is one client's stays on servers within the range.
type TrafficHistoryLane struct {
	Email   string               `json:"email" example:"alice"`
	Seconds int64                `json:"seconds" example:"7200"`
	Spans   []TrafficHistorySpan `json:"spans"`
}

type TrafficPresenceStats struct {
	OnlineNow      int64                `json:"onlineNow" example:"5"`
	Clients        int64                `json:"clients" example:"12"`
	Sessions       int64                `json:"sessions" example:"64"`
	Seconds        int64                `json:"seconds" example:"259200"`
	LongestSeconds int64                `json:"longestSeconds" example:"28800"`
	BucketSeconds  int64                `json:"bucketSeconds" example:"3600"`
	Servers        []TrafficServerStat  `json:"servers"`
	Timeline       []TrafficOnlinePoint `json:"timeline"`
	Lanes          []TrafficHistoryLane `json:"lanes"`
}

type statSession struct {
	server, name, email string
	start, end          int64
	active              bool
}

func (s *Store) statSessions(ctx context.Context, f TrafficFilter, openSince int64) ([]statSession, error) {
	where, args := f.sessionWhere()
	rows, err := s.db.QueryContext(ctx, `SELECT sessions.server_id, coalesce(servers.key, ''), coalesce(servers.name, ''),
		clients.email, sessions.start, sessions.end`+sessionsJoined+where+` ORDER BY sessions.start LIMIT ?`,
		append(args, maxStatsSessions)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []statSession
	for rows.Next() {
		var id int64
		var it statSession
		if err := rows.Scan(&id, &it.server, &it.name, &it.email, &it.start, &it.end); err != nil {
			return nil, err
		}
		if id == 0 {
			it.server = LocalServer
		}
		it.active = it.end >= openSince
		it.start, it.end = max(it.start, f.From), min(it.end, f.To)
		if it.end >= it.start {
			out = append(out, it)
		}
	}
	return out, rows.Err()
}

// PresenceStats turns server stays into the servers-and-sessions dashboard:
// totals, per-server figures, online clients over time and per-client history.
func (s *Store) PresenceStats(ctx context.Context, f TrafficFilter, now time.Time) (TrafficPresenceStats, error) {
	if f.To <= 0 {
		f.To = now.Unix() + 1
	}
	if f.From <= 0 {
		f.From = now.Add(-Retention).Unix()
	}
	out := TrafficPresenceStats{
		BucketSeconds: bucketFor(f.To - f.From),
		Servers:       []TrafficServerStat{},
		Timeline:      []TrafficOnlinePoint{},
		Lanes:         []TrafficHistoryLane{},
	}
	list, err := s.statSessions(ctx, f, now.Add(-SessionGrace).Unix())
	if err != nil {
		return out, err
	}

	serverIdx := map[string]int{}
	serverClients := map[string]map[string]bool{}
	clients, onlineNow := map[string]bool{}, map[string]bool{}
	lanes := map[string]*TrafficHistoryLane{}
	for _, it := range list {
		i, ok := serverIdx[it.server]
		if !ok {
			i = len(out.Servers)
			serverIdx[it.server] = i
			out.Servers = append(out.Servers, TrafficServerStat{Server: it.server, Name: it.name})
			serverClients[it.server] = map[string]bool{}
		}
		secs := it.end - it.start
		sv := &out.Servers[i]
		sv.Sessions++
		sv.Seconds += secs
		sv.LongestSeconds = max(sv.LongestSeconds, secs)
		if it.active {
			sv.OnlineNow++
		}
		serverClients[it.server][it.email] = true
		clients[it.email] = true
		if it.active {
			onlineNow[it.email] = true
		}
		out.Sessions++
		out.Seconds += secs
		out.LongestSeconds = max(out.LongestSeconds, secs)
		lane := lanes[it.email]
		if lane == nil {
			lane = &TrafficHistoryLane{Email: it.email}
			lanes[it.email] = lane
		}
		lane.Seconds += secs
		lane.Spans = append(lane.Spans, TrafficHistorySpan{Server: it.server, Start: it.start, End: it.end, Active: it.active})
	}
	out.OnlineNow, out.Clients = int64(len(onlineNow)), int64(len(clients))
	for i := range out.Servers {
		out.Servers[i].Clients = int64(len(serverClients[out.Servers[i].Server]))
	}
	// This panel has no name, so it sorts ahead of the named nodes.
	slices.SortFunc(out.Servers, func(a, b TrafficServerStat) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Server, b.Server))
	})
	for i, sv := range out.Servers {
		serverIdx[sv.Server] = i
	}

	out.Timeline = onlineTimeline(list, serverIdx, len(out.Servers), f.From, f.To, out.BucketSeconds)
	for _, l := range lanes {
		out.Lanes = append(out.Lanes, *l)
	}
	slices.SortFunc(out.Lanes, func(a, b TrafficHistoryLane) int {
		return cmp.Or(cmp.Compare(b.Seconds, a.Seconds), cmp.Compare(a.Email, b.Email))
	})
	if len(out.Lanes) > maxHistoryLanes {
		out.Lanes = out.Lanes[:maxHistoryLanes]
	}
	return out, nil
}

// onlineTimeline counts distinct clients per server whose stay overlaps each bucket.
func onlineTimeline(list []statSession, serverIdx map[string]int, servers int, from, to, bucket int64) []TrafficOnlinePoint {
	first := (from / bucket) * bucket
	n := int((to - first + bucket - 1) / bucket)
	seen := make([]map[string]bool, n*servers)
	points := make([]TrafficOnlinePoint, n)
	for i := range points {
		points[i] = TrafficOnlinePoint{T: first + int64(i)*bucket, Online: make([]int64, servers)}
	}
	for _, it := range list {
		si := serverIdx[it.server]
		firstB := int((it.start - first) / bucket)
		for b := firstB; b < n; b++ {
			if b > firstB && first+int64(b)*bucket >= it.end {
				break
			}
			key := b*servers + si
			if seen[key] == nil {
				seen[key] = map[string]bool{}
			}
			if !seen[key][it.email] {
				seen[key][it.email] = true
				points[b].Online[si]++
			}
		}
	}
	return points
}
