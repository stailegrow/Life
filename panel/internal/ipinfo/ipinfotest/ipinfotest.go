// Package ipinfotest writes small DB-IP-shaped databases for tests.
package ipinfotest

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"

	"github.com/mhsanaei/3x-ui/v3/internal/ipinfo"
)

func writeDB(t *testing.T, path, kind string, records map[string]mmdbtype.Map) {
	t.Helper()
	tree, err := mmdbwriter.New(mmdbwriter.Options{DatabaseType: kind, RecordSize: 24})
	if err != nil {
		t.Fatal(err)
	}
	for cidr, rec := range records {
		_, n, _ := net.ParseCIDR(cidr)
		if err := tree.Insert(n, rec); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := tree.WriteTo(f); err != nil {
		t.Fatal(err)
	}
}

// Write builds DB-IP-shaped databases covering two Russian providers:
// 95.24.0.0/16 and 95.25.0.0/16 Vimpelcom (two ASNs), 178.66.0.0/16 Rostelecom.
func Write(t *testing.T, dir string) {
	t.Helper()
	writeDB(t, filepath.Join(dir, ipinfo.ASNFile), "DBIP-ASN-Lite (compat=GeoLite2-ASN)", map[string]mmdbtype.Map{
		"95.24.0.0/16":  {"autonomous_system_number": mmdbtype.Uint32(8402), "autonomous_system_organization": mmdbtype.String("PJSC Vimpelcom")},
		"178.66.0.0/16": {"autonomous_system_number": mmdbtype.Uint32(12389), "autonomous_system_organization": mmdbtype.String("Rostelecom")},
		"95.25.0.0/16":  {"autonomous_system_number": mmdbtype.Uint32(16345), "autonomous_system_organization": mmdbtype.String("PJSC Vimpelcom")},
	})
	writeDB(t, filepath.Join(dir, ipinfo.CityFile), "DBIP-City-Lite (compat=GeoLite2-City)", map[string]mmdbtype.Map{
		"95.24.0.0/16": {
			"city":    mmdbtype.Map{"names": mmdbtype.Map{"en": mmdbtype.String("Moscow"), "ru": mmdbtype.String("Москва")}},
			"country": mmdbtype.Map{"iso_code": mmdbtype.String("RU")},
		},
		"178.66.0.0/16": {
			"city":    mmdbtype.Map{"names": mmdbtype.Map{"en": mmdbtype.String("Kazan")}},
			"country": mmdbtype.Map{"iso_code": mmdbtype.String("RU")},
		},
	})
}
