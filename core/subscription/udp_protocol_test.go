package subscription_test

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"testing"

	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/subscription"
	"github.com/metacubex/mihomo/hub/executor"
	"go.yaml.in/yaml/v3"
)

func TestFixedEndpointUDPProtocolsCompileWithoutTrustBypass(t *testing.T) {
	wgKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	privateKey, _ := x509.MarshalECPrivateKey(ecKey)
	publicKey, _ := x509.MarshalPKIXPublicKey(&ecKey.PublicKey)
	for _, node := range []map[string]any{
		{"type": "hysteria", "auth-str": "fixture", "up": "10 Mbps", "down": "20 Mbps"},
		{"type": "hysteria2", "password": "fixture", "obfs": "salamander", "obfs-password": "fixture"},
		{"type": "tuic", "uuid": "11111111-1111-1111-1111-111111111111", "password": "fixture", "congestion-controller": "cubic"},
		{"type": "shadowquic", "username": "fixture", "password": "fixture"},
		{"type": "wireguard", "ip": "10.0.0.2", "private-key": base64.StdEncoding.EncodeToString(wgKey.Bytes()), "public-key": base64.StdEncoding.EncodeToString(wgKey.PublicKey().Bytes())},
		{"type": "masque", "network": "h3", "ip": "10.0.0.2", "private-key": base64.StdEncoding.EncodeToString(privateKey), "public-key": base64.StdEncoding.EncodeToString(publicKey)},
	} {
		t.Run(node["type"].(string), func(t *testing.T) {
			node["server"], node["port"] = "192.0.2.1", 443
			source, err := yaml.Marshal(map[string]any{"proxies": []any{node}})
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := subscription.Parse(source)
			if err != nil {
				t.Fatal(err)
			}
			if parsed.Nodes[0].Rejection != "" {
				t.Fatalf("valid fixed-endpoint front rejected: %s", parsed.Nodes[0].Rejection)
			}
			compiled, err := chain.Compile(chain.Input{Front: parsed.Nodes[0], Exit: chain.Endpoint{Host: "192.0.2.2", Port: 1080}, Preset: "allProxy"})
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := executor.ParseWithBytes([]byte(compiled.Config))
			if err != nil {
				t.Fatalf("pinned adapter rejected front: %v", err)
			}
			for _, proxy := range cfg.Proxies {
				proxy.Close()
			}
		})
	}
}

func TestMultiPortAndMultiPeerSchemasValidateAndParseInPinnedCore(t *testing.T) {
	wgKey1, _ := ecdh.X25519().GenerateKey(rand.Reader)
	wgKey2, _ := ecdh.X25519().GenerateKey(rand.Reader)
	validNodes := []map[string]any{
		{"type": "hysteria2", "server": "192.0.2.1", "port": 443, "ports": "1000-1010,2000", "hop-interval": "30", "password": "fixture"},
		{"type": "hysteria", "server": "192.0.2.1", "port": 443, "ports": "1000-1010", "hop-interval": 30, "auth-str": "fixture", "up": "10 Mbps", "down": "20 Mbps"},
		{"type": "mieru", "server": "192.0.2.1", "port-range": "3000-3010", "transport": "UDP", "username": "fixture", "password": "fixture"},
		{
			"type": "wireguard", "ip": "10.0.0.2", "private-key": base64.StdEncoding.EncodeToString(wgKey1.Bytes()),
			"peers": []any{
				map[string]any{"server": "peer1.example", "port": 51820, "public-key": base64.StdEncoding.EncodeToString(wgKey1.PublicKey().Bytes()), "allowed-ips": []any{"10.0.0.0/24"}},
				map[string]any{"server": "peer2.example", "port": 51821, "public-key": base64.StdEncoding.EncodeToString(wgKey2.PublicKey().Bytes()), "allowed-ips": []any{"0.0.0.0/0"}},
			},
		},
	}
	for _, node := range validNodes {
		source, _ := yaml.Marshal(map[string]any{"proxies": []any{node}})
		parsed, err := subscription.Parse(source)
		if err != nil || parsed.Nodes[0].Rejection != "" {
			t.Fatalf("valid multi-endpoint node rejected (%s): %+v (%v)", node["type"], parsed, err)
		}
		compiled, err := chain.Compile(chain.Input{Front: parsed.Nodes[0], Exit: chain.Endpoint{Host: "192.0.2.2", Port: 1080}, Preset: "allProxy"})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := executor.ParseWithBytes([]byte(compiled.Config))
		if err != nil {
			t.Fatalf("pinned core rejected %s: %v", node["type"], err)
		}
		for _, proxy := range cfg.Proxies {
			proxy.Close()
		}
	}
	for _, bad := range []map[string]any{
		{"type": "hysteria2", "server": "192.0.2.1", "port": 443, "ports": "2000-1000", "password": "fixture"},
		{"type": "hysteria2", "server": "192.0.2.1", "port": 443, "ports": "0-10", "password": "fixture"},
		{"type": "mieru", "server": "192.0.2.1", "port": 443, "port-range": "3000-3010", "transport": "TCP", "username": "fixture", "password": "fixture"},
		{"type": "wireguard", "ip": "10.0.0.2", "private-key": base64.StdEncoding.EncodeToString(wgKey1.Bytes()), "peers": []any{
			map[string]any{"server": "peer1.example", "port": 51820, "public-key": base64.StdEncoding.EncodeToString(wgKey1.PublicKey().Bytes()), "allowed-ips": []any{"::/0"}},
		}},
	} {
		source, _ := yaml.Marshal(map[string]any{"proxies": []any{bad}})
		parsed, err := subscription.Parse(source)
		if err != nil || parsed.Nodes[0].Rejection == "" {
			t.Fatalf("invalid multi-endpoint config accepted (%s): %+v (%v)", bad["type"], parsed, err)
		}
	}
}
