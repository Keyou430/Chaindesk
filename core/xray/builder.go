package xray

import (
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"strings"

	"github.com/omniproxy/core/subscription"
)

// AntiDPIConfig defines v2rayNG-compatible Xray anti-censorship parameters.
type AntiDPIConfig struct {
	EnableFragment  bool   `json:"enableFragment"`
	FragmentPackets string `json:"fragmentPackets,omitempty"` // "tlshello" or "1-3"
	FragmentLength  string `json:"fragmentLength,omitempty"`  // e.g. "50-100"
	FragmentDelay   string `json:"fragmentDelay,omitempty"`   // e.g. "10-20"
	FragmentMax     string `json:"fragmentMaxSplit,omitempty"`
	EnableNoise     bool   `json:"enableNoise"`
	NoiseRand       string `json:"noiseRand,omitempty"`  // e.g. "10-20"
	NoiseDelay      string `json:"noiseDelay,omitempty"` // e.g. "10-16"
	EnableMux       bool   `json:"enableMux"`
	MuxConcurrency  int    `json:"muxConcurrency,omitempty"`
	XUDPConcurrency int    `json:"xudpConcurrency,omitempty"`
	BrowserDialer   string `json:"browserDialer,omitempty"` // "", "okhttp", "webview", "native"
}

// RequiresXrayCoProcessor reports whether a node or policy uses Xray-exclusive capabilities
// that warrant running Xray as an anti-DPI co-processor ahead of Mihomo.
func RequiresXrayCoProcessor(node subscription.Node, antiDPI *AntiDPIConfig) bool {
	if node.EngineHint == subscription.EngineXray {
		return true
	}
	if netType, _ := node.Options["network"].(string); netType == "xdrive" {
		return true
	}
	if xrayOpts, ok := node.Options["xray-opts"].(map[string]any); ok && len(xrayOpts) > 0 {
		return true
	}
	if antiDPI != nil && (antiDPI.EnableFragment || antiDPI.EnableNoise || antiDPI.EnableMux || antiDPI.BrowserDialer != "") {
		return CanCompileToXray(node.Protocol)
	}
	return false
}

// CanCompileToXray reports whether Xray-core natively supports the given protocol.
func CanCompileToXray(protocol string) bool {
	switch strings.ToLower(protocol) {
	case "vless", "vmess", "ss", "trojan", "socks5", "http", "wireguard", "hysteria2", "masque":
		return true
	default:
		return false
	}
}

// BuildOutbound converts a validated Unified IR Node into an Xray Outbound JSON object,
// porting v2rayNG's CoreOutboundBuilder rules (XHTTP, XDrive+Mux.Cool, FinalMask Fragment/Noise/UDPHop/Gecko, REALITY).
func BuildOutbound(node subscription.Node, tag string, dialerProxyTag string, antiDPI *AntiDPIConfig) (map[string]any, error) {
	return BuildOutboundWithOptions(node, tag, dialerProxyTag, antiDPI, false)
}

