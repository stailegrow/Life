package panel

import (
	"encoding/json"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
)

func TestLifeStableInfoValidation(t *testing.T) {
	current := config.GetBaseVersion()
	cases := []struct {
		info PanelUpdateInfo
		ok   bool
	}{
		{PanelUpdateInfo{Channel: "life-stable", CurrentVersion: current, LatestVersion: "3.4.1", Supported: true, UpdateAvailable: true}, true},
		{PanelUpdateInfo{Channel: "life-stable", CurrentVersion: current, LatestVersion: current, Supported: true}, true},
		{PanelUpdateInfo{Channel: "manual", CurrentVersion: current, Status: "unsupported"}, true},
		{PanelUpdateInfo{Channel: "stable", CurrentVersion: current, LatestVersion: "99.9.9", Supported: true, UpdateAvailable: true}, false},
		{PanelUpdateInfo{Channel: "life-stable", CurrentVersion: current, LatestVersion: "3.3.0", Supported: true, UpdateAvailable: true}, false},
		{PanelUpdateInfo{Channel: "life-stable", CurrentVersion: current, LatestVersion: "3.4.1-rc1", Supported: true, UpdateAvailable: true}, false},
		{PanelUpdateInfo{Channel: "life-stable", CurrentVersion: "0.0.0", LatestVersion: "3.4.1", Supported: true, UpdateAvailable: true}, false},
		{PanelUpdateInfo{Channel: "life-stable", CurrentVersion: current, LatestVersion: "3.4.1", Supported: false, UpdateAvailable: true}, false},
	}
	for _, tc := range cases {
		data, _ := json.Marshal(tc.info)
		_, err := parseLifeUpdateInfo(data)
		if (err == nil) != tc.ok {
			t.Fatalf("unexpected result for %+v: %v", tc.info, err)
		}
	}
}

func TestLifeStableRejectsUnselectedAndOlderVersions(t *testing.T) {
	s := &PanelService{}
	for _, v := range []string{"", "latest", "dev-latest", "v3.4.1", "3.4.1;echo bad", "3.3.0", "3.4.0", "03.4.1", "3.4.1-rc1"} {
		if id, err := s.StartLifeUpdate(v); id != 0 || err == nil {
			t.Fatalf("unsafe version accepted: %q", v)
		}
	}
}
