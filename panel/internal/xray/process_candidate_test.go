package xray

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestPreparedConfigPrivateFileAndTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell helper requires POSIX")
	}
	dir := t.TempDir()
	active := filepath.Join(dir, "config.json")
	if err := os.WriteFile(active, []byte("last-working"), 0600); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(dir, "core")
	if err := os.WriteFile(helper, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{InboundConfigs: []InboundConfig{{Tag: "relay", TuicRelay: true, TuicInboundID: 3}}}
	stage, err := prepareConfigAt(context.Background(), cfg, helper, dir)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(stage.path)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("private stage mode: %v %v", st, err)
	}
	if !stage.config.InboundConfigs[0].TuicRelay || stage.config.InboundConfigs[0].TuicInboundID != 3 {
		t.Fatal("relay metadata lost")
	}
	stage.Close()
	if _, err := os.Stat(stage.path); !os.IsNotExist(err) {
		t.Fatal("staged file not cleaned")
	}
	prior, _ := os.ReadFile(active)
	if string(prior) != "last-working" {
		t.Fatal("preflight overwrote active file")
	}
	if err := os.WriteFile(helper, []byte("#!/bin/sh\nexec sleep 10\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := prepareConfigAt(ctx, cfg, helper, dir); err == nil || !strings.Contains(err.Error(), "deadline") {
		t.Fatalf("preflight timeout: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("timeout did not terminate helper")
	}
	matches, _ := filepath.Glob(filepath.Join(dir, ".candidate-*"))
	if len(matches) > 0 {
		t.Fatal("failed preflight leaked staged config")
	}
}

func TestConcurrentPreparedProcessStartHasOneChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell helper requires POSIX")
	}
	dir := t.TempDir()
	t.Setenv("XUI_BIN_FOLDER", dir)
	t.Setenv("XUI_LOG_FOLDER", t.TempDir())
	helper := filepath.Join(dir, GetBinaryName())
	if err := os.WriteFile(helper, []byte("#!/bin/sh\ncase \"$1\" in\nrun) exit 0;;\n-version) echo 'Xray test-fixture';;\n-c) exec sleep 60;;\nesac\n"), 0700); err != nil {
		t.Fatal(err)
	}
	stage, err := PrepareConfig(context.Background(), &Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	p := stage.NewProcess()
	defer p.Stop()
	results := make(chan error, 2)
	go func() { results <- p.Start() }()
	go func() { results <- p.Start() }()
	a, b := <-results, <-results
	if (a == nil) == (b == nil) || !p.IsRunning() {
		t.Fatalf("expected exactly one started child, got %v %v", a, b)
	}
}
