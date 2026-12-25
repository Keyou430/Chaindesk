package engine

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/metacubex/mihomo/config"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/subscription"
	"github.com/omniproxy/core/xray"
)

type OmniRuntimeInput struct {
	Omni              chain.OmniInput   `json:"omni"`
	ResolvedHosts     map[string]string `json:"resolvedHosts,omitempty"`
	TunStack          string            `json:"tunStack,omitempty"` // "sing_tun", "hev_socks5_tunnel", "proxy_only"
	LocalSocksPort    int               `json:"localSocksPort,omitempty"`
	XrayBinaryPath    string            `json:"xrayBinaryPath,omitempty"`
	XrayAssetDir      string            `json:"xrayAssetDir,omitempty"`
	BrowserDialerAddr string            `json:"browserDialerAddr,omitempty"`
}

type OmniSessionInfo struct {
	SessionID      uint64 `json:"sessionId"`
	EngineMode     string `json:"engineMode"`
	TunStack       string `json:"tunStack"`
	LocalSocksPort int    `json:"localSocksPort,omitempty"`
	LocalSocksUser string `json:"localSocksUser,omitempty"`
	LocalSocksPass string `json:"localSocksPass,omitempty"`
}

type noopCloser struct{}

func (noopCloser) Close() error { return nil }

type preparedOmniSession struct {
	cfg     *config.Config
	policy  runtimeSessionPolicy
	info    OmniSessionInfo
	xraySub *xray.CoProcessor
}

func allocateLocalSocksListener(requestedPort int, withAuth bool) (int, string, string, error) {
	port := requestedPort
	if port <= 0 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, "", "", errors.New("LOCAL_SOCKS_PORT_UNAVAILABLE")
		}
		port = ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
	}
	if !withAuth {
		return port, "", "", nil
	}
	var uBuf, pBuf [12]byte
	if _, err := rand.Read(uBuf[:]); err != nil {
		return 0, "", "", errors.New("CSPRNG_FAILED")
	}
	if _, err := rand.Read(pBuf[:]); err != nil {
		return 0, "", "", errors.New("CSPRNG_FAILED")
	}
	return port, "hev_" + hex.EncodeToString(uBuf[:]), hex.EncodeToString(pBuf[:]), nil
}

func preserveTLSIdentityBeforeIPRewrite(proxyMap map[string]any, protocol, originalHost string) {
	if originalHost == "" {
		return
	}
	if _, err := netip.ParseAddr(originalHost); err == nil {
		return
	}
	switch protocol {
	case "vmess", "vless":
		if proxyMap["servername"] == nil || proxyMap["servername"] == "" {
			proxyMap["servername"] = originalHost
			if proxyMap["network"] == "ws" {
				if options, ok := proxyMap["ws-opts"].(map[string]any); ok {
					if headers, ok := options["headers"].(map[string]any); ok {
						for key, value := range headers {
							if strings.EqualFold(key, "Host") && value != "" {
								proxyMap["servername"] = value
							}
						}
					}
				}
			}
		}
	case "trojan", "anytls", "socks5", "http", "gost-relay", "trusttunnel", "hysteria", "hysteria2", "tuic", "shadowquic", "masque":
		if proxyMap["sni"] == nil || proxyMap["sni"] == "" {
			proxyMap["sni"] = originalHost
		}
	}
	if (protocol == "vmess" || protocol == "vless") && proxyMap["network"] == "ws" {
		options, _ := proxyMap["ws-opts"].(map[string]any)
		if options == nil {
			options = make(map[string]any)
			proxyMap["ws-opts"] = options
		}
		headers, _ := options["headers"].(map[string]any)
		if headers == nil {
			headers = make(map[string]any)
			options["headers"] = headers
		}
		hasHost := false
		for key := range headers {
			hasHost = hasHost || strings.EqualFold(key, "Host")
		}
		if !hasHost {
			headers["Host"] = originalHost
		}
	}
	if protocol == "vless" && proxyMap["network"] == "xhttp" {
		options, _ := proxyMap["xhttp-opts"].(map[string]any)
		if options == nil {
			options = make(map[string]any)
			proxyMap["xhttp-opts"] = options
		}
		if hostVal, _ := options["host"].(string); hostVal == "" {
			if sn, _ := proxyMap["servername"].(string); sn != "" {
				options["host"] = sn
			} else {
				options["host"] = originalHost
			}
		}
	}
}

