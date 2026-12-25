package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/omniproxy/core/chain"
	"go.yaml.in/yaml/v3"
)

func TestServiceAcceptsBundledRuleVersion(t *testing.T) {
	expected := map[string]string{"geoip.dat": GeoIPSHA256, "geosite.dat": GeoSiteSHA256}
	for _, rule := range chain.RuleFiles() {
		if expected[rule.Name] != rule.SHA256 {
			t.Errorf("service would reject %s from %s", rule.Name, chain.RuleVersion)
		}
	}
}

func TestValidateTokenAndSID(t *testing.T) {
	token := strings.Repeat("ab", 32)
	if !ValidateToken(token, token) {
		t.Fatal("expected matching token to validate")
	}
	if ValidateToken(strings.Repeat("cd", 32), token) {
		t.Fatal("expected mismatched token to fail")
	}
	if ValidateToken("short", "short") {
		t.Fatal("expected short token to fail")
	}
	if !IsValidWindowsSID("S-1-5-21-123456789-987654321-111111-1001") {
		t.Fatal("expected valid user SID")
	}
	if IsValidWindowsSID("not-a-sid") {
		t.Fatal("expected invalid SID to be rejected")
	}
}

func TestVerifyFileSHA256(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.bin")
	payload := []byte("omniproxy-service-test-payload")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	if err := VerifyFileSHA256(path, hexSum); err != nil {
		t.Fatalf("expected valid hash: %v", err)
	}
	if err := VerifyFileSHA256(path, strings.Repeat("0", 64)); err == nil {
		t.Fatal("expected mismatched hash error")
	}
}

func TestSanitizeAndValidateConfig(t *testing.T) {
	raw := `
mixed-port: 7897
allow-lan: true
ipv6: true
external-ui: "ui"
geox-url:
  geoip: "https://evil.example/geoip.dat"
external-controller-pipe: "\\\\.\\pipe\\evil"
listeners:
  - name: evil
    type: mixed
    port: 9999
tun:
  enable: true
  stack: mixed
`
	secret := "0123456789abcdef0123456789abcdef"
	out, err := SanitizeAndValidateConfig(raw, 19090, secret)
	if err != nil {
		t.Fatalf("unexpected sanitize error: %v", err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("unmarshal sanitized yaml: %v", err)
	}
	if parsed["external-controller"] != "127.0.0.1:19090" {
		t.Fatalf("unexpected controller: %v", parsed["external-controller"])
	}
	if parsed["secret"] != secret {
		t.Fatalf("unexpected secret: %v", parsed["secret"])
	}
	if parsed["allow-lan"] != false || parsed["ipv6"] != false || parsed["bind-address"] != "127.0.0.1" {
		t.Fatalf("security fields not locked down: %#v", parsed)
	}
	for _, key := range forbiddenConfigKeys {
		if _, exists := parsed[key]; exists {
			t.Fatalf("forbidden key %q survived sanitization", key)
		}
	}

	if _, err := SanitizeAndValidateConfig(raw, 80, secret); err == nil {
		t.Fatal("expected low controller port rejection")
	}
	if _, err := SanitizeAndValidateConfig(raw, 19090, "short"); err == nil {
		t.Fatal("expected short secret rejection")
	}
}

func TestConflictWhitelists(t *testing.T) {
	for _, svc := range []string{"clash_verge_service", "CLASH_VERGE_SERVICE", "mihomo_party_service", "FlClashHelperService"} {
		if !IsWhitelistedConflictService(svc) {
			t.Fatalf("expected service %q to be whitelisted", svc)
		}
	}
	for _, svc := range []string{"OmniProxyService", "Spooler", "WinDefend", ""} {
		if IsWhitelistedConflictService(svc) {
			t.Fatalf("service %q must NEVER be whitelisted", svc)
		}
	}

	for _, proc := range []string{"clash-verge.exe", "VERGE-MIHOMO.EXE", "v2rayN.exe", "sing-box.exe", `C:\foo\clash-verge.exe`} {
		if !IsWhitelistedConflictProcess(proc) {
			t.Fatalf("expected process %q to be whitelisted", proc)
		}
	}
	for _, proc := range []string{"clash-verge-service.exe", "mihomo-party-service.exe", "OmniProxy.exe", "omniproxy-service.exe", "omnicore-cli.exe", "mihomo.exe", "xray.exe", "node.exe", "chrome.exe", "explorer.exe"} {
		if IsWhitelistedConflictProcess(proc) {
			t.Fatalf("process %q must NEVER be whitelisted", proc)
		}
	}
}
