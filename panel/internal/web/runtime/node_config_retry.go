package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// NodeConfigPushError exposes only known safe diagnostics; the peer's raw body,
// inbound settings, tokens, and URL contents must not be persisted or logged.
type NodeConfigPushError struct {
	Code   string
	Status int
	cause  error
}

func (e *NodeConfigPushError) Error() string {
	if e.Status > 0 {
		return fmt.Sprintf("Node config push: HTTP %d (%s)", e.Status, e.Code)
	}
	if e.Code == "INBOUND_PORT_CONFLICT" {
		return "Node config push: INBOUND_PORT_CONFLICT (port already occupied on receiving node)"
	}
	return "Node config push: " + e.Code
}
func (e *NodeConfigPushError) Unwrap() error { return e.cause }
func (e *NodeConfigPushError) permanent() bool {
	return e.Status == http.StatusBadRequest || e.Status == http.StatusConflict || e.Status == http.StatusUnprocessableEntity || e.Status == http.StatusUnsupportedMediaType || e.Status == http.StatusRequestEntityTooLarge || e.Status == 0 && strings.HasPrefix(e.Code, "INBOUND_")
}

func isInboundConfigPush(method, path string) bool {
	return method == http.MethodPost && (path == "panel/api/inbounds/add" || strings.HasPrefix(path, "panel/api/inbounds/update/"))
}

func knownConfigCode(code string, status int) string {
	known := map[string]int{"CONFIG_UNSUPPORTED_ENCODING": 415, "CONFIG_UNSUPPORTED_METHOD": 400, "CONFIG_READ_FAILED": 400, "CONFIG_TOO_LARGE": 413, "CONFIG_DECODE_FAILED": 400, "CONFIG_HASH_MISMATCH": 400}
	if v, ok := known[code]; ok && v == status {
		return code
	}
	switch status {
	case 401, 403:
		return "AUTHORIZATION_REFUSED"
	case 413:
		return "REQUEST_TOO_LARGE"
	case 429:
		return "THROTTLED"
	default:
		if status >= 500 {
			return "RECEIVER_UNAVAILABLE"
		}
		return "REJECTED"
	}
}
func inboundHTTPError(status int, body []byte) *NodeConfigPushError {
	var env struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(body, &env)
	return &NodeConfigPushError{Code: knownConfigCode(env.Code, status), Status: status}
}
func inboundAPIError(code, msg string) *NodeConfigPushError {
	switch code {
	case "INBOUND_PORT_CONFLICT", "INBOUND_VALIDATION_FAILED", "INBOUND_FALLBACK_INVALID", "INBOUND_TLS_INVALID", "INBOUND_CAPABILITY_UNSUPPORTED", "INBOUND_APPLY_FAILED":
		return &NodeConfigPushError{Code: code}
	}
	if code == "" {
		switch msg {
		case "port already occupied":
			return &NodeConfigPushError{Code: "INBOUND_PORT_CONFLICT"}
		case "request body failed validation":
			return &NodeConfigPushError{Code: "INBOUND_VALIDATION_FAILED"}
		}
	}
	return &NodeConfigPushError{Code: "INBOUND_APPLY_FAILED"}
}

type configRetryState struct {
	fingerprint string
	until       time.Time
	err         *NodeConfigPushError
}

const nodeConfigRetryInterval = 30 * time.Second

func (r *Remote) deferredConfigRetry(tag, fp string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	state, ok := r.configRetries[tag]
	if !ok {
		return nil
	}
	if state.fingerprint != fp || !time.Now().Before(state.until) {
		delete(r.configRetries, tag)
		return nil
	}
	return state.err
}
func (r *Remote) holdConfigRetry(tag, fp string, err error) {
	var e *NodeConfigPushError
	if !errors.As(err, &e) || !e.permanent() {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.configRetries == nil {
		r.configRetries = map[string]configRetryState{}
	}
	if len(r.configRetries) >= 512 {
		for k, state := range r.configRetries {
			if !time.Now().Before(state.until) {
				delete(r.configRetries, k)
			}
		}
	}
	if len(r.configRetries) < 512 {
		r.configRetries[tag] = configRetryState{fp, time.Now().Add(nodeConfigRetryInterval), e}
	}
}
