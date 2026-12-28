package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func stagedTestFixture(t *testing.T) (*XrayService, func(string, string), string) {
	t.Helper()
	bin := os.Getenv("LIFE_TEST_XRAY_BINARY")
	if bin == "" {
		t.Skip("set LIFE_TEST_XRAY_BINARY to a local Xray executable")
	}
	setupConflictDB(t)
	dir := t.TempDir()
	t.Setenv("XUI_BIN_FOLDER", dir)
	t.Setenv("XUI_LOG_FOLDER", t.TempDir())
	data, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, xray.GetBinaryName()), data, 0700); err != nil {
		t.Fatal(err)
	}
	// Refuse to interfere with any process owned by other test fixtures.
	if p := currentXrayProcess(); p != nil && p.IsRunning() {
		t.Fatal("unexpected active test core")
	}
	prev, result := xrayState.snapshot()
	prevHeld := xrayState.heldBackReason()
	wasStopped := isManuallyStopped.Load()
	oldVerify := verifyXrayCandidate
	oldPromote := promoteXrayCandidate
	oldRejection := rejectedXrayCandidate
	rejectedXrayCandidate = restartRejection{}
	t.Cleanup(func() {
		verifyXrayCandidate = oldVerify
		promoteXrayCandidate = oldPromote
		rejectedXrayCandidate = oldRejection
		if p := currentXrayProcess(); p != nil && p.IsRunning() {
			_ = p.Stop()
		}
		if p := xrayState.launchingProcess(); p != nil && p.IsRunning() {
			_ = p.Stop()
		}
		xrayState.mu.Lock()
		xrayState.process = prev
		xrayState.result = result
		xrayState.heldBack = prevHeld
		xrayState.launching = nil
		xrayState.mu.Unlock()
		isManuallyStopped.Store(wasStopped)
	})
	xrayState.replace(nil)
	isManuallyStopped.Store(false)
	port := freeLoopbackPort(t)
	set := func(loglevel, protocol string) {
		t.Helper()
		raw := fmt.Sprintf(`{"log":{"loglevel":%q},"dns":{"servers":["localhost"]},"api":{"tag":"api","services":["HandlerService","StatsService"]},"inbounds":[{"listen":"127.0.0.1","port":%d,"tag":"api","protocol":"tunnel","settings":{"address":"127.0.0.1"}}],"outbounds":[{"tag":"direct","protocol":%q}],"stats":{},"routing":{"rules":[{"type":"field","inboundTag":["api"],"outboundTag":"api"}]}}`, loglevel, port, protocol)
		if err := (&SettingService{}).saveSetting("xrayTemplateConfig", raw); err != nil {
			t.Fatal(err)
		}
	}
	return &XrayService{}, set, filepath.Join(dir, "config.json")
}

