package subscription_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/subscription"
	"github.com/metacubex/mihomo/hub/executor"
)

func TestWebSocketOptionsSurviveProfileAndChainCompilation(t *testing.T) {
	source := `proxies:
- name: fixture
  type: vless
  server: front.example
  port: 443
  uuid: 11111111-1111-1111-1111-111111111111
  tls: true
  network: ws
  ws-opts:
    path: /隧道?token=fixture&mode=1
    headers: {Host: edge.example}
    max-early-data: 2048
    early-data-header-name: Sec-WebSocket-Protocol
    v2ray-http-upgrade: true
`
	result, err := subscription.Parse([]byte(source))
	if err != nil || len(result.Nodes) != 1 {
		t.Fatalf("import failed: %v", err)
	}
	if result.Nodes[0].Rejection != "" {
		t.Fatalf("valid TLS WebSocket rejected: %s", result.Nodes[0].Rejection)
	}
	encoded, _ := json.Marshal(result.Nodes[0])
	var restored subscription.Node
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	validated, err := subscription.Validate(restored)
	if err != nil {
		t.Fatalf("JSON profile round trip failed: %v", err)
	}
	compiled, err := chain.Compile(chain.Input{Front: validated, Exit: chain.Endpoint{Host: "exit.example", Port: 1080}, Preset: "allProxy"})
	if err != nil {
		t.Fatal(err)
	}
	var document struct{ Proxies []map[string]any }
	if err := json.Unmarshal([]byte(compiled.Config), &document); err != nil {
		t.Fatal(err)
	}
	ws, ok := document.Proxies[0]["ws-opts"].(map[string]any)
	if !ok || ws["path"] != "/隧道?token=fixture&mode=1" || ws["max-early-data"] != float64(2048) || ws["v2ray-http-upgrade"] != true {
		t.Fatal("transport options lost during profile or compile")
	}
	if ws["headers"].(map[string]any)["Host"] != "edge.example" || document.Proxies[1]["dialer-proxy"] != "CHAIN_DESK_FRONT" {
		t.Fatal("HTTP Host or fixed-exit direction changed")
	}
	parsed, err := executor.ParseWithBytes([]byte(compiled.Config))
	if err != nil {
		t.Fatalf("pinned core rejected compiled WebSocket: %v", err)
	}
	for _, proxy := range parsed.Proxies {
		proxy.Close()
	}
	validated.Options["ws-opts"].(map[string]any)["headers"].(map[string]any)["Host"] = "changed.example"
	if restored.Options["ws-opts"].(map[string]any)["headers"].(map[string]any)["Host"] != "edge.example" {
		t.Fatal("validation retained mutable nested profile data")
	}
	if restored.ID != result.Nodes[0].ID {
		t.Fatal("nested Unicode identity changed after JSON round trip")
	}
}

func TestTransportIdentityDistinguishesPathAndHost(t *testing.T) {
	base := "proxies: [{type: vless, server: front.example, port: 443, uuid: 11111111-1111-1111-1111-111111111111, tls: true, network: ws, ws-opts: {path: /one, headers: {Host: edge.example}}}]"
	ids := map[string]bool{}
	for _, source := range []string{base, strings.Replace(base, "/one", "/two", 1), strings.Replace(base, "edge.example", "other.example", 1)} {
		result, err := subscription.Parse([]byte(source))
		if err != nil || result.Nodes[0].Rejection != "" {
			t.Fatalf("transport import failed: %v", err)
		}
		if ids[result.Nodes[0].ID] {
			t.Fatal("different WebSocket path/Host collapsed to the same identity")
		}
		ids[result.Nodes[0].ID] = true
	}
}

