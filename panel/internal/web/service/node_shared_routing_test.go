package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func sharedFixtureRules(t *testing.T, data string) []json.RawMessage {
	t.Helper()
	var rules []json.RawMessage
	if err := json.Unmarshal([]byte(data), &rules); err != nil {
		t.Fatal(err)
	}
	return rules
}

func TestSharedRoutingSelectionCAS(t *testing.T) {
	setupConflictDB(t)
	db := database.GetDB()
	a := model.Node{Name: "a", Address: "a.example", Port: 443}
	b := model.Node{Name: "b", Address: "b.example", Port: 443}
	for _, n := range []*model.Node{&a, &b} {
		if err := db.Create(n).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := NodeService{}
	rule := sharedFixtureRules(t, `[{"domain":["domain:example.org"],"outboundTag":"direct"}]`)
	if err := svc.SaveSharedRouting(SharedRoutingPlan{NodeIDs: []int{a.Id}, Rules: rule}); err != nil {
		t.Fatal(err)
	}
	plan, err := svc.SharedRoutingPlan()
	if err != nil || len(plan.NodeIDs) != 1 || plan.NodeIDs[0] != a.Id || len(plan.Nodes) != 1 {
		t.Fatalf("unexpected plan %+v %v", plan, err)
	}
	if err = svc.SaveSharedRouting(SharedRoutingPlan{NodeIDs: []int{b.Id}, Rules: rule}); err == nil {
		t.Fatal("stale revision accepted")
	}
	if err = svc.SaveSharedRouting(SharedRoutingPlan{Revision: plan.Revision, NodeIDs: []int{b.Id}, Rules: rule}); err != nil {
		t.Fatal(err)
	}
	plan, err = svc.SharedRoutingPlan()
	if err != nil || len(plan.NodeIDs) != 1 || plan.NodeIDs[0] != b.Id || len(plan.Nodes) != 2 {
		t.Fatalf("unexpected reassignment %+v %v", plan, err)
	}
	if plan.Nodes[0].Selected || plan.Nodes[0].Rules != "[]" || plan.Nodes[0].State != "pending" {
		t.Fatal("deselection did not persist clearing tombstone")
	}
}

func TestSharedRoutingOverlayPreservesLocalAndSkipsMissing(t *testing.T) {
	cfg := &xray.Config{RouterConfig: []byte(`{"domainStrategy":"AsIs","rules":[{"ruleTag":"protected","inboundTag":["panel-egress"],"outboundTag":"direct"},{"inboundTag":["api"],"outboundTag":"api"},{"ruleTag":"local","domain":["domain:local.example"],"outboundTag":"direct"},{"ruleTag":"catchall","network":"tcp,udp","outboundTag":"direct"}]}`), OutboundConfigs: []byte(`[{"protocol":"freedom","tag":"direct"}]`), InboundConfigs: []xray.InboundConfig{{Tag: "in-1"}}}
	rules := sharedFixtureRules(t, `[{"inboundTag":["in-1"],"domain":["domain:shared.test"],"outboundTag":"direct"},{"inboundTag":["missing"],"outboundTag":"direct"},{"domain":["domain:bad.test"],"outboundTag":"missing"},{"port":"nonsense","outboundTag":"direct"}]`)
	normalized, err := normalizeSharedRules(rules)
	if err != nil {
		t.Fatal(err)
	}
	key := receivedRoutingKey("master")
	if err = mergeSharedRouting(cfg, []model.NodeSharedRouting{{Key: key, Rules: normalized}}, 3); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Rules          []map[string]any `json:"rules"`
		DomainStrategy string           `json:"domainStrategy"`
	}
	if err = json.Unmarshal(cfg.RouterConfig, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Rules) != 5 || got.Rules[0]["ruleTag"] != "protected" || got.Rules[1]["outboundTag"] != "api" || got.Rules[2]["ruleTag"] != routingRuleTag(key, 0) || got.Rules[3]["ruleTag"] != "local" || got.Rules[4]["ruleTag"] != "catchall" || got.DomainStrategy != "AsIs" {
		t.Fatalf("unexpected overlay: %s", cfg.RouterConfig)
	}
	if skipped := sharedRoutingSkipped(cfg, key, normalized); len(skipped) != 3 {
		t.Fatalf("skips=%v", skipped)
	}
	changed := strings.Replace(normalized, "shared.test", "new.test", 1)
	if skipped := sharedRoutingSkipped(cfg, key, changed); len(skipped) != 4 {
		t.Fatalf("old revision falsely acknowledged: %v", skipped)
	}
	if skipped := sharedRoutingSkipped(cfg, key, "[]"); len(skipped) != 1 {
		t.Fatalf("old rule survives removal: %v", skipped)
	}
	if _, err = normalizeSharedRules(sharedFixtureRules(t, `[{"domain":["example"],"outboundTag":"direct","webhook":{"url":"http://example.test/"}}]`)); err == nil {
		t.Fatal("network callback accepted")
	}
}

