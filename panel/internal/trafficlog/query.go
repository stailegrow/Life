package trafficlog

import (
	"context"
	"database/sql"
	"encoding/csv"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// TrafficFilter narrows the log. Times are unix seconds; zero means unbounded.
type TrafficFilter struct {
	From        int64  `json:"from" example:"1735689600"`
	To          int64  `json:"to" example:"1736294400"`
	Email       string `json:"email" example:"alice"`
	Host        string `json:"host" example:"youtube"`
	FlaggedOnly bool   `json:"flaggedOnly" example:"false"`
	Category    string `json:"category" example:"social"`
	Server      string `json:"server" example:"local"`
}

type TrafficConnection struct {
	ID       int64  `json:"id" example:"48213"`
	TS       int64  `json:"ts" example:"1735732800"`
	Server   string `json:"server" example:"Germany"`
	Email    string `json:"email" example:"alice"`
	Host     string `json:"host" example:"www.youtube.com"`
	Port     int    `json:"port" example:"443"`
	Network  string `json:"network" example:"tcp"`
	Source   string `json:"source" example:"203.0.113.9"`
	Inbound  string `json:"inbound" example:"in-443-tcp"`
	Outbound string `json:"outbound" example:"direct"`
	Flagged  bool   `json:"flagged" example:"false"`
	Registry bool   `json:"registry" example:"false"`
	Category string `json:"category" example:"video"`
	Owner    string `json:"owner" example:""`
}

type TrafficConnectionPage struct {
	Items []TrafficConnection `json:"items"`
	Total int64               `json:"total" example:"1250"`
}

type TrafficHostCount struct {
	Host        string `json:"host" example:"www.youtube.com"`
	Connections int64  `json:"connections" example:"420"`
	Clients     int64  `json:"clients" example:"7"`
	Flagged     bool   `json:"flagged" example:"false"`
	Registry    bool   `json:"registry" example:"true"`
	Category    string `json:"category" example:"social"`
	Owner       string `json:"owner" example:"Telegram Messenger Inc"`
}

type TrafficClientCount struct {
	Email       string `json:"email" example:"alice"`
	Connections int64  `json:"connections" example:"980"`
	Hosts       int64  `json:"hosts" example:"64"`
	Flagged     int64  `json:"flagged" example:"3"`
}

type TrafficServerCount struct {
	Server      string `json:"server" example:"node:6b1d2f3e"`
	Name        string `json:"name" example:"Germany"`
	Connections int64  `json:"connections" example:"5400"`
	Clients     int64  `json:"clients" example:"9"`
	Flagged     int64  `json:"flagged" example:"2"`
}

type TrafficTimelinePoint struct {
	T           int64 `json:"t" example:"1735732800"`
	Connections int64 `json:"connections" example:"120"`
	Flagged     int64 `json:"flagged" example:"0"`
}

type TrafficSummary struct {
	Connections    int64                  `json:"connections" example:"15400"`
	Clients        int64                  `json:"clients" example:"11"`
	Hosts          int64                  `json:"hosts" example:"830"`
	Flagged        int64                  `json:"flagged" example:"5"`
	TopHosts       []TrafficHostCount     `json:"topHosts"`
	TopClients     []TrafficClientCount   `json:"topClients"`
	ForbiddenHosts []TrafficHostCount     `json:"forbiddenHosts"`
	TopServers     []TrafficServerCount   `json:"topServers"`
	BucketSeconds  int64                  `json:"bucketSeconds" example:"3600"`
	Timeline       []TrafficTimelinePoint `json:"timeline"`
	Previous       TrafficTotals          `json:"previous"`
	// PreviousComplete is false while the store's history starts after the
	// previous period does, so a comparison would read as a jump.
	PreviousComplete bool                   `json:"previousComplete" example:"true"`
	Categories       []TrafficCategoryCount `json:"categories"`
	// Heatmap counts connections by weekday (Monday first) and hour in the store's zone.
	Heatmap [][]int64 `json:"heatmap"`
}

// TrafficCategoryCount is the traffic to one kind of site; an empty category
// holds the sites no list names.
type TrafficCategoryCount struct {
	Category    string `json:"category" example:"video"`
	Connections int64  `json:"connections" example:"5200"`
	Clients     int64  `json:"clients" example:"8"`
	Hosts       int64  `json:"hosts" example:"64"`
}

// TrafficTotals are the headline counts of a summary, here for the period of
// the same length right before the requested one.
type TrafficTotals struct {
	Connections int64 `json:"connections" example:"14100"`
	Clients     int64 `json:"clients" example:"10"`
	Hosts       int64 `json:"hosts" example:"790"`
	Flagged     int64 `json:"flagged" example:"9"`
}

type Stats struct {
	Connections int64 `json:"connections" example:"2400000"`
	Oldest      int64 `json:"oldest" example:"1735128000"`
	Newest      int64 `json:"newest" example:"1735732800"`
	SizeBytes   int64 `json:"sizeBytes" example:"268435456"`
}

const topLimit = 10

// timelineBuckets are the bucket widths a chart may use, smallest first; the
// first one that keeps the chart within maxTimelinePoints wins.
var timelineBuckets = []int64{300, 3600, 3 * 3600, 6 * 3600, 86400}

const maxTimelinePoints = 168

const rowsJoined = ` FROM conns JOIN clients ON clients.id = conns.client_id JOIN hosts ON hosts.id = conns.host_id
	LEFT JOIN servers ON servers.id = conns.server_id`

const rowColumns = `SELECT conns.rowid, conns.ts, coalesce(servers.name, ''), clients.email, hosts.name, conns.port, conns.network, conns.source,
	(SELECT name FROM tags WHERE id = conns.inbound_id), (SELECT name FROM tags WHERE id = conns.outbound_id), hosts.flagged, hosts.registry, hosts.category, hosts.owner`

// forbiddenHostIDs are sites in the RKN registry copy plus the operator's own blocklist.
const forbiddenHostIDs = `SELECT id FROM hosts WHERE flagged = 1 OR registry = 1`

// attrConds filters through the small dictionary tables instead of joining
// them; both conns and hourly carry client_id and host_id.
func (f TrafficFilter) attrConds() ([]string, []any) {
	var conds []string
	var args []any
	if f.Email != "" {
		conds, args = append(conds, "client_id = (SELECT id FROM clients WHERE email = ?)"), append(args, f.Email)
	}
	if h := strings.ToLower(strings.TrimSpace(f.Host)); h != "" {
		conds = append(conds, `host_id IN (SELECT id FROM hosts WHERE name LIKE ? ESCAPE '\')`)
		args = append(args, "%"+escapeLike(h)+"%")
	}
	if f.FlaggedOnly {
		conds = append(conds, "host_id IN ("+forbiddenHostIDs+")")
	}
	if f.Category != "" {
		conds, args = append(conds, "host_id IN (SELECT id FROM hosts WHERE category = ?)"), append(args, f.Category)
	}
	switch f.Server {
	case "":
	case LocalServer:
		conds = append(conds, "server_id = 0")
	default:
		conds, args = append(conds, "server_id = (SELECT id FROM servers WHERE key = ?)"), append(args, f.Server)
	}
	return conds, args
}

// where filters raw connections by time and attributes.
func (f TrafficFilter) where() (string, []any) {
	var conds []string
	var args []any
	if f.From > 0 {
		conds, args = append(conds, "ts >= ?"), append(args, f.From)
	}
	if f.To > 0 {
		conds, args = append(conds, "ts < ?"), append(args, f.To)
	}
	attr, attrArgs := f.attrConds()
	return joinWhere(append(conds, attr...)), append(args, attrArgs...)
}

// counted is the row set every aggregate reads, with columns client_id,
// host_id, n (connections) and t (time). Whole hours inside the range come
// from the hourly rollup and the partial edge hours from raw rows, so the
// totals stay exact while a week costs a few hundred thousand rows, not millions.
func (f TrafficFilter) counted(useRollup bool) (string, []any) {
	attr, attrArgs := f.attrConds()
	if !useRollup {
		where, args := f.where()
		return `(SELECT server_id, client_id, host_id, 1 AS n, ts AS t FROM conns` + where + `)`, args
	}
	hourStart := (f.From + 3599) / 3600 * 3600
	hourEnd := f.To / 3600 * 3600
	rollup := joinWhere(append([]string{"hour >= ?", "hour < ?"}, attr...))
	edges := joinWhere(append([]string{"((ts >= ? AND ts < ?) OR (ts >= ? AND ts < ?))"}, attr...))
	args := append([]any{hourStart, hourEnd}, attrArgs...)
	args = append(append(args, f.From, hourStart, hourEnd, f.To), attrArgs...)
	return `(SELECT server_id, client_id, host_id, n, hour AS t FROM hourly` + rollup +
		` UNION ALL SELECT server_id, client_id, host_id, 1, ts FROM conns` + edges + `)`, args
}

func joinWhere(conds []string) string {
	if len(conds) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(conds, " AND ")
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// Query returns one page of connections, newest first.
func (s *Store) Query(ctx context.Context, f TrafficFilter, page, size int) (TrafficConnectionPage, error) {
	page, size = max(page, 1), min(max(size, 1), 1000)
	where, args := f.where()
	out := TrafficConnectionPage{Items: []TrafficConnection{}}
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM conns`+where, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	rows, err := s.db.QueryContext(ctx, rowColumns+rowsJoined+where+` ORDER BY conns.ts DESC, conns.rowid DESC LIMIT ? OFFSET ?`,
		append(args, size, (page-1)*size)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		it, err := scanConnection(rows)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, it)
	}
	return out, rows.Err()
}

type scanner interface{ Scan(dest ...any) error }

func scanConnection(r scanner) (TrafficConnection, error) {
	var it TrafficConnection
	var network int
	err := r.Scan(&it.ID, &it.TS, &it.Server, &it.Email, &it.Host, &it.Port, &network, &it.Source, &it.Inbound, &it.Outbound, &it.Flagged, &it.Registry, &it.Category, &it.Owner)
	it.Network = networkName(network)
	return it, err
}

func networkName(n int) string {
	if n == NetworkUDP {
		return "udp"
	}
	return "tcp"
}

// Summary aggregates the filtered log for the dashboard. An open-ended range
// is bounded by now and the retention window so the timeline has edges.
func (s *Store) Summary(ctx context.Context, f TrafficFilter, now time.Time) (TrafficSummary, error) {
	if f.To <= 0 {
		f.To = now.Unix() + 1
	}
	if f.From <= 0 {
		f.From = now.Add(-Retention).Unix()
	}
	out := TrafficSummary{BucketSeconds: bucketFor(f.To - f.From)}
	useRollup := out.BucketSeconds >= 3600
	rows, args := f.counted(useRollup)
	flaggedN := "CASE WHEN host_id IN (" + forbiddenHostIDs + ") THEN n ELSE 0 END"

	cur, err := s.totals(ctx, rows, args)
	if err != nil {
		return out, err
	}
	out.Connections, out.Clients, out.Hosts, out.Flagged = cur.Connections, cur.Clients, cur.Hosts, cur.Flagged
	prev := f
	prev.From, prev.To = f.From-(f.To-f.From), f.From
	prevRows, prevArgs := prev.counted(useRollup)
	if out.Previous, err = s.totals(ctx, prevRows, prevArgs); err != nil {
		return out, err
	}
	var first sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT min(hour) FROM hourly`).Scan(&first); err != nil {
		return out, err
	}
	out.PreviousComplete = first.Valid && first.Int64 <= prev.From
	if out.TopHosts, err = s.hostCounts(ctx, rows, args, ""); err != nil {
		return out, err
	}
	if out.ForbiddenHosts, err = s.hostCounts(ctx, rows, args, " WHERE host_id IN ("+forbiddenHostIDs+")"); err != nil {
		return out, err
	}
	if out.TopClients, err = s.clientCounts(ctx, rows, args, flaggedN); err != nil {
		return out, err
	}
	if out.TopServers, err = s.serverCounts(ctx, rows, args, flaggedN); err != nil {
		return out, err
	}
	if out.Categories, err = s.categoryCounts(ctx, rows, args); err != nil {
		return out, err
	}
	if out.Heatmap, err = s.heatmap(ctx, rows, args); err != nil {
		return out, err
	}
	out.Timeline, err = s.timeline(ctx, rows, args, flaggedN, f.From, f.To, out.BucketSeconds)
	return out, err
}

func (s *Store) categoryCounts(ctx context.Context, rows string, args []any) ([]TrafficCategoryCount, error) {
	r, err := s.db.QueryContext(ctx, `SELECT hosts.category, sum(u.n), count(DISTINCT u.client_id), count(DISTINCT u.host_id)
		FROM `+rows+` u JOIN hosts ON hosts.id = u.host_id GROUP BY hosts.category ORDER BY 2 DESC, 1`, args...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := []TrafficCategoryCount{}
	for r.Next() {
		var c TrafficCategoryCount
		if err := r.Scan(&c.Category, &c.Connections, &c.Clients, &c.Hosts); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, r.Err()
}

func (s *Store) heatmap(ctx context.Context, rows string, args []any) ([][]int64, error) {
	out := make([][]int64, 7)
	for i := range out {
		out[i] = make([]int64, 24)
	}
	r, err := s.db.QueryContext(ctx, `SELECT (t / 3600) * 3600 AS h, sum(n) FROM `+rows+` u GROUP BY h`, args...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	for r.Next() {
		var hour, n int64
		if err := r.Scan(&hour, &n); err != nil {
			return nil, err
		}
		at := time.Unix(hour, 0).In(s.loc)
		out[(int(at.Weekday())+6)%7][at.Hour()] += n
	}
	return out, r.Err()
}

func (s *Store) totals(ctx context.Context, rows string, args []any) (TrafficTotals, error) {
	var t TrafficTotals
	flaggedN := "CASE WHEN host_id IN (" + forbiddenHostIDs + ") THEN n ELSE 0 END"
	err := s.db.QueryRowContext(ctx, `SELECT coalesce(sum(n), 0), count(DISTINCT client_id), count(DISTINCT host_id),
		coalesce(sum(`+flaggedN+`), 0) FROM `+rows+` u`, args...).Scan(&t.Connections, &t.Clients, &t.Hosts, &t.Flagged)
	return t, err
}

func (s *Store) hostCounts(ctx context.Context, rows string, args []any, where string) ([]TrafficHostCount, error) {
	r, err := s.db.QueryContext(ctx, `SELECT hosts.name, g.n, g.c, hosts.flagged, hosts.registry, hosts.category, hosts.owner FROM (
		SELECT host_id, sum(n) AS n, count(DISTINCT client_id) AS c FROM `+rows+` u`+where+` GROUP BY host_id
	) g JOIN hosts ON hosts.id = g.host_id ORDER BY g.n DESC, hosts.name LIMIT ?`, append(slices.Clone(args), topLimit)...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := []TrafficHostCount{}
	for r.Next() {
		var h TrafficHostCount
		if err := r.Scan(&h.Host, &h.Connections, &h.Clients, &h.Flagged, &h.Registry, &h.Category, &h.Owner); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, r.Err()
}

func (s *Store) clientCounts(ctx context.Context, rows string, args []any, flaggedN string) ([]TrafficClientCount, error) {
	r, err := s.db.QueryContext(ctx, `SELECT clients.email, g.n, g.h, g.f FROM (
		SELECT client_id, sum(n) AS n, count(DISTINCT host_id) AS h, sum(`+flaggedN+`) AS f FROM `+rows+` u GROUP BY client_id
	) g JOIN clients ON clients.id = g.client_id ORDER BY g.n DESC, clients.email LIMIT ?`, append(slices.Clone(args), topLimit)...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := []TrafficClientCount{}
	for r.Next() {
		var c TrafficClientCount
		if err := r.Scan(&c.Email, &c.Connections, &c.Hosts, &c.Flagged); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, r.Err()
}

func (s *Store) serverCounts(ctx context.Context, rows string, args []any, flaggedN string) ([]TrafficServerCount, error) {
	r, err := s.db.QueryContext(ctx, `SELECT g.server_id, coalesce(servers.key, ''), coalesce(servers.name, ''), g.n, g.c, g.f FROM (
		SELECT server_id, sum(n) AS n, count(DISTINCT client_id) AS c, sum(`+flaggedN+`) AS f FROM `+rows+` u GROUP BY server_id
	) g LEFT JOIN servers ON servers.id = g.server_id ORDER BY g.n DESC, servers.name`, args...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := []TrafficServerCount{}
	for r.Next() {
		var id int64
		var c TrafficServerCount
		if err := r.Scan(&id, &c.Server, &c.Name, &c.Connections, &c.Clients, &c.Flagged); err != nil {
			return nil, err
		}
		if id == 0 {
			c.Server = LocalServer
		}
		out = append(out, c)
	}
	return out, r.Err()
}

func bucketFor(span int64) int64 {
	for _, b := range timelineBuckets {
		if span/b <= maxTimelinePoints {
			return b
		}
	}
	return timelineBuckets[len(timelineBuckets)-1]
}

// timeline returns one point per bucket across [from, to), zero-filled so the
// chart shows quiet hours as quiet rather than skipping them.
func (s *Store) timeline(ctx context.Context, rows string, args []any, flaggedN string, from, to, bucket int64) ([]TrafficTimelinePoint, error) {
	r, err := s.db.QueryContext(ctx, `SELECT (t / ?) * ? AS b, sum(n), sum(`+flaggedN+`) FROM `+rows+` u GROUP BY b`,
		append([]any{bucket, bucket}, args...)...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	counts := map[int64]TrafficTimelinePoint{}
	for r.Next() {
		var p TrafficTimelinePoint
		if err := r.Scan(&p.T, &p.Connections, &p.Flagged); err != nil {
			return nil, err
		}
		counts[p.T] = p
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	out := []TrafficTimelinePoint{}
	for t := (from / bucket) * bucket; t < to; t += bucket {
		p, ok := counts[t]
		if !ok {
			p = TrafficTimelinePoint{T: t}
		}
		out = append(out, p)
	}
	return out, nil
}

// csvSafe defuses cells a spreadsheet would run as a formula; hosts come from
// whatever a client asked to connect to, so they are attacker-chosen text.
func csvSafe(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func yesOrEmpty(v bool) string {
	if v {
		return "yes"
	}
	return ""
}

// Export writes the filtered log as CSV, oldest first, in the store's zone.
func (s *Store) Export(ctx context.Context, w io.Writer, f TrafficFilter) error {
	where, args := f.where()
	rows, err := s.db.QueryContext(ctx, rowColumns+rowsJoined+where+` ORDER BY conns.ts, conns.rowid`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"time", "server", "client", "host", "port", "network", "source", "inbound", "outbound", "flagged", "registry"}); err != nil {
		return err
	}
	for rows.Next() {
		it, err := scanConnection(rows)
		if err != nil {
			return err
		}
		if err := cw.Write([]string{
			time.Unix(it.TS, 0).In(s.loc).Format("2006-01-02 15:04:05"), csvSafe(serverLabel(it.Server)),
			csvSafe(it.Email), csvSafe(it.Host), strconv.Itoa(it.Port), it.Network,
			csvSafe(it.Source), csvSafe(it.Inbound), csvSafe(it.Outbound), yesOrEmpty(it.Flagged), yesOrEmpty(it.Registry),
		}); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	cw.Flush()
	return cw.Error()
}

// Clients lists every client email the store holds, for the filter picker.
func (s *Store) Clients(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT email FROM clients ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	err := s.db.QueryRowContext(ctx, `SELECT count(*), coalesce(min(ts), 0), coalesce(max(ts), 0) FROM conns`).
		Scan(&st.Connections, &st.Oldest, &st.Newest)
	if err != nil {
		return st, err
	}
	for _, suffix := range []string{"", "-wal"} {
		if fi, err := os.Stat(s.path + suffix); err == nil {
			st.SizeBytes += fi.Size()
		}
	}
	return st, nil
}

func serverLabel(name string) string {
	if name == "" {
		return LocalServer
	}
	return name
}
