package subscription

import (
	"errors"
	"math"
	"strings"
	"unicode/utf8"
)

var optionFields = append([]string{
	"type", "server", "port", "cipher", "password", "uuid", "alterId", "tls",
	"servername", "sni", "client-fingerprint", "alpn", "flow", "network",
}, append(append(append(transportOptionFields, protocolOptionFields...), udpOptionFields...), openVPNOptionFields...)...)

// Validate rechecks untrusted DTOs and returns a new, normalized option map.
func Validate(node Node) (Node, error) {
	invalid := errors.New("NO_VALID_FRONT")
	if node.Rejection != "" || !utf8.ValidString(node.Name) || len(node.Options) > len(optionFields) {
		return Node{}, invalid
	}
	fields := make(map[string]any, len(node.Options)+1)
	for key, value := range node.Options {
		known := false
		for _, allowed := range optionFields {
			known = known || key == allowed
		}
		if !known {
			return Node{}, invalid
		}
		value = decodedOption(value, 0)
		if !optionValue(key, value) {
			return Node{}, invalid
		}
		fields[key] = cloneOption(value)
	}
	fields["name"] = node.Name
	parsed := parseNode(fields)
	if parsed.Rejection != "" || node.ID != parsed.ID || node.Protocol != parsed.Protocol || node.Server != parsed.Server || node.Port != parsed.Port {
		return Node{}, invalid
	}
	parsed.DeclaredInsecureTLS = node.DeclaredInsecureTLS
	return parsed, nil
}

func integer(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case int64:
		if number >= 0 && number <= math.MaxInt {
			return int(number), true
		}
	case uint64:
		if number <= math.MaxInt {
			return int(number), true
		}
	}
	return 0, false
}

func optionValue(key string, value any) bool {
	if valid, known := protocolOptionValue(key, value); known {
		return valid
	}
	if check := transportChecks[key]; check != nil {
		return check(value)
	}
	if key == "alpn" {
		_, generic := value.([]any)
		_, strings := value.([]string)
		if !generic && !strings {
			return false
		}
	}
	switch value := value.(type) {
	case string:
		return len(value) <= 4096 && utf8.ValidString(value)
	case bool, int, int64, uint64:
		return true
	case float64:
		return !math.IsNaN(value) && !math.IsInf(value, 0)
	case []string:
		if key != "alpn" || len(value) > 8 {
			return false
		}
		for _, item := range value {
			if len(item) > 32 || !utf8.ValidString(item) {
				return false
			}
		}
		return true
	case []any:
		if key != "alpn" || len(value) > 8 {
			return false
		}
		for _, item := range value {
			text, ok := item.(string)
			if !ok || len(text) > 32 || !utf8.ValidString(text) {
				return false
			}
		}
		return true
	}
	return false
}

func cloneOption(value any) any {
	switch value := value.(type) {
	case map[string]any:
		copy := make(map[string]any, len(value))
		for key, item := range value {
			copy[key] = cloneOption(item)
		}
		return copy
	case []string:
		return append([]string{}, value...)
	case []any:
		copy := make([]any, len(value))
		for index, item := range value {
			copy[index] = cloneOption(item)
		}
		return copy
	default:
		return value
	}
}

func decodedOption(value any, depth int) any {
	if depth > 8 {
		return nil
	}
	switch value := value.(type) {
	case float64:
		if value >= 0 && value <= math.MaxInt32 && math.Trunc(value) == value {
			return int(value)
		}
	case map[string]any:
		copy := make(map[string]any, len(value))
		for key, item := range value {
			copy[key] = decodedOption(item, depth+1)
		}
		return copy
	case []any:
		copy := make([]any, len(value))
		for index, item := range value {
			copy[index] = decodedOption(item, depth+1)
		}
		return copy
	}
	return value
}