// BuildOutboundWithOptions behaves like BuildOutbound while allowing explicit opt-in insecure TLS only
// on nodes whose original subscription declared skip-cert-verify / allowInsecure.
func BuildOutboundWithOptions(node subscription.Node, tag string, dialerProxyTag string, antiDPI *AntiDPIConfig, allowInsecureTLS bool) (map[string]any, error) {
	if node.Rejection != "" {
		return nil, errors.New(node.Rejection)
	}
	if !CanCompileToXray(node.Protocol) {
		return nil, errors.New("XRAY_PROTOCOL_UNSUPPORTED")
	}
	if tag == "" {
		tag = "proxy"
	}
	strOpt := func(key string) string {
		v, _ := node.Options[key].(string)
		return v
	}

	outbound := map[string]any{"tag": tag}
	settings := make(map[string]any)
	streamSettings := make(map[string]any)

	switch node.Protocol {
	case "vless":
		outbound["protocol"] = "vless"
		netType := strOpt("network")
		user := map[string]any{
			"id":         strOpt("uuid"),
			"encryption": "none",
			"level":      8,
		}
		// v2rayNG rule: Xray-core rejects VLESS flow on xdrive transport.
		if flow := strOpt("flow"); flow != "" && netType != "xdrive" {
			user["flow"] = flow
		}
		settings["vnext"] = []any{
			map[string]any{
				"address": node.Server,
				"port":    node.Port,
				"users":   []any{user},
			},
		}
	case "vmess":
		outbound["protocol"] = "vmess"
		cipher := strOpt("cipher")
		if cipher == "" {
			cipher = "auto"
		}
		settings["vnext"] = []any{
			map[string]any{
				"address": node.Server,
				"port":    node.Port,
				"users": []any{
					map[string]any{
						"id":       strOpt("uuid"),
						"alterId":  0,
						"security": cipher,
						"level":    8,
					},
				},
			},
		}
	case "ss":
		outbound["protocol"] = "shadowsocks"
		settings["servers"] = []any{
			map[string]any{
				"address":  node.Server,
				"port":     node.Port,
				"method":   strOpt("cipher"),
				"password": strOpt("password"),
				"level":    8,
			},
		}
	case "trojan":
		outbound["protocol"] = "trojan"
		settings["servers"] = []any{
			map[string]any{
				"address":  node.Server,
				"port":     node.Port,
				"password": strOpt("password"),
				"level":    8,
			},
		}
	case "socks5":
		outbound["protocol"] = "socks"
		srv := map[string]any{
			"address": node.Server,
			"port":    node.Port,
		}
		if u := strOpt("username"); u != "" {
			srv["users"] = []any{map[string]any{"user": u, "pass": strOpt("password")}}
		}
		settings["servers"] = []any{srv}
	case "http":
		outbound["protocol"] = "http"
		srv := map[string]any{
			"address": node.Server,
			"port":    node.Port,
		}
		if u := strOpt("username"); u != "" {
			srv["users"] = []any{map[string]any{"user": u, "pass": strOpt("password")}}
		}
		settings["servers"] = []any{srv}
	case "wireguard":
		outbound["protocol"] = "wireguard"
		settings["secretKey"] = strOpt("private-key")
		settings["address"] = []string{firstNonBlank(strOpt("ip"), "172.16.0.2/32")}
		if mtu, ok := node.Options["mtu"].(int); ok && mtu > 0 {
			settings["mtu"] = mtu
		}
		if reserved, ok := node.Options["reserved"].([]any); ok && len(reserved) == 3 {
			settings["reserved"] = reserved
		}
		if peers, ok := node.Options["peers"].([]any); ok && len(peers) > 0 {
			var wgPeers []any
			for _, item := range peers {
				if p, ok := item.(map[string]any); ok {
					pHost, _ := p["server"].(string)
					pPort, _ := p["port"].(int)
					pKey, _ := p["public-key"].(string)
					peerObj := map[string]any{
						"endpoint":  net.JoinHostPort(pHost, strconv.Itoa(pPort)),
						"publicKey": pKey,
					}
					if psk, _ := p["pre-shared-key"].(string); psk != "" {
						peerObj["preSharedKey"] = psk
					}
					wgPeers = append(wgPeers, peerObj)
				}
			}
			settings["peers"] = wgPeers
		} else {
			peerObj := map[string]any{
				"endpoint":  net.JoinHostPort(node.Server, strconv.Itoa(node.Port)),
				"publicKey": strOpt("public-key"),
			}
			if psk := strOpt("pre-shared-key"); psk != "" {
				peerObj["preSharedKey"] = psk
			}
			settings["peers"] = []any{peerObj}
		}
	case "hysteria2":
		outbound["protocol"] = "hysteria"
		settings["version"] = 2
		settings["address"] = node.Server
		settings["port"] = node.Port
	case "masque":
		outbound["protocol"] = "masque"
		settings["address"] = node.Server
		settings["port"] = node.Port
		settings["privateKey"] = strOpt("private-key")
		settings["publicKey"] = strOpt("public-key")
		settings["localAddresses"] = []string{firstNonBlank(strOpt("ip"), "172.16.0.2")}
		if uriVal := strOpt("uri"); uriVal != "" {
			settings["uri"] = uriVal
		}
	}
	outbound["settings"] = settings

	if node.Protocol != "wireguard" {
		sniHint := populateTransport(streamSettings, node)
		populateTLSAndReality(streamSettings, node, sniHint, allowInsecureTLS)
		if dialerProxyTag != "" {
			streamSettings["sockopt"] = map[string]any{"dialerProxy": dialerProxyTag}
		}
		applyFinalMaskAndFragment(streamSettings, node, dialerProxyTag, antiDPI)
		outbound["streamSettings"] = streamSettings
		applyMuxSettings(outbound, node, antiDPI)
	} else if dialerProxyTag != "" {
		outbound["streamSettings"] = map[string]any{
			"sockopt": map[string]any{"dialerProxy": dialerProxyTag},
		}
	}

	return outbound, nil
}