func TestRejectsMalformedAndInjectedTransportOptions(t *testing.T) {
	for _, options := range []string{
		"ws-opts: wrong",
		"ws-opts: {path: 42}",
		"ws-opts: {max-early-data: -1}",
		"ws-opts: {max-early-data: 1.0}",
		"ws-opts: {headers: {Host: [edge.example]}}",
		"ws-opts: {headers: {'Bad Header': edge.example}}",
		"ws-opts: {headers: {Host: \"edge.example\\r\\nInjected: yes\"}}",
		"ws-opts: {headers: {X-Fixture: \"bad\\u0001\"}}",
		"ws-opts: {headers: {Host: edge.example, host: other.example}}",
		"ws-opts: {skip-cert-verify: true}",
		"ws-opts: {dialer-proxy: DIRECT}",
		"ws-opts: {path: /}, grpc-opts: {grpc-service-name: ignored}",
		"ws-headers: {Host: edge.example}",
	} {
		source := "proxies: [{type: vless, server: front.example, port: 443, uuid: 11111111-1111-1111-1111-111111111111, tls: true, network: ws, " + options + "}]"
		result, err := subscription.Parse([]byte(source))
		if err != nil || result.Nodes[0].Rejection == "" {
			t.Fatalf("malformed/injected transport accepted: %s (%v)", options, err)
		}
	}
}

func TestVLESSXHTTPWithDownloadSettingsSurvivesRoundTripAndRejectsUnsafe(t *testing.T) {
	source := `proxies:
- name: xhttp-front
  type: vless
  server: front.example
  port: 443
  uuid: 11111111-1111-1111-1111-111111111111
  tls: true
  network: xhttp
  xhttp-opts:
    path: /upload
    host: up.example
    mode: packet-up
    reuse-settings:
      max-concurrency: "16"
      h-keep-alive-period: 30
    download-settings:
      server: dl.example
      port: 8443
      tls: true
      path: /download
      host: dl.example
      servername: dl.example
      alpn: [h2]
`
	result, err := subscription.Parse([]byte(source))
	if err != nil || len(result.Nodes) != 1 || result.Nodes[0].Rejection != "" {
		t.Fatalf("valid VLESS xhttp rejected: %+v (%v)", result, err)
	}
	encoded, _ := json.Marshal(result.Nodes[0])
	var restored subscription.Node
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	compiled, err := chain.Compile(chain.Input{Front: restored, Exit: chain.Endpoint{Host: "exit.example", Port: 1080}, Preset: "allProxy"})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := executor.ParseWithBytes([]byte(compiled.Config))
	if err != nil {
		t.Fatalf("pinned core rejected VLESS xhttp: %v", err)
	}
	for _, proxy := range parsed.Proxies {
		proxy.Close()
	}
	strippedSource := "proxies: [{type: vless, server: front.example, port: 443, uuid: 11111111-1111-1111-1111-111111111111, tls: true, network: xhttp, xhttp-opts: {path: /up, download-settings: {server: dl.example, port: 443, skip-cert-verify: true}}}]"
	stripped, err := subscription.Parse([]byte(strippedSource))
	if err != nil || len(stripped.Nodes) != 1 || stripped.Nodes[0].Rejection != "" {
		t.Fatalf("valid VLESS xhttp with ignored skip-cert-verify rejected: %+v (%v)", stripped, err)
	}
	ds := stripped.Nodes[0].Options["xhttp-opts"].(map[string]any)["download-settings"].(map[string]any)
	if _, exists := ds["skip-cert-verify"]; exists {
		t.Fatal("download-settings skip-cert-verify escaped into node options")
	}
	strippedCompiled, err := chain.Compile(chain.Input{Front: stripped.Nodes[0], Exit: chain.Endpoint{Host: "exit.example", Port: 1080}, Preset: "allProxy"})
	if err != nil || strings.Contains(strippedCompiled.Config, "skip-cert-verify") {
		t.Fatalf("skip-cert-verify appeared in compiled xhttp config: %v", err)
	}
	ds["skip-cert-verify"] = true
	if _, err := chain.Compile(chain.Input{Front: stripped.Nodes[0], Exit: chain.Endpoint{Host: "exit.example", Port: 1080}, Preset: "allProxy"}); err == nil || err.Error() != "NO_VALID_FRONT" {
		t.Fatalf("forged download-settings skip-cert-verify accepted: %v", err)
	}
	for _, bad := range []struct {
		fields, code string
	}{
		{"xhttp-opts: {path: /up, download-settings: {server: dl.example, port: 443, skip-cert-verify: secret}}", "FRONT_FIELD_INVALID"},
		{"xhttp-opts: {path: /up, download-settings: {server: dl.example, port: 443, tls: false}}", "FRONT_TLS_INSECURE"},
		{"xhttp-opts: {path: /up, mode: stream-one, download-settings: {server: dl.example, port: 443}}", "FRONT_TRANSPORT_UNSUPPORTED"},
	} {
		badSource := "proxies: [{type: vless, server: front.example, port: 443, uuid: 11111111-1111-1111-1111-111111111111, tls: true, network: xhttp, " + bad.fields + "}]"
		rejected, err := subscription.Parse([]byte(badSource))
		if err != nil || rejected.Nodes[0].Rejection != bad.code {
			t.Fatalf("unsafe xhttp %s: got %+v (%v), want %s", bad.fields, rejected, err, bad.code)
		}
	}
}