func rejection(fields map[string]any, protocol, server string, port int) string {
	hasPeers := protocol == "wireguard" && fields["peers"] != nil
	hasPortRange := protocol == "mieru" && fields["port-range"] != nil
	hasPorts := (protocol == "hysteria" || protocol == "hysteria2") && fields["ports"] != nil
	if (server == "" && !hasPeers) || (port == 0 && !hasPeers && !hasPortRange && !hasPorts) {
		return "FRONT_ENDPOINT_INVALID"
	}
	if _, exists := fields["dialer-proxy"]; exists {
		return "FRONT_CHAIN_UNSUPPORTED"
	}
	if value, exists := fields["skip-cert-verify"]; exists && value != nil {
		if _, ok := value.(bool); !ok {
			return "FRONT_FIELD_INVALID"
		}
		// Ignore subscription skip-cert-verify declarations; strict TLS verification stays enforced.
	}
	for _, key := range []string{"cipher", "password", "uuid", "sni", "servername", "client-fingerprint", "network", "flow"} {
		if value, exists := fields[key]; exists && value != nil {
			text, ok := value.(string)
			if !ok || len(text) > 4096 || !utf8.ValidString(text) {
				return "FRONT_FIELD_INVALID"
			}
		}
	}
	if value, exists := fields["tls"]; exists && value != nil {
		if _, ok := value.(bool); !ok {
			return "FRONT_FIELD_INVALID"
		}
	}
	if value, exists := fields["alpn"]; exists && value != nil {
		if !optionValue("alpn", value) {
			return "FRONT_FIELD_INVALID"
		}
	}
	if rejection := transportRejection(fields, protocol); rejection != "" {
		return rejection
	}
	if rejection := protocolRejection(fields, protocol); rejection != "" {
		return rejection
	}
	for _, key := range []string{"plugin"} {
		if _, exists := fields[key]; exists {
			return "FRONT_TRANSPORT_UNSUPPORTED"
		}
	}
	password, _ := fields["password"].(string)
	uuid, _ := fields["uuid"].(string)
	cipher, _ := fields["cipher"].(string)
	switch protocol {
	case "ss":
		if cipher != "aes-128-gcm" && cipher != "aes-256-gcm" && cipher != "chacha20-ietf-poly1305" {
			return "FRONT_CIPHER_UNSUPPORTED"
		}
		if password == "" {
			return "FRONT_AUTH_INVALID"
		}
	case "vmess", "vless":
		if protocol == "vless" && fields["tls"] != true {
			return "FRONT_TLS_INSECURE"
		}
		if protocol == "vmess" {
			if _, exists := fields["cipher"]; exists && cipher != "auto" {
				return "FRONT_CIPHER_UNSUPPORTED"
			}
			if value, exists := fields["alterId"]; exists {
				if number, ok := integer(value); !ok || number != 0 {
					return "FRONT_TRANSPORT_UNSUPPORTED"
				}
			}
		}
		if !validUUID(uuid) {
			return "FRONT_AUTH_INVALID"
		}
		if flow, _ := fields["flow"].(string); flow != "" && (protocol != "vless" || flow != "xtls-rprx-vision" || fields["network"] != nil && fields["network"] != "" && fields["network"] != "tcp") {
			return "FRONT_TRANSPORT_UNSUPPORTED"
		}
	case "trojan", "anytls":
		if password == "" {
			return "FRONT_AUTH_INVALID"
		}
	case "ssr", "snell", "socks5", "http", "ssh", "gost-relay", "mieru", "sudoku", "trusttunnel", "hysteria", "hysteria2", "tuic", "shadowquic", "wireguard", "masque", "openvpn":
	default:
		return "FRONT_PROTOCOL_UNSUPPORTED"
	}
	return ""
}

func validUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for index, char := range []byte(value) {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			if char != '-' {
				return false
			}
		} else if !strings.ContainsRune("0123456789abcdefABCDEF", rune(char)) {
			return false
		}
	}
	return true
}