func populateTransport(stream map[string]any, node subscription.Node) string {
	strOpt := func(key string) string {
		v, _ := node.Options[key].(string)
		return v
	}
	xrayOpts, _ := node.Options["xray-opts"].(map[string]any)

	if node.Protocol == "hysteria2" {
		stream["network"] = "hysteria"
		stream["hysteriaSettings"] = map[string]any{
			"version": 2,
			"auth":    strOpt("password"),
		}
		var udpMasks []any
		obfs := strOpt("obfs")
		obfsPass := strOpt("obfs-password")
		if obfsPass != "" && !strings.EqualFold(obfs, "none") {
			maskSettings := map[string]any{"password": obfsPass}
			if strings.EqualFold(obfs, "gecko") {
				minPkt, _ := node.Options["obfs-min-packet-size"].(int)
				maxPkt, _ := node.Options["obfs-max-packet-size"].(int)
				if minPkt <= 0 {
					minPkt = 512
				}
				if maxPkt <= 0 {
					maxPkt = 1200
				}
				maskSettings["packetSize"] = strconv.Itoa(minPkt) + "-" + strconv.Itoa(maxPkt)
			}
			udpMasks = append(udpMasks, map[string]any{
				"type":     "salamander",
				"settings": maskSettings,
			})
		}
		if ports := strOpt("ports"); ports != "" {
			interval := normalizeHopInterval(strOpt("hop-interval"))
			udpMasks = append(udpMasks, map[string]any{
				"type": "udphop",
				"settings": map[string]any{
					"mode":        "intervallocal,intervalremote",
					"interval":    interval,
					"remotePorts": ports,
				},
			})
		}
		finalMask := make(map[string]any)
		if len(udpMasks) > 0 {
			finalMask["udp"] = udpMasks
		}
		up := strOpt("up")
		down := strOpt("down")
		if up != "" || down != "" {
			quicParams := map[string]any{"congestion": "brutal"}
			if up != "" {
				quicParams["brutalUp"] = up
			}
			if down != "" {
				quicParams["brutalDown"] = down
			}
			finalMask["quicParams"] = quicParams
		}
		if len(finalMask) > 0 {
			stream["finalmask"] = finalMask
		}
		return strOpt("sni")
	}

	netType := strOpt("network")
	if netType == "" {
		netType = "tcp"
	}
	var sniHint string

	switch netType {
	case "ws":
		wsOpts, _ := node.Options["ws-opts"].(map[string]any)
		path, _ := wsOpts["path"].(string)
		if path == "" {
			path = "/"
		}
		var host string
		if headers, ok := wsOpts["headers"].(map[string]any); ok {
			for k, v := range headers {
				if strings.EqualFold(k, "Host") {
					host, _ = v.(string)
				}
			}
		}
		sniHint = host
		if wsOpts["v2ray-http-upgrade"] == true || (xrayOpts != nil && xrayOpts["httpupgrade"] == true) {
			stream["network"] = "httpupgrade"
			stream["httpupgradeSettings"] = map[string]any{"host": host, "path": path}
		} else {
			stream["network"] = "ws"
			stream["wsSettings"] = map[string]any{"host": host, "path": path}
		}
	case "xhttp":
		stream["network"] = "xhttp"
		xhOpts, _ := node.Options["xhttp-opts"].(map[string]any)
		path, _ := xhOpts["path"].(string)
		if path == "" {
			path = "/"
		}
		host, _ := xhOpts["host"].(string)
		mode, _ := xhOpts["mode"].(string)
		sniHint = host
		xhSettings := map[string]any{"path": path, "host": host}
		if mode != "" {
			xhSettings["mode"] = mode
		}
		if xrayOpts != nil {
			if rawExtra, ok := xrayOpts["xhttp-extra"].(string); ok && rawExtra != "" {
				var parsed any
				if json.Unmarshal([]byte(rawExtra), &parsed) == nil {
					xhSettings["extra"] = parsed
				}
			}
		}
		stream["xhttpSettings"] = xhSettings
	case "xdrive":
		stream["network"] = "xdrive"
		if xrayOpts != nil {
			if rawExtra, ok := xrayOpts["xdrive-extra"].(string); ok && rawExtra != "" {
				var parsed map[string]any
				if json.Unmarshal([]byte(rawExtra), &parsed) == nil {
					stream["xdriveSettings"] = parsed
				}
			}
		}
	case "grpc":
		stream["network"] = "grpc"
		grOpts, _ := node.Options["grpc-opts"].(map[string]any)
		sn, _ := grOpts["grpc-service-name"].(string)
		stream["grpcSettings"] = map[string]any{
			"serviceName":          sn,
			"multiMode":            false,
			"idle_timeout":         60,
			"health_check_timeout": 20,
		}
	case "h2", "http":
		stream["network"] = "h2"
		h2Opts, _ := node.Options["h2-opts"].(map[string]any)
		path, _ := h2Opts["path"].(string)
		if path == "" {
			path = "/"
		}
		var hosts []string
		switch h := h2Opts["host"].(type) {
		case []string:
			hosts = h
		case []any:
			for _, item := range h {
				if s, ok := item.(string); ok {
					hosts = append(hosts, s)
				}
			}
		}
		if len(hosts) > 0 {
			sniHint = hosts[0]
		}
		stream["httpSettings"] = map[string]any{"host": hosts, "path": path}
	default:
		stream["network"] = "tcp"
	}
	return sniHint
}

