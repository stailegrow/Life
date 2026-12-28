package trafficlog

import (
	"context"
	"database/sql"
	"slices"
	"strings"
)

// NormalizePattern turns what an operator pastes (a URL, "*.site.com",
// "Site.COM/path") into the bare lower-case domain or IP the matcher uses.
func NormalizePattern(raw string) string {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p == "" || strings.HasPrefix(p, "#") {
		return ""
	}
	if _, rest, ok := strings.Cut(p, "://"); ok {
		p = rest
	}
	p, _, _ = strings.Cut(p, "/")
	p = strings.TrimPrefix(p, "*.")
	return strings.Trim(p, ".")
}

// matchesAny reports whether host is a pattern or a subdomain of one.
func matchesAny(host string, patterns []string) bool {
	for _, p := range patterns {
		if host == p || strings.HasSuffix(host, "."+p) {
			return true
		}
	}
	return false
}

func (s *Store) loadBlocklist(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT pattern FROM blocklist ORDER BY pattern`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Blocklist returns the stored patterns, sorted.
func (s *Store) Blocklist() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.blocklist)
}

func matchingHostIDs(ctx context.Context, tx *sql.Tx, patterns []string) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, name FROM hosts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		if matchesAny(name, patterns) {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// SetBlocklist replaces the patterns and re-marks every stored host, so
// connections made before a site was listed are flagged too.
func (s *Store) SetBlocklist(ctx context.Context, raw []string) ([]string, error) {
	patterns := make([]string, 0, len(raw))
	for _, r := range raw {
		if p := NormalizePattern(r); p != "" {
			patterns = append(patterns, p)
		}
	}
	slices.Sort(patterns)
	patterns = slices.Compact(patterns)

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM blocklist`); err != nil {
		return nil, err
	}
	for _, p := range patterns {
		if _, err := tx.ExecContext(ctx, `INSERT INTO blocklist (pattern) VALUES (?)`, p); err != nil {
			return nil, err
		}
	}

	flagged, err := matchingHostIDs(ctx, tx, patterns)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE hosts SET flagged = 0 WHERE flagged = 1`); err != nil {
		return nil, err
	}
	for _, id := range flagged {
		if _, err := tx.ExecContext(ctx, `UPDATE hosts SET flagged = 1 WHERE id = ?`, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.blocklist = patterns
	return slices.Clone(patterns), nil
}
