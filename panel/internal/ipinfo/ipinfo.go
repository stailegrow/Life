// Package ipinfo names the provider, country and city behind a client IP from
// local DB-IP Lite databases, so no address leaves the server for a lookup.
package ipinfo

import (
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"

	"github.com/oschwald/maxminddb-golang/v2"
)

const (
	ASNFile  = "dbip-asn.mmdb"
	CityFile = "dbip-city.mmdb"
)

type Info struct {
	ASN      uint
	Provider string
	Country  string
	City     string
	Private  bool
}

// DB reads the two databases; either may be missing, which leaves its fields empty.
type DB struct {
	asn  *maxminddb.Reader
	city *maxminddb.Reader
}

func open(path string) (*maxminddb.Reader, error) {
	r, err := maxminddb.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return r, err
}

func Open(dir string) (*DB, error) {
	asn, err := open(filepath.Join(dir, ASNFile))
	if err != nil {
		return nil, err
	}
	city, err := open(filepath.Join(dir, CityFile))
	if err != nil {
		if asn != nil {
			asn.Close()
		}
		return nil, err
	}
	return &DB{asn: asn, city: city}, nil
}

// Available reports whether there is anything to look addresses up in.
func (d *DB) Available() bool { return d != nil && (d.asn != nil || d.city != nil) }

func (d *DB) Close() {
	if d == nil {
		return
	}
	if d.asn != nil {
		d.asn.Close()
	}
	if d.city != nil {
		d.city.Close()
	}
}

type asnRecord struct {
	Number       uint   `maxminddb:"autonomous_system_number"`
	Organization string `maxminddb:"autonomous_system_organization"`
}

type cityRecord struct {
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
	Country struct {
		ISOCode string `maxminddb:"iso_code"`
	} `maxminddb:"country"`
}

func localName(names map[string]string) string {
	if n := names["ru"]; n != "" {
		return n
	}
	return names["en"]
}

func (d *DB) Lookup(ip string) Info {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return Info{}
	}
	addr = addr.Unmap()
	if addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsUnspecified() {
		return Info{Private: true}
	}
	var out Info
	if d == nil {
		return out
	}
	if d.asn != nil {
		var rec asnRecord
		if err := d.asn.Lookup(addr).Decode(&rec); err == nil {
			out.ASN, out.Provider = rec.Number, rec.Organization
		}
	}
	if d.city != nil {
		var rec cityRecord
		if err := d.city.Lookup(addr).Decode(&rec); err == nil {
			out.Country, out.City = rec.Country.ISOCode, localName(rec.City.Names)
		}
	}
	return out
}

// Exists reports whether a database file is in place, for refresh decisions.
func Exists(dir, file string) bool {
	_, err := os.Stat(filepath.Join(dir, file))
	return err == nil
}