func resolveHostFromMap(host string, resolvedMap map[string]string) (netip.Addr, error) {
	if resolved, ok := resolvedMap[host]; ok && resolved != "" {
		return parseBootstrapIPv4(host, resolved)
	}
	if normalized, err := subscription.NormalizeHost(host); err == nil {
		if resolved, ok := resolvedMap[normalized]; ok && resolved != "" {
			return parseBootstrapIPv4(normalized, resolved)
		}
		return parseBootstrapIPv4(normalized, "")
	}
	return parseBootstrapIPv4(host, "")
}

func parseRuntimeOmni(data []byte) (*preparedOmniSession, error) {
	if len(data) == 0 || len(data) > 512*1024 {
		return nil, errors.New("CHAIN_INPUT_INVALID")
	}
	var req OmniRuntimeInput
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, errors.New("CHAIN_INPUT_INVALID")
	}
	if req.Omni.Preset == "chinaDirect" {
		if err := verifyPresetResources("chinaDirect"); err != nil {
			return nil, err
		}
		req.Omni.RuleVersion = chain.RuleVersion
	}

	tunStack := req.TunStack
	if tunStack == "" {
		tunStack = "sing_tun"
	}
	if tunStack != "sing_tun" && tunStack != "hev_socks5_tunnel" && tunStack != "proxy_only" {
		return nil, errors.New("TUN_STACK_INVALID")
	}

	// Never use pure xray_direct without Mihomo wrapper inside engine runtime so ProbeSession & TUN work uniformly.
	req.Omni.PreferXrayDirect = false

	initialPlan, err := chain.CompileOmni(req.Omni)
	if err != nil {
		return nil, err
	}

	var xrayProc *xray.CoProcessor
	cleanupXray := func() {
		if xrayProc != nil {
			_ = xrayProc.Stop()
			xrayProc = nil
		}
	}

	if initialPlan.EngineMode == xray.ModeHybridXrayMihomo && req.Omni.Bridge == nil {
		if req.XrayBinaryPath == "" {
			return nil, errors.New("XRAY_BINARY_NOT_FOUND")
		}
		xrayEnd := 1
		for xrayEnd < len(req.Omni.Hops) && xray.RequiresXrayCoProcessor(req.Omni.Hops[xrayEnd], nil) {
			xrayEnd++
		}
		xrayHops := make([]subscription.Node, xrayEnd)
		for i := 0; i < xrayEnd; i++ {
			hop := req.Omni.Hops[i]
			rawOpts, _ := json.Marshal(hop.Options)
			var clonedOpts map[string]any
			_ = json.Unmarshal(rawOpts, &clonedOpts)
			if clonedOpts == nil {
				clonedOpts = make(map[string]any)
			}
			preserveTLSIdentityBeforeIPRewrite(clonedOpts, hop.Protocol, hop.Server)
			if hop.Server != "" {
				ipAddr, err := resolveHostFromMap(hop.Server, req.ResolvedHosts)
				if err != nil {
					return nil, err
				}
				hop.Server = ipAddr.String()
				clonedOpts["server"] = ipAddr.String()
			}
			hop.Options = clonedOpts
			xrayHops[i] = hop
		}
		proc, err := xray.StartCoProcessor(xrayHops, xray.CoProcessorOptions{
			BinaryPath:        req.XrayBinaryPath,
			AssetDirectory:    req.XrayAssetDir,
			BrowserDialerAddr: req.BrowserDialerAddr,
			AntiDPI:           req.Omni.AntiDPI,
			AllowInsecureTLS:  req.Omni.AllowInsecureTLS,
			ReadinessTimeout:  5 * time.Second,
		})
		if err != nil {
			return nil, err
		}
		xrayProc = proc
		b := proc.Bridge()
		req.Omni.Bridge = &b
		initialPlan, err = chain.CompileOmni(req.Omni)
		if err != nil {
			cleanupXray()
			return nil, err
		}
	}

	var document map[string]any
	if err := json.Unmarshal([]byte(initialPlan.MihomoConfig), &document); err != nil {
		cleanupXray()
		return nil, errors.New("CORE_CONFIG_INVALID")
	}

	var policy runtimeSessionPolicy
	proxies, _ := document["proxies"].([]any)
	for idx, rawProxy := range proxies {
		pm, ok := rawProxy.(map[string]any)
		if !ok {
			continue
		}
		pType, _ := pm["type"].(string)
		serverStr, _ := pm["server"].(string)
		portVal, _ := intField(pm["port"])
		isDialedOverHop := pm["dialer-proxy"] != nil && pm["dialer-proxy"] != ""

		// Loopback Xray bridge proxy
		if pm["name"] == "CHAIN_XRAY_BRIDGE_NODE" {
			loopAddr := netip.MustParseAddr("127.0.0.1")
			r := []portRange{{start: uint16(portVal), end: uint16(portVal)}}
			var udpR []portRange
			if pm["udp"] == true {
				udpR = r
			}
			policy.endpoints = addEndpointRule(policy.endpoints, loopAddr, r, udpR)
			continue
		}

		preserveTLSIdentityBeforeIPRewrite(pm, pType, serverStr)
		var resolvedAddr netip.Addr
		if serverStr != "" {
			addr, err := resolveHostFromMap(serverStr, req.ResolvedHosts)
			if err != nil {
				cleanupXray()
				return nil, err
			}
			resolvedAddr = addr
			pm["server"] = addr.String()
		}

		// Only the outer hop (idx == 0 and no dialer-proxy) opens direct OS sockets through SocketProtector
		if idx == 0 && !isDialedOverHop {
			var pRange []portRange
			if portVal > 0 {
				pRange = []portRange{{start: uint16(portVal), end: uint16(portVal)}}
			}
			switch pType {
			case "hysteria", "hysteria2", "tuic", "shadowquic":
				udpRanges := append([]portRange(nil), pRange...)
				if spec, _ := pm["ports"].(string); spec != "" {
					parsedRanges, _ := subscription.ParsePortRanges(spec)
					for _, pr := range parsedRanges {
						udpRanges = append(udpRanges, portRange{start: pr.Start, end: pr.End})
					}
					if pType == "hysteria" {
						policy.multiUDP = true
					}
				}
				policy.endpoints = addEndpointRule(policy.endpoints, resolvedAddr, nil, udpRanges)
			case "wireguard":
				if peers, ok := pm["peers"].([]any); ok && len(peers) > 0 {
					for _, item := range peers {
						peer, _ := item.(map[string]any)
						peerHost, _ := peer["server"].(string)
						peerAddr, err := resolveHostFromMap(peerHost, req.ResolvedHosts)
						if err != nil {
							cleanupXray()
							return nil, err
						}
						peerPort, _ := intField(peer["port"])
						peer["server"] = peerAddr.String()
						pr := []portRange{{start: uint16(peerPort), end: uint16(peerPort)}}
						policy.endpoints = addEndpointRule(policy.endpoints, peerAddr, nil, pr)
					}
					if len(peers) >= 2 {
						policy.multiUDP = true
					}
				} else {
					policy.endpoints = addEndpointRule(policy.endpoints, resolvedAddr, nil, pRange)
				}
			case "masque":
				if pm["network"] == "h2" {
					policy.endpoints = addEndpointRule(policy.endpoints, resolvedAddr, pRange, nil)
				} else {
					policy.endpoints = addEndpointRule(policy.endpoints, resolvedAddr, nil, pRange)
				}
			case "openvpn":
				if proto, _ := pm["proto"].(string); proto == "tcp" {
					policy.endpoints = addEndpointRule(policy.endpoints, resolvedAddr, pRange, nil)
				} else {
					policy.endpoints = addEndpointRule(policy.endpoints, resolvedAddr, nil, pRange)
				}
			case "mieru":
				var ranges []portRange
				if portVal > 0 {
					ranges = pRange
				} else if spec, _ := pm["port-range"].(string); spec != "" {
					parsedRanges, _ := subscription.ParsePortRanges(spec)
					for _, pr := range parsedRanges {
						ranges = append(ranges, portRange{start: pr.Start, end: pr.End})
					}
				}
				if pm["transport"] == "UDP" {
					policy.endpoints = addEndpointRule(policy.endpoints, resolvedAddr, nil, ranges)
				} else {
					policy.endpoints = addEndpointRule(policy.endpoints, resolvedAddr, ranges, nil)
				}
			case "vless":
				var udpRanges []portRange
				if hasHTTP3ALPN(pm["alpn"]) {
					udpRanges = pRange
				}
				policy.endpoints = addEndpointRule(policy.endpoints, resolvedAddr, pRange, udpRanges)
				if pm["network"] == "xhttp" {
					if options, ok := pm["xhttp-opts"].(map[string]any); ok {
						if ds, ok := options["download-settings"].(map[string]any); ok {
							dsAddr := resolvedAddr
							if dsHost, _ := ds["server"].(string); dsHost != "" {
								var err error
								dsAddr, err = resolveHostFromMap(dsHost, req.ResolvedHosts)
								if err != nil {
									cleanupXray()
									return nil, err
								}
								ds["server"] = dsAddr.String()
							}
							dsPort := portVal
							if rawPort, ok := intField(ds["port"]); ok && rawPort > 0 {
								dsPort = rawPort
							}
							dsRange := []portRange{{start: uint16(dsPort), end: uint16(dsPort)}}
							var dsUDP []portRange
							if hasHTTP3ALPN(ds["alpn"]) || hasHTTP3ALPN(pm["alpn"]) {
								dsUDP = dsRange
							}
							policy.endpoints = addEndpointRule(policy.endpoints, dsAddr, dsRange, dsUDP)
						}
					}
				}
			default:
				var udpRanges []portRange
				if pm["udp"] == true {
					udpRanges = pRange
				}
				policy.endpoints = addEndpointRule(policy.endpoints, resolvedAddr, pRange, udpRanges)
			}
		}
	}

	info := OmniSessionInfo{
		EngineMode: string(initialPlan.EngineMode),
		TunStack:   tunStack,
	}

	if tunStack == "hev_socks5_tunnel" || tunStack == "proxy_only" {
		withAuth := tunStack == "hev_socks5_tunnel"
		port, u, p, err := allocateLocalSocksListener(req.LocalSocksPort, withAuth)
		if err != nil {
			cleanupXray()
			return nil, err
		}
		document["socks-port"] = port
		document["bind-address"] = "127.0.0.1"
		document["allow-lan"] = false
		if withAuth {
			document["authentication"] = []string{u + ":" + p}
		}
		info.LocalSocksPort = port
		info.LocalSocksUser = u
		info.LocalSocksPass = p
	}

	encoded, err := json.Marshal(document)
	if err != nil {
		cleanupXray()
		return nil, errors.New("CORE_CONFIG_INVALID")
	}
	parsed, err := executor.ParseWithBytes(encoded)
	if err != nil {
		cleanupXray()
		return nil, errors.New("CORE_CONFIG_INVALID")
	}
	return &preparedOmniSession{
		cfg:     parsed,
		policy:  policy,
		info:    info,
		xraySub: xrayProc,
	}, nil
}

