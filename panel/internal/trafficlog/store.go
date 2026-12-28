package trafficlog

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// Retention is how long a connection stays in the store.
const Retention = 7 * 24 * time.Hour

// HistoryRetention keeps the hourly rollup and server stays for long-range
// trends; they cost a few bytes per client-site-hour, not per connection.
const HistoryRetention = 180 * 24 * time.Hour

// maxCollectBytes bounds one pass so a huge backlog is ingested over several
// ticks instead of holding the write lock for minutes.
const maxCollectBytes = 32 << 20

const schema = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS clients (id INTEGER PRIMARY KEY, email TEXT NOT NULL UNIQUE);
CREATE TABLE IF NOT EXISTS hosts (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, flagged INTEGER NOT NULL DEFAULT 0,
	registry INTEGER NOT NULL DEFAULT 0, category TEXT NOT NULL DEFAULT '', owner TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE);
CREATE TABLE IF NOT EXISTS conns (
	ts INTEGER NOT NULL,
	client_id INTEGER NOT NULL,
	host_id INTEGER NOT NULL,
	port INTEGER NOT NULL,
	network INTEGER NOT NULL,
	source TEXT NOT NULL,
	inbound_id INTEGER NOT NULL,
	outbound_id INTEGER NOT NULL,
	server_id INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS conns_ts ON conns (ts);
CREATE INDEX IF NOT EXISTS conns_server_ts ON conns (server_id, ts);
CREATE INDEX IF NOT EXISTS conns_client_ts ON conns (client_id, ts);
CREATE INDEX IF NOT EXISTS conns_host_ts ON conns (host_id, ts);
CREATE INDEX IF NOT EXISTS hosts_flagged ON hosts (flagged) WHERE flagged = 1;
CREATE TABLE IF NOT EXISTS hourly (
	hour INTEGER NOT NULL,
	server_id INTEGER NOT NULL,
	client_id INTEGER NOT NULL,
	host_id INTEGER NOT NULL,
	n INTEGER NOT NULL,
	PRIMARY KEY (hour, server_id, client_id, host_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS hourly_host ON hourly (host_id);
CREATE INDEX IF NOT EXISTS hourly_client ON hourly (client_id);
CREATE TABLE IF NOT EXISTS blocklist (pattern TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS servers (id INTEGER PRIMARY KEY, key TEXT NOT NULL UNIQUE, name TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS registry_domains (name TEXT PRIMARY KEY) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS registry_ips (ip TEXT PRIMARY KEY) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS registry_nets (cidr TEXT PRIMARY KEY) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS reach (ts INTEGER NOT NULL, server_id INTEGER NOT NULL, port INTEGER NOT NULL,
	source TEXT NOT NULL, location TEXT NOT NULL, network TEXT NOT NULL, control INTEGER NOT NULL, ok INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS reach_ts ON reach(ts);
CREATE TABLE IF NOT EXISTS sessions (
	server_id INTEGER NOT NULL,
	client_id INTEGER NOT NULL,
	start INTEGER NOT NULL,
	end INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS sessions_open ON sessions (server_id, client_id, end);
CREATE INDEX IF NOT EXISTS sessions_start ON sessions (start);
CREATE INDEX IF NOT EXISTS sessions_end ON sessions (end);
CREATE INDEX IF NOT EXISTS sessions_client ON sessions (client_id);
`

// liftSingleServer adds the server dimension to a store written before nodes
// were collected. Existing rows are this panel's own: server 0.
const liftSingleServer = `
ALTER TABLE conns ADD COLUMN server_id INTEGER NOT NULL DEFAULT 0;
DROP INDEX IF EXISTS hourly_host;
DROP INDEX IF EXISTS hourly_client;
ALTER TABLE hourly RENAME TO hourly_single;
`

// LocalServer is the filter key for connections made through this panel's
// own Xray; node rows are keyed by their node identity.
const LocalServer = "local"

// Store is the week-long connection log. It is safe for concurrent use.
type Store struct {
	db   *sql.DB
	loc  *time.Location
	path string

	mu           sync.Mutex
	clientIDs    map[string]int64
	hostIDs      map[string]int64
	tagIDs       map[string]int64
	blocklist    []string
	registryNets []*net.IPNet
	categorizer  *Categorizer
}

func Open(ctx context.Context, path string, loc *time.Location) (*Store, error) {
	db, err := sql.Open("sqlite3", "file:"+path+"?_journal_mode=WAL&_busy_timeout=10000&_synchronous=NORMAL")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, loc: loc, path: path}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("traffic log schema: %w", err)
	}
	s.resetCaches()
	if s.blocklist, err = s.loadBlocklist(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if s.registryNets, err = loadRegistryNets(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate(ctx context.Context) error {
	var legacy int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'conns'
		AND NOT EXISTS (SELECT 1 FROM pragma_table_info('conns') WHERE name = 'server_id')`).Scan(&legacy)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if legacy == 1 {
		if _, err := tx.ExecContext(ctx, liftSingleServer); err != nil {
			return err
		}
	}
	if err := addHostColumn(ctx, tx, "category", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := addHostColumn(ctx, tx, "owner", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := addHostColumn(ctx, tx, "registry", `INTEGER NOT NULL DEFAULT 0`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	if legacy == 1 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO hourly (hour, server_id, client_id, host_id, n)
			SELECT hour, 0, client_id, host_id, n FROM hourly_single; DROP TABLE hourly_single;`); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES ('epoch', lower(hex(randomblob(16))))
		ON CONFLICT (key) DO NOTHING`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) resetCaches() {
	s.clientIDs = map[string]int64{}
	s.hostIDs = map[string]int64{}
	s.tagIDs = map[string]int64{}
}

// Collect ingests the access-log lines written since the previous call and
// returns how many connections it stored.
func (s *Store) Collect(ctx context.Context, logPath string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	f, err := os.Open(logPath)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}

	offset, err := s.metaInt(ctx, "offset")
	if err != nil {
		return 0, err
	}
	savedHead, err := s.meta(ctx, "head")
	if err != nil {
		return 0, err
	}
	head, err := firstLine(f)
	if err != nil {
		return 0, err
	}
	if fi.Size() < offset || head != savedHead {
		offset = 0
	}
	if fi.Size() == offset {
		return 0, nil
	}

	buf := make([]byte, min(fi.Size()-offset, maxCollectBytes))
	n, err := f.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	buf = buf[:n]
	end := bytes.LastIndexByte(buf, '\n')
	if end < 0 {
		return 0, nil
	}
	buf = buf[:end+1]

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	w, err := s.newWriter(ctx, tx)
	if err != nil {
		return 0, err
	}

	stored := 0
	for line := range bytes.Lines(buf) {
		c, ok := ParseLine(string(bytes.TrimRight(line, "\r\n")), s.loc)
		if !ok {
			continue
		}
		if err := w.insert(ctx, 0, c); err != nil {
			s.resetCaches()
			return 0, err
		}
		stored++
	}
	if err := s.setMeta(ctx, tx, "offset", strconv.FormatInt(offset+int64(len(buf)), 10)); err != nil {
		return 0, err
	}
	if err := s.setMeta(ctx, tx, "head", head); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		s.resetCaches()
		return 0, err
	}
	return stored, nil
}

// writer inserts connections and keeps the hourly rollup in step. Its
// statements belong to tx and close with it.
type writer struct {
	s           *Store
	tx          *sql.Tx
	conns, roll *sql.Stmt
}

func (s *Store) newWriter(ctx context.Context, tx *sql.Tx) (*writer, error) {
	conns, err := tx.PrepareContext(ctx, `INSERT INTO conns (ts, client_id, host_id, port, network, source, inbound_id, outbound_id, server_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return nil, err
	}
	roll, err := tx.PrepareContext(ctx, `INSERT INTO hourly (hour, server_id, client_id, host_id, n) VALUES (?, ?, ?, ?, 1)
		ON CONFLICT (hour, server_id, client_id, host_id) DO UPDATE SET n = n + 1`)
	if err != nil {
		return nil, err
	}
	return &writer{s: s, tx: tx, conns: conns, roll: roll}, nil
}

func (w *writer) insert(ctx context.Context, serverID int64, c Conn) error {
	s, tx := w.s, w.tx
	clientID, err := s.dictID(ctx, tx, s.clientIDs, "clients", "email", c.Email, nil)
	if err != nil {
		return err
	}
	hostID, err := s.dictID(ctx, tx, s.hostIDs, "hosts", "name", c.Host, func(id int64) error {
		listed, err := inRegistry(ctx, tx, s.registryNets, c.Host)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE hosts SET flagged = ?, registry = ?, category = ?, owner = ? WHERE id = ?`,
			matchesAny(c.Host, s.blocklist), listed, s.categorizer.Category(c.Host), s.categorizer.Owner(c.Host), id)
		return err
	})
	if err != nil {
		return err
	}
	inID, err := s.dictID(ctx, tx, s.tagIDs, "tags", "name", c.Inbound, nil)
	if err != nil {
		return err
	}
	outID, err := s.dictID(ctx, tx, s.tagIDs, "tags", "name", c.Outbound, nil)
	if err != nil {
		return err
	}
	if _, err = w.conns.ExecContext(ctx, c.TS, clientID, hostID, c.Port, c.Network, c.Source, inID, outID, serverID); err != nil {
		return err
	}
	_, err = w.roll.ExecContext(ctx, c.TS/3600*3600, serverID, clientID, hostID)
	return err
}

// dictID returns the id of value in a dictionary table, inserting it when new;
// onInsert runs only for a row this call created.
func (s *Store) dictID(ctx context.Context, tx *sql.Tx, cache map[string]int64, table, column, value string, onInsert func(int64) error) (int64, error) {
	if id, ok := cache[value]; ok {
		return id, nil
	}
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM `+table+` WHERE `+column+` = ?`, value).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		res, err := tx.ExecContext(ctx, `INSERT INTO `+table+` (`+column+`) VALUES (?)`, value)
		if err != nil {
			return 0, err
		}
		if id, err = res.LastInsertId(); err != nil {
			return 0, err
		}
		if onInsert != nil {
			if err := onInsert(id); err != nil {
				return 0, err
			}
		}
	} else if err != nil {
		return 0, err
	}
	cache[value] = id
	return id, nil
}

// Prune removes connections older than Retention, rollup rows and stays older
// than HistoryRetention, and the clients and hosts nothing refers to any more.
func (s *Store) Prune(ctx context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := now.Add(-Retention).Unix()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM conns WHERE ts < ?`, cutoff); err != nil {
		return err
	}
	history := now.Add(-HistoryRetention).Unix()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM hourly WHERE hour < ?`, history/3600*3600); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM reach WHERE ts < ?`, history); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE end < ?`, history); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM hosts WHERE NOT EXISTS (SELECT 1 FROM conns WHERE conns.host_id = hosts.id)
		AND NOT EXISTS (SELECT 1 FROM hourly WHERE hourly.host_id = hosts.id)`); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM clients WHERE NOT EXISTS (SELECT 1 FROM conns WHERE conns.client_id = clients.id)
		AND NOT EXISTS (SELECT 1 FROM hourly WHERE hourly.client_id = clients.id)
		AND NOT EXISTS (SELECT 1 FROM sessions WHERE sessions.client_id = clients.id)`); err != nil {
		return err
	}
	s.resetCaches()
	return nil
}

// firstLine identifies the log file: its first entry carries a microsecond
// timestamp, so a truncated or replaced file starts with a different line.
func firstLine(f *os.File) (string, error) {
	buf := make([]byte, 4096)
	n, err := f.ReadAt(buf, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	line, _, ok := bytes.Cut(buf[:n], []byte{'\n'})
	if !ok {
		return "", nil
	}
	return string(line), nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func (s *Store) meta(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) metaInt(ctx context.Context, key string) (int64, error) {
	v, err := s.meta(ctx, key)
	if err != nil || v == "" {
		return 0, err
	}
	return strconv.ParseInt(v, 10, 64)
}

func (s *Store) setMeta(ctx context.Context, e execer, key, value string) error {
	_, err := e.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// addHostColumn adds a column to a hosts table created before it existed.
func addHostColumn(ctx context.Context, tx *sql.Tx, name, decl string) error {
	var missing int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'hosts'
		AND NOT EXISTS (SELECT 1 FROM pragma_table_info('hosts') WHERE name = ?)`, name).Scan(&missing); err != nil {
		return err
	}
	if missing == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `ALTER TABLE hosts ADD COLUMN `+name+` `+decl)
	return err
}
