package chain_test

import (
	"encoding/json"
	"testing"

	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/subscription"
)

func TestValidateEnhancedConfigEnforcesTopologyAndSecurityInvariants(t *testing.T) {
	node, ok := subscription.ParseURI("trojan://secret123@front.example.com:443#Front1")
	if !ok {
		t.Fatal("ParseURI failed")
	}
	compiled, err := chain.CompileOmni(chain.OmniInput{
		Topology: chain.TopologyChain,
		Hops:     []subscription.Node{node},
		Exit:     &chain.Endpoint{Host: "exit.example.com", Port: 1080, Username: "u1", Password: "p1"},
		Preset:   "allProxy",
	})
	if err != nil {
		t.Fatal(err)
	}

	opts := chain.EnhanceGuardOptions{
		RequireFixedExit: true,
		AllowUDP:         false,
		AllowSplitDirect: false,
	}

	// 1. Safe rule addition (routing custom domain through CHAIN_DESK_EXIT) must pass
	var safeDoc map[string]any
	_ = json.Unmarshal([]byte(compiled.MihomoConfig), &safeDoc)
	origRules := safeDoc["rules"].([]any)
	enhancedRules := append([]any{origRules[0], "DOMAIN-SUFFIX,openai.com,CHAIN_DESK_EXIT"}, origRules[1:]...)
	safeDoc["rules"] = enhancedRules
	safeBytes, _ := json.Marshal(safeDoc)
	if err := chain.ValidateEnhancedConfig(compiled.MihomoConfig, string(safeBytes), opts); err != nil {
		t.Fatalf("expected safe rule overlay to pass guard, got %v", err)
	}

	// 2. Injecting skip-cert-verify: true must fail
	var insecureDoc map[string]any
	_ = json.Unmarshal([]byte(compiled.MihomoConfig), &insecureDoc)
	insecureDoc["proxies"].([]any)[0].(map[string]any)["skip-cert-verify"] = true
	insecureBytes, _ := json.Marshal(insecureDoc)
	if err := chain.ValidateEnhancedConfig(compiled.MihomoConfig, string(insecureBytes), opts); err == nil || err.Error() != "GUARD_TLS_INSECURE_FORBIDDEN" {
		t.Fatalf("expected GUARD_TLS_INSECURE_FORBIDDEN, got %v", err)
	}

	// 3. Tampering with dialer-proxy on CHAIN_DESK_FIXED_EXIT must fail
	var tamperedExit map[string]any
	_ = json.Unmarshal([]byte(compiled.MihomoConfig), &tamperedExit)
	tamperedExit["proxies"].([]any)[1].(map[string]any)["dialer-proxy"] = ""
	tamperedBytes, _ := json.Marshal(tamperedExit)
	if err := chain.ValidateEnhancedConfig(compiled.MihomoConfig, string(tamperedBytes), opts); err == nil || err.Error() != "GUARD_TOPOLOGY_TAMPERED" {
		t.Fatalf("expected GUARD_TOPOLOGY_TAMPERED, got %v", err)
	}

	// 4. Injecting unauthorized DIRECT leak rule must fail
	var leakDoc map[string]any
	_ = json.Unmarshal([]byte(compiled.MihomoConfig), &leakDoc)
	r := leakDoc["rules"].([]any)
	leakDoc["rules"] = append([]any{r[0], "DOMAIN,ipinfo.io,DIRECT"}, r[1:]...)
	leakBytes, _ := json.Marshal(leakDoc)
	if err := chain.ValidateEnhancedConfig(compiled.MihomoConfig, string(leakBytes), opts); err == nil || err.Error() != "GUARD_DIRECT_LEAK_FORBIDDEN" {
		t.Fatalf("expected GUARD_DIRECT_LEAK_FORBIDDEN, got %v", err)
	}

	// 5. Removing NETWORK,udp,REJECT when AllowUDP == false must fail
	var udpDoc map[string]any
	_ = json.Unmarshal([]byte(compiled.MihomoConfig), &udpDoc)
	udpDoc["rules"] = udpDoc["rules"].([]any)[1:]
	udpBytes, _ := json.Marshal(udpDoc)
	if err := chain.ValidateEnhancedConfig(compiled.MihomoConfig, string(udpBytes), opts); err == nil || err.Error() != "GUARD_UDP_RULE_REMOVED" {
		t.Fatalf("expected GUARD_UDP_RULE_REMOVED, got %v", err)
	}
}