func populateTLSAndReality(stream map[string]any, node subscription.Node, sniHint string, allowInsecureTLS bool) {
	strOpt := func(key string) string {
		v, _ := node.Options[key].(string)
		return v
	}
	xrayOpts, _ := node.Options["xray-opts"].(map[string]any)
	sni := firstNonBlank(strOpt("servername"), strOpt("sni"), sniHint, node.Server)
	fp := strOpt("client-fingerprint")

	var alpn []string
	switch rawAlpn := node.Options["alpn"].(type) {
	case []string:
		alpn = rawAlpn
	case []any:
		for _, item := range rawAlpn {
			if s, ok := item.(string); ok && s != "" {
				alpn = append(alpn, s)
			}
		}
	}

	if reality, ok := node.Options["reality-opts"].(map[string]any); ok {
		stream["security"] = "reality"
		pk, _ := reality["public-key"].(string)
		sid, _ := reality["short-id"].(string)
		rlSettings := map[string]any{
			"serverName":  sni,
			"fingerprint": firstNonBlank(fp, "chrome"),
			"publicKey":   pk,
			"shortId":     sid,
		}
		if xrayOpts != nil {
			if spx, _ := xrayOpts["spider-x"].(string); spx != "" {
				rlSettings["spiderX"] = spx
			}
			if pqv, _ := xrayOpts["mldsa65-verify"].(string); pqv != "" {
				rlSettings["mldsa65Verify"] = pqv
			}
		}
		stream["realitySettings"] = rlSettings
		return
	}

	tlsActive := node.Options["tls"] == true || node.Protocol == "trojan" || node.Protocol == "hysteria2"
	if !tlsActive {
		return
	}
	stream["security"] = "tls"
	tlsSettings := map[string]any{
		"allowInsecure": allowInsecureTLS && node.DeclaredInsecureTLS,
		"serverName":    sni,
	}
	if fp != "" {
		tlsSettings["fingerprint"] = fp
	}
	if len(alpn) > 0 {
		tlsSettings["alpn"] = alpn
	}
	if xrayOpts != nil {
		if pcs, _ := xrayOpts["pinned-ca256"].(string); pcs != "" {
			tlsSettings["pinnedPeerCertSha256"] = pcs
		}
		if vcn, _ := xrayOpts["verify-peer-cert-by-name"].(string); vcn != "" {
			tlsSettings["verifyPeerCertByName"] = vcn
		}
		if ech, _ := xrayOpts["ech-config-list"].(string); ech != "" {
			tlsSettings["echConfigList"] = ech
		}
	}
	stream["tlsSettings"] = tlsSettings
}

