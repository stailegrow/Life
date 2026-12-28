package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/outbound"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// restartTrafficGate orders process replacement after any in-flight local
// traffic sample and durable write. It must always be taken before lock:
// traffic maintenance itself can acquire lock while reconciling local users.
var restartTrafficGate sync.Mutex

// WithXrayTrafficWrite holds the restart gate across sampling and persistence,
// but callers must release it before any callbacks that request a restart.
func WithXrayTrafficWrite(write func()) {
	restartTrafficGate.Lock()
	defer restartTrafficGate.Unlock()
	write()
}

var trafficRuntime struct {
	sync.Mutex
	process      *xray.Process
	fresh        *xray.Process
	api          xray.XrayAPI
	beforeSample map[string]int64
}

func markManagedTrafficProcess(p *xray.Process) {
	trafficRuntime.Lock()
	defer trafficRuntime.Unlock()
	trafficRuntime.fresh = p
}

func sampleManagedTraffic(p *xray.Process) ([]*xray.Traffic, []*xray.ClientTraffic, error) {
	trafficRuntime.Lock()
	defer trafficRuntime.Unlock()
	if p == nil || !p.IsRunning() {
		return nil, nil, ErrXrayNotRunning
	}
	if trafficRuntime.process != p {
		trafficRuntime.api.Close()
		trafficRuntime.api.StatsLastValues = nil
		// A fresh managed core starts at zero; don't discard its first sample.
		// An adopted core can have counters from before panel startup, so baseline it.
		if trafficRuntime.fresh == p {
			trafficRuntime.api.StatsLastValues = map[string]int64{"__uvi_new_core": 0}
		}
		trafficRuntime.process = p
	}
	if err := trafficRuntime.api.Init(p.GetAPIPort()); err != nil {
		return nil, nil, err
	}
	defer trafficRuntime.api.Close()
	trafficRuntime.beforeSample = maps.Clone(trafficRuntime.api.StatsLastValues)
	traffics, clients, err := trafficRuntime.api.GetTraffic()
	if err != nil {
		trafficRuntime.beforeSample = nil
	}
	return traffics, clients, err
}

// CompleteXrayTrafficWrite acknowledges the local sample's two independent
// durable commits. Restore only failed families, allowing the next sample to
// retry their deltas without double-counting the successfully written family.
// The caller holds restartTrafficGate across both the sample and this call.
func CompleteXrayTrafficWrite(inboundOK, outboundOK bool) {
	trafficRuntime.Lock()
	defer trafficRuntime.Unlock()
	before := trafficRuntime.beforeSample
	trafficRuntime.beforeSample = nil
	if before == nil || inboundOK && outboundOK {
		return
	}
	restoreTrafficFamilies(trafficRuntime.api.StatsLastValues, before, inboundOK, outboundOK)
}

func restoreTrafficFamilies(current, before map[string]int64, inboundOK, outboundOK bool) {
	failed := func(key string) bool {
		return !inboundOK && (strings.HasPrefix(key, "inbound>>>") || strings.HasPrefix(key, "user>>>")) || !outboundOK && strings.HasPrefix(key, "outbound>>>")
	}
	for key := range current {
		if failed(key) {
			if value, ok := before[key]; ok {
				current[key] = value
			} else {
				delete(current, key)
			}
		}
	}
	for key, value := range before {
		if failed(key) {
			current[key] = value
		}
	}
}

// flushBeforeReplacement runs outside the lifecycle lock, while the restart
// gate excludes concurrent traffic samples. Maintenance may itself take lock.
func (s *XrayService) flushBeforeReplacement(p *xray.Process) error {
	if p == nil || !p.IsRunning() {
		return nil
	}
	if p.GetAPIPort() <= 0 {
		return nil
	}
	traffics, clients, err := sampleManagedTraffic(p)
	if err != nil {
		return fmt.Errorf("drain old Xray counters: %w", err)
	}
	_, _, err = s.inboundService.AddTraffic(traffics, clients)
	if err != nil {
		CompleteXrayTrafficWrite(false, false)
		return fmt.Errorf("persist old Xray counters: %w", err)
	}
	err, _ = (&outbound.OutboundService{}).AddTraffic(traffics, clients)
	CompleteXrayTrafficWrite(true, err == nil)
	return err
}

