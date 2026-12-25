package chain_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/metacubex/mihomo/component/geodata"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/subscription"
	"github.com/omniproxy/core/xray"
)

func TestCompileOmniSingleHopMultiHopAndHybridXrayMihomo(t *testing.T) {
	pbk := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	hop1, _ := subscription.ParseURI("vless://11111111-2222-3333-4444-555555555555@entry.example.com:443?type=tcp&security=reality&pbk=" + pbk + "&sid=01ab&fp=chrome&sni=www.microsoft.com#Hop1")
	hop2, _ := subscription.ParseURI("ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:relaypass")) + "@relay.example.com:8388#Hop2")

	// 1. Single-Hop mode
	singleRes, err := chain.CompileOmni(chain.OmniInput{
		Topology: chain.TopologySingle,
		Hops:     []subscription.Node{hop2},
		Preset:   "allProxy",
	})
	if err != nil {
		t.Fatalf("Single-hop compile failed: %v", err)
	}
	if singleRes.EngineMode != xray.ModeMihomoOnly {
		t.Fatalf("expected mihomo_only, got %s", singleRes.EngineMode)
	}
	parsedSingle, err := executor.ParseWithBytes([]byte(singleRes.MihomoConfig))
	if err != nil {
		t.Fatalf("Mihomo rejected single-hop config: %v", err)
	}
	for _, p := range parsedSingle.Proxies {
		p.Close()
	}

	// 2. Multi-Hop (3-hop: Hop1 -> Hop2 -> Fixed Exit)
	multiRes, err := chain.CompileOmni(chain.OmniInput{
		Topology: chain.TopologyChain,
		Hops:     []subscription.Node{hop1, hop2},
		Exit:     &chain.Endpoint{Host: "exit.example.com", Port: 1080, Username: "u1", Password: "p1"},
		Preset:   "allProxy",
	})
	if err != nil {
		t.Fatalf("Multi-hop compile failed: %v", err)
	}
	parsedMulti, err := executor.ParseWithBytes([]byte(multiRes.MihomoConfig))
	if err != nil {
		t.Fatalf("Mihomo rejected 3-hop config: %v", err)
	}
	for _, p := range parsedMulti.Proxies {
		p.Close()
	}

	// 3. Cycle rejection
	if _, err := chain.CompileOmni(chain.OmniInput{
		Topology: chain.TopologyChain,
		Hops:     []subscription.Node{hop1, hop1},
		Preset:   "allProxy",
	}); err == nil || err.Error() != "CHAIN_CYCLE_DETECTED" {
		t.Fatalf("expected CHAIN_CYCLE_DETECTED, got %v", err)
	}

	// 4. Hybrid Dual-Core (Xray Fragment+Noise Front -> Mihomo Router -> Fixed SOCKS5 Exit)
	hybridRes, err := chain.CompileOmni(chain.OmniInput{
		Topology: chain.TopologyChain,
		Hops:     []subscription.Node{hop1},
		Exit:     &chain.Endpoint{Host: "residential.example.com", Port: 1080, Username: "res", Password: "secret"},
		Preset:   "allProxy",
		AntiDPI: &xray.AntiDPIConfig{
			EnableFragment: true,
			EnableNoise:    true,
		},
	})
	if err != nil {
		t.Fatalf("Hybrid compile failed: %v", err)
	}
	if hybridRes.EngineMode != xray.ModeHybridXrayMihomo || hybridRes.XrayConfig == "" || hybridRes.MihomoConfig == "" {
		t.Fatalf("expected hybrid configs, got mode=%s", hybridRes.EngineMode)
	}
	var xrayDoc map[string]any
	if err := json.Unmarshal([]byte(hybridRes.XrayConfig), &xrayDoc); err != nil {
		t.Fatalf("invalid Xray JSON: %v", err)
	}
	parsedHybrid, err := executor.ParseWithBytes([]byte(hybridRes.MihomoConfig))
	if err != nil {
		t.Fatalf("Mihomo rejected hybrid bridge config: %v", err)
	}
	for _, p := range parsedHybrid.Proxies {
		p.Close()
	}
}

