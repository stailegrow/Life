package trafficlog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

// RegistrySource feeds every entry of one registry list to add.
type RegistrySource func(add func(string) error) error

type RegistryCounts struct {
	Domains int64 `json:"domains" example:"1829088"`
	IPs     int64 `json:"ips" example:"401072"`
}

type RegistryStatus struct {
	Domains   int64 `json:"domains" example:"1829088"`
	IPs       int64 `json:"ips" example:"401072"`
	UpdatedAt int64 `json:"updatedAt" example:"1735732800"`
}

// DecodeRegistryList streams a JSON array of strings, the shape blockedin.org
// serves its lists in, without holding the whole list in memory.
func DecodeRegistryList(r io.Reader, add func(string) error) error {
	dec := json.NewDecoder(r)
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return fmt.Errorf("registry list: want a JSON array, got %v", tok)
	}
	for dec.More() {
		var v string
		if err := dec.Decode(&v); err != nil {
			return err
		}
		if v = strings.ToLower(strings.Trim(v, "\" \t")); v != "" {
			if err := add(v); err != nil {
				return err
			}
		}
	}
	_, err = dec.Token()
	return err
}

func normalizeIP(v string) (string, bool) {
	ip := net.ParseIP(v)
	if ip == nil {
		return "", false
	}
	return ip.String(), true
}

// ReplaceRegistry swaps in a fresh copy of the registry and re-marks every
// stored host, so a site dropped from the registry loses its mark too.
func (s *Store) ReplaceRegistry(ctx context.Context, domains, ips RegistrySource, at time.Time) (RegistryCounts, error) {
	var counts RegistryCounts
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return counts, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, table := range []string{"registry_domains", "registry_ips", "registry_nets"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table); err != nil {
			return counts, err
		}
	}
	addDomain, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO registry_domains (name) VALUES (?)`)
	if err != nil {
		return counts, err
	}
	if err := domains(func(v string) error {
		counts.Domains++
		_, err := addDomain.ExecContext(ctx, v)
		return err
	}); err != nil {
		return counts, fmt.Errorf("registry domains: %w", err)
	}
	addIP, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO registry_ips (ip) VALUES (?)`)
	if err != nil {
		return counts, err
	}
	addNet, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO registry_nets (cidr) VALUES (?)`)
	if err != nil {
		return counts, err
	}
	if err := ips(func(v string) error {
		if _, n, err := net.ParseCIDR(v); err == nil {
			counts.IPs++
			_, err := addNet.ExecContext(ctx, n.String())
			return err
		}
		ip, ok := normalizeIP(v)
		if !ok {
			return nil
		}
		counts.IPs++
		_, err := addIP.ExecContext(ctx, ip)
		return err
	}); err != nil {
		return counts, fmt.Errorf("registry ips: %w", err)
	}
	nets, err := loadRegistryNets(ctx, tx)
	if err != nil {
		return counts, err
	}
	if err := remarkRegistry(ctx, tx, nets); err != nil {
		return counts, err
	}
	if err := s.setMeta(ctx, tx, "registry_updated", strconv.FormatInt(at.Unix(), 10)); err != nil {
		return counts, err
	}
	if err := tx.Commit(); err != nil {
		return counts, err
	}
	s.registryNets = nets
	return counts, nil
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func loadRegistryNets(ctx context.Context, q queryer) ([]*net.IPNet, error) {
	rows, err := q.QueryContext(ctx, `SELECT cidr FROM registry_nets`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*net.IPNet
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		if _, n, err := net.ParseCIDR(c); err == nil {
			out = append(out, n)
		}
	}
	return out, rows.Err()
}

type hostRow struct {
	id   int64
	name string
}

func allHosts(ctx context.Context, tx *sql.Tx) ([]hostRow, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, name FROM hosts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []hostRow
	for rows.Next() {
		var h hostRow
		if err := rows.Scan(&h.id, &h.name); err != nil {
			return nil, err
		}
		all = append(all, h)
	}
	return all, rows.Err()
}

func remarkRegistry(ctx context.Context, tx *sql.Tx, nets []*net.IPNet) error {
	all, err := allHosts(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE hosts SET registry = 0 WHERE registry = 1`); err != nil {
		return err
	}
	for _, h := range all {
		listed, err := inRegistry(ctx, tx, nets, h.name)
		if err != nil {
			return err
		}
		if listed {
			if _, err := tx.ExecContext(ctx, `UPDATE hosts SET registry = 1 WHERE id = ?`, h.id); err != nil {
				return err
			}
		}
	}
	return nil
}

// inRegistry checks an IP exactly and against listed networks, and a domain
// together with every parent: a listed domain covers its subdomains.
func inRegistry(ctx context.Context, tx *sql.Tx, nets []*net.IPNet, host string) (bool, error) {
	if ip, ok := normalizeIP(host); ok {
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM registry_ips WHERE ip = ?`, ip).Scan(&one)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
		parsed := net.ParseIP(ip)
		for _, n := range nets {
			if n.Contains(parsed) {
				return true, nil
			}
		}
		return false, nil
	}
	for name := host; strings.Contains(name, "."); {
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM registry_domains WHERE name = ?`, name).Scan(&one)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
		_, name, _ = strings.Cut(name, ".")
	}
	return false, nil
}

func (s *Store) RegistryStatus(ctx context.Context) (RegistryStatus, error) {
	var st RegistryStatus
	err := s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM registry_domains),
		(SELECT count(*) FROM registry_ips) + (SELECT count(*) FROM registry_nets)`).Scan(&st.Domains, &st.IPs)
	if err != nil {
		return st, err
	}
	v, err := s.meta(ctx, "registry_updated")
	if err != nil || v == "" {
		return st, err
	}
	st.UpdatedAt, err = strconv.ParseInt(v, 10, 64)
	return st, err
}

// ListedAddresses returns which of the given IPs the registry lists.
func (s *Store) ListedAddresses(ctx context.Context, ips []string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var out []string
	for _, ip := range ips {
		listed, err := inRegistry(ctx, tx, s.registryNets, ip)
		if err != nil {
			return nil, err
		}
		if listed {
			out = append(out, ip)
		}
	}
	return out, nil
}

// NewlyListed returns the given IPs that are listed now but were not on the
// previous call, so an alert fires once per listing and again after a relisting.
func (s *Store) NewlyListed(ctx context.Context, ips []string) ([]string, error) {
	listed, err := s.ListedAddresses(ctx, ips)
	if err != nil {
		return nil, err
	}
	prev, err := s.meta(ctx, "registry_alerted")
	if err != nil {
		return nil, err
	}
	known := strings.Split(prev, ",")
	fresh := []string{}
	for _, ip := range listed {
		if !slices.Contains(known, ip) {
			fresh = append(fresh, ip)
		}
	}
	return fresh, s.setMeta(ctx, s.db, "registry_alerted", strings.Join(listed, ","))
}