// mayRetainPriorConfig is intentionally conservative: no stale inbound may
// survive a removal, disabled client, credential rotation or policy change.
// Additional listeners do not grant any previously unauthorized old access.
func mayRetainPriorConfig(prior, desired *xray.Config) bool {
	if prior == nil || desired == nil {
		return false
	}
	next := make(map[string]*xray.InboundConfig, len(desired.InboundConfigs))
	for i := range desired.InboundConfigs {
		ib := &desired.InboundConfigs[i]
		if _, duplicate := next[ib.Tag]; duplicate {
			return false
		}
		next[ib.Tag] = ib
	}
	for i := range prior.InboundConfigs {
		ib := &prior.InboundConfigs[i]
		if other, ok := next[ib.Tag]; !ok || !priorInboundAllowed(ib, other) {
			return false
		}
	}
	return true
}

// Only additive credential lists are exempted from exact inbound equality.
// Each existing effective credential (including UUID/password/key, address,
// flow and peer metadata) must appear unchanged. All non-credential settings
// and handler metadata must match, so an authorization change fails closed.
func priorInboundAllowed(prior, desired *xray.InboundConfig) bool {
	if prior.TuicRelay != desired.TuicRelay || prior.TuicInboundID != desired.TuicInboundID {
		return false
	}
	a, b := *prior, *desired
	a.Settings = nil
	b.Settings = nil
	if !a.Equals(&b) {
		// Previous config can be loaded from an indented persisted snapshot.
		// Compare canonical JSON rather than refusing a whitespace-only difference.
		aa, errA := json.Marshal(a)
		bb, errB := json.Marshal(b)
		if errA != nil || errB != nil || !bytes.Equal(aa, bb) {
			return false
		}
	}
	if reflect.DeepEqual(prior.Settings, desired.Settings) {
		return true
	}
	var old, next map[string]any
	decode := func(raw []byte, target *map[string]any) error {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		return d.Decode(target)
	}
	if decode(prior.Settings, &old) != nil || decode(desired.Settings, &next) != nil {
		return false
	}
	if len(old) != len(next) {
		return false
	}
	for key, value := range old {
		target, exists := next[key]
		if !exists {
			return false
		}
		switch key {
		case "clients", "users", "accounts", "peers":
			before, okA := value.([]any)
			after, okB := target.([]any)
			if !okA || !okB {
				if !reflect.DeepEqual(value, target) {
					return false
				}
				continue
			}
			// Canonical hashes keep the comparison linear even for large client lists.
			counts := make(map[[32]byte]int, len(after))
			for _, candidate := range after {
				raw, _ := json.Marshal(candidate)
				counts[sha256.Sum256(raw)]++
			}
			for _, credential := range before {
				raw, _ := json.Marshal(credential)
				hash := sha256.Sum256(raw)
				if counts[hash] == 0 {
					return false
				}
				counts[hash]--
			}

		default:
			if !reflect.DeepEqual(value, target) {
				return false
			}
		}
	}
	return true
}

var (
	prepareXrayCandidate = xray.PrepareConfig
	verifyXrayCandidate  = verifyPreparedStartup
	promoteXrayCandidate = func(p *xray.Process) error { return p.Promote() }
)

