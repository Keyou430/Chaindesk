package subscription_test

import (
	"crypto/ed25519"
	"encoding/json"
	"strings"
	"testing"

	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/subscription"
	"github.com/metacubex/mihomo/hub/executor"
	"golang.org/x/crypto/ssh"
)

func TestAdditionalTCPProtocolsCompileWithRequiredTrust(t *testing.T) {
	key, err := ssh.NewPublicKey(ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize)).Public())
	if err != nil {
		t.Fatal(err)
	}
	hostKey := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	for _, fields := range []string{
		"type: ssr, cipher: aes-128-cfb, password: fixture, protocol: auth_sha1_v4, obfs: plain",
		"type: snell, psk: fixture, version: 3, obfs-opts: {mode: http, host: edge.example}",
		"type: socks5, tls: true, username: fixture, password: fixture",
		"type: http, tls: true, sni: edge.example, username: fixture, password: fixture, headers: {X-Fixture: yes-string}",
		"type: gost-relay, tls: true, username: fixture, password: fixture",
		"type: ssh, username: fixture, password: fixture, host-key: ['" + hostKey + "']",
		"type: mieru, transport: TCP, username: fixture, password: fixture",
		"type: sudoku, key: fixture, aead-method: chacha20-poly1305, http-mask: false",
		"type: trusttunnel, username: fixture, password: fixture, health-check: false",
	} {
		result, err := subscription.Parse([]byte("proxies: [{server: 192.0.2.1, port: 443, " + fields + "}]"))
		if err != nil {
			t.Fatal(err)
		}
		node := result.Nodes[0]
		t.Run(node.Protocol, func(t *testing.T) {
			if node.Rejection != "" {
				t.Fatalf("valid encrypted front rejected: %s", node.Rejection)
			}
			encoded, _ := json.Marshal(node)
			var restored subscription.Node
			if err := json.Unmarshal(encoded, &restored); err != nil {
				t.Fatal(err)
			}
			compiled, err := chain.Compile(chain.Input{Front: restored, Exit: chain.Endpoint{Host: "192.0.2.2", Port: 1080}, Preset: "allProxy"})
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := executor.ParseWithBytes([]byte(compiled.Config))
			if err != nil {
				t.Fatalf("pinned core rejected front: %v", err)
			}
			for _, proxy := range parsed.Proxies {
				proxy.Close()
			}
		})
	}
}

func TestNewProtocolsRejectMissingTrustAndUnsupportedSidePaths(t *testing.T) {
	for _, fields := range []string{
		"type: socks5, tls: false",
		"type: http, username: fixture, password: fixture",
		"type: gost-relay, password: fixture",
		"type: ssh, username: fixture, password: fixture",
		"type: ssh, username: fixture, private-key: /private/secret, host-key: [bad]",
		"type: snell, psk: '', version: 3",
		"type: sudoku, key: fixture, aead-method: none",
		"type: mieru, transport: TCP, port-range: 1000-2000, username: fixture, password: fixture",
		"type: trusttunnel, username: fixture, password: fixture, quic: true",
		"type: snell, psk: fixture, obfs-opts: {mode: http, dialer-proxy: DIRECT}",
		"type: http, tls: true, headers: {Host: \"edge.example\\r\\nInjected: yes\"}",
		"type: vless, uuid: 11111111-1111-1111-1111-111111111111, tls: true, network: tcp, xhttp-opts: {path: /ignored}",
		"type: anytls, password: fixture, ech-opts: {enable: true, config: ignored}",
	} {
		result, err := subscription.Parse([]byte("proxies: [{server: front.example, port: 443, " + fields + "}]"))
		if err != nil || result.Nodes[0].Rejection == "" {
			t.Fatalf("unsafe or unimplemented configuration accepted: %s (%v)", fields, err)
		}
	}
}