func applyFinalMaskAndFragment(stream map[string]any, node subscription.Node, dialerProxyTag string, antiDPI *AntiDPIConfig) {
	xrayOpts, _ := node.Options["xray-opts"].(map[string]any)
	if xrayOpts != nil {
		if rawFM, _ := xrayOpts["finalmask"].(string); rawFM != "" {
			var parsed map[string]any
			if json.Unmarshal([]byte(rawFM), &parsed) == nil && len(parsed) > 0 {
				stream["finalmask"] = parsed
				return
			}
		}
	}
	if antiDPI == nil || (!antiDPI.EnableFragment && !antiDPI.EnableNoise) {
		return
	}
	// v2rayNG constraint: fragment does not apply when chaining via sockopt.dialerProxy or without TLS/REALITY.
	sec, _ := stream["security"].(string)
	if dialerProxyTag != "" || (sec != "tls" && sec != "reality") {
		return
	}

	finalMask, _ := stream["finalmask"].(map[string]any)
	if finalMask == nil {
		finalMask = make(map[string]any)
	}

	if antiDPI.EnableFragment {
		packets := firstNonBlank(antiDPI.FragmentPackets, "tlshello")
		// v2rayNG rule: REALITY requires byte/packet range ("1-3") rather than "tlshello".
		if sec == "reality" && packets == "tlshello" {
			packets = "1-3"
		}
		fragMask := map[string]any{
			"type": "fragment",
			"settings": map[string]any{
				"packets":  packets,
				"length":   firstNonBlank(antiDPI.FragmentLength, "50-100"),
				"delay":    firstNonBlank(antiDPI.FragmentDelay, "10-20"),
				"maxSplit": firstNonBlank(antiDPI.FragmentMax, "10"),
			},
		}
		if _, exists := finalMask["tcp"]; !exists {
			finalMask["tcp"] = []any{fragMask}
		}
	}

	if antiDPI.EnableNoise {
		noiseMask := map[string]any{
			"type": "noise",
			"settings": map[string]any{
				"noise": []any{
					map[string]any{
						"rand":  firstNonBlank(antiDPI.NoiseRand, "10-20"),
						"delay": firstNonBlank(antiDPI.NoiseDelay, "10-16"),
					},
				},
			},
		}
		if _, exists := finalMask["udp"]; !exists {
			finalMask["udp"] = []any{noiseMask}
		}
	}

	if len(finalMask) > 0 {
		stream["finalmask"] = finalMask
	}
}

