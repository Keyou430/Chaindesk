package chain

import (
	"encoding/json"
	"errors"
	"strconv"
	"unicode/utf8"

	"github.com/omniproxy/core/subscription"
	"github.com/omniproxy/core/xray"
)

type TopologyMode string

const (
	TopologySingle TopologyMode = "single"
	TopologyChain  TopologyMode = "chain"
)

type OmniInput struct {
	Topology         TopologyMode            `json:"topology"` // "single" or "chain"
	Hops             []subscription.Node     `json:"hops"`
	Exit             *Endpoint               `json:"exit,omitempty"`
	Preset           string                  `json:"preset"`
	RuleVersion      string                  `json:"ruleVersion,omitempty"`
	AntiDPI          *xray.AntiDPIConfig     `json:"antiDpi,omitempty"`
	Bridge           *xray.BridgeCredentials `json:"bridge,omitempty"`
	PreferXrayDirect bool                    `json:"preferXrayDirect,omitempty"`
	EnableUDP        bool                    `json:"enableUdp,omitempty"`
}

type OmniResult struct {
	EngineMode        xray.EngineMode `json:"engineMode"`
	MihomoConfig      string          `json:"mihomoConfig,omitempty"`
	XrayConfig        string          `json:"xrayConfig,omitempty"`
	PrimaryGroup      string          `json:"primaryGroup"`
	EntryNodeName     string          `json:"entryNodeName"`
	CapabilityVersion int             `json:"capabilityVersion"`
	XrayHopCount      int             `json:"xrayHopCount"`
}

