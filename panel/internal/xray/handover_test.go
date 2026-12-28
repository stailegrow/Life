//go:build linux

package xray

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A panel image execs its successor: the core it supervises must keep its pid,
// keep its log pipe open, and stay stoppable by the new image.
func TestHandedOverCoreSurvivesThePanelExec(t *testing.T) {
	dir := t.TempDir()
	result := filepath.Join(dir, "result")
	cmd := exec.Command(os.Args[0], "-test.run=TestHandoverHelper", "--", "panel")
	cmd.Env = append(os.Environ(), "XRAY_HANDOVER_HELPER=1", "XRAY_HANDOVER_RESULT="+result, "XUI_LOG_FOLDER="+dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("panel helper: %v\n%s", err, out)
	}
	got, err := os.ReadFile(result)
	if err != nil {
		t.Fatalf("no result from the exec'd panel: %v\n%s", err, out)
	}
	fields := strings.Fields(string(got))
	if len(fields) != 4 || fields[0] != fields[1] || fields[2] != "logging" || fields[3] != "stopped" {
		t.Fatalf("result = %q, want the same core pid before and after exec, still logging, then stopped", got)
	}
}

func helperMode() string {
	for i, arg := range os.Args {
		if arg == "--" && i+1 < len(os.Args) {
			return os.Args[i+1]
		}
	}
	return ""
}

func waitForLine(p *process, prefix string, after string) bool {
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if line := p.logWriter.LastLine(); strings.HasPrefix(line, prefix) && line != after {
			return true
		}
	}
	return false
}

func TestHandoverHelper(t *testing.T) {
	if os.Getenv("XRAY_HANDOVER_HELPER") != "1" {
		return
	}
	switch helperMode() {
	case "core":
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM)
		for i := 0; ; i++ {
			select {
			case <-sig:
				os.Exit(0)
			case <-time.After(20 * time.Millisecond):
				fmt.Printf("tick %d\n", i)
			}
		}
	case "panel":
		p := newProcess(nil)
		core := exec.Command(os.Args[0], "-test.run=TestHandoverHelper", "--", "core")
		if err := p.startLogged(core); err != nil {
			t.Fatal(err)
		}
		if !waitForLine(p, "tick ", "") {
			t.Fatal("core never logged")
		}
		h, err := (&Process{p}).Detach()
		if err != nil {
			t.Fatal(err)
		}
		env := append(os.Environ(), h.Env(), fmt.Sprintf("XRAY_HANDOVER_PID=%d", core.Process.Pid))
		t.Fatal(syscall.Exec(os.Args[0], []string{os.Args[0], "-test.run=TestHandoverHelper", "--", "adopter"}, env))
	case "adopter":
		h, ok := TakeHandover()
		if !ok {
			t.Fatal("no handover in the environment")
		}
		if _, still := os.LookupEnv(HandoverEnv); still {
			t.Fatal("handover left in the environment for children to inherit")
		}
		p, err := Adopt(nil, h)
		if err != nil {
			t.Fatal(err)
		}
		state := "silent"
		if last := p.logWriter.LastLine(); waitForLine(p.process, "tick ", last) {
			state = "logging"
		}
		stopped := "running"
		if err := p.Stop(); err == nil && !p.IsRunning() {
			stopped = "stopped"
		}
		line := fmt.Sprintf("%s %d %s %s", os.Getenv("XRAY_HANDOVER_PID"), h.Pid, state, stopped)
		if err := os.WriteFile(os.Getenv("XRAY_HANDOVER_RESULT"), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
