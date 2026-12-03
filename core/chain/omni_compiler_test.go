package chain_test

import (
	"encoding/base64"
	"encoding/json"
	"testing"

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
