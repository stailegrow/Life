package trafficlog

import (
	"context"
	"slices"
	"strings"
)

const maxSourceRows = 2000

// SourceRow is one client address seen in the detailed log.
type SourceRow struct {
	IP          string
	Connections int64
	Clients     []string
	LastSeen    int64
}

// Sources lists the addresses clients connected from within the filter,
// busiest first; only the detailed log keeps addresses, so it spans Retention.
func (s *Store) Sources(ctx context.Context, f TrafficFilter) ([]SourceRow, error) {
	where, args := f.where()
	rows, err := s.db.QueryContext(ctx, `SELECT conns.source, count(*), group_concat(DISTINCT clients.email), max(conns.ts)
		FROM conns JOIN clients ON clients.id = conns.client_id`+where+` GROUP BY conns.source ORDER BY 2 DESC, 1 LIMIT ?`,
		append(args, maxSourceRows)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SourceRow{}
	for rows.Next() {
		var r SourceRow
		var emails string
		if err := rows.Scan(&r.IP, &r.Connections, &emails, &r.LastSeen); err != nil {
			return nil, err
		}
		r.Clients = strings.Split(emails, ",")
		slices.Sort(r.Clients)
		out = append(out, r)
	}
	return out, rows.Err()
}
