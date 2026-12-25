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

	// 6. Enabling dns.ipv6 must fail
	var ipv6Doc map[string]any
	_ = json.Unmarshal([]byte(compiled.MihomoConfig), &ipv6Doc)
	ipv6Doc["dns"].(map[string]any)["ipv6"] = true
	ipv6Bytes, _ := json.Marshal(ipv6Doc)
	if err := chain.ValidateEnhancedConfig(compiled.MihomoConfig, string(ipv6Bytes), opts); err == nil || err.Error() != "GUARD_DNS_IPV6_FORBIDDEN" {
		t.Fatalf("expected GUARD_DNS_IPV6_FORBIDDEN, got %v", err)
	}

	// 7. Disabling dns.respect-rules must fail
	var respectDoc map[string]any
	_ = json.Unmarshal([]byte(compiled.MihomoConfig), &respectDoc)
	respectDoc["dns"].(map[string]any)["respect-rules"] = false
	respectBytes, _ := json.Marshal(respectDoc)
	if err := chain.ValidateEnhancedConfig(compiled.MihomoConfig, string(respectBytes), opts); err == nil || err.Error() != "GUARD_DNS_RESPECT_RULES_REMOVED" {
		t.Fatalf("expected GUARD_DNS_RESPECT_RULES_REMOVED, got %v", err)
	}

	// 8. Injecting domestic DNS into dns.nameserver must fail
	var domDnsDoc map[string]any
	_ = json.Unmarshal([]byte(compiled.MihomoConfig), &domDnsDoc)
	domDnsDoc["dns"].(map[string]any)["nameserver"] = []any{"https://dns.alidns.com/dns-query"}
	domDnsBytes, _ := json.Marshal(domDnsDoc)
	if err := chain.ValidateEnhancedConfig(compiled.MihomoConfig, string(domDnsBytes), opts); err == nil || err.Error() != "GUARD_DNS_DOMESTIC_LEAK_FORBIDDEN" {
		t.Fatalf("expected GUARD_DNS_DOMESTIC_LEAK_FORBIDDEN, got %v", err)
	}

	// 9. Injecting dns.fallback must fail
	var fbDoc map[string]any
	_ = json.Unmarshal([]byte(compiled.MihomoConfig), &fbDoc)
	fbDoc["dns"].(map[string]any)["fallback"] = []any{"8.8.8.8"}
	fbBytes, _ := json.Marshal(fbDoc)
	if err := chain.ValidateEnhancedConfig(compiled.MihomoConfig, string(fbBytes), opts); err == nil || err.Error() != "GUARD_DNS_FALLBACK_FORBIDDEN" {
		t.Fatalf("expected GUARD_DNS_FALLBACK_FORBIDDEN, got %v", err)
	}

	// 10. Disabling sniffer must fail
	var snifferDoc map[string]any
	_ = json.Unmarshal([]byte(compiled.MihomoConfig), &snifferDoc)
	snifferDoc["sniffer"].(map[string]any)["enable"] = false
	snifferBytes, _ := json.Marshal(snifferDoc)
	if err := chain.ValidateEnhancedConfig(compiled.MihomoConfig, string(snifferBytes), opts); err == nil || err.Error() != "GUARD_SNIFFER_DISABLED" {
		t.Fatalf("expected GUARD_SNIFFER_DISABLED, got %v", err)
	}

	// 11. Opt-in AllowInsecureTLS preserves originally declared self-signed proxy while rejecting new injections
	yamlSrc := `
proxies:
  - { name: "strict-node", type: trojan, server: strict.example.com, port: 443, password: "p1" }
  - { name: "selfsigned-node", type: anytls, server: ss.example.com, port: 8443, password: "p2", skip-cert-verify: true }
`
	parsed, err := subscription.Parse([]byte(yamlSrc))
	if err != nil || len(parsed.Nodes) != 2 {
		t.Fatalf("parse failed: %v", err)
	}
	var strictNode, selfSignedNode subscription.Node
	for _, n := range parsed.Nodes {
		if n.Name == "strict-node" {
			strictNode = n
		} else {
			selfSignedNode = n
		}
	}
	optInCompiled, err := chain.CompileOmni(chain.OmniInput{
		Topology:         chain.TopologyChain,
		Hops:             []subscription.Node{selfSignedNode, strictNode},
		Preset:           "allProxy",
		AllowInsecureTLS: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	optInGuard := chain.EnhanceGuardOptions{
		RequireFixedExit: false,
		AllowUDP:         false,
		AllowSplitDirect: false,
		AllowInsecureTLS: true,
	}
	if err := chain.ValidateEnhancedConfig(optInCompiled.MihomoConfig, optInCompiled.MihomoConfig, optInGuard); err != nil {
		t.Fatalf("expected declared selfsigned proxy to pass guard with AllowInsecureTLS=true, got %v", err)
	}
	// Forging skip-cert-verify onto strict-node must still fail even when AllowInsecureTLS=true
	var forgedDoc map[string]any
	_ = json.Unmarshal([]byte(optInCompiled.MihomoConfig), &forgedDoc)
	forgedDoc["proxies"].([]any)[1].(map[string]any)["skip-cert-verify"] = true
	forgedBytes, _ := json.Marshal(forgedDoc)
	if err := chain.ValidateEnhancedConfig(optInCompiled.MihomoConfig, string(forgedBytes), optInGuard); err == nil || err.Error() != "GUARD_TLS_INSECURE_FORBIDDEN" {
		t.Fatalf("expected GUARD_TLS_INSECURE_FORBIDDEN when forging onto strict node, got %v", err)
	}
}
