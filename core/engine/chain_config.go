package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"strings"

	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/subscription"
	"github.com/metacubex/mihomo/config"
	"github.com/metacubex/mihomo/hub/executor"
)

type runtimeChainInput struct {
	Input          chain.Input       `json:"input"`
	FrontIPv4      string            `json:"frontIpv4"`
	ExitIPv4       string            `json:"exitIpv4"`
	ExtraEndpoints map[string]string `json:"extraEndpoints,omitempty"`
}

type runtimeSessionPolicy struct {
	endpoints []endpointRule
	multiUDP  bool
}

func decodeChainInput(data []byte, output any) error {
	if len(data) == 0 || len(data) > 128*1024 {
		return errors.New("CHAIN_INPUT_INVALID")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(output) != nil || decoder.Decode(new(any)) != io.EOF {
		return errors.New("CHAIN_INPUT_INVALID")
	}
	return nil
}

func CompileChain(data []byte) (chain.Result, error) {
	coreMutex.Lock()
	defer coreMutex.Unlock()
	if session.id != 0 {
		return chain.Result{}, errors.New("CORE_SESSION_ACTIVE")
	}
	var input chain.Input
	if err := decodeChainInput(data, &input); err != nil {
		return chain.Result{}, err
	}
	compiled, err := chain.Compile(input)
	if err != nil {
		return chain.Result{}, err
	}
	if err := verifyPresetResources(input.Preset); err != nil {
		return chain.Result{}, err
	}
	parsed, err := executor.ParseWithBytes([]byte(compiled.Config))
	if err != nil {
		return chain.Result{}, errors.New("CORE_CONFIG_INVALID")
	}
	for _, proxy := range parsed.Proxies {
		proxy.Close()
	}
	return compiled, nil
}

func parseBootstrapIPv4(original, resolved string) (netip.Addr, error) {
	value := resolved
	if value == "" {
		value = original
	}
	address, err := netip.ParseAddr(value)
	if err != nil || !address.Is4() || address.IsUnspecified() || address.IsMulticast() {
		return netip.Addr{}, errors.New("BOOTSTRAP_REQUIRED")
	}
	return address, nil
}

func intField(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		return int(number), true
	case int:
		return number, true
	}
	return 0, false
}

func hasHTTP3ALPN(value any) bool {
	switch list := value.(type) {
	case []any:
		for _, item := range list {
			if item == "h3" {
				return true
			}
		}
	case []string:
		for _, item := range list {
			if item == "h3" {
				return true
			}
		}
	}
	return false
}

func addEndpointRule(rules []endpointRule, addr netip.Addr, tcpPorts, udpPorts []portRange) []endpointRule {
	for i := range rules {
		if rules[i].addr == addr {
			rules[i].tcp = append(rules[i].tcp, tcpPorts...)
			rules[i].udp = append(rules[i].udp, udpPorts...)
			return rules
		}
	}
	return append(rules, endpointRule{
		addr: addr,
		tcp:  append([]portRange(nil), tcpPorts...),
		udp:  append([]portRange(nil), udpPorts...),
	})
}