func TestStagedXrayRestartPreflightAndRecovery(t *testing.T) {
	svc, set, activePath := stagedTestFixture(t)
	set("error", "invalid-protocol")
	if err := svc.RestartXray(true); err == nil {
		t.Fatal("first boot accepted invalid preflight")
	}
	if _, err := os.Stat(activePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid first boot wrote active config: %v", err)
	}
	set("error", "freedom")
	if err := svc.RestartXray(true); err != nil {
		t.Fatal(err)
	}
	first := currentXrayProcess()
	if first == nil || !first.IsRunning() {
		t.Fatal("verified child absent")
	}
	firstPID := first.PID()
	priorBytes, err := os.ReadFile(activePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RestartXray(false); err != nil || currentXrayProcess() != first {
		t.Fatalf("unchanged config restarted: %v", err)
	}
	set("error", "invalid-protocol")
	if err := svc.RestartXray(true); err == nil {
		t.Fatal("invalid config accepted")
	}
	if currentXrayProcess() != first || first.PID() != firstPID {
		t.Fatal("preflight stopped healthy authorized core")
	}
	actual, _ := os.ReadFile(activePath)
	if string(actual) != string(priorBytes) {
		t.Fatal("preflight clobbered active config")
	}

	set("warning", "freedom")
	actualVerify := verifyXrayCandidate
	verifyCalls := 0
	verifyXrayCandidate = func(ctx context.Context, p *xray.Process) error {
		verifyCalls++
		if verifyCalls == 1 {
			return errors.New("injected startup timeout")
		}
		return actualVerify(ctx, p)
	}
	if err := svc.RestartXray(true); err == nil {
		t.Fatal("replacement failure was not reported")
	}
	restored := currentXrayProcess()
	if restored == first || restored == nil || !restored.IsRunning() {
		t.Fatal("prior core not restored")
	}
	if verifyCalls != 2 {
		t.Fatalf("want one candidate and one rollback, got %d", verifyCalls)
	}
	actual, _ = os.ReadFile(activePath)
	if string(actual) != string(priorBytes) {
		t.Fatal("rollback did not restore prior snapshot")
	}
	if !strings.Contains(svc.GetHeldBackConfig(), "restored") {
		t.Fatal("held-back status missing")
	}
	if first.IsRunning() {
		t.Fatal("old child still running")
	}

	verifyCalls = 0
	verifyXrayCandidate = func(context.Context, *xray.Process) error {
		verifyCalls++
		return errors.New("injected readiness failure")
	}
	if err := svc.RestartXray(true); err == nil || !strings.Contains(err.Error(), "restore prior") {
		t.Fatalf("failed rollback not reported: %v", err)
	}
	if svc.IsXrayRunning() || xrayState.launchingProcess() != nil {
		t.Fatal("failed rollback left an active candidate")
	}
	if verifyCalls != 2 {
		t.Fatalf("expected exactly two attempts, got %d", verifyCalls)
	}
}

func TestStagedXrayManualStopCancelsCandidate(t *testing.T) {
	svc, set, _ := stagedTestFixture(t)
	set("error", "freedom")
	entered := make(chan struct{})
	verifyXrayCandidate = func(ctx context.Context, _ *xray.Process) error {
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	}
	done := make(chan error, 1)
	go func() { done <- svc.RestartXray(true) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("candidate never started")
	}
	stopped := make(chan error, 1)
	go func() { stopped <- svc.StopXray() }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled candidate promoted")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("restart not cancelled")
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("manual stop deadlocked")
	}
	if svc.IsXrayRunning() || xrayState.launchingProcess() != nil {
		t.Fatal("cancelled child still running")
	}
}

func TestRestartWaitsForTrafficWriteWithoutLifecycleLock(t *testing.T) {
	svc, set, _ := stagedTestFixture(t)
	set("error", "freedom")
	entered, release, writerDone := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		WithXrayTrafficWrite(func() { close(entered); <-release; lock.Lock(); lock.Unlock() })
		close(writerDone)
	}()
	<-entered
	restarted := make(chan error, 1)
	go func() { restarted <- svc.RestartXray(true) }()
	close(release)
	select {
	case <-writerDone:
	case <-time.After(3 * time.Second):
		t.Fatal("traffic commit could not acquire lifecycle lock")
	}
	select {
	case err := <-restarted:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("restart deadlocked")
	}
}

func TestPriorRetentionRejectsRevokedOrRotatedInbound(t *testing.T) {
	prior := configFromInbounds(t, `{"tag":"a","port":10111,"protocol":"vless","settings":{"clients":[{"email":"same","id":"previous"}]}}`)
	revoked := configFromInbounds(t, ``)
	rotated := configFromInbounds(t, `{"tag":"a","port":10111,"protocol":"vless","settings":{"clients":[{"email":"same","id":"new"}]}}`)
	additive := configFromInbounds(t, `{"tag":"a","port":10111,"protocol":"vless","settings":{"clients":[{"email":"same","id":"previous"}]}},{"tag":"b","port":10112,"protocol":"vless","settings":{}}`)
	if mayRetainPriorConfig(prior, revoked) || mayRetainPriorConfig(prior, rotated) {
		t.Fatal("revoked credential remains authorized")
	}
	if !mayRetainPriorConfig(prior, additive) {
		t.Fatal("unchanged prior inbound rejected for additive change")
	}
	additionalClient := configFromInbounds(t, `{"tag":"a","port":10111,"protocol":"vless","settings":{"clients":[{"email":"same","id":"previous"},{"email":"new","id":"additional"}]}}`)
	if !mayRetainPriorConfig(prior, additionalClient) {
		t.Fatal("existing credential safely retained when new credential added")
	}
	unauthorizedPolicy := configFromInbounds(t, `{"tag":"a","port":10111,"protocol":"vless","settings":{"clients":[{"email":"same","id":"previous"}],"decryption":"different"}}`)
	if mayRetainPriorConfig(prior, unauthorizedPolicy) {
		t.Fatal("changed non-credential authorization settings accepted")
	}

}