// launchPrepared is called only under lock. Track a candidate before exec;
// retain any un-reaped child after a stop failure to prevent duplicate starts.
func (s *XrayService) launchPrepared(ctx context.Context, stage *xray.PreparedConfig, validate func() error) (*xray.Process, error) {
	if child := xrayState.launchingProcess(); child != nil {
		if child.IsRunning() {
			return nil, errors.New("previous Xray candidate has not exited")
		}
		xrayState.clearLaunching(child)
	}
	p := stage.NewProcess()
	xrayState.setLaunching(p)
	if err := p.Start(); err != nil {
		xrayState.clearLaunching(p)
		return nil, err
	}
	cleanup := func(cause error) (*xray.Process, error) {
		stopErr := p.Stop()
		if !p.IsRunning() {
			xrayState.clearLaunching(p)
		}
		if errors.Is(stopErr, xray.ErrXrayNotRunning) {
			stopErr = nil
		}
		return nil, errors.Join(cause, stopErr)
	}
	if err := verifyXrayCandidate(ctx, p); err != nil {
		return cleanup(err)
	}
	if ctx.Err() != nil {
		return cleanup(ctx.Err())
	}
	if validate != nil {
		if err := validate(); err != nil {
			return cleanup(err)
		}
	}
	relayCtx, relayCancel := context.WithTimeout(ctx, 10*time.Second)
	err := publishTuicRelayBatch(relayCtx, p.GetConfig())
	relayCancel()
	if err != nil {
		return cleanup(err)
	}
	if ctx.Err() != nil {
		invalidateTuicRelayReadiness(p.GetConfig())
		return cleanup(ctx.Err())
	}
	if err := promoteXrayCandidate(p); err != nil {
		invalidateTuicRelayReadiness(p.GetConfig())
		return cleanup(fmt.Errorf("publish verified Xray configuration: %w", err))
	}
	if ctx.Err() != nil {
		invalidateTuicRelayReadiness(p.GetConfig())
		return cleanup(ctx.Err())
	}
	xrayState.clearLaunching(p)
	xrayState.replace(p)
	markManagedTrafficProcess(p)
	return p, nil
}

func (s *XrayService) recoverPrior(ctx context.Context, prior, desired *xray.Config, cause error) error {
	if ctx.Err() != nil || !mayRetainPriorConfig(prior, desired) {
		xrayState.holdBack("candidate rejected; prior config cannot be retained safely")
		return cause
	}
	// Rebuild authority after the failed startup, not just from the old snapshot:
	// credentials or node assignment may have changed concurrently.
	current, err := s.GetXrayConfig()
	if err != nil || !mayRetainPriorConfig(prior, current) {
		xrayState.holdBack("candidate rejected; prior authorization is no longer current")
		return errors.Join(cause, err)
	}
	stage, err := prepareXrayCandidate(ctx, prior)
	if err == nil {
		defer stage.Close()
		_, err = s.launchPrepared(ctx, stage, func() error {
			fresh, err := s.GetXrayConfig()
			if err != nil {
				return err
			}
			if !mayRetainPriorConfig(prior, fresh) {
				return errors.New("prior authorization changed during recovery")
			}
			return nil
		})
	}
	if err != nil {
		xrayState.holdBack("candidate and recovery failed; Xray is not ready")
		return errors.Join(cause, fmt.Errorf("restore prior Xray configuration: %w", err))
	}
	logger.Warning("Xray candidate failed; restored last authorized working config")
	xrayState.holdBack("candidate failed; last authorized working config restored")
	return cause
}

// Candidate cooldown is keyed to the exact generated config and installed
// binary version metadata. Force requests bypass it; other requests retry
// on a bounded schedule rather than disconnecting a restored core every tick.
type restartRejection struct {
	key      [32]byte
	failures int
	until    time.Time
}

var rejectedXrayCandidate restartRejection // guarded by lifecycle lock
func candidateKey(cfg *xray.Config) [32]byte {
	data, _ := json.Marshal(cfg)
	if stat, err := os.Stat(xray.GetBinaryPath()); err == nil {
		data = fmt.Appendf(data, "|%d|%d", stat.Size(), stat.ModTime().UnixNano())
	}
	return sha256.Sum256(data)
}
func recordCandidateRejection(cfg *xray.Config) {
	key := candidateKey(cfg)
	if rejectedXrayCandidate.key != key {
		rejectedXrayCandidate = restartRejection{key: key}
	}
	rejectedXrayCandidate.failures++
	delay := time.Duration(min(rejectedXrayCandidate.failures, 6)) * 30 * time.Second
	rejectedXrayCandidate.until = time.Now().Add(delay)
}
func candidateDeferred(cfg *xray.Config) bool {
	return rejectedXrayCandidate.key == candidateKey(cfg) && time.Now().Before(rejectedXrayCandidate.until)
}