func TestSharedRoutingReceiverRejectsStaleAndConflictWhileStopped(t *testing.T) {
	setupConflictDB(t)
	svc := NodeService{}
	push := runtime.SharedRoutingPush{MasterGuid: "master", Revision: 10, Rules: sharedFixtureRules(t, `[{"domain":["domain:example.org"],"outboundTag":"direct"}]`)}
	ack, err := svc.ApplySharedRouting(push)
	if err != nil || ack.State != "pending" || ack.AppliedRevision != 0 {
		t.Fatalf("stopped node claims application: %+v %v", ack, err)
	}
	if _, err = svc.ApplySharedRouting(push); err != nil {
		t.Fatal("idempotent retry rejected", err)
	}
	push.Revision = 9
	if _, err = svc.ApplySharedRouting(push); err == nil {
		t.Fatal("stale accepted")
	}
	push.Revision = 10
	push.Rules = nil
	if _, err = svc.ApplySharedRouting(push); err == nil {
		t.Fatal("same revision changed list accepted")
	}
	push.Revision = 11
	if _, err = svc.ApplySharedRouting(push); err != nil {
		t.Fatal(err)
	}
	var row model.NodeSharedRouting
	if err = database.GetDB().First(&row, "key = ?", receivedRoutingKey("master")).Error; err != nil || row.Rules != "[]" {
		t.Fatalf("clear not persisted %+v %v", row, err)
	}
}

