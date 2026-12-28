package runtime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestNodeConfigRetryScopesToPayloadAndRedacts(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"CONFIG_HASH_MISMATCH","msg":"secret-body-token"}`))
	}))
	defer srv.Close()
	r := NewRemote(nodeForPlainServer(t, srv, "verify", "fake-token"), nil)
	a := &model.Inbound{Tag: "first", Protocol: model.VLESS, Port: 443, Settings: `{"clients":[]}`}
	b := &model.Inbound{Tag: "second", Protocol: model.VLESS, Port: 444, Settings: `{"clients":[]}`}
	r.cacheSet(a.Tag, 1)
	r.cacheSet(b.Tag, 2)
	if _, err := r.ReconcileInbound(context.Background(), a, true); err == nil || strings.Contains(err.Error(), "secret-body-token") || !strings.Contains(err.Error(), "CONFIG_HASH_MISMATCH") {
		t.Fatal("wrong diagnostic", err)
	}
	if _, err := r.ReconcileInbound(context.Background(), a, true); err == nil || calls != 1 {
		t.Fatal("unchanged retry was not deferred", err, calls)
	}
	if _, err := r.ReconcileInbound(context.Background(), b, true); err == nil || calls != 2 {
		t.Fatal("unrelated inbound not attempted", err, calls)
	}
	a.Remark = "revision changed"
	if _, err := r.ReconcileInbound(context.Background(), a, true); err == nil || calls != 3 {
		t.Fatal("new revision not attempted", err, calls)
	}
	r.mu.Lock()
	state := r.configRetries[a.Tag]
	state.until = time.Now().Add(-time.Second)
	r.configRetries[a.Tag] = state
	r.mu.Unlock()
	if _, err := r.ReconcileInbound(context.Background(), a, true); err == nil || calls != 4 {
		t.Fatal("elapsed retry not attempted", err, calls)
	}
}

func TestNodeConfigStructuredAndUnknownErrorCodes(t *testing.T) {
	for _, code := range []string{"INBOUND_PORT_CONFLICT", "malicious-secret-value"} {
		e := inboundAPIError(code, "secret-response")
		if strings.Contains(e.Error(), "secret") || !e.permanent() {
			t.Fatal("unsafe or unclassified diagnostic", e)
		}
	}
	e := &NodeConfigPushError{Code: "TRANSPORT_FAILED", cause: context.DeadlineExceeded}
	if !errors.Is(e, context.DeadlineExceeded) || e.permanent() {
		t.Fatal("transport exception should not persist a validation retry", e)
	}
}
