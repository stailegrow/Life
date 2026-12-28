package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
	"github.com/xtls/xray-core/infra/conf"
	"gorm.io/gorm"
)

const sharedRoutingMaxRules = 128
const sharedRoutingMaxBytes = 256 << 10

var sharedRouteMutationMu sync.Mutex

type SharedRoutingPlan struct {
	Revision       int64                     `json:"revision"`
	Rules          []json.RawMessage         `json:"rules"`
	NodeIDs        []int                     `json:"nodeIds"`
	Nodes          []model.NodeSharedRouting `json:"nodes,omitempty"`
	AvailableRules []json.RawMessage         `json:"availableRules,omitempty"`
}

func nodeRoutingKey(id int) string          { return "node:" + strconv.Itoa(id) }
func receivedRoutingKey(guid string) string { return "received:" + guid }
func validRoutingMaster(guid string) bool {
	if len(guid) == 0 || len(guid) > 128 {
		return false
	}
	for _, c := range guid {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// Validate list shape and reasonable limits before persisting or transporting it.
// Tags are namespaced in the receiving overlay to preserve local rule identity.
var sharedRuleMatchKeys = []string{"domain", "domains", "ip", "port", "sourcePort", "network", "source", "sourceIP", "user", "inboundTag", "protocol", "attrs", "localIP", "localPort", "vlessRoute", "process", "localOS"}

func normalizeSharedRules(raw []json.RawMessage) (string, error) {
	if len(raw) > sharedRoutingMaxRules {
		return "", fmt.Errorf("maximum %d shared rules", sharedRoutingMaxRules)
	}
	result := make([]json.RawMessage, 0, len(raw))
	size := 0
	for idx, r := range raw {
		size += len(r)
		if size > sharedRoutingMaxBytes {
			return "", errors.New("shared routing list too large")
		}
		var rule map[string]any
		if err := json.Unmarshal(r, &rule); err != nil || rule == nil {
			return "", fmt.Errorf("rule %d must be an object", idx+1)
		}
		if _, ok := rule["enabled"]; ok {
			if enabled, good := rule["enabled"].(bool); !good || !enabled {
				return "", fmt.Errorf("rule %d must be enabled", idx+1)
			}
			delete(rule, "enabled")
		}
		if v, ok := rule["type"]; ok && v != "field" {
			return "", fmt.Errorf("rule %d must be a field rule", idx+1)
		}
		rule["type"] = "field"
		outbound, _ := rule["outboundTag"].(string)
		balancer, _ := rule["balancerTag"].(string)
		if (outbound == "") == (balancer == "") {
			return "", fmt.Errorf("rule %d requires exactly one outboundTag or balancerTag", idx+1)
		}
		if v, ok := rule["inboundTag"]; ok {
			arr, ok := v.([]any)
			if !ok || len(arr) == 0 {
				return "", fmt.Errorf("rule %d inboundTag must be a nonempty array", idx+1)
			}
			for _, a := range arr {
				if tag, ok := a.(string); !ok || tag == "" {
					return "", fmt.Errorf("rule %d invalid inboundTag", idx+1)
				}
			}
		}
		// Require a genuine match; no implicit global catch-all via shared rules.
		hasMatch := false
		for _, k := range sharedRuleMatchKeys {
			if v, ok := rule[k]; ok && v != nil {
				switch x := v.(type) {
				case string:
					hasMatch = hasMatch || x != ""
				case []any:
					hasMatch = hasMatch || len(x) > 0
				case map[string]any:
					hasMatch = hasMatch || len(x) > 0
				default:
					hasMatch = true
				}
			}
		}
		if !hasMatch {
			return "", fmt.Errorf("rule %d has no match conditions", idx+1)
		}
		delete(rule, "ruleTag")
		// Network callbacks (webhooks), scripts and future unknown directives
		// are not part of the shared field-routing contract.
		for k := range rule {
			if k == "type" || k == "outboundTag" || k == "balancerTag" {
				continue
			}
			supported := false
			for _, key := range sharedRuleMatchKeys {
				if k == key {
					supported = true
					break
				}
			}
			if !supported {
				return "", fmt.Errorf("rule %d unsupported field %q", idx+1, k)
			}
		}
		encoded, err := json.Marshal(rule)
		if err != nil {
			return "", err
		}
		result = append(result, encoded)
	}
	encoded, err := json.Marshal(result)
	return string(encoded), err
}

func (s *NodeService) SharedRoutingPlan() (SharedRoutingPlan, error) {
	db := database.GetDB()
	out := SharedRoutingPlan{Rules: []json.RawMessage{}, NodeIDs: []int{}, Nodes: []model.NodeSharedRouting{}}
	var master model.NodeSharedRouting
	if err := db.First(&master, "key = ?", "master").Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return out, err
	}
	out.Revision = master.Revision
	if master.Rules != "" {
		if err := json.Unmarshal([]byte(master.Rules), &out.Rules); err != nil {
			return out, err
		}
	}
	if err := db.Where("node_id > 0").Order("node_id").Find(&out.Nodes).Error; err != nil {
		return out, err
	}
	for _, row := range out.Nodes {
		if row.Selected {
			out.NodeIDs = append(out.NodeIDs, row.NodeID)
		}
	}
	// Browser admin can pick from the master's enabled local rule inventory,
	// without retrieving unrelated outbounds or credentials from the template.
	if template, err := (&SettingService{}).GetXrayConfigTemplate(); err == nil {
		var config struct {
			Routing struct {
				Rules []json.RawMessage `json:"rules"`
			} `json:"routing"`
		}
		if json.Unmarshal([]byte(UnwrapXrayTemplateConfig(template)), &config) == nil {
			bytes := 0
			for _, rule := range config.Routing.Rules {
				if len(out.AvailableRules) >= sharedRoutingMaxRules || bytes+len(rule) > sharedRoutingMaxBytes {
					break
				}
				if _, err := normalizeSharedRules([]json.RawMessage{rule}); err != nil {
					continue
				}
				var fields map[string]any
				_ = json.Unmarshal(rule, &fields)
				if fields["outboundTag"] == "api" {
					continue
				}
				out.AvailableRules = append(out.AvailableRules, rule)
				bytes += len(rule)
			}
		}
	}
	return out, nil
}

func (s *NodeService) SaveSharedRouting(plan SharedRoutingPlan) error {
	rules, err := normalizeSharedRules(plan.Rules)
	if err != nil {
		return err
	}
	if len(plan.NodeIDs) > 500 {
		return errors.New("too many selected nodes")
	}
	selected := map[int]bool{}
	for _, id := range plan.NodeIDs {
		if id <= 0 || selected[id] {
			return errors.New("invalid or duplicate selected node")
		}
		selected[id] = true
	}
	sharedRouteMutationMu.Lock()
	defer sharedRouteMutationMu.Unlock()
	db := database.GetDB()
	return db.Transaction(func(tx *gorm.DB) error {
		var master model.NodeSharedRouting
		err := tx.First(&master, "key = ?", "master").Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if plan.Revision != master.Revision {
			return errors.New("shared routing revision changed; reload")
		}
		revision := time.Now().UnixMilli()
		if revision <= master.Revision {
			revision = master.Revision + 1
		}
		for id := range selected {
			var n model.Node
			if err := tx.First(&n, id).Error; err != nil {
				return fmt.Errorf("selected node %d not found", id)
			}
		}
		var rows []model.NodeSharedRouting
		if err := tx.Where("node_id > 0").Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			if !selected[row.NodeID] && !row.Selected {
				continue
			}
			row.Selected = selected[row.NodeID]
			row.Revision = revision
			row.Rules = rules
			if !row.Selected {
				row.Rules = "[]"
			}
			row.State = "pending"
			row.Detail = ""
			row.LastAttempt = 0
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
			delete(selected, row.NodeID)
		}
		for id := range selected {
			if err := tx.Create(&model.NodeSharedRouting{Key: nodeRoutingKey(id), NodeID: id, Selected: true, Revision: revision, Rules: rules, State: "pending"}).Error; err != nil {
				return err
			}
		}
		return tx.Save(&model.NodeSharedRouting{Key: "master", Revision: revision, Rules: rules}).Error
	})
}

