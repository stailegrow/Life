//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/sub"
	"github.com/mhsanaei/3x-ui/v3/internal/web"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/tgbot"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// upgradeInPlace execs the panel binary now on disk in this same process, so
// systemd sees no restart and the Xray core, still our child, keeps its clients.
func upgradeInPlace(exe string, server *web.Server, subServer *sub.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, exe, "-v").CombinedOutput(); err != nil {
		return fmt.Errorf("new panel binary %s does not run: %w: %s", exe, err, strings.TrimSpace(string(out)))
	}
	logger.Info("Upgrading the panel in place, xray-core keeps running")
	tgbot.StopBot()
	if err := server.StopForExec(); err != nil {
		logger.Warning("stop panel before exec:", err)
	}
	_ = subServer.Stop()
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, xray.HandoverEnv+"=") {
			env = append(env, kv)
		}
	}
	h, err := server.DetachXray()
	switch {
	case err == nil:
		env = append(env, h.Env())
	case !errors.Is(err, xray.ErrXrayNotRunning):
		// A core whose log pipe cannot be handed over would die on its next write.
		logger.Warning("hand xray over, restarting it instead:", err)
		_ = server.StopXray()
	}
	service.CloseTrafficLog()
	_ = database.CloseDB()
	err = syscall.Exec(exe, os.Args, env)
	logger.Error("exec of the new panel binary failed:", err)
	os.Exit(1)
	return err
}
