package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
)

type SharedRoutingPush struct {
	MasterGuid string            `json:"masterGuid"`
	Revision   int64             `json:"revision"`
	Rules      []json.RawMessage `json:"rules"`
}

type SharedRoutingResult struct {
	Revision        int64    `json:"revision"`
	AppliedRevision int64    `json:"appliedRevision"`
	State           string   `json:"state"`
	Skipped         []string `json:"skipped,omitempty"`
}

var sharedSkipDetail = regexp.MustCompile(`^rule [1-9][0-9]{0,2}: (missing (inbound|outbound|balancer) reference|not applied \(invalid, conflicting, or older running configuration\))$`)

func (r *Remote) PushSharedRouting(ctx context.Context, push SharedRoutingPush) (SharedRoutingResult, error) {
	var result SharedRoutingResult
	env, err := r.do(ctx, http.MethodPost, "panel/api/nodes/sharedRouting/apply", push)
	if err != nil {
		return result, err
	}
	if err = json.Unmarshal(env.Obj, &result); err != nil {
		return result, err
	}
	if result.Revision != push.Revision || (result.State != "applied" && result.State != "partial" && result.State != "pending") {
		return result, fmt.Errorf("invalid shared-routing acknowledgement")
	}
	if result.State == "applied" && (result.AppliedRevision != push.Revision || len(result.Skipped) > 0) {
		return result, fmt.Errorf("invalid applied shared routing acknowledgement")
	}
	if result.State != "applied" && result.AppliedRevision != 0 {
		return result, fmt.Errorf("invalid partial shared routing acknowledgement")
	}
	if len(result.Skipped) > 129 {
		return result, fmt.Errorf("too many shared routing diagnostics")
	}
	for i, detail := range result.Skipped {
		if detail != "obsolete shared rule remains in running configuration" && !sharedSkipDetail.MatchString(detail) {
			result.Skipped[i] = "Node reported a skipped or unconfirmed rule"
		}
	}
	return result, nil
}
