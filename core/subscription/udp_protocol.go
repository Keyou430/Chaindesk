package subscription

import (
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"net/netip"
	"strconv"
	"strings"
)

type PortRange struct {
	Start uint16
	End   uint16
}

func ParsePortRanges(spec string) ([]PortRange, bool) {
	if spec == "" || len(spec) > 256 || strings.ContainsAny(spec, " \t\r\n") {
		return nil, false
	}
	parts := strings.Split(spec, ",")
	if len(parts) > 16 {
		return nil, false
	}
	parsePort := func(text string) (uint16, bool) {
		if text == "" || len(text) > 5 || text[0] == '0' {
			return 0, false
		}
		for i := 0; i < len(text); i++ {
			if text[i] < '0' || text[i] > '9' {
				return 0, false
			}
		}
		value, err := strconv.Atoi(text)
		if err != nil || value < 1 || value > 65535 {
			return 0, false
		}
		return uint16(value), true
	}
	ranges := make([]PortRange, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			return nil, false
		}
		if startText, endText, hasDash := strings.Cut(part, "-"); hasDash {
			start, okStart := parsePort(startText)
			end, okEnd := parsePort(endText)
			if !okStart || !okEnd || start > end {
				return nil, false
			}
			ranges = append(ranges, PortRange{Start: start, End: end})
		} else {
			port, ok := parsePort(part)
			if !ok {
				return nil, false
			}
			ranges = append(ranges, PortRange{Start: port, End: port})
		}
	}
	return ranges, true
}

var udpOptionFields = []string{
	"auth", "auth-str", "up", "down", "up-speed", "down-speed", "ports", "hop-interval", "obfs-protocol",
	"obfs-password", "obfs-min-packet-size", "obfs-max-packet-size", "recv-window-conn", "recv-window",
	"disable-mtu-discovery", "fast-open", "cwnd", "bbr-profile", "udp-mtu", "handshake-timeout",
	"initial-stream-receive-window", "max-stream-receive-window", "initial-connection-receive-window", "max-connection-receive-window",
	"token", "heartbeat-interval", "reduce-rtt", "request-timeout", "udp-relay-mode", "congestion-controller",
	"disable-sni", "max-udp-relay-packet-size", "max-open-streams", "max-datagram-frame-size",
	"udp-over-stream", "udp-over-stream-version", "zero-rtt", "keep-alive-interval", "quic-versions",
	"ip", "ipv6", "public-key", "pre-shared-key", "workers", "mtu", "persistent-keepalive", "reserved", "peers", "allowed-ips",
	"ip-stack", "remote-dns-resolve", "refresh-server-ip-interval", "uri",
}

var udpProtocolSchemas = map[string]map[string]optionCheck{
	"hysteria": {
		"auth": textOption, "auth-str": textOption, "up": textOption, "down": textOption,
		"up-speed": boundedInteger(100000), "down-speed": boundedInteger(100000),
		"protocol": textOption, "obfs-protocol": textOption, "obfs": textOption,
		"ports": textOption, "hop-interval": boundedInteger(86400),
		"recv-window-conn": boundedInteger(64 << 20), "recv-window": boundedInteger(64 << 20),
		"disable-mtu-discovery": boolOption, "fast-open": boolOption,
	},
	"hysteria2": {
		"up": textOption, "down": textOption, "ports": textOption, "hop-interval": textOption,
		"obfs": textOption, "obfs-password": textOption, "obfs-min-packet-size": boundedInteger(65535), "obfs-max-packet-size": boundedInteger(65535),
		"cwnd": boundedInteger(65535), "bbr-profile": textOption, "udp-mtu": boundedInteger(65535), "handshake-timeout": boundedInteger(120),
		"initial-stream-receive-window": boundedInteger(64 << 20), "max-stream-receive-window": boundedInteger(64 << 20),
		"initial-connection-receive-window": boundedInteger(64 << 20), "max-connection-receive-window": boundedInteger(64 << 20),
	},
	"tuic": {
		"token": textOption, "heartbeat-interval": boundedInteger(86400000), "reduce-rtt": boolOption,
		"request-timeout": boundedInteger(120000), "udp-relay-mode": textOption, "congestion-controller": textOption,
		"disable-sni": boolOption, "max-udp-relay-packet-size": boundedInteger(65535), "fast-open": boolOption,
		"max-open-streams": boundedInteger(65535), "cwnd": boundedInteger(65535), "bbr-profile": textOption,
		"recv-window-conn": boundedInteger(64 << 20), "recv-window": boundedInteger(64 << 20),
		"disable-mtu-discovery": boolOption, "max-datagram-frame-size": boundedInteger(65535),
		"udp-over-stream": boolOption, "udp-over-stream-version": boundedInteger(2),
	},
	"shadowquic": {
		"username": textOption, "quic-versions": stringList, "udp-over-stream": boolOption, "zero-rtt": boolOption,
		"keep-alive-interval": boundedInteger(86400000), "congestion-controller": textOption,
		"up": textOption, "down": textOption, "cwnd": boundedInteger(65535), "bbr-profile": textOption,
		"recv-window-conn": boundedInteger(64 << 20), "recv-window": boundedInteger(64 << 20),
		"disable-mtu-discovery": boolOption, "max-datagram-frame-size": boundedInteger(65535), "max-open-streams": boundedInteger(65535),
	},
	"wireguard": {
		"ip": localIPv4, "public-key": key32, "private-key": key32, "pre-shared-key": key32,
		"workers": boundedInteger(64), "mtu": boundedInteger(65535), "persistent-keepalive": boundedInteger(86400),
		"reserved": byteTriplet, "peers": wireGuardPeersOption, "ip-stack": ipStackOptions,
		"remote-dns-resolve": boolOption, "refresh-server-ip-interval": boundedInteger(86400),
	},
	"masque": {
		"ip": localIPv4, "public-key": ecPublicKey, "private-key": ecPrivateKey, "uri": textOption,
		"mtu": boundedInteger(65535), "handshake-timeout": boundedInteger(120),
		"congestion-controller": textOption, "cwnd": boundedInteger(65535), "bbr-profile": textOption,
		"ip-stack": ipStackOptions, "remote-dns-resolve": boolOption,
	},
}

