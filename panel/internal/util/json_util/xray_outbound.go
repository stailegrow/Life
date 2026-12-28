package json_util

import (
	"encoding/json"
	"fmt"
)

// FlattenXrayOutbound upgrades the old single-endpoint outbound representation
// to the flat settings accepted by both Xray 26.11.9 and 26.12.22.
// Keep stored configurations and the editor's representation unchanged.
func FlattenXrayOutbound(raw []byte) ([]byte, error) {
	return flattenXrayOutbound(raw, false)
}

// FlattenXrayOutboundForCurrentCore emits only native multiplex settings for
// the panel's own current core. JSON subscriptions retain the legacy field
// as well, so older cores continue honoring their original mux policy.
func FlattenXrayOutboundForCurrentCore(raw []byte) ([]byte, error) {
	return flattenXrayOutbound(raw, true)
}

func flattenXrayOutbound(raw []byte, currentOnly bool) ([]byte, error) {
	var outbound map[string]json.RawMessage
	if err := json.Unmarshal(raw, &outbound); err != nil {
		return nil, err
	}
	var protocol string
	_ = json.Unmarshal(outbound["protocol"], &protocol)
	var key string
	switch protocol {
	case "vless", "vmess":
		key = "vnext"
	case "trojan", "shadowsocks", "socks", "http":
		key = "servers"
	}
	var settings map[string]json.RawMessage
	if len(outbound["settings"]) > 0 {
		if err := json.Unmarshal(outbound["settings"], &settings); err != nil {
			if key != "" || len(outbound["mux"]) > 0 {
				return nil, err
			}
			return raw, nil
		}
	}
	if settings == nil {
		settings = make(map[string]json.RawMessage)
	}
	changed := false
	if legacy, ok := settings[key]; key != "" && ok {
		changed = true
		delete(settings, key)
		// Older cores preferred an explicitly specified flat address to nested settings.
		if addr := settings["address"]; len(addr) == 0 || string(addr) == "null" {
			var endpoints []map[string]json.RawMessage
			if err := json.Unmarshal(legacy, &endpoints); err != nil || len(endpoints) != 1 || endpoints[0] == nil {
				return nil, fmt.Errorf("%s outbound needs exactly one legacy endpoint", protocol)
			}
			endpoint := endpoints[0]
			if users, exists := endpoint["users"]; exists {
				var accounts []map[string]json.RawMessage
				if err := json.Unmarshal(users, &accounts); err != nil || len(accounts) > 1 {
					return nil, fmt.Errorf("%s outbound needs at most one legacy account", protocol)
				}
				delete(endpoint, "users")
				if len(accounts) == 1 {
					for k, v := range accounts[0] {
						// Do not let an account's unknown fields replace the endpoint.
						switch k {
						case "level", "email", "id", "flow", "seed", "encryption", "reverse", "testpre", "testseed", "multiplex", "security", "experiments", "user", "pass":
							endpoint[k] = v
						}
					}
				}
			}
			for k, v := range endpoint {
				if k == "multiplex" {
					if _, explicit := settings[k]; explicit {
						continue
					}
				}
				settings[k] = v
			}
		}
	}
	mux, hasMux := outbound["mux"]
	if hasMux {
		var legacy struct {
			Enabled         bool   `json:"enabled"`
			Concurrency     int16  `json:"concurrency"`
			XudpConcurrency int16  `json:"xudpConcurrency"`
			XudpProxyUDP443 string `json:"xudpProxyUDP443"`
		}
		if err := json.Unmarshal(mux, &legacy); err != nil {
			return nil, fmt.Errorf("invalid %s legacy mux: %w", protocol, err)
		}
		_, nativeExplicit := settings["multiplex"]
		if legacy.Enabled && protocol != "vless" && protocol != "vmess" {
			return nil, fmt.Errorf("%s outbound: enabled legacy mux has no native equivalent in Xray 26.12.22", protocol)
		}
		if legacy.Enabled && !nativeExplicit {
			if legacy.XudpConcurrency < 0 {
				return nil, fmt.Errorf("%s outbound: legacy xudpConcurrency < 0 has no exact native multiplex equivalent", protocol)
			}
			maxTCP := int(legacy.Concurrency)
			if maxTCP < 0 {
				maxTCP = 0
			} else if maxTCP < 128 {
				maxTCP = 128
			}
			maxUDP := int(legacy.XudpConcurrency)
			udp443 := legacy.XudpProxyUDP443
			if udp443 == "" {
				udp443 = "reject"
			}
			if udp443 != "reject" && udp443 != "allow" && udp443 != "skip" {
				return nil, fmt.Errorf("%s outbound: invalid legacy xudpProxyUDP443", protocol)
			}
			if maxTCP == 0 && maxUDP == 0 && udp443 == "reject" {
				return nil, fmt.Errorf("%s outbound: legacy UDP/443 rejection with both mux pools disabled cannot be represented natively", protocol)
			}
			var flow string
			_ = json.Unmarshal(settings["flow"], &flow)
			if protocol == "vless" && flow != "" && maxTCP > 0 {
				return nil, fmt.Errorf("VLESS outbound: TCP multiplex conflicts with VLESS flow; disable TCP mux explicitly")
			}
			native := struct {
				TCP      int    `json:"maxInnerConns"`
				UDP      int    `json:"xudpMaxInnerConns"`
				UDP443   string `json:"xudpProxyUDP443"`
				Reuse    int    `json:"maxReuseTimes"`
				UDPReuse int    `json:"xudpMaxReuseTimes"`
			}{maxTCP, maxUDP, udp443, 1024, 1024}
			encoded, err := json.Marshal(native)
			if err != nil {
				return nil, err
			}
			settings["multiplex"] = encoded
			changed = true
		}
		if currentOnly {
			delete(outbound, "mux")
			changed = true
		}
	}
	if !changed {
		return raw, nil
	}
	// Preserve absent settings for unrelated protocols if only stripping a
	// disabled mux. Otherwise publish the normalized flat/native settings.
	if _, ok := outbound["settings"]; ok || len(settings) > 0 {
		encoded, err := json.Marshal(settings)
		if err != nil {
			return nil, err
		}
		outbound["settings"] = encoded
	}
	return json.Marshal(outbound)
}

