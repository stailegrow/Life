// Package reachcheck asks public probe networks whether a server's VPN port
// answers from inside Russia, so blocking shows up as data rather than reports.
package reachcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	SourceCheckHost  = "checkhost"
	SourceGlobalping = "globalping"
)

// Probe is one vantage point's answer. Control probes sit outside Russia and
// tell a block apart from a server that is simply down.
type Probe struct {
	Source   string
	Location string
	Network  string
	Control  bool
	OK       bool
}

// Checker talks to check-host.net and globalping.io; the URLs are fields so
// tests can stand in for both services.
type Checker struct {
	Client        *http.Client
	CheckHostURL  string
	GlobalpingURL string
	Poll          time.Duration
	PollAttempts  int
}

func New() *Checker {
	return &Checker{
		Client:        &http.Client{Timeout: 30 * time.Second},
		CheckHostURL:  "https://check-host.net",
		GlobalpingURL: "https://api.globalping.io",
		Poll:          5 * time.Second,
		PollAttempts:  12,
	}
}

var (
	checkHostRU      = []string{"ru2.node.check-host.net", "ru3.node.check-host.net"}
	checkHostControl = []string{"nl1.node.check-host.net", "de2.node.check-host.net"}
	globalpingRU     = []string{
		"Russia+MTS", "Russia+ER-Telecom", "Russia+Rostelecom", "Russia+Beeline", "Russia+MegaFon",
		"Russia+Novosibirsk", "Russia+Vladivostok", "Russia+Saint Petersburg", "Russia+Yekaterinburg",
		"Russia+Moscow", "Russia+Kazan", "Russia+Krasnodar",
	}
)

const userAgent = "LifePanel (+blocking analysis)"

func (c *Checker) getJSON(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Checker) wait(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(c.Poll):
		return nil
	}
}

// checkHostLocation names a check-host node by its city, falling back to its host.
func checkHostLocation(node string, info map[string][]string) string {
	if v := info[node]; len(v) >= 3 && v[2] != "" {
		return v[2]
	}
	return strings.TrimSuffix(node, ".node.check-host.net")
}

// CheckHost opens a TCP connection to ip:port from Moscow nodes and from
// European control nodes. A node that never answers is left out.
func (c *Checker) CheckHost(ctx context.Context, ip string, port int) ([]Probe, error) {
	nodes := append(append([]string{}, checkHostRU...), checkHostControl...)
	q := url.Values{"host": {ip + ":" + strconv.Itoa(port)}}
	for _, n := range nodes {
		q.Add("node", n)
	}
	var start struct {
		RequestID string              `json:"request_id"`
		Nodes     map[string][]string `json:"nodes"`
	}
	if err := c.getJSON(ctx, c.CheckHostURL+"/check-tcp?"+q.Encode(), &start); err != nil {
		return nil, err
	}
	if start.RequestID == "" {
		return nil, fmt.Errorf("check-host: no request id")
	}
	var res map[string]json.RawMessage
	for range c.PollAttempts {
		if err := c.wait(ctx); err != nil {
			return nil, err
		}
		if err := c.getJSON(ctx, c.CheckHostURL+"/check-result/"+start.RequestID, &res); err != nil {
			return nil, err
		}
		done := true
		for _, n := range nodes {
			if raw, ok := res[n]; !ok || string(raw) == "null" {
				done = false
			}
		}
		if done {
			break
		}
	}
	var out []Probe
	for _, n := range nodes {
		raw, ok := res[n]
		if !ok || string(raw) == "null" {
			continue
		}
		var answers []map[string]any
		_ = json.Unmarshal(raw, &answers)
		reached := len(answers) > 0 && answers[0]["address"] != nil
		control := n == checkHostControl[0] || n == checkHostControl[1]
		out = append(out, Probe{Source: SourceCheckHost, Location: checkHostLocation(n, start.Nodes), Control: control, OK: reached})
	}
	return out, nil
}

// Globalping TCP-pings ip:port from cities and home providers across Russia.
func (c *Checker) Globalping(ctx context.Context, ip string, port int) ([]Probe, error) {
	type loc struct {
		Magic string `json:"magic"`
		Limit int    `json:"limit"`
	}
	body := map[string]any{
		"type":               "ping",
		"target":             ip,
		"measurementOptions": map[string]any{"protocol": "TCP", "port": port, "packets": 3},
	}
	locs := make([]loc, 0, len(globalpingRU))
	for _, m := range globalpingRU {
		locs = append(locs, loc{Magic: m, Limit: 1})
	}
	body["locations"] = locs
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.GlobalpingURL+"/v1/measurements", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	var created struct {
		ID string `json:"id"`
	}
	err = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("globalping: HTTP %d", resp.StatusCode)
	}
	if err != nil || created.ID == "" {
		return nil, fmt.Errorf("globalping: no measurement id")
	}
	var m struct {
		Status  string `json:"status"`
		Results []struct {
			Probe struct {
				City    string `json:"city"`
				Network string `json:"network"`
			} `json:"probe"`
			Result struct {
				Status string `json:"status"`
				Stats  *struct {
					Loss *float64 `json:"loss"`
				} `json:"stats"`
			} `json:"result"`
		} `json:"results"`
	}
	for range c.PollAttempts {
		if err := c.wait(ctx); err != nil {
			return nil, err
		}
		if err := c.getJSON(ctx, c.GlobalpingURL+"/v1/measurements/"+created.ID, &m); err != nil {
			return nil, err
		}
		if m.Status != "in-progress" {
			break
		}
	}
	out := make([]Probe, 0, len(m.Results))
	for _, r := range m.Results {
		ok := r.Result.Status == "finished" && r.Result.Stats != nil && r.Result.Stats.Loss != nil && *r.Result.Stats.Loss < 100
		out = append(out, Probe{Source: SourceGlobalping, Location: r.Probe.City, Network: r.Probe.Network, OK: ok})
	}
	return out, nil
}