// CompileOmni compiles Single-Hop, N-Hop Chain, Xray-Direct, and Hybrid Xray+Mihomo configurations.
func CompileOmni(input OmniInput) (OmniResult, error) {
	if len(input.Hops) == 0 || len(input.Hops) > 8 {
		return OmniResult{}, errors.New("NO_VALID_FRONT")
	}
	switch input.Preset {
	case "allProxy":
	case "chinaDirect":
		if input.RuleVersion != RuleVersion {
			return OmniResult{}, errors.New("RULE_RESOURCE_UNAVAILABLE")
		}
	default:
		return OmniResult{}, errors.New("RULE_PRESET_INVALID")
	}

	validatedHops := make([]subscription.Node, len(input.Hops))
	for i, hop := range input.Hops {
		v, err := subscription.Validate(hop)
		if err != nil {
			return OmniResult{}, err
		}
		validatedHops[i] = v
	}

	// Pairwise cycle / duplicate endpoint detection across all hops
	for i := 0; i < len(validatedHops); i++ {
		for j := i + 1; j < len(validatedHops); j++ {
			if validatedHops[i].ID == validatedHops[j].ID ||
				(validatedHops[i].Server != "" && validatedHops[i].Server == validatedHops[j].Server &&
					validatedHops[i].Port != 0 && validatedHops[i].Port == validatedHops[j].Port) {
				return OmniResult{}, errors.New("CHAIN_CYCLE_DETECTED")
			}
		}
	}

	if input.Topology == "" {
		if input.Exit != nil {
			input.Topology = TopologyChain
		} else {
			input.Topology = TopologySingle
		}
	}
	if input.Topology == TopologyChain && len(validatedHops) == 1 && input.Exit == nil {
		return OmniResult{}, errors.New("EXIT_REQUIRED_FOR_SINGLE_FRONT_CHAIN")
	}

	var normalizedExitHost string
	if input.Exit != nil {
		host, err := subscription.NormalizeHost(input.Exit.Host)
		if err != nil || input.Exit.Port < 1 || input.Exit.Port > 65535 {
			return OmniResult{}, errors.New("EXIT_ADDRESS_INVALID")
		}
		u, p := input.Exit.Username, input.Exit.Password
		if !utf8.ValidString(u) || !utf8.ValidString(p) ||
			(u != "" || p != "") && (len(u) < 1 || len(u) > 255 || len(p) < 1 || len(p) > 255) {
			return OmniResult{}, errors.New("EXIT_AUTH_INVALID")
		}
		for _, hop := range validatedHops {
			if hopMatchesEndpoint(hop, host, input.Exit.Port) {
				return OmniResult{}, errors.New("NO_VALID_FRONT")
			}
		}
		normalizedExitHost = host
	}

	mode := xray.DecideEngineMode(validatedHops, input.AntiDPI, input.PreferXrayDirect && input.Exit == nil)

	// Pure Xray Direct mode (single hop, no Mihomo router needed)
	if mode == xray.ModeXrayDirect {
		bridge := input.Bridge
		if bridge == nil {
			allocated, err := xray.AllocateBridge()
			if err != nil {
				return OmniResult{}, err
			}
			bridge = &allocated
		}
		xrayCfg, err := xray.BuildCoProcessorConfig(validatedHops, input.AntiDPI, bridge.Port, bridge.Username, bridge.Password)
		if err != nil {
			return OmniResult{}, err
		}
		return OmniResult{
			EngineMode:        xray.ModeXrayDirect,
			XrayConfig:        xrayCfg,
			PrimaryGroup:      "proxy",
			EntryNodeName:     "CHAIN_DESK_NODE_" + validatedHops[0].ID,
			CapabilityVersion: subscription.CapabilityVersion,
			XrayHopCount:      len(validatedHops),
		}, nil
	}

	var xrayCfg string
	var mihomoProxies []map[string]any
	var proxyGroups []map[string]any
	var lastGroupName string
	var xrayHopCount int
	entryNodeName := "CHAIN_DESK_NODE_" + validatedHops[0].ID

	if mode == xray.ModeHybridXrayMihomo {
		// Split hops: Xray handles leading anti-DPI hop(s), exposing a local authenticated SOCKS5 bridge to Mihomo
		xrayEnd := 1
		for xrayEnd < len(validatedHops) && xray.RequiresXrayCoProcessor(validatedHops[xrayEnd], nil) {
			xrayEnd++
		}
		xrayHopCount = xrayEnd
		bridge := input.Bridge
		if bridge == nil {
			allocated, err := xray.AllocateBridge()
			if err != nil {
				return OmniResult{}, err
			}
			bridge = &allocated
		}
		var err error
		xrayCfg, err = xray.BuildCoProcessorConfig(validatedHops[:xrayEnd], input.AntiDPI, bridge.Port, bridge.Username, bridge.Password)
		if err != nil {
			return OmniResult{}, err
		}
		bridgeProxy := map[string]any{
			"name":     "CHAIN_XRAY_BRIDGE_NODE",
			"type":     "socks5",
			"server":   bridge.Host,
			"port":     bridge.Port,
			"username": bridge.Username,
			"password": bridge.Password,
			"udp":      input.EnableUDP,
		}
		mihomoProxies = append(mihomoProxies, bridgeProxy)
		proxyGroups = append(proxyGroups, map[string]any{
			"name":    "CHAIN_HOP_0",
			"type":    "select",
			"proxies": []string{"CHAIN_XRAY_BRIDGE_NODE"},
		})
		lastGroupName = "CHAIN_HOP_0"

		for idx := xrayEnd; idx < len(validatedHops); idx++ {
			hop := validatedHops[idx]
			hopOpts := cloneMapWithoutXrayOpts(hop.Options)
			hopName := "CHAIN_DESK_NODE_" + strconv.Itoa(idx) + "_" + hop.ID
			hopOpts["name"] = hopName
			hopOpts["udp"] = input.EnableUDP
			hopOpts["dialer-proxy"] = lastGroupName
			mihomoProxies = append(mihomoProxies, hopOpts)
			groupName := "CHAIN_HOP_" + strconv.Itoa(idx)
			proxyGroups = append(proxyGroups, map[string]any{
				"name":    groupName,
				"type":    "select",
				"proxies": []string{hopName},
			})
			lastGroupName = groupName
		}
	} else {
		for idx, hop := range validatedHops {
			hopOpts := cloneMapWithoutXrayOpts(hop.Options)
			hopName := "CHAIN_DESK_NODE_" + hop.ID
			if idx > 0 {
				hopName = "CHAIN_DESK_NODE_" + strconv.Itoa(idx) + "_" + hop.ID
			}
			hopOpts["name"] = hopName
			hopOpts["udp"] = input.EnableUDP
			if lastGroupName != "" {
				hopOpts["dialer-proxy"] = lastGroupName
			}
			mihomoProxies = append(mihomoProxies, hopOpts)
			groupName := "CHAIN_DESK_FRONT"
			if idx > 0 {
				groupName = "CHAIN_HOP_" + strconv.Itoa(idx)
			}
			proxyGroups = append(proxyGroups, map[string]any{
				"name":    groupName,
				"type":    "select",
				"proxies": []string{hopName},
			})
			lastGroupName = groupName
		}
	}

	targetGroup := lastGroupName
	if input.Exit != nil {
		exitProxy := map[string]any{
			"name":         "CHAIN_DESK_FIXED_EXIT",
			"type":         "socks5",
			"server":       normalizedExitHost,
			"port":         input.Exit.Port,
			"udp":          input.EnableUDP,
			"dialer-proxy": lastGroupName,
		}
		if input.Exit.Username != "" {
			exitProxy["username"] = input.Exit.Username
			exitProxy["password"] = input.Exit.Password
		}
		mihomoProxies = append(mihomoProxies, exitProxy)
		proxyGroups = append(proxyGroups, map[string]any{
			"name":    "CHAIN_DESK_EXIT",
			"type":    "select",
			"proxies": []string{"CHAIN_DESK_FIXED_EXIT"},
		})
		targetGroup = "CHAIN_DESK_EXIT"
	} else if targetGroup != "CHAIN_DESK_EXIT" {
		// Alias final group as CHAIN_DESK_EXIT so DNS & routing probes work identically across single-hop & chain modes
		proxyGroups = append(proxyGroups, map[string]any{
			"name":    "CHAIN_DESK_EXIT",
			"type":    "select",
			"proxies": []string{lastGroupName},
		})
		targetGroup = "CHAIN_DESK_EXIT"
	}

	doc := buildMihomoDocument(mihomoProxies, proxyGroups, targetGroup, input.Preset, input.EnableUDP)
	encoded, err := json.Marshal(doc)
	if err != nil {
		return OmniResult{}, errors.New("CHAIN_COMPILE_FAILED")
	}
	return OmniResult{
		EngineMode:        mode,
		MihomoConfig:      string(encoded),
		XrayConfig:        xrayCfg,
		PrimaryGroup:      targetGroup,
		EntryNodeName:     entryNodeName,
		CapabilityVersion: subscription.CapabilityVersion,
		XrayHopCount:      xrayHopCount,
	}, nil
}

