package service

import (
	"fmt"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/xray/geodata"
)

// A geosite list longer than one page must be read to its end, and a list an
// older geosite.dat lacks must not cost the categories that are present.
func TestCategorySourcesPagesAndSkipsMissingLists(t *testing.T) {
	youtube := make([]geodata.GeoEntry, 1203)
	for i := range youtube {
		youtube[i] = geodata.GeoEntry{Kind: "domain", Value: fmt.Sprintf("v%d.youtube.com", i)}
	}
	entries := func(file, code string, offset, limit int) (geodata.GeoEntryPage, error) {
		if file == "geoip.dat" && code == "telegram" {
			return geodata.GeoEntryPage{Total: 1, Items: []geodata.GeoEntry{{Kind: "cidr", Value: "91.108.4.0/22"}}}, nil
		}
		if file != "geosite.dat" || code != "youtube" {
			return geodata.GeoEntryPage{}, geodata.ErrUnknownCategory
		}
		end := min(offset+limit, len(youtube))
		return geodata.GeoEntryPage{Total: len(youtube), Items: youtube[offset:end]}, nil
	}
	sources, err := categorySources(entries)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, s := range sources {
		got[s.Category] = len(s.Rules)
	}
	// video: 1203 geosite rules plus its two extra domains; messengers: the geoip range.
	if got["video"] != 1205 || got["messengers"] != 1 || got["social"] != 0 || len(sources) != len(trafficCategoryLists) {
		t.Fatalf("rules per category = %v", got)
	}
}
