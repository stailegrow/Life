package panel

import (
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
)

var lifeStableVersion = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)

func offlineLifeUpdateInfo() *PanelUpdateInfo {
	return &PanelUpdateInfo{Channel: "manual", CurrentVersion: config.GetBaseVersion(), Status: "unsupported", Reason: "Verified Life update helper is unavailable or this installation is unsupported; use verified offline maintenance."}
}

func parseLifeUpdateInfo(data []byte) (*PanelUpdateInfo, error) {
	var info PanelUpdateInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("invalid Life update response")
	}
	current := config.GetBaseVersion()
	if info.CurrentVersion != current {
		return nil, fmt.Errorf("wrong Life update source version")
	}
	if info.Channel == "manual" && !info.Supported && !info.UpdateAvailable {
		return &info, nil
	}
	if info.Channel != "life-stable" || !info.Supported || !lifeStableVersion.MatchString(info.LatestVersion) || info.UpdateAvailable != isNewerVersion(info.LatestVersion, current) || (!info.UpdateAvailable && info.LatestVersion != current) {
		return nil, fmt.Errorf("invalid Life stable channel response")
	}
	return &info, nil
}

// StartLifeUpdate accepts the exact stable version seen and explicitly selected
// by the local panel admin. It never uses the upstream updater or a rolling tag.
func (s *PanelService) StartLifeUpdate(target string) (int64, error) {
	if !config.IsLifeBuild || !lifeStableVersion.MatchString(target) || !isNewerVersion(target, config.GetBaseVersion()) {
		return 0, fmt.Errorf("invalid or non-newer Life stable release")
	}
	return launchLifeUpdate(target)
}