func TestStagedXrayHotApplyAndRevokedCredentialFailure(t *testing.T) {
	svc, set, _ := stagedTestFixture(t)
	set("error", "freedom")
	if err := svc.RestartXray(true); err != nil {
		t.Fatal(err)
	}
	prev := currentXrayProcess()
	template, err := (&SettingService{}).GetXrayConfigTemplate()
	if err != nil {
		t.Fatal(err)
	}
	template = strings.Replace(template, `{"tag":"direct","protocol":"freedom"}`, `{"tag":"direct","protocol":"freedom"},{"tag":"second","protocol":"freedom"}`, 1)
	if err := (&SettingService{}).saveSetting("xrayTemplateConfig", template); err != nil {
		t.Fatal(err)
	}
	if err := svc.RestartXray(false); err != nil {
		t.Fatal(err)
	}
	if currentXrayProcess() != prev {
		t.Fatal("hot outbound addition restarted the core")
	}
	if !strings.Contains(string(prev.GetConfig().OutboundConfigs), "second") {
		t.Fatal("hot outbound missing")
	}
	// Remove the previous listener and introduce an invalid outbound. No revoked
	// listener may remain serving just to preserve availability.
	template = strings.Replace(template, `"protocol":"tunnel"`, `"protocol":"invalid-inbound"`, 1)
	if err := (&SettingService{}).saveSetting("xrayTemplateConfig", template); err != nil {
		t.Fatal(err)
	}
	if err := svc.RestartXray(true); err == nil {
		t.Fatal("invalid replacement accepted")
	}
	if prev.IsRunning() {
		t.Fatal("prior unauthorized inbound still running")
	}
}

func TestCandidateRetryBackoffIsConfigScoped(t *testing.T) {
	previous := rejectedXrayCandidate
	defer func() { rejectedXrayCandidate = previous }()
	rejectedXrayCandidate = restartRejection{}
	a := configFromInbounds(t, `{"tag":"a","port":10111,"protocol":"socks"}`)
	b := configFromInbounds(t, `{"tag":"b","port":10112,"protocol":"socks"}`)
	recordCandidateRejection(a)
	if !candidateDeferred(a) || candidateDeferred(b) {
		t.Fatal("candidate cooldown not scoped")
	}
	rejectedXrayCandidate.until = time.Now().Add(-time.Second)
	if candidateDeferred(a) {
		t.Fatal("candidate remained blocked after backoff")
	}
}

func TestTrafficWriteFailureRetriesOnlyFailedFamily(t *testing.T) {
	old := map[string]int64{"inbound>>>a>>>traffic>>>uplink": 5, "user>>>u>>>traffic>>>uplink": 8, "outbound>>>b>>>traffic>>>uplink": 4}
	current := map[string]int64{"inbound>>>a>>>traffic>>>uplink": 9, "user>>>u>>>traffic>>>uplink": 12, "outbound>>>b>>>traffic>>>uplink": 11, "outbound>>>new>>>traffic>>>downlink": 4}
	restoreTrafficFamilies(current, old, true, false)
	if current["inbound>>>a>>>traffic>>>uplink"] != 9 || current["user>>>u>>>traffic>>>uplink"] != 12 || current["outbound>>>b>>>traffic>>>uplink"] != 4 {
		t.Fatalf("incorrect retry baseline %v", current)
	}
	if _, ok := current["outbound>>>new>>>traffic>>>downlink"]; ok {
		t.Fatal("new stat on failed family was not reset")
	}
}

func TestStagedXrayOccupiedListenerRestoresPrior(t *testing.T) {
	svc, set, _ := stagedTestFixture(t)
	set("error", "freedom")
	if err := svc.RestartXray(true); err != nil {
		t.Fatal(err)
	}
	before := currentXrayProcess()
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	port := occupied.Addr().(*net.TCPAddr).Port
	template, err := (&SettingService{}).GetXrayConfigTemplate()
	if err != nil {
		t.Fatal(err)
	}
	template = strings.Replace(template, `],"outbounds"`, fmt.Sprintf(`,{"listen":"127.0.0.1","port":%d,"tag":"occupied","protocol":"socks","settings":{"auth":"noauth"}}],"outbounds"`, port), 1)
	if err := (&SettingService{}).saveSetting("xrayTemplateConfig", template); err != nil {
		t.Fatal(err)
	}
	if err := svc.RestartXray(true); err == nil {
		t.Fatal("candidate acquired foreign listener")
	}
	restored := currentXrayProcess()
	if restored == nil || !restored.IsRunning() || restored == before {
		t.Fatal("real bind failure did not restore prior core")
	}
	if !strings.Contains(svc.GetHeldBackConfig(), "restored") {
		t.Fatal("bind failure held-back not exposed")
	}
}
