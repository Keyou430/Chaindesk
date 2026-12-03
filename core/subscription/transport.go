package subscription

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/http/httpguts"
)

var transportOptionFields = []string{
	"ws-opts", "http-opts", "h2-opts", "grpc-opts", "xhttp-opts", "reality-opts", "xray-opts",
	"idle-session-check-interval", "idle-session-timeout", "min-idle-session", "disable-reuse", "client-metadata",
}

type optionCheck func(any) bool

func textOption(value any) bool {
	text, ok := value.(string)
	return ok && len(text) <= 4096 && utf8.ValidString(text) && !strings.ContainsAny(text, "\r\n\x00")
}

func boolOption(value any) bool { _, ok := value.(bool); return ok }

func boundedInteger(maximum int) optionCheck {
	return func(value any) bool {
		number, ok := integer(value)
		return ok && number >= 0 && number <= maximum
	}
}

func stringList(value any) bool {
	switch list := value.(type) {
	case []any:
		if len(list) > 32 {
			return false
		}
		for _, item := range list {
			if !textOption(item) {
				return false
			}
		}
		return true
	case []string:
		if len(list) > 32 {
			return false
		}
		for _, item := range list {
			if !textOption(item) {
				return false
			}
		}
		return true
	}
	return false
}

func headerOptions(list bool) optionCheck {
	return func(value any) bool {
		fields, ok := value.(map[string]any)
		if !ok || len(fields) > 32 {
			return false
		}
		seen := make(map[string]bool, len(fields))
		validValue := func(value any) bool {
			text, ok := value.(string)
			return ok && textOption(text) && httpguts.ValidHeaderFieldValue(text)
		}
		for key, item := range fields {
			folded := strings.ToLower(key)
			if len(key) > 256 || !httpguts.ValidHeaderFieldName(key) || seen[folded] {
				return false
			}
			seen[folded] = true
			if list {
				if !stringList(item) {
					return false
				}
				switch values := item.(type) {
				case []any:
					for _, value := range values {
						if !validValue(value) {
							return false
						}
					}
				case []string:
					for _, value := range values {
						if !validValue(value) {
							return false
						}
					}
				}
			} else if !validValue(item) {
				return false
			}
		}
		return true
	}
}

func objectOptions(fields map[string]optionCheck) optionCheck {
	return func(value any) bool {
		object, ok := value.(map[string]any)
		if !ok || len(object) > len(fields) {
			return false
		}
		for key, item := range object {
			check := fields[key]
			if check == nil || !check(item) {
				return false
			}
		}
		return true
	}
}

var xhttpReuseFields = map[string]optionCheck{
	"max-concurrency": textOption, "max-connections": textOption, "c-max-reuse-times": textOption,
	"h-max-request-times": textOption, "h-max-reusable-secs": textOption, "h-keep-alive-period": boundedInteger(86400),
}

var realityFields = map[string]optionCheck{
	"public-key": textOption, "short-id": textOption, "support-x25519mlkem768": boolOption,
}

var xhttpDownloadFields = map[string]optionCheck{
	"path": textOption, "host": textOption, "headers": headerOptions(false),
	"reuse-settings": objectOptions(xhttpReuseFields),
	"server":         textOption, "port": boundedInteger(65535), "tls": boolOption, "alpn": alpnOptions,
	"reality-opts": objectOptions(realityFields), "servername": textOption, "client-fingerprint": textOption,
}

func stripDownloadSkipCertVerify(fields map[string]any) map[string]any {
	xhttp, ok := fields["xhttp-opts"].(map[string]any)
	if !ok {
		return fields
	}
	ds, ok := xhttp["download-settings"].(map[string]any)
	if !ok {
		return fields
	}
	if _, isBool := ds["skip-cert-verify"].(bool); !isBool {
		return fields
	}
	dsCopy := make(map[string]any, len(ds))
	for key, item := range ds {
		if key != "skip-cert-verify" {
			dsCopy[key] = item
		}
	}
	xhttpCopy := make(map[string]any, len(xhttp))
	for key, item := range xhttp {
		xhttpCopy[key] = item
	}
	xhttpCopy["download-settings"] = dsCopy
	fieldsCopy := make(map[string]any, len(fields))
	for key, item := range fields {
		fieldsCopy[key] = item
	}
	fieldsCopy["xhttp-opts"] = xhttpCopy
	return fieldsCopy
}

func alpnOptions(value any) bool {
	switch items := value.(type) {
	case []string:
		if len(items) > 8 {
			return false
		}
		for _, item := range items {
			if len(item) > 32 || !utf8.ValidString(item) {
				return false
			}
		}
		return true
	case []any:
		if len(items) > 8 {
			return false
		}
		for _, item := range items {
			text, ok := item.(string)
			if !ok || len(text) > 32 || !utf8.ValidString(text) {
				return false
			}
		}
		return true
	}
	return false
}

