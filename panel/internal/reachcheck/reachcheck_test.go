package reachcheck

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testChecker(srv *httptest.Server) *Checker {
	return &Checker{Client: srv.Client(), CheckHostURL: srv.URL, GlobalpingURL: srv.URL, Poll: time.Millisecond, PollAttempts: 5}
}

func probes(ps []Probe) string {
	var b []string
	for _, p := range ps {
		b = append(b, fmt.Sprintf("%s/%s/%s control=%v ok=%v", p.Source, p.Location, p.Network, p.Control, p.OK))
	}
	return strings.Join(b, "; ")
}

// Moscow nodes time out while Europe connects: the shape of an RKN block.
func TestCheckHostSeesMoscowBlockedAndEuropeOpen(t *testing.T) {
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/check-tcp"):
			if r.URL.Query().Get("host") != "2.27.55.240:443" || len(r.URL.Query()["node"]) != 4 {
				t.Errorf("unexpected check request %s", r.URL)
			}
			fmt.Fprint(w, `{"ok":1,"request_id":"abc","nodes":{"ru2.node.check-host.net":["ru","Russia","Moscow"],"nl1.node.check-host.net":["nl","Netherlands","Amsterdam"]}}`)
		case r.URL.Path == "/check-result/abc":
			polls++
			if polls == 1 {
				fmt.Fprint(w, `{"ru2.node.check-host.net":null,"ru3.node.check-host.net":null,"nl1.node.check-host.net":null,"de2.node.check-host.net":null}`)
				return
			}
			fmt.Fprint(w, `{"ru2.node.check-host.net":[{"error":"Connection timed out"}],"ru3.node.check-host.net":[{"error":"Connection timed out"}],
				"nl1.node.check-host.net":[{"address":"2.27.55.240","time":0.01}],"de2.node.check-host.net":[{"address":"2.27.55.240","time":0.02}]}`)
		}
	}))
	defer srv.Close()
	got, err := testChecker(srv).CheckHost(t.Context(), "2.27.55.240", 443)
	if err != nil {
		t.Fatal(err)
	}
	want := "checkhost/Moscow/ control=false ok=false; checkhost/ru3/ control=false ok=false; checkhost/Amsterdam/ control=true ok=true; checkhost/de2/ control=true ok=true"
	if probes(got) != want {
		t.Fatalf("probes\n got %s\nwant %s", probes(got), want)
	}
}

func TestGlobalpingCountsLossyProbesAsUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/measurements":
			var body struct {
				Target             string         `json:"target"`
				MeasurementOptions map[string]any `json:"measurementOptions"`
				Locations          []any          `json:"locations"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Target != "48.102.177.172" || body.MeasurementOptions["port"] != float64(2028) || len(body.Locations) != 12 {
				t.Errorf("unexpected measurement %+v", body)
			}
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprint(w, `{"id":"m1"}`)
		case r.URL.Path == "/v1/measurements/m1":
			fmt.Fprint(w, `{"status":"finished","results":[
				{"probe":{"city":"Moscow","network":"MTS PJSC"},"result":{"status":"finished","stats":{"loss":0}}},
				{"probe":{"city":"Kazan","network":"Rostelecom"},"result":{"status":"finished","stats":{"loss":100}}},
				{"probe":{"city":"Omsk","network":"ER-Telecom"},"result":{"status":"failed"}}]}`)
		}
	}))
	defer srv.Close()
	got, err := testChecker(srv).Globalping(t.Context(), "48.102.177.172", 2028)
	if err != nil {
		t.Fatal(err)
	}
	want := "globalping/Moscow/MTS PJSC control=false ok=true; globalping/Kazan/Rostelecom control=false ok=false; globalping/Omsk/ER-Telecom control=false ok=false"
	if probes(got) != want {
		t.Fatalf("probes\n got %s\nwant %s", probes(got), want)
	}
}