func startOmniSessionInternal(data []byte, descriptor io.Closer, makeTun func(tunStack string) (io.Closer, error), protect func(int) bool) (OmniSessionInfo, error) {
	coreMutex.Lock()
	defer coreMutex.Unlock()
	accepted := false
	defer func() {
		if !accepted && descriptor != nil {
			_ = descriptor.Close()
		}
	}()
	if session.id != 0 {
		return OmniSessionInfo{}, errors.New("CORE_SESSION_ACTIVE")
	}
	prepared, err := parseRuntimeOmni(data)
	if err != nil {
		return OmniSessionInfo{}, err
	}
	executor.ApplyConfig(prepared.cfg, true)
	session.next++
	if err = socketProtector.enableSessionPolicy(protect, prepared.policy.endpoints, session.next, prepared.policy.multiUDP); err != nil {
		if prepared.xraySub != nil {
			_ = prepared.xraySub.Stop()
		}
		_ = stopRuntime()
		return OmniSessionInfo{}, err
	}
	socketProtector.setLocalPolicy(true)
	socketProtector.setSplitRouting(prepared.cfg.General.GeodataMode)
	// Suspend user traffic until ProbeSession + ActivateSession succeeds
	if prepared.info.TunStack != "proxy_only" {
		// In proxy_only mode, there is no TUN capture; probe and activate still govern session state
	}
	tunCloser, err := makeTun(prepared.info.TunStack)
	if err != nil {
		if prepared.xraySub != nil {
			_ = prepared.xraySub.Stop()
		}
		_ = stopRuntime()
		return OmniSessionInfo{}, errors.New("CORE_TUN_START_FAILED")
	}
	session.id = session.next
	session.device = descriptor
	if session.device == nil {
		session.device = noopCloser{}
	}
	session.tun = tunCloser
	session.probes = newSessionTasks()
	session.verified = newAtomicBool()
	session.xrayProc = prepared.xraySub
	prepared.info.SessionID = session.id
	accepted = true
	return prepared.info, nil
}