var ipStackOptions = objectOptions(map[string]optionCheck{"mode": textOption, "congestion-controller": textOption})

func localIPv4(value any) bool {
	text, ok := value.(string)
	if !ok {
		return false
	}
	if prefix, err := netip.ParsePrefix(text); err == nil {
		return prefix.Addr().Is4() && !prefix.Addr().IsUnspecified() && !prefix.Addr().IsMulticast()
	}
	ip, err := netip.ParseAddr(text)
	return err == nil && ip.Is4() && !ip.IsUnspecified() && !ip.IsMulticast()
}

func key32(value any) bool {
	text, ok := value.(string)
	if !ok || len(text) > 64 {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(text)
	return err == nil && len(decoded) == 32
}

func ecPrivateKey(value any) bool {
	text, ok := value.(string)
	if !ok || len(text) > 4096 {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return false
	}
	_, err = x509.ParseECPrivateKey(decoded)
	return err == nil
}

func ecPublicKey(value any) bool {
	text, ok := value.(string)
	if !ok || len(text) > 4096 {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return false
	}
	key, err := x509.ParsePKIXPublicKey(decoded)
	_, elliptic := key.(*ecdsa.PublicKey)
	return err == nil && elliptic
}

func byteTriplet(value any) bool {
	list, ok := value.([]any)
	if !ok || len(list) != 3 {
		return false
	}
	for _, item := range list {
		if !boundedInteger(255)(item) {
			return false
		}
	}
	return true
}

func ipv4CIDRList(value any) bool {
	list, ok := value.([]any)
	if !ok || len(list) == 0 || len(list) > 32 {
		return false
	}
	for _, item := range list {
		text, ok := item.(string)
		if !ok {
			return false
		}
		prefix, err := netip.ParsePrefix(text)
		if err != nil || !prefix.Addr().Is4() {
			return false
		}
	}
	return true
}

func wireGuardPeersOption(value any) bool {
	list, ok := value.([]any)
	if !ok || len(list) == 0 || len(list) > 16 {
		return false
	}
	peerCheck := objectOptions(map[string]optionCheck{
		"server": func(v any) bool {
			text, ok := v.(string)
			if !ok {
				return false
			}
			_, err := NormalizeHost(text)
			return err == nil
		},
		"port":           func(v any) bool { port, ok := integer(v); return ok && port >= 1 && port <= 65535 },
		"public-key":     key32,
		"pre-shared-key": key32,
		"reserved":       byteTriplet,
		"allowed-ips":    ipv4CIDRList,
	})
	for _, item := range list {
		peer, ok := item.(map[string]any)
		if !ok || !peerCheck(peer) {
			return false
		}
		if _, ok := peer["server"].(string); !ok {
			return false
		}
		if port, ok := integer(peer["port"]); !ok || port < 1 || port > 65535 {
			return false
		}
		if !key32(peer["public-key"]) || !ipv4CIDRList(peer["allowed-ips"]) {
			return false
		}
	}
	return true
}

func udpProtocolRejection(fields map[string]any, protocol string) string {
	text := func(key string) string { value, _ := fields[key].(string); return value }
	if ports := text("ports"); ports != "" {
		if _, ok := ParsePortRanges(ports); !ok {
			return "FRONT_FIELD_INVALID"
		}
	}
	if fields["disable-sni"] == true {
		return "FRONT_TLS_INSECURE"
	}
	switch protocol {
	case "hysteria":
		if text("auth") == "" && text("auth-str") == "" {
			return "FRONT_AUTH_INVALID"
		}
		if text("up") == "" || text("down") == "" {
			return "FRONT_FIELD_INVALID"
		}
		if mode := text("protocol"); mode != "" && mode != "udp" {
			return "FRONT_TRANSPORT_UNSUPPORTED"
		}
		if mode := text("obfs-protocol"); mode != "" && mode != "udp" {
			return "FRONT_TRANSPORT_UNSUPPORTED"
		}
	case "hysteria2":
		if text("password") == "" {
			return "FRONT_AUTH_INVALID"
		}
		if text("obfs") != "" && text("obfs-password") == "" {
			return "FRONT_AUTH_INVALID"
		}
	case "tuic":
		if text("token") == "" && (!validUUID(text("uuid")) || text("password") == "") {
			return "FRONT_AUTH_INVALID"
		}
	case "shadowquic":
		if text("username") == "" || text("password") == "" {
			return "FRONT_AUTH_INVALID"
		}
	case "wireguard":
		peers, hasPeers := fields["peers"].([]any)
		if !localIPv4(fields["ip"]) || text("private-key") == "" {
			return "FRONT_AUTH_INVALID"
		}
		if (!hasPeers || len(peers) == 0) && text("public-key") == "" {
			return "FRONT_AUTH_INVALID"
		}
		if fields["remote-dns-resolve"] == true {
			return "FRONT_TRANSPORT_UNSUPPORTED"
		}
	case "masque":
		if !localIPv4(fields["ip"]) || text("private-key") == "" || text("public-key") == "" {
			return "FRONT_AUTH_INVALID"
		}
		if fields["remote-dns-resolve"] == true {
			return "FRONT_TRANSPORT_UNSUPPORTED"
		}
	}
	return ""
}