var transportChecks = map[string]optionCheck{
	"ws-opts": objectOptions(map[string]optionCheck{
		"path": textOption, "headers": headerOptions(false), "max-early-data": boundedInteger(65536),
		"early-data-header-name": func(value any) bool {
			text, ok := value.(string)
			return ok && len(text) <= 256 && httpguts.ValidHeaderFieldName(text)
		},
		"v2ray-http-upgrade": boolOption, "v2ray-http-upgrade-fast-open": boolOption,
	}),
	"http-opts": objectOptions(map[string]optionCheck{
		"method": textOption, "path": stringList, "headers": headerOptions(true),
	}),
	"h2-opts": objectOptions(map[string]optionCheck{"host": stringList, "path": textOption}),
	"grpc-opts": objectOptions(map[string]optionCheck{
		"grpc-service-name": textOption, "grpc-user-agent": textOption,
		"ping-interval": boundedInteger(86400), "max-connections": boundedInteger(32),
		"min-streams": boundedInteger(65535), "max-streams": boundedInteger(65535),
	}),
	"xhttp-opts": objectOptions(map[string]optionCheck{
		"path": textOption, "host": textOption, "mode": textOption, "headers": headerOptions(false),
		"no-grpc-header": boolOption, "x-padding-bytes": textOption, "x-padding-obfs-mode": boolOption,
		"x-padding-key": textOption, "x-padding-header": textOption, "x-padding-placement": textOption,
		"x-padding-method": textOption, "uplink-http-method": textOption, "session-placement": textOption,
		"session-key": textOption, "session-table": textOption, "session-length": textOption,
		"seq-placement": textOption, "seq-key": textOption, "uplink-data-placement": textOption,
		"uplink-data-key": textOption, "uplink-chunk-size": textOption, "sc-max-each-post-bytes": textOption,
		"sc-min-posts-interval-ms": textOption, "reuse-settings": objectOptions(xhttpReuseFields),
		"download-settings": objectOptions(xhttpDownloadFields),
	}),
	"reality-opts":                objectOptions(realityFields),
	"xray-opts": objectOptions(map[string]optionCheck{
		"xhttp-extra": textOption, "xdrive-extra": textOption, "finalmask": textOption,
		"pinned-ca256": textOption, "verify-peer-cert-by-name": textOption,
		"ech-config-list": textOption, "mldsa65-verify": textOption, "spider-x": textOption,
		"httpupgrade": boolOption, "browser-dialer": textOption,
	}),
	"idle-session-check-interval": boundedInteger(86400), "idle-session-timeout": boundedInteger(86400),
	"min-idle-session": boundedInteger(32), "disable-reuse": boolOption, "client-metadata": textOption,
}

func validRealityOptions(options map[string]any, fingerprint string) string {
	key, _ := options["public-key"].(string)
	decoded, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil || len(decoded) != 32 {
		return "FRONT_TRANSPORT_UNSUPPORTED"
	}
	shortID, _ := options["short-id"].(string)
	if decoded, err := hex.DecodeString(shortID); err != nil || len(decoded) > 8 {
		return "FRONT_FIELD_INVALID"
	}
	if fingerprint == "" {
		return "FRONT_FIELD_INVALID"
	}
	return ""
}

func transportRejection(fields map[string]any, protocol string) string {
	network, _ := fields["network"].(string)
	if network == "" {
		network = "tcp"
	}
	allowed := network == "tcp"
	switch protocol {
	case "vmess":
		allowed = allowed || network == "ws" || network == "http" || network == "h2" || network == "grpc"
	case "vless":
		allowed = allowed || network == "ws" || network == "http" || network == "h2" || network == "grpc" || network == "xhttp" || network == "xdrive"
	case "trojan":
		allowed = allowed || network == "ws" || network == "grpc"
	case "masque":
		allowed = fields["network"] == nil || fields["network"] == "" || network == "h2" || network == "h3" || network == "h3-l4proxy"
	}
	if !allowed {
		return "FRONT_TRANSPORT_UNSUPPORTED"
	}
	for key, check := range transportChecks {
		value, exists := fields[key]
		if !exists || value == nil {
			continue
		}
		if !check(value) {
			return "FRONT_FIELD_INVALID"
		}
		switch key {
		case "ws-opts", "http-opts", "h2-opts", "grpc-opts", "xhttp-opts":
			transport := strings.TrimSuffix(key, "-opts")
			if network != transport {
				return "FRONT_TRANSPORT_UNSUPPORTED"
			}
			if key == "xhttp-opts" {
				if protocol != "vless" {
					return "FRONT_TRANSPORT_UNSUPPORTED"
				}
				if fields["tls"] != true {
					return "FRONT_TLS_INSECURE"
				}
				options := value.(map[string]any)
				if ds, exists := options["download-settings"].(map[string]any); exists {
					if mode, _ := options["mode"].(string); mode == "stream-one" {
						return "FRONT_TRANSPORT_UNSUPPORTED"
					}
					if ds["tls"] == false {
						return "FRONT_TLS_INSECURE"
					}
					if server, ok := ds["server"].(string); ok {
						if _, err := NormalizeHost(server); err != nil {
							return "FRONT_ENDPOINT_INVALID"
						}
					}
					if portValue, exists := ds["port"]; exists {
						if port, ok := integer(portValue); !ok || port < 1 || port > 65535 {
							return "FRONT_ENDPOINT_INVALID"
						}
					}
					if reality, exists := ds["reality-opts"].(map[string]any); exists {
						fp, _ := ds["client-fingerprint"].(string)
						if fp == "" {
							fp, _ = fields["client-fingerprint"].(string)
						}
						if code := validRealityOptions(reality, fp); code != "" {
							return code
						}
					}
				}
			}
		case "reality-opts":
			if protocol != "vmess" && protocol != "vless" && protocol != "trojan" {
				return "FRONT_TRANSPORT_UNSUPPORTED"
			}
			if protocol != "trojan" && fields["tls"] != true {
				return "FRONT_TLS_INSECURE"
			}
			fingerprint, _ := fields["client-fingerprint"].(string)
			if code := validRealityOptions(value.(map[string]any), fingerprint); code != "" {
				return code
			}
		case "xray-opts":
			if protocol == "vless" && network == "xdrive" && fields["tls"] != true {
				return "FRONT_TLS_INSECURE"
			}
		default:
			if protocol != "anytls" {
				return "FRONT_TRANSPORT_UNSUPPORTED"
			}
		}
	}
	return ""
}
