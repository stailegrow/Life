//go:build linux

package panel

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
)

const lifeUpdateHelper = "/usr/local/x-ui/life-panel-updater.py"
const lifePython = "/usr/bin/python3"
const lifeSystemdRun = "/usr/bin/systemd-run"

// A root-owned leaf in a user-writable directory can be replaced before exec.
// Verify every ancestor and, for OS-provided executables only, a root-managed
// symlink target confined to /usr/bin.
func trustedRootAncestors(path string) bool {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return false
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
			return false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != 0 {
			return false
		}
		if dir == "/" {
			return true
		}
	}
}

func trustedRootExecutable(path string, systemLink bool) bool {
	if !trustedRootAncestors(path) {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 {
		return false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if !systemLink {
			return false
		}
		resolved, err := filepath.EvalSymlinks(path)
		return err == nil && strings.HasPrefix(resolved, "/usr/bin/") && trustedRootExecutable(resolved, false)
	}
	return info.Mode().IsRegular() && info.Mode().Perm()&0022 == 0 && info.Mode().Perm()&0100 != 0 && info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) == 0
}

func safeLifeHelper() bool {
	if os.Geteuid() != 0 || !trustedRootExecutable(lifeUpdateHelper, false) || !trustedRootExecutable(lifePython, true) || !trustedRootExecutable(lifeSystemdRun, true) {
		return false
	}
	info, err := os.Lstat(lifeUpdateHelper)
	if err != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Nlink != 1 {
		return false
	}
	exe, err := os.Executable()
	return err == nil && exe == "/usr/local/x-ui/x-ui" && trustedRootExecutable(exe, false)
}

func getLifeUpdateInfo() (*PanelUpdateInfo, error) {
	if !safeLifeHelper() {
		return offlineLifeUpdateInfo(), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, lifePython, lifeUpdateHelper, "check", "--current", config.GetBaseVersion())
	data, err := cmd.Output()
	if err != nil || len(data) > 65536 {
		return offlineLifeUpdateInfo(), nil
	}
	info, err := parseLifeUpdateInfo(data)
	if err != nil {
		return offlineLifeUpdateInfo(), nil
	}
	return info, nil
}

func launchLifeUpdate(target string) (int64, error) {
	if !safeLifeHelper() {
		return 0, fmt.Errorf("verified Life update helper is unavailable")
	}
	runID := time.Now().UnixNano()
	if !acquireUpdateSlot(runID) {
		return 0, fmt.Errorf("a panel update is already in progress")
	}
	launched := false
	defer func() {
		if !launched {
			releaseUpdateSlot()
		}
	}()
	// Fixed unit plus the helper's OS-level lock prevent concurrency across restarts.
	// No inherited secret-bearing environment and no detached fallback inside x-ui.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, lifeSystemdRun, "--unit=life-panel-update", "--collect", "--property=Type=exec", lifePython, lifeUpdateHelper, "apply", "--run-id", strconv.FormatInt(runID, 10), "--version", target)
	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("could not start independent Life update service")
	}
	launched = true
	return runID, nil
}
