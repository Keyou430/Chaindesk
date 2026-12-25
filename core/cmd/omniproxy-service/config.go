package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	MihomoSHA256  = "0b4c7353057a78de8a09db445351aadec7d72a4f48adc7d99691f3c5ff74d3da"
	WintunSHA256  = "e5da8447dc2c320edc0fc52fa01885c103de8c118481f683643cacc3220dafce"
	GeoIPSHA256   = "d4ec4c5e5d5a38c1399964ea9fd8c94288426a3b31b483904b67819fc07f4466"
	GeoSiteSHA256 = "55c0ff0bb7a75de661de7a30984ece344d9c7840a37a92893b59af9f4baed280"

	ServiceName        = "OmniProxyService"
	ServiceDisplayName = "OmniProxy TUN Core Service"
	ServiceDescription = "Runs verified OmniProxy Mihomo core with Wintun privileges so the desktop UI stays unelevated."
	PipeName           = `\\.\pipe\omniproxy-tun-service-v1`
	ProtocolVersion    = 1
	ServiceVersion     = "1.1.1"
	MaxConfigBytes     = 4 * 1024 * 1024
	MaxRequestBytes    = MaxConfigBytes + 64*1024
)

var WhitelistedConflictServices = []string{
	"clash_verge_service",
	"mihomo_party_service",
	"ClashNyanpasuService",
	"FlClashHelperService",
	"sing-box-service",
}

var WhitelistedConflictProcesses = []string{
	"clash-verge.exe",
	"verge-mihomo.exe",
	"verge-mihomo-alpha.exe",
	"clash for windows.exe",
	"clash-nyanpasu.exe",
	"mihomo-party.exe",
	"flclash.exe",
	"v2rayn.exe",
	"nekoray.exe",
	"nekobox.exe",
	"clash-meta.exe",
	"clash-win64.exe",
	"sing-box.exe",
}

var protectedOwnProcesses = []string{
	"omniproxy.exe",
	"omniproxy-service.exe",
	"omnicore-cli.exe",
	"mihomo.exe",
	"xray.exe",
}

func IsWhitelistedConflictService(name string) bool {
	trimmed := strings.TrimSpace(name)
	for _, svc := range WhitelistedConflictServices {
		if strings.EqualFold(trimmed, svc) {
			return true
		}
	}
	return false
}

