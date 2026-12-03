package subscription

import (
	"crypto/x509"
	"encoding/pem"
	"strings"
)

var openVPNOptionFields = []string{
	"proto", "dev", "data-ciphers", "data-ciphers-fallback", "comp-lzo", "ca", "cert",
	"tls-auth", "key-direction", "tls-crypt", "tls-crypt-v2", "peer-info", "ping", "ping-restart", "tran-window",
}

var openVPNSchema = map[string]optionCheck{
	"username": textOption, "proto": textOption, "dev": textOption, "auth": textOption,
	"data-ciphers": stringList, "data-ciphers-fallback": textOption, "comp-lzo": textOption,
	"ca": inlineCertificates, "cert": inlineCertificates, "key": inlinePrivateKey,
	"tls-auth": inlineStaticKey, "tls-crypt": inlineStaticKey, "tls-crypt-v2": inlineStaticKey, "key-direction": textOption,
	"peer-info": headerOptions(false), "ping": boundedInteger(86400), "ping-restart": boundedInteger(86400),
	"tran-window": boundedInteger(86400), "handshake-timeout": boundedInteger(120), "mtu": boundedInteger(65535),
	"ip-stack": ipStackOptions, "remote-dns-resolve": boolOption,
}

func inlineCertificates(value any) bool {
	text, ok := value.(string)
	if !ok || len(text) > 32768 {
		return false
	}
	rest := []byte(text)
	count := 0
	for len(strings.TrimSpace(string(rest))) > 0 {
		block, remaining := pem.Decode(rest)
		if block == nil || block.Type != "CERTIFICATE" {
			return false
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return false
		}
		count++
		if count > 16 {
			return false
		}
		rest = remaining
	}
	return count > 0
}

func inlineStaticKey(value any) bool {
	text, ok := value.(string)
	return ok && len(text) <= 8192 && strings.HasPrefix(strings.TrimSpace(text), "-----BEGIN OpenVPN ") && strings.Contains(text, "-----END OpenVPN ")
}

func openVPNRejection(fields map[string]any) string {
	if !inlineCertificates(fields["ca"]) {
		return "FRONT_TLS_INSECURE"
	}
	text := func(key string) string { value, _ := fields[key].(string); return value }
	if mode := text("proto"); mode != "" && mode != "tcp" && mode != "udp" {
		return "FRONT_TRANSPORT_UNSUPPORTED"
	}
	if device := text("dev"); device != "" && device != "tun" {
		return "FRONT_TRANSPORT_UNSUPPORTED"
	}
	if fields["remote-dns-resolve"] == true {
		return "FRONT_TRANSPORT_UNSUPPORTED"
	}
	if text("cert") != "" || text("key") != "" {
		if !inlineCertificates(fields["cert"]) || !inlinePrivateKey(fields["key"]) {
			return "FRONT_AUTH_INVALID"
		}
	} else if text("username") == "" || text("password") == "" {
		return "FRONT_AUTH_INVALID"
	}
	return ""
}
