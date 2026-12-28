package trafficlog

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
)

// TrafficPullRow is one of a node's own connections as the master pulls it.
type TrafficPullRow struct {
	ID       int64  `json:"id" example:"1042"`
	TS       int64  `json:"ts" example:"1735732800"`
	Email    string `json:"email" example:"alice"`
	Host     string `json:"host" example:"www.youtube.com"`
	Port     int    `json:"port" example:"443"`
	Network  int    `json:"network" example:"0"`
	Source   string `json:"source" example:"203.0.113.9"`
	Inbound  string `json:"inbound" example:"in-443-tcp"`
	Outbound string `json:"outbound" example:"direct"`
}

// TrafficPullPage carries the store epoch: a node whose store was recreated
// restarts its row ids, and the new epoch tells the master to start over.
type TrafficPullPage struct {
	Epoch string           `json:"epoch" example:"5f0c1e9a2b7d4c3e8a6b1d2f3e4c5b6a"`
	Next  int64            `json:"next" example:"1042"`
	Items []TrafficPullRow `json:"items"`
}

type TrafficServer struct {
	Key  string `json:"key" example:"node:6b1d2f3e"`
	Name string `json:"name" example:"Germany"`
}

// PullCursor is how far the master has read a node's log.
type PullCursor struct {
	Epoch string
	After int64
}

const maxPullRows = 5000

// Pull returns this panel's own connections after the given row id, oldest
// first. Rows pulled from nodes are left out so no hop counts them twice.
func (s *Store) Pull(ctx context.Context, after int64, limit int) (TrafficPullPage, error) {
	page := TrafficPullPage{Next: after, Items: []TrafficPullRow{}}
	epoch, err := s.meta(ctx, "epoch")
	if err != nil {
		return page, err
	}
	page.Epoch = epoch
	rows, err := s.db.QueryContext(ctx, `SELECT conns.rowid, conns.ts, clients.email, hosts.name, conns.port, conns.network, conns.source,
		(SELECT name FROM tags WHERE id = conns.inbound_id), (SELECT name FROM tags WHERE id = conns.outbound_id)
		FROM conns JOIN clients ON clients.id = conns.client_id JOIN hosts ON hosts.id = conns.host_id
		WHERE conns.server_id = 0 AND conns.rowid > ? ORDER BY conns.rowid LIMIT ?`, after, min(max(limit, 1), maxPullRows))
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var r TrafficPullRow
		if err := rows.Scan(&r.ID, &r.TS, &r.Email, &r.Host, &r.Port, &r.Network, &r.Source, &r.Inbound, &r.Outbound); err != nil {
			return page, err
		}
		page.Items = append(page.Items, r)
		page.Next = r.ID
	}
	return page, rows.Err()
}

func (s *Store) PullCursor(ctx context.Context, key string) (PullCursor, error) {
	v, err := s.meta(ctx, "pull:"+key)
	if err != nil || v == "" {
		return PullCursor{}, err
	}
	epoch, after, _ := strings.Cut(v, ":")
	n, err := strconv.ParseInt(after, 10, 64)
	return PullCursor{Epoch: epoch, After: n}, err
}

// IngestRemote stores a page pulled from node key with cursor cur. A page from
// a different epoch than a non-zero cursor is discarded and the cursor reset.
func (s *Store) IngestRemote(ctx context.Context, key, name string, cur PullCursor, page TrafficPullPage) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	setCursor := func(c PullCursor) error {
		return s.setMeta(ctx, tx, "pull:"+key, c.Epoch+":"+strconv.FormatInt(c.After, 10))
	}
	if cur.After > 0 && page.Epoch != cur.Epoch {
		if err := setCursor(PullCursor{Epoch: page.Epoch}); err != nil {
			return 0, err
		}
		return 0, tx.Commit()
	}

	serverID, err := upsertServer(ctx, tx, key, name)
	if err != nil {
		return 0, err
	}
	w, err := s.newWriter(ctx, tx)
	if err != nil {
		return 0, err
	}
	for _, r := range page.Items {
		c := Conn{
			TS: r.TS, Email: r.Email, Host: strings.ToLower(r.Host), Port: r.Port, Network: r.Network,
			Source: r.Source, Inbound: r.Inbound, Outbound: r.Outbound,
		}
		if err := w.insert(ctx, serverID, c); err != nil {
			s.resetCaches()
			return 0, err
		}
	}
	if err := setCursor(PullCursor{Epoch: page.Epoch, After: page.Next}); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		s.resetCaches()
		return 0, err
	}
	return len(page.Items), nil
}

func upsertServer(ctx context.Context, tx *sql.Tx, key, name string) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM servers WHERE key = ?`, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		res, err := tx.ExecContext(ctx, `INSERT INTO servers (key, name) VALUES (?, ?)`, key, name)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE servers SET name = ? WHERE id = ? AND name <> ?`, name, id, name)
	return id, err
}

// Servers lists the nodes whose connections the store holds, by name.
func (s *Store) Servers(ctx context.Context) ([]TrafficServer, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, name FROM servers ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TrafficServer{}
	for rows.Next() {
		var sv TrafficServer
		if err := rows.Scan(&sv.Key, &sv.Name); err != nil {
			return nil, err
		}
		out = append(out, sv)
	}
	return out, rows.Err()
}