func IsWhitelistedConflictProcess(exeName string) bool {
	// CI 在非 Windows 主机也会校验 Windows 进程路径。
	base := strings.ToLower(strings.TrimSpace(path.Base(strings.ReplaceAll(exeName, `\`, "/"))))
	for _, own := range protectedOwnProcesses {
		if base == own {
			return false
		}
	}
	for _, proc := range WhitelistedConflictProcesses {
		if base == proc {
			return true
		}
	}
	return false
}

var validSIDRegex = regexp.MustCompile(`^S-1-\d+(-\d+)+$`)

var forbiddenConfigKeys = []string{
	"external-ui",
	"external-ui-url",
	"external-ui-name",
	"external-ui-download-url",
	"geox-url",
	"external-controller-pipe",
	"external-controller-unix",
	"external-controller-tls",
	"listeners",
}

type IPCRequest struct {
	Action           string   `json:"action"`
	Token            string   `json:"token,omitempty"`
	OwnerPID         uint32   `json:"ownerPid,omitempty"`
	ConfigYAML       string   `json:"configYaml,omitempty"`
	ControllerPort   int      `json:"controllerPort,omitempty"`
	ControllerSecret string   `json:"controllerSecret,omitempty"`
	MixedPort        int      `json:"mixedPort,omitempty"`
	ExcludePIDs      []uint32 `json:"excludePids,omitempty"`
}

type IPCResponse struct {
	OK               bool     `json:"ok"`
	Error            string   `json:"error,omitempty"`
	ErrorCode        string   `json:"errorCode,omitempty"`
	Version          string   `json:"version,omitempty"`
	ProtocolVersion  int      `json:"protocolVersion,omitempty"`
	CoreRunning      bool     `json:"coreRunning"`
	CorePID          uint32   `json:"corePid,omitempty"`
	StagedConfigPath string   `json:"stagedConfigPath,omitempty"`
	StoppedServices  []string `json:"stoppedServices,omitempty"`
	KilledProcesses  []string `json:"killedProcesses,omitempty"`
}

type OwnerMetadata struct {
	OwnerSID       string `json:"ownerSid"`
	ServiceVersion string `json:"serviceVersion"`
}

func IsValidWindowsSID(sid string) bool {
	return validSIDRegex.MatchString(strings.TrimSpace(sid))
}

func ValidateToken(provided, expected string) bool {
	p := strings.TrimSpace(provided)
	e := strings.TrimSpace(expected)
	if len(e) < 32 || len(p) != len(e) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(p), []byte(e)) == 1
}

func VerifyFileSHA256(path, expectedHex string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("hash %s: %w", path, err)
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actual, strings.TrimSpace(expectedHex)) {
		return fmt.Errorf("sha256 mismatch for %s: got %s want %s", path, actual, expectedHex)
	}
	return nil
}

func SanitizeAndValidateConfig(rawYAML string, controllerPort int, controllerSecret string) ([]byte, error) {
	if len(strings.TrimSpace(rawYAML)) == 0 {
		return nil, errors.New("config YAML is empty")
	}
	if len(rawYAML) > MaxConfigBytes {
		return nil, fmt.Errorf("config YAML exceeds %d bytes", MaxConfigBytes)
	}
	if controllerPort < 1024 || controllerPort > 65535 {
		return nil, fmt.Errorf("invalid controller port %d", controllerPort)
	}
	secret := strings.TrimSpace(controllerSecret)
	if len(secret) < 16 {
		return nil, errors.New("controller secret must be at least 16 characters")
	}

	var doc map[string]any
	if err := yaml.Unmarshal([]byte(rawYAML), &doc); err != nil {
		return nil, fmt.Errorf("parse config YAML: %w", err)
	}
	if doc == nil {
		return nil, errors.New("config YAML root must be a mapping")
	}

	for _, key := range forbiddenConfigKeys {
		delete(doc, key)
	}

	doc["external-controller"] = fmt.Sprintf("127.0.0.1:%d", controllerPort)
	doc["secret"] = secret
	doc["bind-address"] = "127.0.0.1"
	doc["allow-lan"] = false
	doc["geodata-mode"] = true
	doc["geo-auto-update"] = false
	doc["ipv6"] = false

	// Ensure external-controller-cors remains locked down
	doc["external-controller-cors"] = map[string]any{
		"allow-private-network": false,
		"allow-origins":         []string{},
	}

	out, err := yaml.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("marshal sanitized YAML: %w", err)
	}
	if len(out) > MaxConfigBytes {
		return nil, fmt.Errorf("sanitized config YAML exceeds %d bytes", MaxConfigBytes)
	}
	return out, nil
}

func SanitizeStageConfig(rawYAML string) ([]byte, error) {
	if len(strings.TrimSpace(rawYAML)) == 0 {
		return nil, errors.New("config YAML is empty")
	}
	if len(rawYAML) > MaxConfigBytes {
		return nil, fmt.Errorf("config YAML exceeds %d bytes", MaxConfigBytes)
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(rawYAML), &doc); err != nil {
		return nil, fmt.Errorf("parse config YAML: %w", err)
	}
	if doc == nil {
		return nil, errors.New("config YAML root must be a mapping")
	}
	ctrl, ok := doc["external-controller"].(string)
	if !ok || !strings.HasPrefix(ctrl, "127.0.0.1:") {
		return nil, errors.New("staged config must bind external-controller to 127.0.0.1")
	}
	secret, ok := doc["secret"].(string)
	if !ok || len(strings.TrimSpace(secret)) < 16 {
		return nil, errors.New("staged config missing valid controller secret")
	}
	for _, key := range forbiddenConfigKeys {
		delete(doc, key)
	}
	doc["bind-address"] = "127.0.0.1"
	doc["allow-lan"] = false
	doc["geodata-mode"] = true
	doc["geo-auto-update"] = false
	doc["ipv6"] = false
	doc["external-controller-cors"] = map[string]any{
		"allow-private-network": false,
		"allow-origins":         []string{},
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("marshal sanitized stage YAML: %w", err)
	}
	return out, nil
}