func parseRuntimeChain(data []byte) (*config.Config, string, runtimeSessionPolicy, error) {
	var prepared runtimeChainInput
	if err := decodeChainInput(data, &prepared); err != nil {
		return nil, "", runtimeSessionPolicy{}, err
	}
	compiled, err := chain.Compile(prepared.Input)
	if err != nil {
		return nil, "", runtimeSessionPolicy{}, err
	}
	if err := verifyPresetResources(prepared.Input.Preset); err != nil {
		return nil, "", runtimeSessionPolicy{}, err
	}
	exitAddr, err := parseBootstrapIPv4(prepared.Input.Exit.Host, prepared.ExitIPv4)
	if err != nil {
		return nil, "", runtimeSessionPolicy{}, err
	}
	var frontAddr netip.Addr
	if prepared.Input.Front.Server != "" {
		frontAddr, err = parseBootstrapIPv4(prepared.Input.Front.Server, prepared.FrontIPv4)
		if err != nil {
			return nil, "", runtimeSessionPolicy{}, err
		}
		if frontAddr == exitAddr && prepared.Input.Front.Port == prepared.Input.Exit.Port && prepared.Input.Front.Port != 0 {
			return nil, "", runtimeSessionPolicy{}, errors.New("NO_VALID_FRONT")
		}
	}
	var document map[string]any
	if json.Unmarshal([]byte(compiled.Config), &document) != nil {
		return nil, "", runtimeSessionPolicy{}, errors.New("CORE_CONFIG_INVALID")
	}
	proxies := document["proxies"].([]any)
	front := proxies[0].(map[string]any)
	protocol := prepared.Input.Front.Protocol
	if prepared.Input.Front.Server != "" {
		if _, err := netip.ParseAddr(prepared.Input.Front.Server); err != nil {
			switch protocol {
			case "vmess", "vless":
				if front["servername"] == nil || front["servername"] == "" {
					front["servername"] = prepared.Input.Front.Server
					if front["network"] == "ws" {
						if options, ok := front["ws-opts"].(map[string]any); ok {
							if headers, ok := options["headers"].(map[string]any); ok {
								for key, value := range headers {
									if strings.EqualFold(key, "Host") && value != "" {
										front["servername"] = value
									}
								}
							}
						}
					}
				}
			case "trojan", "anytls", "socks5", "http", "gost-relay", "trusttunnel", "hysteria", "hysteria2", "tuic", "shadowquic":
				if front["sni"] == nil || front["sni"] == "" {
					front["sni"] = prepared.Input.Front.Server
				}
			}
			if (protocol == "vmess" || protocol == "vless") && front["network"] == "ws" {
				options, _ := front["ws-opts"].(map[string]any)
				if options == nil {
					options = make(map[string]any)
					front["ws-opts"] = options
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
					headers["Host"] = prepared.Input.Front.Server
				}
			}
			if protocol == "vless" && front["network"] == "xhttp" {
				options, _ := front["xhttp-opts"].(map[string]any)
				if options == nil {
					options = make(map[string]any)
					front["xhttp-opts"] = options
				}
				if hostVal, _ := options["host"].(string); hostVal == "" {
					if sn, _ := front["servername"].(string); sn != "" {
						options["host"] = sn
					} else {
						options["host"] = prepared.Input.Front.Server
					}
				}
			}
		}
		front["server"] = frontAddr.String()
	}
	proxies[1].(map[string]any)["server"] = exitAddr.String()

	var policy runtimeSessionPolicy
	primaryPort := prepared.Input.Front.Port
	var primaryRange []portRange
	if primaryPort > 0 {
		primaryRange = []portRange{{start: uint16(primaryPort), end: uint16(primaryPort)}}
	}
	resolveExtra := func(host string) (netip.Addr, error) {
		if normalized, err := subscription.NormalizeHost(host); err == nil {
			if resolved, ok := prepared.ExtraEndpoints[host]; ok {
				return parseBootstrapIPv4(host, resolved)
			}
			if resolved, ok := prepared.ExtraEndpoints[normalized]; ok {
				return parseBootstrapIPv4(normalized, resolved)
			}
			return parseBootstrapIPv4(normalized, "")
		}
		return parseBootstrapIPv4(host, prepared.ExtraEndpoints[host])
	}

	switch protocol {
	case "openvpn":
		proto, _ := front["proto"].(string)
		if proto == "tcp" {
			policy.endpoints = addEndpointRule(policy.endpoints, frontAddr, primaryRange, nil)
		} else {
			policy.endpoints = addEndpointRule(policy.endpoints, frontAddr, nil, primaryRange)
		}
	case "mieru":
		var ranges []portRange
		if primaryPort > 0 {
			ranges = primaryRange
		} else if spec, _ := front["port-range"].(string); spec != "" {
			parsedRanges, _ := subscription.ParsePortRanges(spec)
			for _, r := range parsedRanges {
				ranges = append(ranges, portRange{start: r.Start, end: r.End})
			}
		}
		if front["transport"] == "UDP" {
			policy.endpoints = addEndpointRule(policy.endpoints, frontAddr, nil, ranges)
		} else {
			policy.endpoints = addEndpointRule(policy.endpoints, frontAddr, ranges, nil)
		}
	case "hysteria", "hysteria2":
		udpRanges := append([]portRange(nil), primaryRange...)
		if spec, _ := front["ports"].(string); spec != "" {
			parsedRanges, _ := subscription.ParsePortRanges(spec)
			for _, r := range parsedRanges {
				udpRanges = append(udpRanges, portRange{start: r.Start, end: r.End})
			}
			if protocol == "hysteria" {
				policy.multiUDP = true
			}
		}
		policy.endpoints = addEndpointRule(policy.endpoints, frontAddr, nil, udpRanges)
	case "tuic", "shadowquic":
		policy.endpoints = addEndpointRule(policy.endpoints, frontAddr, nil, primaryRange)
	case "masque":
		if front["network"] == "h2" {
			policy.endpoints = addEndpointRule(policy.endpoints, frontAddr, primaryRange, nil)
		} else {
			policy.endpoints = addEndpointRule(policy.endpoints, frontAddr, nil, primaryRange)
		}
	case "wireguard":
		if peers, ok := front["peers"].([]any); ok && len(peers) > 0 {
			for _, item := range peers {
				peer := item.(map[string]any)
				peerHost, _ := peer["server"].(string)
				peerAddr, err := resolveExtra(peerHost)
				if err != nil {
					return nil, "", runtimeSessionPolicy{}, err
				}
				peerPort, _ := intField(peer["port"])
				if peerAddr == exitAddr && peerPort == prepared.Input.Exit.Port {
					return nil, "", runtimeSessionPolicy{}, errors.New("NO_VALID_FRONT")
				}
				peer["server"] = peerAddr.String()
				r := []portRange{{start: uint16(peerPort), end: uint16(peerPort)}}
				policy.endpoints = addEndpointRule(policy.endpoints, peerAddr, nil, r)
			}
			if len(peers) >= 2 {
				policy.multiUDP = true
			}
		} else {
			policy.endpoints = addEndpointRule(policy.endpoints, frontAddr, nil, primaryRange)
		}
	case "vless":
		var udpRanges []portRange
		if hasHTTP3ALPN(front["alpn"]) {
			udpRanges = primaryRange
		}
		policy.endpoints = addEndpointRule(policy.endpoints, frontAddr, primaryRange, udpRanges)
		if front["network"] == "xhttp" {
			if options, ok := front["xhttp-opts"].(map[string]any); ok {
				if ds, ok := options["download-settings"].(map[string]any); ok {
					dsAddr := frontAddr
					if dsHost, _ := ds["server"].(string); dsHost != "" {
						if _, err := netip.ParseAddr(dsHost); err != nil {
							if sn, _ := ds["servername"].(string); sn == "" {
								if parentSN, _ := front["servername"].(string); parentSN != "" {
									ds["servername"] = parentSN
								} else {
									ds["servername"] = dsHost
								}
							}
							if h, _ := ds["host"].(string); h == "" {
								if sn, _ := ds["servername"].(string); sn != "" {
									ds["host"] = sn
								} else {
									ds["host"] = dsHost
								}
							}
						}
						var err error
						dsAddr, err = resolveExtra(dsHost)
						if err != nil {
							return nil, "", runtimeSessionPolicy{}, err
						}
						ds["server"] = dsAddr.String()
					}
					dsPort := primaryPort
					if rawPort, ok := intField(ds["port"]); ok && rawPort > 0 {
						dsPort = rawPort
					}
					if dsAddr == exitAddr && dsPort == prepared.Input.Exit.Port {
						return nil, "", runtimeSessionPolicy{}, errors.New("NO_VALID_FRONT")
					}
					dsRange := []portRange{{start: uint16(dsPort), end: uint16(dsPort)}}
					var dsUDP []portRange
					if ds["alpn"] != nil {
						if hasHTTP3ALPN(ds["alpn"]) {
							dsUDP = dsRange
						}
					} else if hasHTTP3ALPN(front["alpn"]) {
						dsUDP = dsRange
					}
					policy.endpoints = addEndpointRule(policy.endpoints, dsAddr, dsRange, dsUDP)
				}
			}
		}
	default:
		policy.endpoints = addEndpointRule(policy.endpoints, frontAddr, primaryRange, nil)
	}

	encoded, err := json.Marshal(document)
	if err != nil {
		return nil, "", runtimeSessionPolicy{}, errors.New("CORE_CONFIG_INVALID")
	}
	parsed, err := executor.ParseWithBytes(encoded)
	if err != nil {
		return nil, "", runtimeSessionPolicy{}, errors.New("CORE_CONFIG_INVALID")
	}
	return parsed, compiled.FrontName, policy, nil
}