func TestVLESSNullFlowAndNoneEncryptionSurviveRoundTrip(t *testing.T) {
	source := "proxies: [{name: 'fixture', type: vless, server: 198.51.100.10, port: 443, uuid: 11111111-1111-1111-1111-111111111111, alterId: 0, cipher: auto, udp: true, flow: null, encryption: none, tls: true, skip-cert-verify: false, servername: front.example, network: ws}]"
	result, err := subscription.Parse([]byte(source))
	if err != nil || len(result.Nodes) != 1 || result.Nodes[0].Rejection != "" {
		t.Fatalf("VLESS WS with null flow and encryption none rejected: %+v (%v)", result, err)
	}
	node := result.Nodes[0]
	if _, hasFlow := node.Options["flow"]; hasFlow {
		t.Fatal("null flow escaped into node options")
	}
	if _, hasEncryption := node.Options["encryption"]; hasEncryption {
		t.Fatal("encryption none escaped into node options")
	}
	encoded, _ := json.Marshal(node)
	var restored subscription.Node
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	validated, err := subscription.Validate(restored)
	if err != nil {
		t.Fatalf("JSON round trip validate failed: %v", err)
	}
	compiled, err := chain.Compile(chain.Input{Front: validated, Exit: chain.Endpoint{Host: "exit.example", Port: 1080}, Preset: "allProxy"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(compiled.Config, `"flow"`) || strings.Contains(compiled.Config, `"encryption"`) {
		t.Fatalf("unexpected flow/encryption leaked into compiled config")
	}
	parsed, err := executor.ParseWithBytes([]byte(compiled.Config))
	if err != nil {
		t.Fatalf("pinned core rejected VLESS WS node: %v", err)
	}
	for _, proxy := range parsed.Proxies {
		proxy.Close()
	}

	for _, forgedKey := range []string{"flow", "encryption"} {
		forged := restored
		forged.Options = map[string]any{}
		for k, v := range validated.Options {
			forged.Options[k] = v
		}
		if forgedKey == "flow" {
			forged.Options[forgedKey] = nil
		} else {
			forged.Options[forgedKey] = "none"
		}
		if _, err := chain.Compile(chain.Input{Front: forged, Exit: chain.Endpoint{Host: "exit.example", Port: 1080}, Preset: "allProxy"}); err == nil || err.Error() != "NO_VALID_FRONT" {
			t.Fatalf("forged %s option accepted: %v", forgedKey, err)
		}
	}

	for _, bad := range []struct {
		fields, code string
	}{
		{"type: vless, uuid: 11111111-1111-1111-1111-111111111111, tls: true, encryption: mlkem768x25519plus.native.1rtt.fixture", "FRONT_TRANSPORT_UNSUPPORTED"},
		{"type: vless, uuid: 11111111-1111-1111-1111-111111111111, tls: true, encryption: 123", "FRONT_FIELD_INVALID"},
		{"type: trojan, password: fixture, encryption: none", "FRONT_TRANSPORT_UNSUPPORTED"},
	} {
		rejected, err := subscription.Parse([]byte("proxies: [{server: front.example, port: 443, " + bad.fields + "}]"))
		if err != nil || rejected.Nodes[0].Rejection != bad.code {
			t.Fatalf("%s: got %+v (%v), want %s", bad.fields, rejected, err, bad.code)
		}
	}
}
