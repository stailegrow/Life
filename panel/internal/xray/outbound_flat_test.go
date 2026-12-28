package xray

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
)

func TestFlattenXrayOutboundBuilds(t *testing.T) {
	for name, cfg := range map[string]string{
		"vless":       `{"protocol":"vless","settings":{"vnext":[{"address":"127.0.0.1","port":443,"users":[{"id":"c3bec6e9-75d7-48d3-adaa-4bace05345c5","encryption":"none"}]}]}}`,
		"vmess":       `{"protocol":"vmess","settings":{"vnext":[{"address":"127.0.0.1","port":443,"users":[{"id":"c3bec6e9-75d7-48d3-adaa-4bace05345c5","security":"auto"}]}]}}`,
		"trojan":      `{"protocol":"trojan","settings":{"servers":[{"address":"127.0.0.1","port":443,"password":"test"}]}}`,
		"shadowsocks": `{"protocol":"shadowsocks","settings":{"servers":[{"address":"127.0.0.1","port":443,"password":"test","method":"aes-128-gcm"}]}}`,
		"socks":       `{"protocol":"socks","settings":{"servers":[{"address":"127.0.0.1","port":1080,"users":[{"user":"test","pass":"example"}]}]}}`,
		"http":        `{"protocol":"http","settings":{"servers":[{"address":"127.0.0.1","port":8080,"users":[{"user":"test","pass":"example"}]}],"headers":{"X-Test":"example"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			normalized, err := json_util.FlattenXrayOutbound([]byte(cfg))
			if err != nil {
				t.Fatal(err)
			}
			if string(normalized) == cfg {
				t.Fatal("not normalized")
			}
			if err := ValidateOutboundConfig(normalized); err != nil {
				t.Fatal(err)
			}
			if err := ValidateOutboundConfig([]byte(cfg)); err != nil {
				t.Fatal(err)
			}
			if bin := os.Getenv("LIFE_TEST_XRAY_BINARY"); bin != "" {
				config := filepath.Join(t.TempDir(), "config.json")
				payload := append([]byte(`{"dns":{"servers":["localhost"]},"outbounds":[`), normalized...)
				payload = append(payload, []byte(`]}`)...)
				if err := os.WriteFile(config, payload, 0600); err != nil {
					t.Fatal(err)
				}
				if output, err := exec.Command(bin, "run", "-test", "-config", config).CombinedOutput(); err != nil {
					t.Fatalf("Xray config test: %v: %s", err, output)
				}
			}

		})
	}
}

func TestFlattenXrayRejectsMultipleEndpointsAndAccounts(t *testing.T) {
	for _, raw := range []string{
		`{"protocol":"vless","settings":{"vnext":[{"address":"a"},{"address":"b"}]}}`,
		`{"protocol":"socks","settings":{"servers":[{"address":"a","users":[{"user":"a"},{"user":"b"}]}]}}`,
	} {
		if _, err := json_util.FlattenXrayOutbound([]byte(raw)); err == nil {
			t.Fatal("unrepresentable input was accepted")
		}
	}
}
