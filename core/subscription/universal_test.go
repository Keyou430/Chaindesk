package subscription_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/omniproxy/core/subscription"
)

func TestUniversalImporterParsesShareURIsAndBase64AndExportsRoundTrip(t *testing.T) {
	pbk := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	vmessJSON, _ := json.Marshal(map[string]any{
		"v": "2", "ps": "VMess-WS", "add": "vmess.example.com", "port": "443",
		"id": "11111111-2222-3333-4444-555555555555", "aid": "0", "scy": "auto",
		"net": "ws", "host": "cdn.example.com", "path": "/ws", "tls": "tls", "sni": "cdn.example.com",
	})
	uris := []string{
		"vless://11111111-2222-3333-4444-555555555555@vless.example.com:443?type=xhttp&security=reality&pbk=" + pbk + "&sid=01ab&fp=chrome&sni=www.microsoft.com&path=%2Fapi&pqv=mlkemtest#VLESS-Reality-PQ",
		"vmess://" + base64.StdEncoding.EncodeToString(vmessJSON),
		"ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:supersecret")) + "@ss.example.com:8388#SS-Node",
		"anytls://anypass@any.example.com:443?sni=any.example.com&fp=chrome#AnyTLS-Node",
		"hy2://hypass@hy2.example.com:8443?sni=hy2.example.com&mport=20000-30000&obfs=salamander&obfs-password=obfspw#Hy2-Hop",
		"tuic://11111111-2222-3333-4444-555555555555:tuicpass@tuic.example.com:443?sni=tuic.example.com&congestion_control=bbr#TUIC-v5",
	}

	rawFeed := strings.Join(uris, "\n")
	res, err := subscription.Parse([]byte(rawFeed))
	if err != nil {
		t.Fatalf("Parse URI list failed: %v", err)
	}
	if res.Format != subscription.FormatURIList || len(res.Nodes) != 6 {
		t.Fatalf("unexpected URI result: format=%s count=%d", res.Format, len(res.Nodes))
	}
	for _, n := range res.Nodes {
		if n.Rejection != "" {
			t.Fatalf("expected valid node %s (%s), got rejection %s", n.Name, n.Protocol, n.Rejection)
		}
	}
	if res.Nodes[0].EngineHint != subscription.EngineXray {
		t.Fatalf("expected pqv REALITY VLESS node to prefer EngineXray, got %s", res.Nodes[0].EngineHint)
	}
	if res.Nodes[3].EngineHint != subscription.EngineMihomo {
		t.Fatalf("expected AnyTLS node to prefer EngineMihomo, got %s", res.Nodes[3].EngineHint)
	}

	// Round-trip Base64 export & re-import
	b64Feed := subscription.ExportSubscriptionBase64(res.Nodes)
	resB64, err := subscription.Parse([]byte(b64Feed))
	if err != nil {
		t.Fatalf("Parse Base64 feed failed: %v", err)
	}
	if resB64.Format != subscription.FormatBase64URI || len(resB64.Nodes) != 6 {
		t.Fatalf("unexpected Base64 result: format=%s count=%d", resB64.Format, len(resB64.Nodes))
	}
}

func TestUniversalImporterParsesXrayCustomJSON(t *testing.T) {
	pbk := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	xrayDoc := `{
		"remarks": "Imported-Xray-Custom",
		"outbounds": [
			{
				"tag": "proxy",
				"protocol": "vless",
				"settings": {
					"vnext": [{
						"address": "xray.example.com",
						"port": 443,
						"users": [{"id": "11111111-2222-3333-4444-555555555555", "flow": "xtls-rprx-vision"}]
					}]
				},
				"streamSettings": {
					"network": "tcp",
					"security": "reality",
					"realitySettings": {
						"serverName": "www.apple.com",
						"fingerprint": "chrome",
						"publicKey": "` + pbk + `",
						"shortId": "abcd",
						"mldsa65Verify": "pqkey"
					},
					"finalmask": {"tcp": [{"type": "fragment"}]}
				}
			},
			{"tag": "direct", "protocol": "freedom"}
		]
	}`
	res, err := subscription.Parse([]byte(xrayDoc))
	if err != nil {
		t.Fatalf("Parse Xray JSON failed: %v", err)
	}
	if res.Format != subscription.FormatXrayJSON || len(res.Nodes) != 1 {
		t.Fatalf("unexpected Xray JSON result: format=%s count=%d", res.Format, len(res.Nodes))
	}
	if res.Nodes[0].Rejection != "" || res.Nodes[0].EngineHint != subscription.EngineXray {
		t.Fatalf("unexpected Xray JSON node state: rejection=%s hint=%s", res.Nodes[0].Rejection, res.Nodes[0].EngineHint)
	}
}