func hopMatchesEndpoint(hop subscription.Node, host string, port int) bool {
	if hop.Server == host && hop.Port == port && hop.Port != 0 {
		return true
	}
	if hop.Protocol == "wireguard" {
		if peers, ok := hop.Options["peers"].([]any); ok {
			for _, item := range peers {
				if peer, ok := item.(map[string]any); ok {
					peerServer, _ := peer["server"].(string)
					if normalized, err := subscription.NormalizeHost(peerServer); err == nil {
						if p, ok := peer["port"].(int); ok && normalized == host && p == port {
							return true
						}
					}
				}
			}
		}
	}
	if hop.Protocol == "vless" {
		if xhttp, ok := hop.Options["xhttp-opts"].(map[string]any); ok {
			if ds, ok := xhttp["download-settings"].(map[string]any); ok {
				dsServer, _ := ds["server"].(string)
				if dsServer == "" {
					dsServer = hop.Server
				} else if normalized, err := subscription.NormalizeHost(dsServer); err == nil {
					dsServer = normalized
				}
				dsPort, _ := ds["port"].(int)
				if dsPort == 0 {
					dsPort = hop.Port
				}
				if dsServer == host && dsPort == port {
					return true
				}
			}
		}
	}
	return false
}

func cloneMapWithoutXrayOpts(src map[string]any) map[string]any {
	out := make(map[string]any, len(src))
	for k, v := range src {
		if k == "xray-opts" {
			continue
		}
		out[k] = v
	}
	return out
}

func buildMihomoDocument(proxies []map[string]any, groups []map[string]any, targetGroup, preset string, enableUDP bool) map[string]any {
	var rules []string
	if !enableUDP {
		rules = append(rules, "NETWORK,udp,REJECT")
	}
	rules = append(rules,
		"DOMAIN,www.gstatic.com,"+targetGroup,
		"DOMAIN,cp.cloudflare.com,"+targetGroup,
		"DOMAIN,api.ipify.org,"+targetGroup,
		"DOMAIN,www.cloudflare.com,"+targetGroup,
		"DOMAIN,localhost,DIRECT",
		"DOMAIN-SUFFIX,local,DIRECT",
		"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
		"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
		"IP-CIDR,169.254.0.0/16,DIRECT,no-resolve",
		"MATCH,"+targetGroup,
	)
	dns := map[string]any{
		"enable":                  true,
		"enhanced-mode":           "redir-host",
		"ipv6":                    false,
		"prefer-h3":               false,
		"default-nameserver":      []string{"223.5.5.5", "119.29.29.29"},
		"proxy-server-nameserver": []string{"223.5.5.5", "119.29.29.29"},
		"nameserver":              []string{"https://1.1.1.1/dns-query#" + targetGroup},
	}
	if preset == "chinaDirect" {
		rules = append(rules[:len(rules)-1], "GEOSITE,cn,DIRECT", "GEOIP,CN,DIRECT,no-resolve", "MATCH,"+targetGroup)
		dns["direct-nameserver"] = []string{"https://dns.alidns.com/dns-query#DIRECT"}
		dns["nameserver-policy"] = map[string]any{"geosite:cn": []string{"https://dns.alidns.com/dns-query#DIRECT"}}
	}
	return map[string]any{
		"mode":              "rule",
		"ipv6":              false,
		"allow-lan":         false,
		"bind-address":      "127.0.0.1",
		"log-level":         "silent",
		"geo-auto-update":   false,
		"geodata-mode":      preset == "chinaDirect",
		"find-process-mode": "off",
		"profile":           map[string]any{"store-selected": false, "store-fake-ip": false},
		"tun":               map[string]any{"enable": false},
		"dns":               dns,
		"proxies":           proxies,
		"proxy-groups":      groups,
		"rules":             rules,
	}
}