// FlattenXrayOutbounds normalizes an outbound list, preserving untouched entries.
func FlattenXrayOutbounds(raw []byte) ([]byte, error) { return flattenXrayOutbounds(raw, false) }

func FlattenXrayOutboundsForCurrentCore(raw []byte) ([]byte, error) {
	return flattenXrayOutbounds(raw, true)
}

func flattenXrayOutbounds(raw []byte, currentOnly bool) ([]byte, error) {
	if len(raw) == 0 {
		return raw, nil
	}
	var outbounds []json.RawMessage
	if err := json.Unmarshal(raw, &outbounds); err != nil {
		return nil, err
	}
	changed := false
	for i, out := range outbounds {
		next, err := flattenXrayOutbound(out, currentOnly)
		if err != nil {
			return nil, fmt.Errorf("outbound %d: %w", i+1, err)
		}
		if string(next) != string(out) {
			changed = true
		}
		outbounds[i] = next
	}
	if !changed {
		return raw, nil
	}
	return json.Marshal(outbounds)
}

// FlattenXrayConfigOutbounds upgrades only the outbound array of a complete
// client configuration, leaving all DNS, routing and security choices intact.
func FlattenXrayConfigOutbounds(raw []byte) ([]byte, error) {
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	outbounds, ok := cfg["outbounds"]
	if !ok {
		return raw, nil
	}
	flat, err := FlattenXrayOutbounds(outbounds)
	if err != nil {
		return nil, err
	}
	if string(outbounds) == string(flat) {
		return raw, nil
	}
	cfg["outbounds"] = flat
	return json.Marshal(cfg)
}