// Avoid DB/network work for existing installations with no selected nodes.
// Even a fully applied desired state is periodically checked/replayed to a
// restored node. The CAS update must not acknowledge an older in-flight push.
func (s *NodeService) ReconcileSharedRouting(ctx context.Context, rt *runtime.Remote, n *model.Node) error {
	db := database.GetDB()
	var row model.NodeSharedRouting
	if err := db.First(&row, "key = ?", nodeRoutingKey(n.Id)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	// Keep deselection tombstones replayable for restored nodes.
	now := time.Now().Unix()
	if now-row.LastAttempt < 30 {
		return nil
	}
	claimed := db.Model(&model.NodeSharedRouting{}).Where("key = ? AND revision = ? AND last_attempt = ?", row.Key, row.Revision, row.LastAttempt).Update("last_attempt", now)
	if claimed.Error != nil {
		return claimed.Error
	}
	if claimed.RowsAffected == 0 {
		return nil
	}
	guid, err := (&SettingService{}).GetPanelGuid()
	var rules []json.RawMessage
	if err == nil {
		err = json.Unmarshal([]byte(row.Rules), &rules)
	}
	var ack runtime.SharedRoutingResult
	if err == nil {
		ack, err = rt.PushSharedRouting(ctx, runtime.SharedRoutingPush{MasterGuid: guid, Revision: row.Revision, Rules: rules})
	}
	updates := map[string]any{"state": ack.State, "detail": strings.Join(ack.Skipped, "; "), "applied_revision": ack.AppliedRevision}
	if err != nil {
		updates = map[string]any{"state": "error", "detail": "Node did not acknowledge shared routing (offline, incompatible, or revision rejected)"}
	}
	if updateErr := db.Model(&model.NodeSharedRouting{}).Where("key = ? AND revision = ?", row.Key, row.Revision).Updates(updates).Error; updateErr != nil {
		return updateErr
	}
	return err
}

func routingRuleTag(key string, i int) string {
	sum := sha256.Sum256([]byte(key))
	return "life-shared-" + hex.EncodeToString(sum[:8]) + "-" + strconv.Itoa(i+1)
}

// Merge overlays into generated config only. Local definitions and generated
// control-plane precedence are retained; opted-in master rules precede ordinary
// local rules, as in upstream shared routing.
func mergeSharedRouting(cfg *xray.Config, rows []model.NodeSharedRouting, baseRuleCount int) error {
	if len(rows) == 0 {
		return nil
	}
	routing := map[string]any{}
	if len(cfg.RouterConfig) > 0 {
		if err := json.Unmarshal(cfg.RouterConfig, &routing); err != nil {
			return err
		}
	}
	if routing == nil {
		routing = map[string]any{}
	}
	if script, _ := routing["script"].(string); script != "" {
		return nil
	} // do not replace scripts
	local, _ := routing["rules"].([]any)
	tagged := map[string]bool{}
	for _, raw := range local {
		if r, ok := raw.(map[string]any); ok {
			if tag, ok := r["ruleTag"].(string); ok {
				tagged[tag] = true
			}
		}
	}
	inboundTags := map[string]bool{}
	for _, ib := range cfg.InboundConfigs {
		inboundTags[ib.Tag] = true
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Key < rows[j].Key })
	shared := []any{}
	for _, row := range rows {
		var rules []map[string]any
		if err := json.Unmarshal([]byte(row.Rules), &rules); err != nil {
			return err
		}
		for i, r := range rules {
			tag := routingRuleTag(row.Key, i)
			if tagged[tag] {
				continue
			}
			outbound, _ := r["outboundTag"].(string)
			balancer, _ := r["balancerTag"].(string)
			if outbound != "" && !outboundTagExists(cfg.OutboundConfigs, outbound) {
				continue
			}
			if balancer != "" && !routingTagIsBalancer(routing, balancer) {
				continue
			}
			missing := false
			if tags, ok := r["inboundTag"].([]any); ok {
				for _, v := range tags {
					t, _ := v.(string)
					if !inboundTags[t] {
						missing = true
						break
					}
				}
			}
			if missing {
				continue
			}
			r["ruleTag"] = tag
			// The receiving node validates its own geodata and field types using
			// the very same Xray parser. Invalid rules never poison local config.
			raw, err := json.Marshal(r)
			if err != nil {
				continue
			}
			if _, err := (&conf.RouterConfig{RuleList: []json.RawMessage{raw}}).Build(); err != nil {
				continue
			}
			tagged[tag] = true
			shared = append(shared, r)
		}
	}
	if len(shared) == 0 {
		return nil
	}
	// Generated egress and control-plane rules are prepended by GetXrayConfig.
	// Keep all of them ahead of opted-in master policy. Like upstream, place
	// shared policy before ordinary local user rules, without editing them.
	pos := len(local) - baseRuleCount
	if pos < 0 {
		pos = 0
	}
	if pos > len(local) {
		pos = len(local)
	}
	for i, raw := range local {
		if r, ok := raw.(map[string]any); ok && r["outboundTag"] == "api" {
			if tags, ok := r["inboundTag"].([]any); ok && len(tags) == 1 && tags[0] == "api" && i >= pos {
				pos = i + 1
			}
		}
	}
	merged := append([]any{}, local[:pos]...)
	merged = append(merged, shared...)
	merged = append(merged, local[pos:]...)
	routing["rules"] = merged
	result, err := json.Marshal(routing)
	if err == nil {
		cfg.RouterConfig = result
	}
	return err
}