func TestSharedRoutingRetryCASAndRestoredPeer(t *testing.T) {
	setupConflictDB(t)
	db := database.GetDB()
	svc := NodeService{}
	var requests int
	var offline = true
	var editInFlight = false
	var n model.Node
	var plan SharedRoutingPlan
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if offline {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		var push runtime.SharedRoutingPush
		if err := json.NewDecoder(r.Body).Decode(&push); err != nil {
			t.Error(err)
			return
		}
		if editInFlight {
			editInFlight = false
			if err := svc.SaveSharedRouting(SharedRoutingPlan{Revision: plan.Revision, NodeIDs: []int{n.Id}, Rules: sharedFixtureRules(t, `[{"domain":["new.example"],"outboundTag":"direct"}]`)}); err != nil {
				t.Error(err)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": runtime.SharedRoutingResult{State: "applied", Revision: push.Revision, AppliedRevision: push.Revision}})
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	n = model.Node{Name: "peer", Address: u.Hostname(), Port: port, Scheme: "http", ApiToken: "synthetic-token", AllowPrivateAddress: true, Enable: true}
	if err := db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}
	rt := runtime.NewRemote(&n, nil)
	if err := svc.SaveSharedRouting(SharedRoutingPlan{NodeIDs: []int{n.Id}, Rules: sharedFixtureRules(t, `[{"domain":["old.example"],"outboundTag":"direct"}]`)}); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReconcileSharedRouting(context.Background(), rt, &n); err == nil {
		t.Fatal("offline unexpectedly acknowledged")
	}
	plan, _ = svc.SharedRoutingPlan()
	if plan.Nodes[0].State != "error" || plan.Nodes[0].AppliedRevision != 0 {
		t.Fatalf("offline status %+v", plan.Nodes)
	}
	if err := svc.ReconcileSharedRouting(context.Background(), rt, &n); err != nil || requests != 1 {
		t.Fatal("retry not bounded", err, requests)
	}
	resetAttempt := func() {
		if err := db.Model(&model.NodeSharedRouting{}).Where("node_id = ?", n.Id).Update("last_attempt", 0).Error; err != nil {
			t.Fatal(err)
		}
	}
	resetAttempt()
	offline = false
	editInFlight = true
	if err := svc.ReconcileSharedRouting(context.Background(), rt, &n); err != nil {
		t.Fatal(err)
	}
	updated, _ := svc.SharedRoutingPlan()
	if updated.Revision <= plan.Revision || updated.Nodes[0].AppliedRevision != 0 || updated.Nodes[0].State != "pending" {
		t.Fatal("stale acknowledgement overwrote newer intent", updated)
	}
	if err := svc.ReconcileSharedRouting(context.Background(), rt, &n); err != nil {
		t.Fatal(err)
	}
	applied, _ := svc.SharedRoutingPlan()
	if applied.Nodes[0].AppliedRevision != applied.Revision {
		t.Fatal("new revision not delivered", applied)
	}
	resetAttempt()
	if err := svc.ReconcileSharedRouting(context.Background(), rt, &n); err != nil || requests != 4 {
		t.Fatal("restored-peer replay not performed", err, requests)
	}
}

func TestNodeConfigSyncErrorCAS(t *testing.T) {
	setupConflictDB(t)
	db := database.GetDB()
	node := model.Node{Name: "peer", Address: "peer.example", Port: 443}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	svc := NodeService{}
	if err := svc.MarkNodeDirty(node.Id); err != nil {
		t.Fatal(err)
	}
	_, _, _, oldRev, err := svc.NodeSyncState(node.Id)
	if err != nil {
		t.Fatal(err)
	}
	if err = svc.MarkNodeDirty(node.Id); err != nil {
		t.Fatal(err)
	}
	_, _, _, newRev, err := svc.NodeSyncState(node.Id)
	if err != nil || newRev <= oldRev {
		t.Fatal("revision not monotonic", oldRev, newRev, err)
	}
	if err = svc.RecordConfigSyncFailure(node.Id, oldRev, &runtime.NodeConfigPushError{Code: "INBOUND_VALIDATION_FAILED"}); err != nil {
		t.Fatal(err)
	}
	if err = db.First(&node, node.Id).Error; err != nil || node.ConfigSyncError != "" {
		t.Fatal("stale diagnostic persisted", node.ConfigSyncError, err)
	}
	if err = svc.RecordConfigSyncFailure(node.Id, newRev, &runtime.NodeConfigPushError{Code: "INBOUND_VALIDATION_FAILED"}); err != nil {
		t.Fatal(err)
	}
	if err = db.First(&node, node.Id).Error; err != nil || !strings.Contains(node.ConfigSyncError, "INBOUND_VALIDATION_FAILED") {
		t.Fatal("diagnostic missing", node.ConfigSyncError, err)
	}
	if err = svc.ClearNodeDirty(node.Id, newRev); err != nil {
		t.Fatal(err)
	}
	if err = db.First(&node, node.Id).Error; err != nil || node.ConfigDirty || node.ConfigSyncError != "" {
		t.Fatal("ack did not clear exact revision", node, err)
	}
}

func TestDeleteNodeRequiresOverlayCleared(t *testing.T) {
	setupConflictDB(t)
	db := database.GetDB()
	n := model.Node{Name: "peer", Address: "peer.example", Port: 443}
	if err := db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}
	svc := NodeService{}
	if err := svc.SaveSharedRouting(SharedRoutingPlan{NodeIDs: []int{n.Id}, Rules: sharedFixtureRules(t, `[{"domain":["example"],"outboundTag":"direct"}]`)}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(n.Id); err == nil {
		t.Fatal("node with active overlay deleted")
	}
	plan, _ := svc.SharedRoutingPlan()
	if err := svc.SaveSharedRouting(SharedRoutingPlan{Revision: plan.Revision}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(n.Id); err == nil {
		t.Fatal("node without clearing acknowledgement deleted")
	}
	plan, _ = svc.SharedRoutingPlan()
	if err := db.Model(&model.NodeSharedRouting{}).Where("node_id = ?", n.Id).Updates(map[string]any{"applied_revision": plan.Revision, "state": "applied"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(n.Id); err != nil {
		t.Fatal(err)
	}
	plan, err := svc.SharedRoutingPlan()
	if err != nil || len(plan.Nodes) != 0 {
		t.Fatal("orphaned master routing state", plan, err)
	}
}
