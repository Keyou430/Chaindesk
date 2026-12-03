package engine

import (
	"encoding/json"
	"io"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/subscription"
	"github.com/omniproxy/core/xray"
)

func TestOmniRuntimeLifecycleSingleAndHybridXray(t *testing.T) {
	imported, err := subscription.Parse([]byte("vless://11111111-2222-3333-4444-555555555555@vless.example.com:443?type=ws&security=tls&sni=vless.example.com&path=%2Fws#HybridNode"))
	if err != nil || len(imported.Nodes) != 1 {
		t.Fatalf("import failed: %v", err)
	}

	// 1. Single-hop mihomo_only with hev_socks5_tunnel authenticated local listener
	rawSingle, err := json.Marshal(OmniRuntimeInput{
		Omni: chain.OmniInput{
			Topology: chain.TopologySingle,
			Hops:     imported.Nodes,
			Preset:   "allProxy",
		},
		ResolvedHosts: map[string]string{
			"vless.example.com": "198.51.100.25",
		},
		TunStack: "hev_socks5_tunnel",
	})
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	info, err := startOmniForHostTest(rawSingle)
	if err != nil {
		t.Fatalf("startOmni single failed: %v", err)
	}
	if info.SessionID == 0 || info.LocalSocksPort <= 0 || info.LocalSocksUser == "" {
		_ = StopSession(info.SessionID)
		t.Fatalf("unexpected OmniSessionInfo: %+v", info)
	}
	if !xray.VerifySOCKS5Auth(xray.BridgeCredentials{
		Host:     "127.0.0.1",
		Port:     info.LocalSocksPort,
		Username: info.LocalSocksUser,
		Password: info.LocalSocksPass,
	}, 2*time.Second) {
		_ = StopSession(info.SessionID)
		t.Fatalf("expected Mihomo local authenticated SOCKS5 listener on port %d to accept RFC1929 handshake", info.LocalSocksPort)
	}
	if err := StopSession(info.SessionID); err != nil {
		t.Fatalf("StopSession failed: %v", err)
	}

	// 2. Hybrid Xray + Mihomo cascade when staged xray.exe is available on Windows
	if runtime.GOOS == "windows" {
		xrayBin := filepath.Join("..", "..", "desktop", "src-tauri", "resources", "xray.exe")
		rawHybrid, _ := json.Marshal(OmniRuntimeInput{
			Omni: chain.OmniInput{
				Topology: chain.TopologyChain,
				Hops:     imported.Nodes,
				Exit: &chain.Endpoint{
					Host: "exit.example.com",
					Port: 1080,
				},
				Preset: "allProxy",
				AntiDPI: &xray.AntiDPIConfig{
					EnableFragment:  true,
					FragmentPackets: "tlshello",
					FragmentLength:  "30-60",
					FragmentDelay:   "5-15",
				},
			},
			ResolvedHosts: map[string]string{
				"vless.example.com": "198.51.100.25",
				"exit.example.com":  "198.51.100.99",
			},
			TunStack:       "proxy_only",
			XrayBinaryPath: xrayBin,
		})
		hInfo, err := startOmniForHostTest(rawHybrid)
		if err != nil {
			t.Fatalf("startOmni hybrid xray+mihomo failed: %v", err)
		}
		if hInfo.EngineMode != string(xray.ModeHybridXrayMihomo) {
			_ = StopSession(hInfo.SessionID)
			t.Fatalf("expected hybrid_xray_mihomo, got %s", hInfo.EngineMode)
		}
		if err := StopSession(hInfo.SessionID); err != nil {
			t.Fatalf("StopSession hybrid failed: %v", err)
		}
	}
}

func startOmniForHostTest(raw []byte) (OmniSessionInfo, error) {
	return startOmniSessionInternal(raw, noopCloser{}, func(_ string) (io.Closer, error) {
		return noopCloser{}, nil
	}, func(_ int) bool { return true })
}
