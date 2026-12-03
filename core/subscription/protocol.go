package subscription

import (
	"encoding/pem"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

var protocolOptionFields = []string{
	"psk", "version", "reuse", "obfs-opts", "obfs", "obfs-param", "protocol", "protocol-param",
	"username", "headers", "private-key", "private-key-passphrase", "host-key", "host-key-algorithms",
	"forward", "mux", "transport", "port-range", "multiplexing", "handshake-mode", "traffic-pattern",
	"key", "aead-method", "padding-min", "padding-max", "table-type", "enable-pure-downlink",
	"http-mask", "http-mask-mode", "http-mask-tls", "http-mask-host", "path-root", "multiplex",
	"http-mask-multiplex", "custom-table", "custom-tables", "health-check", "quic",
	"max-connections", "min-streams", "max-streams",
}

var deferredOptionFields = strings.Fields(`
accept-dns accept-routes amnezia-wg-option auth-key authenticated-length ca cert certificate comp-lzo control-url
data-ciphers data-ciphers-fallback dev dhcp disable-kcp-input disable-p2p disable-quic-input dns ech-opts
enable-encryption enable-exit-node enable-kcp-proxy enable-quic-proxy encrypted-hello encryption encryption-algorithm
ephemeral exit-node exit-node-allow-lan-access exit-nodes fingerprint global-padding hostname httpmask identity-secret
instance-name ipv4 jls-opts key-direction latency-first listeners local-private-key local-public-key low-bandwidth
mapped-listeners mekya-opts mkcp-opts name-cert-verify network-name network-secret no-listener orbit packet-addr
packet-encoding peer-info physical-mtu ping ping-restart planet plugin plugin-opts primary-port private-mode
proto proxy-networks realm-opts remote-trace-level remote-trace-target restls-opts secondary-port secure-mode
shadow-tls-opts smux ss-opts state-dir tcp-fallback-mode tcp-fallback-relay tld-dns-zone tls-auth tls-crypt tls-crypt-v2
tlsmirror-opts tran-window udp-over-tcp udp-over-tcp-version ws-headers xudp
`)

var protocolSchemas = map[string]map[string]optionCheck{
	"ssr": {"obfs": textOption, "obfs-param": textOption, "protocol": textOption, "protocol-param": textOption},
	"snell": {"psk": textOption, "version": boundedInteger(5), "reuse": boolOption,
		"obfs-opts": objectOptions(map[string]optionCheck{"mode": textOption, "host": textOption})},
	"socks5":     {"username": textOption},
	"http":       {"username": textOption, "headers": headerOptions(false)},
	"gost-relay": {"username": textOption, "forward": boolOption, "mux": boolOption},
	"ssh": {"username": textOption, "private-key": inlinePrivateKey, "private-key-passphrase": textOption,
		"host-key": hostKeys, "host-key-algorithms": stringList},
	"mieru": {"username": textOption, "transport": textOption, "port-range": textOption,
		"multiplexing": textOption, "handshake-mode": textOption, "traffic-pattern": textOption},
	"sudoku": {"key": textOption, "aead-method": textOption, "padding-min": boundedInteger(65535),
		"padding-max": boundedInteger(65535), "table-type": textOption, "enable-pure-downlink": boolOption,
		"http-mask": boolOption, "http-mask-mode": textOption, "http-mask-tls": boolOption,
		"http-mask-host": textOption, "path-root": textOption, "multiplex": textOption,
		"http-mask-multiplex": textOption, "custom-table": textOption, "custom-tables": stringList},
	"trusttunnel": {"username": textOption, "health-check": boolOption, "quic": boolOption,
		"max-connections": boundedInteger(32), "min-streams": boundedInteger(65535), "max-streams": boundedInteger(65535)},
}

func inlinePrivateKey(value any) bool {
	text, ok := value.(string)
	if !ok || len(text) > 32768 || !utf8.ValidString(text) {
		return false
	}
	block, rest := pem.Decode([]byte(text))
	return block != nil && strings.HasSuffix(block.Type, "PRIVATE KEY") && strings.TrimSpace(string(rest)) == ""
}

func hostKeys(value any) bool {
	if !stringList(value) {
		return false
	}
	list, _ := value.([]any)
	if typed, ok := value.([]string); ok {
		for _, key := range typed {
			list = append(list, key)
		}
	}
	if len(list) == 0 {
		return false
	}
	for _, key := range list {
		if _, _, _, rest, err := ssh.ParseAuthorizedKey([]byte(key.(string))); err != nil || len(rest) != 0 {
			return false
		}
	}
	return true
}

func protocolOptionValue(key string, value any) (bool, bool) {
	known := false
	if check := openVPNSchema[key]; check != nil {
		known = true
		if check(value) {
			return true, true
		}
	}
	for _, schema := range protocolSchemas {
		if check := schema[key]; check != nil {
			known = true
			if check(value) {
				return true, true
			}
		}
	}
	for _, schema := range udpProtocolSchemas {
		if check := schema[key]; check != nil {
			known = true
			if check(value) {
				return true, true
			}
		}
	}
	return false, known
}

func protocolRejection(fields map[string]any, protocol string) string {
	for _, key := range deferredOptionFields {
		value, exists := fields[key]
		if !exists || value == nil {
			continue
		}
		if protocol == "openvpn" && openVPNSchema[key] != nil {
			continue
		}
		if protocol == "vless" && key == "encryption" {
			text, ok := value.(string)
			if !ok {
				return "FRONT_FIELD_INVALID"
			}
			if text == "" || text == "none" {
				continue
			}
		}
		return "FRONT_TRANSPORT_UNSUPPORTED"
	}
	schema := protocolSchemas[protocol]
	if schema == nil {
		schema = udpProtocolSchemas[protocol]
	}
	if protocol == "openvpn" {
		schema = openVPNSchema
	}
	for _, key := range append(append(protocolOptionFields, udpOptionFields...), openVPNOptionFields...) {
		value, exists := fields[key]
		if !exists || value == nil {
			continue
		}
		check := schema[key]
		if check == nil {
			return "FRONT_TRANSPORT_UNSUPPORTED"
		}
		if !check(value) {
			return "FRONT_FIELD_INVALID"
		}
	}
	if rejection := udpProtocolRejection(fields, protocol); rejection != "" {
		return rejection
	}
	if protocol == "openvpn" {
		return openVPNRejection(fields)
	}
	text := func(key string) string { value, _ := fields[key].(string); return value }
	switch protocol {
	case "ssr":
		switch text("cipher") {
		case "aes-128-cfb", "aes-192-cfb", "aes-256-cfb", "chacha20-ietf":
		default:
			return "FRONT_CIPHER_UNSUPPORTED"
		}
		if text("password") == "" || text("protocol") == "" || text("obfs") == "" {
			return "FRONT_AUTH_INVALID"
		}
	case "snell":
		if text("psk") == "" {
			return "FRONT_AUTH_INVALID"
		}
		if options, ok := fields["obfs-opts"].(map[string]any); ok && options["mode"] != "http" && options["mode"] != "tls" {
			return "FRONT_TRANSPORT_UNSUPPORTED"
		}
	case "socks5", "http", "gost-relay":
		if fields["tls"] != true {
			return "FRONT_TLS_INSECURE"
		}
		if (text("username") == "") != (text("password") == "") {
			return "FRONT_AUTH_INVALID"
		}
		if fields["forward"] == true {
			return "FRONT_TRANSPORT_UNSUPPORTED"
		}
	case "ssh":
		if text("username") == "" || text("password") == "" && text("private-key") == "" {
			return "FRONT_AUTH_INVALID"
		}
		if !hostKeys(fields["host-key"]) {
			return "FRONT_TLS_INSECURE"
		}
	case "mieru":
		transport := text("transport")
		if transport != "TCP" && transport != "UDP" {
			return "FRONT_TRANSPORT_UNSUPPORTED"
		}
		port, _ := integer(fields["port"])
		portRange := text("port-range")
		if (port == 0) == (portRange == "") {
			return "FRONT_FIELD_INVALID"
		}
		if portRange != "" {
			ranges, ok := ParsePortRanges(portRange)
			if !ok || len(ranges) != 1 || !strings.Contains(portRange, "-") {
				return "FRONT_FIELD_INVALID"
			}
		}
		if text("username") == "" || text("password") == "" {
			return "FRONT_AUTH_INVALID"
		}
	case "sudoku":
		if text("key") == "" {
			return "FRONT_AUTH_INVALID"
		}
		if method := text("aead-method"); method != "" && method != "aes-128-gcm" && method != "chacha20-poly1305" {
			return "FRONT_CIPHER_UNSUPPORTED"
		}
	case "trusttunnel":
		if fields["quic"] == true || fields["health-check"] == true {
			return "FRONT_TRANSPORT_UNSUPPORTED"
		}
		if text("username") == "" || text("password") == "" {
			return "FRONT_AUTH_INVALID"
		}
	}
	return ""
}
