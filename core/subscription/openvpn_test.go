package subscription_test

import (
	"encoding/json"
	"encoding/pem"
	"net/http/httptest"
	"testing"

	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/subscription"
	"github.com/metacubex/mihomo/hub/executor"
	"go.yaml.in/yaml/v3"
)

func TestOpenVPNRequiresInlineTrustAndPreservesItThroughJSON(t *testing.T) {
	fixture := httptest.NewTLSServer(nil)
	certificate := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: fixture.Certificate().Raw}))
	fixture.Close()
	for _, ca := range []string{certificate, "/private/ca.pem", "not-a-certificate"} {
		node := map[string]any{"type": "openvpn", "server": "192.0.2.1", "port": 1194, "proto": "udp", "ca": ca, "username": "fixture", "password": "fixture", "cipher": "AES-256-GCM", "auth": "SHA256"}
		source, _ := yaml.Marshal(map[string]any{"proxies": []any{node}})
		parsed, err := subscription.Parse(source)
		if err != nil {
			t.Fatal(err)
		}
		if ca != certificate {
			if parsed.Nodes[0].Rejection == "" {
				t.Fatal("OpenVPN accepted file path or malformed trust data")
			}
			continue
		}
		if parsed.Nodes[0].Rejection != "" {
			t.Fatalf("inline trusted OpenVPN configuration rejected: %s", parsed.Nodes[0].Rejection)
		}
		encoded, _ := json.Marshal(parsed.Nodes[0])
		var restored subscription.Node
		if err := json.Unmarshal(encoded, &restored); err != nil {
			t.Fatal(err)
		}
		compiled, err := chain.Compile(chain.Input{Front: restored, Exit: chain.Endpoint{Host: "192.0.2.2", Port: 1080}, Preset: "allProxy"})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := executor.ParseWithBytes([]byte(compiled.Config))
		if err != nil {
			t.Fatal(err)
		}
		for _, proxy := range cfg.Proxies {
			proxy.Close()
		}
	}
}
