package trafficlog

import (
	"context"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

// CategoryIP marks hosts a client reached by bare address, which no site list can name.
const CategoryIP = "ip"

// CategoryRule is one geosite-style rule: kind is domain (the domain and its
// subdomains), full (that name only), keyword (substring), regexp, or cidr
// for an address range.
type CategoryRule struct {
	Kind  string
	Value string
}

// CategorySource is one category and the rules that put a host into it. Lower
// tiers are consulted first; within a tier the most specific rule wins, and on
// a tie the source listed earlier.
type CategorySource struct {
	Category string
	Tier     int
	Rules    []CategoryRule
}

// OwnerRule names the category of addresses whose network owner contains Match.
type OwnerRule struct {
	Match    string
	Category string
}

// IPOwner names the organisation an address belongs to, "" when unknown.
type IPOwner func(ip string) string

type keywordRule struct{ value, category string }

type regexpRule struct {
	re       *regexp.Regexp
	category string
}

type prefixRule struct {
	prefix   netip.Prefix
	category string
}

type categoryTier struct {
	full     map[string]string
	suffix   map[string]string
	keywords []keywordRule
	regexps  []regexpRule
	prefixes []prefixRule
}

// Categorizer names a host's category: domains by site lists, bare addresses
// by address ranges and then by who owns the network.
type Categorizer struct {
	tiers      []*categoryTier
	owner      IPOwner
	ownerRules []OwnerRule
}

func NewCategorizer(sources []CategorySource) *Categorizer {
	byTier := map[int]*categoryTier{}
	var order []int
	for _, src := range sources {
		t := byTier[src.Tier]
		if t == nil {
			t = &categoryTier{full: map[string]string{}, suffix: map[string]string{}}
			byTier[src.Tier] = t
			order = append(order, src.Tier)
		}
		for _, r := range src.Rules {
			v := strings.ToLower(strings.TrimSpace(r.Value))
			if v == "" {
				continue
			}
			switch r.Kind {
			case "full":
				if _, ok := t.full[v]; !ok {
					t.full[v] = src.Category
				}
			case "domain":
				if _, ok := t.suffix[v]; !ok {
					t.suffix[v] = src.Category
				}
			case "keyword":
				t.keywords = append(t.keywords, keywordRule{v, src.Category})
			case "regexp":
				if re, err := regexp.Compile(r.Value); err == nil {
					t.regexps = append(t.regexps, regexpRule{re, src.Category})
				}
			case "cidr":
				if p, err := netip.ParsePrefix(v); err == nil {
					t.prefixes = append(t.prefixes, prefixRule{p.Masked(), src.Category})
				}
			}
		}
	}
	slices.Sort(order)
	c := &Categorizer{}
	for _, tier := range order {
		t := byTier[tier]
		slices.SortStableFunc(t.prefixes, func(a, b prefixRule) int { return b.prefix.Bits() - a.prefix.Bits() })
		c.tiers = append(c.tiers, t)
	}
	return c
}

// WithOwners lets bare addresses no range names fall back to their network owner.
func (c *Categorizer) WithOwners(owner IPOwner, rules []OwnerRule) *Categorizer {
	c.owner = owner
	c.ownerRules = make([]OwnerRule, len(rules))
	for i, r := range rules {
		c.ownerRules[i] = OwnerRule{Match: strings.ToLower(r.Match), Category: r.Category}
	}
	return c
}

func (t *categoryTier) domain(host string) string {
	if cat, ok := t.full[host]; ok {
		return cat
	}
	for name := host; name != ""; {
		if cat, ok := t.suffix[name]; ok {
			return cat
		}
		_, rest, found := strings.Cut(name, ".")
		if !found {
			break
		}
		name = rest
	}
	for _, k := range t.keywords {
		if strings.Contains(host, k.value) {
			return k.category
		}
	}
	for _, r := range t.regexps {
		if r.re.MatchString(host) {
			return r.category
		}
	}
	return ""
}

func (t *categoryTier) address(ip netip.Addr) string {
	for _, p := range t.prefixes {
		if p.prefix.Contains(ip) {
			return p.category
		}
	}
	return ""
}

func (c *Categorizer) Category(host string) string {
	if c == nil {
		return ""
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		for _, t := range c.tiers {
			if cat := t.address(ip); cat != "" {
				return cat
			}
		}
		if owner := strings.ToLower(c.Owner(host)); owner != "" {
			for _, r := range c.ownerRules {
				if strings.Contains(owner, r.Match) {
					return r.Category
				}
			}
		}
		return CategoryIP
	}
	for _, t := range c.tiers {
		if cat := t.domain(host); cat != "" {
			return cat
		}
	}
	return ""
}

// Owner names the network a bare address belongs to; domains have none.
func (c *Categorizer) Owner(host string) string {
	if c == nil || c.owner == nil {
		return ""
	}
	if _, err := netip.ParseAddr(host); err != nil {
		return ""
	}
	return c.owner(host)
}

// SetCategorizer installs the category lists and re-marks every stored host,
// so a refreshed geosite file reaches past visits too.
func (s *Store) SetCategorizer(ctx context.Context, c *Categorizer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	all, err := allHosts(ctx, tx)
	if err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `UPDATE hosts SET category = ?, owner = ? WHERE id = ? AND (category <> ? OR owner <> ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, h := range all {
		cat, owner := c.Category(h.name), c.Owner(h.name)
		if _, err := stmt.ExecContext(ctx, cat, owner, h.id, cat, owner); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.categorizer = c
	return nil
}
