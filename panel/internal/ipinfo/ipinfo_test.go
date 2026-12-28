package ipinfo_test

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/ipinfo"
	"github.com/mhsanaei/3x-ui/v3/internal/ipinfo/ipinfotest"
)

func TestLookupNamesProviderAndCity(t *testing.T) {
	dir := t.TempDir()
	ipinfotest.Write(t, dir)
	db, err := ipinfo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for ip, want := range map[string]ipinfo.Info{
		"95.24.10.1":   {ASN: 8402, Provider: "PJSC Vimpelcom", Country: "RU", City: "Москва"},
		"178.66.1.2":   {ASN: 12389, Provider: "Rostelecom", Country: "RU", City: "Kazan"},
		"8.8.8.8":      {},
		"192.168.1.10": {Private: true},
		"127.0.0.1":    {Private: true},
		"not-an-ip":    {},
	} {
		if got := db.Lookup(ip); got != want {
			t.Errorf("%s -> %+v, want %+v", ip, got, want)
		}
	}
}

func TestOpenWithoutDatabasesIsUnavailableNotAnError(t *testing.T) {
	db, err := ipinfo.Open(t.TempDir())
	if err != nil || db.Available() {
		t.Fatalf("empty dir: available=%v err=%v", db.Available(), err)
	}
	if got := db.Lookup("95.24.10.1"); got != (ipinfo.Info{}) {
		t.Fatalf("lookup without databases = %+v", got)
	}
}