func TestHybridHopPartitionKeepsMihomoTailOutOfXray(t *testing.T) {
	front, ok := subscription.ParseURI("vless://11111111-2222-3333-4444-555555555555@entry.example.com:443?type=ws&security=tls&sni=entry.example.com&path=%2Fws#Front")
	if !ok {
		t.Fatal("failed to parse VLESS fixture")
	}
	for _, tailYAML := range []string{
		"proxies: [{name: tail, type: ss, server: tail.example.com, port: 8388, cipher: aes-256-gcm, password: fixture}]",
		"proxies: [{name: tail, type: snell, server: tail.example.com, port: 9443, psk: AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=, version: 3}]",
	} {
		imported, err := subscription.Parse([]byte(tailYAML))
		if err != nil {
			t.Fatal(err)
		}
		if len(imported.Nodes) != 1 {
			t.Fatalf("unexpected imported tail count: %d", len(imported.Nodes))
		}
		hops := []subscription.Node{front, imported.Nodes[0]}
		antiDPI := &xray.AntiDPIConfig{EnableFragment: true}
		plan, err := chain.CompileOmni(chain.OmniInput{Topology: chain.TopologyChain, Hops: hops, Preset: "allProxy", AntiDPI: antiDPI})
		if err != nil {
			t.Fatal(err)
		}
		if plan.EngineMode != xray.ModeHybridXrayMihomo || plan.XrayHopCount != 1 {
			t.Fatalf("wrong partition for %s: mode=%s Xray hops=%d", hops[1].Protocol, plan.EngineMode, plan.XrayHopCount)
		}
		startup, err := xray.BuildCoProcessorConfig(hops[:plan.XrayHopCount], antiDPI, 33001, "fixture", "fixture")
		if err != nil {
			t.Fatalf("Xray received a Mihomo-only tail: %v", err)
		}
		var doc struct {
			Outbounds []struct {
				Protocol string `json:"protocol"`
			} `json:"outbounds"`
		}
		if err := json.Unmarshal([]byte(startup), &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.Outbounds) != 2 || doc.Outbounds[0].Protocol != "vless" {
			t.Fatalf("tail was duplicated into Xray: %s", startup)
		}
		var mihomo struct {
			Proxies []map[string]any `json:"proxies"`
		}
		if err := json.Unmarshal([]byte(plan.MihomoConfig), &mihomo); err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, proxy := range mihomo.Proxies {
			if proxy["server"] == "tail.example.com" {
				found++
			}
		}
		if found != 1 {
			t.Fatalf("Mihomo tail count=%d", found)
		}
		parsed, err := executor.ParseWithBytes([]byte(plan.MihomoConfig))
		if err != nil {
			t.Fatalf("Mihomo rejected its assigned tail: %v", err)
		}
		for _, proxy := range parsed.Proxies {
			proxy.Close()
		}
	}
}

