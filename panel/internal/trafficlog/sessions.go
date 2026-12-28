package trafficlog

import (
	"context"
	"math"
	"time"
)

// SessionGrace is how long a client may drop out of a server's online list
// before its session there ends; it spans a missed sampling tick or two.
const SessionGrace = 90 * time.Second

const maxPresenceRows = 500

// OnlineServer is who is online on one server at a sampling instant.
type OnlineServer struct {
	Name   string
	Emails []string
}

// OnlineSnapshot maps a server key (LocalServer or a node key) to its online clients.
type OnlineSnapshot map[string]OnlineServer

type TrafficSession struct {
	Server  string `json:"server" example:"Germany"`
	Email   string `json:"email" example:"alice"`
	Start   int64  `json:"start" example:"1735729200"`
	End     int64  `json:"end" example:"1735732800"`
	Seconds int64  `json:"seconds" example:"3600"`
	Active  bool   `json:"active" example:"true"`
}

type TrafficSessionPage struct {
	Items []TrafficSession `json:"items"`
	Total int64            `json:"total" example:"84"`
}

// TrafficPresence is how long one client was connected to one server.
type TrafficPresence struct {
	Email    string `json:"email" example:"alice"`
	Server   string `json:"server" example:"node:6b1d2f3e"`
	Name     string `json:"name" example:"Germany"`
	Seconds  int64  `json:"seconds" example:"12600"`
	Sessions int64  `json:"sessions" example:"4"`
	LastSeen int64  `json:"lastSeen" example:"1735732800"`
}

// TouchSessions records one sampling of the online lists: a client still
// online extends its open session, one newly online starts a new session.
func (s *Store) TouchSessions(ctx context.Context, now time.Time, snap OnlineSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	at, openSince := now.Unix(), now.Add(-SessionGrace).Unix()
	for key, sv := range snap {
		var serverID int64
		if key != LocalServer {
			if serverID, err = upsertServer(ctx, tx, key, sv.Name); err != nil {
				return err
			}
		}
		for _, email := range sv.Emails {
			clientID, err := s.dictID(ctx, tx, s.clientIDs, "clients", "email", email, nil)
			if err != nil {
				s.resetCaches()
				return err
			}
			res, err := tx.ExecContext(ctx, `UPDATE sessions SET end = ? WHERE rowid = (
				SELECT rowid FROM sessions WHERE server_id = ? AND client_id = ? AND end >= ? ORDER BY end DESC LIMIT 1)`,
				at, serverID, clientID, openSince)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO sessions (server_id, client_id, start, end) VALUES (?, ?, ?, ?)`,
				serverID, clientID, at, at); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		s.resetCaches()
		return err
	}
	return nil
}

// sessionWhere keeps sessions overlapping the range; host filters do not
// apply, a session is a stay on a server, not a visit to a site.
func (f TrafficFilter) sessionWhere() (string, []any) {
	var conds []string
	var args []any
	if f.From > 0 {
		conds, args = append(conds, "sessions.end >= ?"), append(args, f.From)
	}
	if f.To > 0 {
		conds, args = append(conds, "sessions.start < ?"), append(args, f.To)
	}
	if f.Email != "" {
		conds, args = append(conds, "sessions.client_id = (SELECT id FROM clients WHERE email = ?)"), append(args, f.Email)
	}
	switch f.Server {
	case "":
	case LocalServer:
		conds = append(conds, "sessions.server_id = 0")
	default:
		conds, args = append(conds, "sessions.server_id = (SELECT id FROM servers WHERE key = ?)"), append(args, f.Server)
	}
	return joinWhere(conds), args
}

const sessionsJoined = ` FROM sessions JOIN clients ON clients.id = sessions.client_id
	LEFT JOIN servers ON servers.id = sessions.server_id`

// Sessions returns one page of server stays, latest first.
func (s *Store) Sessions(ctx context.Context, f TrafficFilter, now time.Time, page, size int) (TrafficSessionPage, error) {
	page, size = max(page, 1), min(max(size, 1), 1000)
	where, args := f.sessionWhere()
	out := TrafficSessionPage{Items: []TrafficSession{}}
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM sessions`+where, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT coalesce(servers.name, ''), clients.email, sessions.start, sessions.end`+
		sessionsJoined+where+` ORDER BY sessions.start DESC, clients.email, sessions.server_id LIMIT ? OFFSET ?`,
		append(args, size, (page-1)*size)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	openSince := now.Add(-SessionGrace).Unix()
	for rows.Next() {
		var it TrafficSession
		if err := rows.Scan(&it.Server, &it.Email, &it.Start, &it.End); err != nil {
			return out, err
		}
		it.Seconds, it.Active = it.End-it.Start, it.End >= openSince
		out.Items = append(out.Items, it)
	}
	return out, rows.Err()
}

// Presence totals each client's time on each server, clipped to the range.
func (s *Store) Presence(ctx context.Context, f TrafficFilter, now time.Time) ([]TrafficPresence, error) {
	where, args := f.sessionWhere()
	from, to := f.From, f.To
	if to <= 0 {
		to = math.MaxInt64
	}
	rows, err := s.db.QueryContext(ctx, `SELECT clients.email, sessions.server_id, coalesce(servers.key, ''), coalesce(servers.name, ''),
		sum(max(min(sessions.end, ?) - max(sessions.start, ?), 0)) AS secs, count(*), max(sessions.end)`+
		sessionsJoined+where+` GROUP BY sessions.server_id, sessions.client_id ORDER BY secs DESC, clients.email LIMIT ?`,
		append(append([]any{to, from}, args...), maxPresenceRows)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TrafficPresence{}
	for rows.Next() {
		var p TrafficPresence
		var serverID int64
		if err := rows.Scan(&p.Email, &serverID, &p.Server, &p.Name, &p.Seconds, &p.Sessions, &p.LastSeen); err != nil {
			return nil, err
		}
		if serverID == 0 {
			p.Server = LocalServer
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
