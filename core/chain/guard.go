package chain

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
)

type EnhanceGuardOptions struct {
	RequireFixedExit bool `json:"requireFixedExit"`
	AllowUDP         bool `json:"allowUdp"`
	AllowSplitDirect bool `json:"allowSplitDirect"`
	AllowInsecureTLS bool `json:"allowInsecureTls,omitempty"`
}

// ValidateEnhancedConfig enforces OmniProxy's mandatory post-enhancement topology and security invariants
// after Merge YAML or sandboxed JS script processing.
func ValidateEnhancedConfig(originalJSON, enhancedJSON string, opts EnhanceGuardOptions) error {
	var orig, next map[string]any
	if err := json.Unmarshal([]byte(originalJSON), &orig); err != nil {
		return errors.New("GUARD_ORIGINAL_INVALID")
	}
	if err := json.Unmarshal([]byte(enhancedJSON), &next); err != nil {
		return errors.New("GUARD_ENHANCED_INVALID")
	}

	// 1. Disallow remote providers or LAN exposure or unauthorized TUN enabling
	for _, forbiddenProvider := range []string{"proxy-providers", "rule-providers"} {
		if v, exists := next[forbiddenProvider]; exists && v != nil {
			if m, ok := v.(map[string]any); !ok || len(m) > 0 {
				return errors.New("GUARD_REMOTE_PROVIDER_FORBIDDEN")
			}
		}
	}
	if next["allow-lan"] == true {
		return errors.New("GUARD_ALLOW_LAN_FORBIDDEN")
	}
	if tunMap, ok := next["tun"].(map[string]any); ok && tunMap["enable"] == true {
		return errors.New("GUARD_UNCONTROLLED_TUN_FORBIDDEN")
	}

	// 2. Verify all original proxies preserve identity, TLS verification, and dialer-proxy topology
	origProxies := indexByName(orig["proxies"])
	nextProxies := indexByName(next["proxies"])
	if len(origProxies) == 0 || len(nextProxies) == 0 {
		return errors.New("GUARD_PROXIES_MISSING")
	}
	if opts.RequireFixedExit && nextProxies["CHAIN_DESK_FIXED_EXIT"] == nil {
		return errors.New("GUARD_FIXED_EXIT_REMOVED")
	}

	for name, origP := range origProxies {
		nextP := nextProxies[name]
		if nextP == nil {
			return errors.New("GUARD_CHAIN_PROXY_REMOVED")
		}
		for _, immutableKey := range []string{"type", "server", "port", "dialer-proxy"} {
			if !sameValue(origP[immutableKey], nextP[immutableKey]) {
				return errors.New("GUARD_TOPOLOGY_TAMPERED")
			}
		}
	}

	for name, nextP := range nextProxies {
		if nextP["skip-cert-verify"] == true {
			origP := origProxies[name]
			if !opts.AllowInsecureTLS || origP == nil || origP["skip-cert-verify"] != true {
				return errors.New("GUARD_TLS_INSECURE_FORBIDDEN")
			}
		}
		if xhttp, ok := nextP["xhttp-opts"].(map[string]any); ok {
			if ds, ok := xhttp["download-settings"].(map[string]any); ok && ds["skip-cert-verify"] == true {
				return errors.New("GUARD_TLS_INSECURE_FORBIDDEN")
			}
		}
		if !opts.AllowUDP && nextP["udp"] == true {
			return errors.New("GUARD_UDP_FORBIDDEN")
		}
	}

	// 3. Verify CHAIN_DESK_EXIT group integrity
	origGroups := indexByName(orig["proxy-groups"])
	nextGroups := indexByName(next["proxy-groups"])
	for gName, origG := range origGroups {
		if strings.HasPrefix(gName, "CHAIN_") {
			nextG := nextGroups[gName]
			if nextG == nil || !sameValue(origG["proxies"], nextG["proxies"]) {
				return errors.New("GUARD_CHAIN_GROUP_TAMPERED")
			}
		}
	}

	// 4. Verify rules invariants (UDP guard, probe pins, final MATCH, no unauthorized DIRECT leak)
	rawRules, ok := next["rules"].([]any)
	if !ok || len(rawRules) == 0 {
		return errors.New("GUARD_RULES_MISSING")
	}
	rules := make([]string, 0, len(rawRules))
	for _, item := range rawRules {
		s, ok := item.(string)
		if !ok {
			return errors.New("GUARD_RULE_INVALID")
		}
		rules = append(rules, strings.TrimSpace(s))
	}
	if !opts.AllowUDP && rules[0] != "NETWORK,udp,REJECT" {
		return errors.New("GUARD_UDP_RULE_REMOVED")
	}
	lastRule := rules[len(rules)-1]
	if lastRule != "MATCH,CHAIN_DESK_EXIT" {
		return errors.New("GUARD_FINAL_MATCH_TAMPERED")
	}
	if opts.RequireFixedExit && !opts.AllowSplitDirect {
		allowedLocalDirect := map[string]bool{
			"DOMAIN,localhost,DIRECT":              true,
			"DOMAIN-SUFFIX,local,DIRECT":           true,
			"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve": true,
			"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve":  true,
			"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve": true,
			"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve": true,
			"IP-CIDR,169.254.0.0/16,DIRECT,no-resolve": true,
		}
		for _, r := range rules {
			parts := strings.Split(r, ",")
			if len(parts) >= 3 && strings.EqualFold(strings.TrimSpace(parts[2]), "DIRECT") && !allowedLocalDirect[r] {
				return errors.New("GUARD_DIRECT_LEAK_FORBIDDEN")
			}
			if len(parts) == 2 && strings.EqualFold(strings.TrimSpace(parts[0]), "MATCH") && strings.EqualFold(strings.TrimSpace(parts[1]), "DIRECT") {
				return errors.New("GUARD_DIRECT_LEAK_FORBIDDEN")
			}
		}
	}

	// 5. Verify DNS & Sniffer anti-leak invariants
	if next["ipv6"] == true {
		return errors.New("GUARD_DNS_IPV6_FORBIDDEN")
	}
	origDNS, _ := orig["dns"].(map[string]any)
	if nextDNS, ok := next["dns"].(map[string]any); ok {
		if nextDNS["ipv6"] == true {
			return errors.New("GUARD_DNS_IPV6_FORBIDDEN")
		}
		if origDNS != nil && origDNS["respect-rules"] == true && nextDNS["respect-rules"] != true {
			return errors.New("GUARD_DNS_RESPECT_RULES_REMOVED")
		}
		if fb, ok := nextDNS["fallback"].([]any); ok && len(fb) > 0 {
			return errors.New("GUARD_DNS_FALLBACK_FORBIDDEN")
		}
		nextNS, _ := nextDNS["nameserver"].([]any)
		for _, item := range nextNS {
			s, ok := item.(string)
			if !ok {
				continue
			}
			lower := strings.ToLower(strings.TrimSpace(s))
			if lower == "system" ||
				strings.Contains(lower, "alidns") ||
				strings.Contains(lower, "doh.pub") ||
				strings.Contains(lower, "223.5.5.5") ||
				strings.Contains(lower, "223.6.6.6") ||
				strings.Contains(lower, "119.29.29.29") ||
				strings.Contains(lower, "114.114.114.114") {
				return errors.New("GUARD_DNS_DOMESTIC_LEAK_FORBIDDEN")
			}
		}
		if origDNS != nil {
			if origNS, ok := origDNS["nameserver"].([]any); ok && allPinnedToExit(origNS) {
				if len(nextNS) == 0 || !allPinnedToExit(nextNS) {
					return errors.New("GUARD_DNS_DOMESTIC_LEAK_FORBIDDEN")
				}
			}
		}
	}
	if origSniffer, ok := orig["sniffer"].(map[string]any); ok && origSniffer["enable"] == true {
		nextSniffer, ok := next["sniffer"].(map[string]any)
		if !ok || nextSniffer["enable"] != true {
			return errors.New("GUARD_SNIFFER_DISABLED")
		}
	}

	return nil
}

func allPinnedToExit(servers []any) bool {
	if len(servers) == 0 {
		return false
	}
	for _, item := range servers {
		s, ok := item.(string)
		if !ok || !strings.HasSuffix(strings.TrimSpace(s), "#CHAIN_DESK_EXIT") {
			return false
		}
	}
	return true
}

func indexByName(raw any) map[string]map[string]any {
	out := make(map[string]map[string]any)
	list, ok := raw.([]any)
	if !ok {
		return out
	}
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			if name, ok := m["name"].(string); ok && name != "" {
				out[name] = m
			}
		}
	}
	return out
}

func sameValue(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	ba, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	var va, vb any
	_ = json.Unmarshal(ba, &va)
	_ = json.Unmarshal(bb, &vb)
	return reflect.DeepEqual(va, vb)
}