func sharedRoutingRuleCount(raw []byte) int {
	var routing struct {
		Rules []json.RawMessage `json:"rules"`
	}
	if json.Unmarshal(raw, &routing) != nil {
		return 0
	}
	return len(routing.Rules)
}

func injectSharedNodeRouting(cfg *xray.Config, baseRuleCount int) error {
	db := database.GetDB()
	if db == nil || !db.Migrator().HasTable(&model.NodeSharedRouting{}) {
		return nil
	}
	var rows []model.NodeSharedRouting
	if err := db.Where("key LIKE ?", "received:%").Find(&rows).Error; err != nil {
		return err
	}
	return mergeSharedRouting(cfg, rows, baseRuleCount)
}

func sharedRoutingSkipped(cfg *xray.Config, key, normalized string) []string {
	var expected []map[string]any
	_ = json.Unmarshal([]byte(normalized), &expected)
	actual := map[string]map[string]any{}
	if cfg != nil {
		var r struct {
			Rules []map[string]any `json:"rules"`
		}
		if json.Unmarshal(cfg.RouterConfig, &r) == nil {
			for _, rule := range r.Rules {
				if tag, ok := rule["ruleTag"].(string); ok {
					actual[tag] = rule
				}
			}
		}
	}
	skipped := []string{}
	prefix := strings.TrimSuffix(routingRuleTag(key, 0), "1")
	for i, rule := range expected {
		tag := routingRuleTag(key, i)
		rule["ruleTag"] = tag
		if !reflect.DeepEqual(actual[tag], rule) {
			reason := "not applied (invalid, conflicting, or older running configuration)"
			if cfg != nil {
				if target, _ := rule["outboundTag"].(string); target != "" && !outboundTagExists(cfg.OutboundConfigs, target) {
					reason = "missing outbound reference"
				}
				if target, _ := rule["balancerTag"].(string); target != "" {
					var routing map[string]any
					_ = json.Unmarshal(cfg.RouterConfig, &routing)
					if !routingTagIsBalancer(routing, target) {
						reason = "missing balancer reference"
					}
				}
				if tags, ok := rule["inboundTag"].([]any); ok {
					for _, v := range tags {
						found := false
						for _, ib := range cfg.InboundConfigs {
							if ib.Tag == v {
								found = true
								break
							}
						}
						if !found {
							reason = "missing inbound reference"
							break
						}
					}
				}
			}
			skipped = append(skipped, fmt.Sprintf("rule %d: %s", i+1, reason))
		}
		delete(actual, tag)
	}
	for tag := range actual {
		if strings.HasPrefix(tag, prefix) {
			skipped = append(skipped, "obsolete shared rule remains in running configuration")
			break
		}
	}
	return skipped
}