func applyMuxSettings(outbound map[string]any, node subscription.Node, antiDPI *AntiDPIConfig) {
	netType, _ := node.Options["network"].(string)
	if netType == "xdrive" {
		// v2rayNG rule: Xray-core requires Mux.Cool enabled on xdrive outbounds.
		conc := 8
		xudpConc := 16
		if antiDPI != nil {
			if antiDPI.MuxConcurrency > 0 {
				conc = antiDPI.MuxConcurrency
			}
			if antiDPI.XUDPConcurrency > 0 {
				xudpConc = antiDPI.XUDPConcurrency
			}
		}
		outbound["mux"] = map[string]any{
			"enabled":         true,
			"concurrency":     conc,
			"xudpConcurrency": xudpConc,
			"xudpProxyUDP443": "reject",
		}
		return
	}
	if antiDPI == nil || !antiDPI.EnableMux {
		return
	}
	switch node.Protocol {
	case "ss", "socks5", "http", "trojan", "wireguard", "hysteria2", "masque":
		return
	}
	if netType == "xhttp" {
		return
	}
	conc := antiDPI.MuxConcurrency
	if conc <= 0 {
		conc = 8
	}
	if flow, _ := node.Options["flow"].(string); node.Protocol == "vless" && flow != "" {
		conc = -1
	}
	xudpConc := antiDPI.XUDPConcurrency
	if xudpConc <= 0 {
		xudpConc = 16
	}
	outbound["mux"] = map[string]any{
		"enabled":         true,
		"concurrency":     conc,
		"xudpConcurrency": xudpConc,
		"xudpProxyUDP443": "reject",
	}
}

// BuildCoProcessorConfig compiles an isolated Xray JSON config exposing a local authenticated
// loopback SOCKS5 inbound (127.0.0.1:<port>) that forwards traffic through one or more Xray outbounds.
func BuildCoProcessorConfig(hops []subscription.Node, antiDPI *AntiDPIConfig, listenPort int, username, password string) (string, error) {
	return BuildCoProcessorConfigWithOptions(hops, antiDPI, listenPort, username, password, false)
}

// BuildCoProcessorConfigWithOptions compiles an isolated Xray JSON config with explicit TLS opt-in handling.
func BuildCoProcessorConfigWithOptions(hops []subscription.Node, antiDPI *AntiDPIConfig, listenPort int, username, password string, allowInsecureTLS bool) (string, error) {
	if len(hops) == 0 {
		return "", errors.New("XRAY_HOPS_EMPTY")
	}
	if listenPort < 1 || listenPort > 65535 {
		return "", errors.New("XRAY_PORT_INVALID")
	}
	if username == "" || password == "" {
		return "", errors.New("XRAY_AUTH_REQUIRED")
	}

	var outbounds []any
	for i := len(hops) - 1; i >= 0; i-- {
		tag := "xray_hop_" + strconv.Itoa(i)
		if i == len(hops)-1 {
			tag = "proxy"
		}
		var dialerTag string
		if i > 0 {
			dialerTag = "xray_hop_" + strconv.Itoa(i-1)
		}
		var hopAntiDPI *AntiDPIConfig
		if i == 0 {
			hopAntiDPI = antiDPI
		}
		ob, err := BuildOutboundWithOptions(hops[i], tag, dialerTag, hopAntiDPI, allowInsecureTLS)
		if err != nil {
			return "", err
		}
		outbounds = append(outbounds, ob)
	}
	outbounds = append(outbounds, map[string]any{"tag": "block", "protocol": "blackhole"})

	doc := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []any{
			map[string]any{
				"tag":      "omni_loopback_in",
				"listen":   "127.0.0.1",
				"port":     listenPort,
				"protocol": "socks",
				"settings": map[string]any{
					"auth": "password",
					"accounts": []any{
						map[string]any{"user": username, "pass": password},
					},
					"udp": true,
				},
			},
		},
		"outbounds": outbounds,
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules": []any{
				map[string]any{
					"inboundTag":  []string{"omni_loopback_in"},
					"outboundTag": "proxy",
				},
			},
		},
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		return "", errors.New("XRAY_ENCODE_FAILED")
	}
	return string(encoded), nil
}

func normalizeHopInterval(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "30"
	}
	if n, err := strconv.Atoi(trimmed); err == nil {
		if n < 5 {
			return "30"
		}
		return trimmed
	}
	if a, b, ok := strings.Cut(trimmed, "-"); ok {
		start, err1 := strconv.Atoi(strings.TrimSpace(a))
		end, err2 := strconv.Atoi(strings.TrimSpace(b))
		if err1 == nil && err2 == nil {
			if start < 5 {
				start = 5
			}
			if end < start {
				end = start
			}
			return strconv.Itoa(start) + "-" + strconv.Itoa(end)
		}
	}
	return "30"
}

func firstNonBlank(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
