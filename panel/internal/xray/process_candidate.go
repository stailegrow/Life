package xray

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// PreparedConfig is a private staged snapshot tested with the exact installed core.
// It never replaces config.json until the candidate is verified and promoted.
type PreparedConfig struct {
	path   string
	config *Config
}

// PrepareConfig performs the installed core's configuration test with a bounded
// deadline. Configurations contain credentials; the staged file is always 0600.
func PrepareConfig(ctx context.Context, cfg *Config) (*PreparedConfig, error) {
	if err := os.MkdirAll(config.GetLogFolder(), 0770); err != nil {
		return nil, fmt.Errorf("prepare Xray log folder: %w", err)
	}
	return prepareConfigAt(ctx, cfg, GetBinaryPath(), filepath.Dir(GetConfigPath()))
}

func prepareConfigAt(ctx context.Context, cfg *Config, binary, dir string) (*PreparedConfig, error) {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	snapshot := *cfg
	// Preserve non-serialized panel metadata (e.g. TUIC relay ownership) and
	// the original raw payloads used by hot-diff equality.
	snapshot.InboundConfigs = append([]InboundConfig(nil), cfg.InboundConfigs...)
	file, err := os.CreateTemp(dir, ".candidate-*.json")
	if err != nil {
		return nil, err
	}
	stage := &PreparedConfig{path: file.Name(), config: &snapshot}
	defer file.Close()
	if _, err = file.Write(data); err != nil {
		stage.Close()
		return nil, err
	}
	if err = file.Close(); err != nil {
		stage.Close()
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "run", "-test", "-config", stage.path)
	// Do not leak credentials in an external core's diagnostic. The rejected
	// configuration is still available in the local UI for correction.
	if err = cmd.Run(); err != nil {
		stage.Close()
		if ctx.Err() != nil {
			return nil, fmt.Errorf("Xray config preflight: %w", ctx.Err())
		}
		return nil, fmt.Errorf("Xray config preflight failed: %w", err)
	}
	return stage, nil
}

func (s *PreparedConfig) Close() {
	if s != nil && s.path != "" {
		_ = os.Remove(s.path)
	}
}

// NewPreparedProcess starts from the exact tested snapshot rather than
// overwriting the active configuration path with an unverified candidate.
func (s *PreparedConfig) NewProcess() *Process {
	p := NewTestProcess(s.config, s.path)
	p.preparedFile = true
	return p
}

// Promote publishes the verified snapshot atomically and makes future hot
// writes use the canonical path. A failed publication leaves the previous
// canonical config in place (except a post-rename sync failure, reconciled by
// the caller's recovery path).
func (p *Process) Promote() error {
	p.mu.RLock()
	path := p.configPath
	p.mu.RUnlock()
	if path == "" || path == GetConfigPath() {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err = writeFileAtomic(GetConfigPath(), data, 0600); err != nil {
		return err
	}
	p.mu.Lock()
	p.configPath = ""
	p.preparedFile = false
	p.mu.Unlock()
	_ = os.Remove(path)
	return nil
}

// PID is the OS identity of the current child. Never use a PID from an exited
// process: it may have already been reused.
func (p *Process) PID() int {
	if !p.IsRunning() {
		return 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

func (p *Process) Done() <-chan struct{} {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.done
}

// StartupDiagnostic is deliberately short; a raw Xray log may include private
// config values. Use the actual error class rather than dumping logs.
func (p *Process) StartupDiagnostic() string {
	if err := p.GetErr(); err != nil {
		return strings.TrimSpace(err.Error())
	}
	return "Xray child exited before readiness"
}
