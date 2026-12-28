package sub

import (
	"reflect"
	"testing"
)

func TestXhttpH2OptionsPreservedInSubscriptions(t *testing.T) {
	h2 := map[string]any{"MaxReadFrameSize": float64(16384), "PingTimeout": float64(5)}
	if got := buildXhttpExtra(map[string]any{"h2Params": h2})["h2Params"]; !reflect.DeepEqual(got, h2) {
		t.Fatalf("link extra: %#v", got)
	}
	if got := buildXhttpExtra(map[string]any{"mode": "auto"})["h2Params"]; got != nil {
		t.Fatalf("default unexpectedly included: %#v", got)
	}
	wrapped := map[string]any{"mode": "auto", "extra": map[string]any{"h2Params": h2}}
	if got := buildXhttpExtra(wrapped)["h2Params"]; !reflect.DeepEqual(got, h2) {
		t.Fatalf("wrapped link extra: %#v", got)
	}
	svc := SubJsonService{}
	stream := svc.streamData(`{"network":"xhttp","xhttpSettings":{"path":"/fixture","h2Params":{"MaxReadFrameSize":16384,"PingTimeout":5}}}`, "")
	xh := stream["xhttpSettings"].(map[string]any)
	if !reflect.DeepEqual(xh["h2Params"], h2) {
		t.Fatalf("JSON subscription: %#v", xh)
	}
}