func TestCompileOmniAntiLeakRulesDNSAndSniffer(t *testing.T) {
	hop, ok := subscription.ParseURI("ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:relaypass")) + "@relay.example.com:8388#Hop")
	if !ok {
		t.Fatal("failed to parse SS fixture")
	}

	// 1. allProxy + EnableUDP: false
	allProxyRes, err := chain.CompileOmni(chain.OmniInput{
		Topology:  chain.TopologySingle,
		Hops:      []subscription.Node{hop},
		Preset:    "allProxy",
		EnableUDP: false,
	})
	if err != nil {
		t.Fatalf("allProxy compile failed: %v", err)
	}
	parsedAllProxy, err := executor.ParseWithBytes([]byte(allProxyRes.MihomoConfig))
	if err != nil {
		t.Fatalf("Mihomo rejected allProxy config: %v", err)
	}
	for _, p := range parsedAllProxy.Proxies {
		p.Close()
	}
	var allDoc map[string]any
	if err := json.Unmarshal([]byte(allProxyRes.MihomoConfig), &allDoc); err != nil {
		t.Fatal(err)
	}
	allRules := allDoc["rules"].([]any)
	if len(allRules) == 0 || allRules[0] != "NETWORK,udp,REJECT" {
		t.Fatalf("expected NETWORK,udp,REJECT as first rule, got %v", allRules[0])
	}
	allDNS := allDoc["dns"].(map[string]any)
	if allDNS["respect-rules"] != true || allDNS["ipv6"] != false {
		t.Fatalf("expected respect-rules=true and ipv6=false, got %v", allDNS)
	}
	if _, exists := allDNS["direct-nameserver"]; exists {
		t.Fatalf("direct-nameserver must be absent in allProxy mode")
	}
	if _, exists := allDNS["nameserver-policy"]; exists {
		t.Fatalf("nameserver-policy must be absent in allProxy mode")
	}
	allSniffer := allDoc["sniffer"].(map[string]any)
	if allSniffer["enable"] != true || allSniffer["parse-pure-ip"] != true {
		t.Fatalf("expected sniffer enabled with parse-pure-ip, got %v", allSniffer)
	}
	if err := chain.ValidateEnhancedConfig(allProxyRes.MihomoConfig, allProxyRes.MihomoConfig, chain.EnhanceGuardOptions{
		RequireFixedExit: false,
		AllowUDP:         false,
		AllowSplitDirect: false,
	}); err != nil {
		t.Fatalf("ValidateEnhancedConfig failed on allProxy output: %v", err)
	}

	// 2. chinaDirect + EnableUDP: true (load verified bundled geodata)
	runtimeDirectory := t.TempDir()
	for _, file := range chain.RuleFiles() {
		data, err := os.ReadFile(filepath.Join("../../android/app/src/main/assets/rules", file.Name))
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(data)
		if int64(len(data)) != file.Bytes || hex.EncodeToString(digest[:]) != file.SHA256 {
			t.Fatal("unverified geodata cannot enter isolated parser test")
		}
		if err := os.WriteFile(filepath.Join(runtimeDirectory, file.Name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	previousHome := C.Path.HomeDir()
	previousGeodataMode := geodata.GeodataMode()
	C.SetHomeDir(runtimeDirectory)
	geodata.ClearGeoSiteCache()
	geodata.ClearGeoIPCache()
	t.Cleanup(func() {
		geodata.ClearGeoSiteCache()
		geodata.ClearGeoIPCache()
		C.SetHomeDir(previousHome)
		geodata.SetGeodataMode(previousGeodataMode)
	})

	chinaRes, err := chain.CompileOmni(chain.OmniInput{
		Topology:    chain.TopologySingle,
		Hops:        []subscription.Node{hop},
		Preset:      "chinaDirect",
		RuleVersion: chain.RuleVersion,
		EnableUDP:   true,
	})
	if err != nil {
		t.Fatalf("chinaDirect compile failed: %v", err)
	}
	parsedChina, err := executor.ParseWithBytes([]byte(chinaRes.MihomoConfig))
	if err != nil {
		t.Fatalf("Mihomo rejected chinaDirect config: %v", err)
	}
	geodata.SetGeodataMode(parsedChina.General.GeodataMode)
	for _, p := range parsedChina.Proxies {
		p.Close()
	}

	matchRule := func(host, ip string, network C.NetWork, port uint16) string {
		metadata := &C.Metadata{
			Host:    host,
			DstIP:   netip.MustParseAddr(ip),
			DstPort: port,
			NetWork: network,
		}
		for _, rule := range parsedChina.Rules {
			if ok, adapter := rule.Match(metadata, C.RuleMatchHelper{}); ok {
				return adapter
			}
		}
		return ""
	}

	if got := matchRule("browserleaks.com", "119.133.7.14", C.UDP, 443); got != "CHAIN_DESK_EXIT" {
		t.Fatalf("expected UDP/443 for pinned domain with EnableUDP=true to route via CHAIN_DESK_EXIT, got %s", got)
	}
	for _, host := range []string{
		"browserleaks.com",
		"ipleak.net",
		"ping0.cc",
		"scamalytics.com",
		"whoer.net",
		"pixelscan.net",
		"ipinfo.io",
		"test-ipv6.com",
		"api.openai.com",
		"chatgpt.com",
		"api.anthropic.com",
		"claude.ai",
		"cursor.com",
		"gemini.google.com",
	} {
		// Even if a domestic CDN/cache IPv4 (119.133.7.14) is paired, pinned domains must route via CHAIN_DESK_EXIT.
		if got := matchRule(host, "119.133.7.14", C.TCP, 443); got != "CHAIN_DESK_EXIT" {
			t.Fatalf("%s with CN IPv4: expected CHAIN_DESK_EXIT, got %s", host, got)
		}
	}
	if got := matchRule("baidu.com", "1.1.1.1", C.TCP, 443); got != "DIRECT" {
		t.Fatalf("baidu.com: expected DIRECT, got %s", got)
	}

	// 3. Verify shared PinnedProxyDomainSuffixes includes expanded AI/IDE coverage
	pinnedSet := make(map[string]bool)
	for _, d := range chain.PinnedProxyDomainSuffixes() {
		pinnedSet[d] = true
	}
	for _, wantDomain := range []string{"claudeusercontent.com", "perplexity.ai", "githubcopilot.com", "windsurf.com", "grok.com"} {
		if !pinnedSet[wantDomain] {
			t.Fatalf("expected %s in PinnedProxyDomainSuffixes()", wantDomain)
		}
	}

	// 4. Verify BlockQuic: true blocks UDP/443 + TCP/UDP 853 while allowing general UDP (e.g. 5353) when EnableUDP=true
	quicRes, err := chain.CompileOmni(chain.OmniInput{
		Topology:    chain.TopologySingle,
		Hops:        []subscription.Node{hop},
		Preset:      "chinaDirect",
		RuleVersion: chain.RuleVersion,
		EnableUDP:   true,
		BlockQuic:   true,
	})
	if err != nil {
		t.Fatalf("BlockQuic compile failed: %v", err)
	}
	parsedQuic, err := executor.ParseWithBytes([]byte(quicRes.MihomoConfig))
	if err != nil {
		t.Fatalf("Mihomo rejected BlockQuic config: %v", err)
	}
	geodata.SetGeodataMode(parsedQuic.General.GeodataMode)
	for _, p := range parsedQuic.Proxies {
		p.Close()
	}
	matchQuic := func(host, ip string, network C.NetWork, port uint16) string {
		m := &C.Metadata{Host: host, DstIP: netip.MustParseAddr(ip), DstPort: port, NetWork: network}
		for _, rule := range parsedQuic.Rules {
			if ok, adapter := rule.Match(m, C.RuleMatchHelper{}); ok {
				return adapter
			}
		}
		return ""
	}
	if got := matchQuic("browserleaks.com", "198.51.100.1", C.UDP, 443); got != "REJECT" {
		t.Fatalf("BlockQuic=true: UDP/443 matched %s, want REJECT", got)
	}
	if got := matchQuic("dns.google", "8.8.8.8", C.TCP, 853); got != "REJECT" {
		t.Fatalf("BlockQuic=true: TCP/853 matched %s, want REJECT", got)
	}
	if got := matchQuic("dns.google", "8.8.8.8", C.UDP, 853); got != "REJECT" {
		t.Fatalf("BlockQuic=true: UDP/853 matched %s, want REJECT", got)
	}
	if got := matchQuic("browserleaks.com", "198.51.100.1", C.UDP, 5353); got != "CHAIN_DESK_EXIT" {
		t.Fatalf("BlockQuic=true + EnableUDP=true: UDP/5353 matched %s, want CHAIN_DESK_EXIT", got)
	}

	// 5. Verify BlockQuic: true with EnableUDP: false keeps NETWORK,udp,REJECT at rules[0] and passes ValidateEnhancedConfig
	strictRes, err := chain.CompileOmni(chain.OmniInput{
		Topology:  chain.TopologySingle,
		Hops:      []subscription.Node{hop},
		Preset:    "allProxy",
		EnableUDP: false,
		BlockQuic: true,
	})
	if err != nil {
		t.Fatalf("strict BlockQuic compile failed: %v", err)
	}
	var strictDoc map[string]any
	if err := json.Unmarshal([]byte(strictRes.MihomoConfig), &strictDoc); err != nil {
		t.Fatal(err)
	}
	strictRules := strictDoc["rules"].([]any)
	if strictRules[0] != "NETWORK,udp,REJECT" || strictRules[1] != "DST-PORT,853,REJECT" {
		t.Fatalf("unexpected strict BlockQuic rules prefix: %v", strictRules[:2])
	}
	if err := chain.ValidateEnhancedConfig(strictRes.MihomoConfig, strictRes.MihomoConfig, chain.EnhanceGuardOptions{
		RequireFixedExit: false,
		AllowUDP:         false,
		AllowSplitDirect: false,
	}); err != nil {
		t.Fatalf("ValidateEnhancedConfig failed on strict BlockQuic config: %v", err)
	}

	var chinaDoc map[string]any
	if err := json.Unmarshal([]byte(chinaRes.MihomoConfig), &chinaDoc); err != nil {
		t.Fatal(err)
	}
	chinaDNS := chinaDoc["dns"].(map[string]any)
	wantOverseas := []any{
		"https://1.1.1.1/dns-query#CHAIN_DESK_EXIT",
		"https://8.8.8.8/dns-query#CHAIN_DESK_EXIT",
	}
	if !reflect.DeepEqual(chinaDNS["nameserver"], wantOverseas) {
		t.Fatalf("unexpected nameserver: %v", chinaDNS["nameserver"])
	}
	policy := chinaDNS["nameserver-policy"].(map[string]any)
	for _, key := range []string{
		"+.browserleaks.com",
		"+.ipleak.net",
		"+.ping0.cc",
		"+.openai.com",
		"+.anthropic.com",
	} {
		if !reflect.DeepEqual(policy[key], wantOverseas) {
			t.Fatalf("nameserver-policy[%s] = %v, want %v", key, policy[key], wantOverseas)
		}
	}
	wantDirect := []any{
		"https://dns.alidns.com/dns-query#DIRECT",
		"https://doh.pub/dns-query#DIRECT",
	}
	if !reflect.DeepEqual(policy["geosite:cn"], wantDirect) {
		t.Fatalf("nameserver-policy[geosite:cn] = %v, want %v", policy["geosite:cn"], wantDirect)
	}
}

func TestAllowInsecureTLSIsOptInAndScopedToDeclaredNodes(t *testing.T) {
	yamlSrc := `
proxies:
  - { name: "strict-node", type: trojan, server: strict.example.com, port: 443, password: "p1", skip-cert-verify: false }
  - { name: "selfsigned-node", type: anytls, server: ss.example.com, port: 8443, password: "p2", sni: "www.apple.com", skip-cert-verify: true }
`
	parsed, err := subscription.Parse([]byte(yamlSrc))
	if err != nil || len(parsed.Nodes) != 2 {
		t.Fatalf("unexpected parse result: %+v (%v)", parsed, err)
	}
	var strictNode, selfSignedNode subscription.Node
	for _, n := range parsed.Nodes {
		if _, leaked := n.Options["skip-cert-verify"]; leaked {
			t.Fatalf("skip-cert-verify leaked into options on %s", n.Name)
		}
		if n.Name == "strict-node" {
			strictNode = n
		} else if n.Name == "selfsigned-node" {
			selfSignedNode = n
		}
	}
	if strictNode.DeclaredInsecureTLS || !selfSignedNode.DeclaredInsecureTLS {
		t.Fatalf("unexpected DeclaredInsecureTLS flags: strict=%v selfSigned=%v", strictNode.DeclaredInsecureTLS, selfSignedNode.DeclaredInsecureTLS)
	}

	// Default AllowInsecureTLS=false must emit strict TLS (no skip-cert-verify)
	strictRes, err := chain.CompileOmni(chain.OmniInput{
		Topology: chain.TopologyChain,
		Hops:     []subscription.Node{selfSignedNode, strictNode},
		Preset:   "allProxy",
	})
	if err != nil {
		t.Fatal(err)
	}
	var strictDoc map[string]any
	_ = json.Unmarshal([]byte(strictRes.MihomoConfig), &strictDoc)
	for _, p := range strictDoc["proxies"].([]any) {
		if p.(map[string]any)["skip-cert-verify"] == true {
			t.Fatalf("expected no skip-cert-verify when AllowInsecureTLS is false: %v", p)
		}
	}

	// Opt-in AllowInsecureTLS=true enables skip-cert-verify ONLY on nodes with DeclaredInsecureTLS=true
	optInRes, err := chain.CompileOmni(chain.OmniInput{
		Topology:         chain.TopologyChain,
		Hops:             []subscription.Node{selfSignedNode, strictNode},
		Preset:           "allProxy",
		AllowInsecureTLS: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	var optInDoc map[string]any
	_ = json.Unmarshal([]byte(optInRes.MihomoConfig), &optInDoc)
	proxies := optInDoc["proxies"].([]any)
	if proxies[0].(map[string]any)["skip-cert-verify"] != true {
		t.Fatalf("expected selfsigned-node to emit skip-cert-verify: true, got %v", proxies[0])
	}
	if proxies[1].(map[string]any)["skip-cert-verify"] == true {
		t.Fatalf("strict-node must NOT inherit skip-cert-verify: true, got %v", proxies[1])
	}
}
