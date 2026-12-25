package xray

import (
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/omniproxy/core/subscription"
)

func TestStartCoProcessorWithStagedXrayBinary(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("staged xray.exe test runs on Windows host")
	}
	binPath := filepath.Join("..", "..", "desktop", "src-tauri", "resources", "xray.exe")
	res, err := subscription.Parse([]byte("vless://11111111-2222-3333-4444-555555555555@127.0.0.1:443?type=ws&security=tls&sni=example.com&path=%2Fws#XrayRealTest"))
	if err != nil || len(res.Nodes) != 1 {
		t.Fatalf("parse node failed: %v", err)
	}
	proc, err := StartCoProcessor(res.Nodes, CoProcessorOptions{
		BinaryPath: binPath,
		AntiDPI: &AntiDPIConfig{
			EnableFragment:  true,
			FragmentPackets: "tlshello",
			FragmentLength:  "20-50",
			FragmentDelay:   "5-10",
		},
		ReadinessTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("StartCoProcessor failed: %v", err)
	}
	defer func() { _ = proc.Stop() }()

	if !proc.Running() {
		t.Fatalf("expected co-processor to be running")
	}
	if !VerifySOCKS5Auth(proc.Bridge(), time.Second) {
		t.Fatalf("expected RFC 1929 SOCKS5 auth check to succeed on live xray bridge %+v", proc.Bridge())
	}
	wrong := proc.Bridge()
	wrong.Password = "invalid_password"
	if VerifySOCKS5Auth(wrong, 500*time.Millisecond) {
		t.Fatalf("expected invalid SOCKS5 password to be rejected by live xray bridge")
	}
	if err := proc.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if proc.Running() {
		t.Fatalf("expected co-processor to be stopped")
	}
}

func TestDecideEngineModeEngagesXrayForMuxPreset(t *testing.T) {
	node := subscription.Node{
		ID:         "trojan-mux-1",
		Name:       "HK Trojan",
		Protocol:   "trojan",
		Server:     "hk.example.com",
		Port:       443,
		EngineHint: subscription.EngineBoth,
	}
	if got := DecideEngineMode([]subscription.Node{node}, &AntiDPIConfig{EnableMux: true}, false); got != ModeHybridXrayMihomo {
		t.Fatalf("expected ModeHybridXrayMihomo when EnableMux is true, got %s", got)
	}
}