func (s *NodeService) ApplySharedRouting(push runtime.SharedRoutingPush) (runtime.SharedRoutingResult, error) {
	result := runtime.SharedRoutingResult{Revision: push.Revision, State: "pending"}
	if !validRoutingMaster(push.MasterGuid) || push.Revision <= 0 {
		return result, errors.New("invalid master or revision")
	}
	rules, err := normalizeSharedRules(push.Rules)
	if err != nil {
		return result, err
	}
	sharedRouteMutationMu.Lock()
	defer sharedRouteMutationMu.Unlock()
	db := database.GetDB()
	key := receivedRoutingKey(push.MasterGuid)
	var previous model.NodeSharedRouting
	if err = db.First(&previous, "key = ?", key).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return result, err
	}
	if previous.Revision > push.Revision || (previous.Revision == push.Revision && !bytes.Equal([]byte(previous.Rules), []byte(rules))) {
		return result, errors.New("stale or conflicting shared routing revision")
	}
	if previous.Revision != push.Revision {
		if previous.Revision == 0 {
			var count int64
			if err = db.Model(&model.NodeSharedRouting{}).Where("key LIKE ?", "received:%").Count(&count).Error; err != nil {
				return result, err
			}
			if count >= 32 {
				return result, errors.New("too many shared routing masters")
			}
		}
		if err = db.Save(&model.NodeSharedRouting{Key: key, Revision: push.Revision, Rules: rules}).Error; err != nil {
			return result, err
		}
	}
	xsvc := &XrayService{}
	if !xsvc.IsXrayRunning() {
		return result, nil
	}
	if err = xsvc.RestartXray(false); err != nil {
		return result, err
	}
	process := currentXrayProcess()
	if process == nil || !process.IsRunning() {
		return result, nil
	}
	actual := process.GetConfig()
	result.Skipped = sharedRoutingSkipped(actual, key, rules)
	if len(result.Skipped) > 0 {
		result.State = "partial"
		return result, nil
	}
	result.State = "applied"
	result.AppliedRevision = push.Revision
	return result, nil
}
