package subscription

import (
	"bytes"
	"encoding/json"
	"strings"
)

// parseXrayJSON parses custom Xray JSON configurations (either {"outbounds": [...]} or an array of configs/outbounds)
// into Unified IR Nodes, skipping built-in direct/block/dns outbounds.
func parseXrayJSON(source []byte) (Result, bool) {
	trimmed := bytes.TrimSpace(source)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return Result{}, false
	}
	var rawOutbounds []map[string]any
	var rootRemark string
	if trimmed[0] == '{' {
		var doc map[string]any
		if json.Unmarshal(trimmed, &doc) != nil {
			return Result{}, false
		}
		rootRemark, _ = doc["remarks"].(string)
		if obs, ok := doc["outbounds"].([]any); ok {
			for _, item := range obs {
				if ob, ok := item.(map[string]any); ok {
					rawOutbounds = append(rawOutbounds, ob)
				}
			}
		} else if _, hasProto := doc["protocol"].(string); hasProto {
			rawOutbounds = append(rawOutbounds, doc)
		}
	} else {
		var arr []any
		if json.Unmarshal(trimmed, &arr) != nil {
			return Result{}, false
		}
		for _, item := range arr {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if obs, hasObs := obj["outbounds"].([]any); hasObs {
				remark, _ := obj["remarks"].(string)
				for _, sub := range obs {
					if ob, ok := sub.(map[string]any); ok {
						if remark != "" && ob["_remark"] == nil {
							ob["_remark"] = remark
						}
						rawOutbounds = append(rawOutbounds, ob)
					}
				}
			} else if _, hasProto := obj["protocol"].(string); hasProto {
				rawOutbounds = append(rawOutbounds, obj)
			}
		}
	}
	if len(rawOutbounds) == 0 {
		return Result{}, false
	}
	result := Result{CapabilityVersion: CapabilityVersion, Format: FormatXrayJSON, Nodes: []Node{}}
	var deferredInsecure []Node
	identities := make(map[string]bool)
	parsedAny := false
	for _, ob := range rawOutbounds {
		proto, _ := ob["protocol"].(string)
		proto = strings.ToLower(strings.TrimSpace(proto))
		switch proto {
		case "", "freedom", "blackhole", "dns", "loopback", "dokodemo-door":
			continue
		}
		fields := outboundToFields(ob, rootRemark)
		if fields == nil {
			continue
		}
		parsedAny = true
		insecureHint := declaredInsecureTLS(fields)
		node := parseNode(fields)
		node.DeclaredInsecureTLS = insecureHint
		if identities[node.ID] {
			result.Duplicates++
		} else {
			identities[node.ID] = true
			if node.Rejection == "" && insecureHint {
				deferredInsecure = append(deferredInsecure, node)
			} else {
				result.Nodes = append(result.Nodes, node)
			}
		}
	}
	result.Nodes = append(result.Nodes, deferredInsecure...)
	if !parsedAny {
		return Result{}, false
	}
	return result, true
}

func outboundToFields(ob map[string]any, fallbackRemark string) map[string]any {
	proto, _ := ob["protocol"].(string)
	proto = strings.ToLower(strings.TrimSpace(proto))
	tag, _ := ob["tag"].(string)
	remark, _ := ob["_remark"].(string)
	name := firstNonEmpty(remark, fallbackRemark, tag, proto)
	settings, _ := ob["settings"].(map[string]any)
	if settings == nil {
		return nil
	}
	fields := map[string]any{"name": name}
	switch proto {
	case "vless":
		fields["type"] = "vless"
		applyXrayVnextOrFlat(fields, settings)
	case "vmess":
		fields["type"] = "vmess"
		applyXrayVnextOrFlat(fields, settings)
	case "shadowsocks":
		fields["type"] = "ss"
		applyXrayServersOrFlat(fields, settings)
	case "trojan":
		fields["type"] = "trojan"
		applyXrayServersOrFlat(fields, settings)
	case "socks":
		fields["type"] = "socks5"
		applyXrayServersOrFlat(fields, settings)
	case "http":
		fields["type"] = "http"
		applyXrayServersOrFlat(fields, settings)
	default:
		return nil
	}
	if stream, ok := ob["streamSettings"].(map[string]any); ok {
		applyXrayStreamSettings(fields, stream)
	}
	return fields
}

func applyXrayVnextOrFlat(fields map[string]any, settings map[string]any) {
	if vnext, ok := settings["vnext"].([]any); ok && len(vnext) > 0 {
		if srv, ok := vnext[0].(map[string]any); ok {
			fields["server"], _ = srv["address"].(string)
			fields["port"] = parseFlexibleInt(srv["port"])
			if users, ok := srv["users"].([]any); ok && len(users) > 0 {
				if u, ok := users[0].(map[string]any); ok {
					fields["uuid"], _ = u["id"].(string)
					if flow, ok := u["flow"].(string); ok && flow != "" {
						fields["flow"] = flow
					}
					if sec, ok := u["security"].(string); ok && sec != "" && fields["type"] == "vmess" {
						fields["cipher"] = sec
					}
				}
			}
			return
		}
	}
	fields["server"], _ = settings["address"].(string)
	fields["port"] = parseFlexibleInt(settings["port"])
	fields["uuid"], _ = settings["id"].(string)
	if flow, ok := settings["flow"].(string); ok && flow != "" {
		fields["flow"] = flow
	}
	if sec, ok := settings["security"].(string); ok && sec != "" && fields["type"] == "vmess" {
		fields["cipher"] = sec
	}
}

func applyXrayServersOrFlat(fields map[string]any, settings map[string]any) {
	src := settings
	if servers, ok := settings["servers"].([]any); ok && len(servers) > 0 {
		if s, ok := servers[0].(map[string]any); ok {
			src = s
		}
	}
	fields["server"], _ = src["address"].(string)
	fields["port"] = parseFlexibleInt(src["port"])
	if pass, ok := src["password"].(string); ok && pass != "" {
		fields["password"] = pass
	}
	if method, ok := src["method"].(string); ok && method != "" {
		fields["cipher"] = method
	}
	if users, ok := src["users"].([]any); ok && len(users) > 0 {
		if u, ok := users[0].(map[string]any); ok {
			if user, ok := u["user"].(string); ok && user != "" {
				fields["username"] = user
			}
			if pass, ok := u["pass"].(string); ok && pass != "" {
				fields["password"] = pass
			}
		}
	}
}

func applyXrayStreamSettings(fields map[string]any, stream map[string]any) {
	netType, _ := stream["network"].(string)
	netType = strings.ToLower(strings.TrimSpace(netType))
	switch netType {
	case "ws":
		fields["network"] = "ws"
		if ws, ok := stream["wsSettings"].(map[string]any); ok {
			wsOpts := make(map[string]any)
			if p, ok := ws["path"].(string); ok && p != "" {
				wsOpts["path"] = p
			}
			if h, ok := ws["host"].(string); ok && h != "" {
				wsOpts["headers"] = map[string]any{"Host": h}
			}
			if len(wsOpts) > 0 {
				fields["ws-opts"] = wsOpts
			}
		}
	case "xhttp", "splithttp":
		fields["network"] = "xhttp"
		if xh, ok := stream["xhttpSettings"].(map[string]any); ok {
			xhOpts := make(map[string]any)
			if p, ok := xh["path"].(string); ok && p != "" {
				xhOpts["path"] = p
			}
			if h, ok := xh["host"].(string); ok && h != "" {
				xhOpts["host"] = h
			}
			if m, ok := xh["mode"].(string); ok && m != "" {
				xhOpts["mode"] = m
			}
			if extra, ok := xh["extra"]; ok && extra != nil {
				if encoded, err := json.Marshal(extra); err == nil {
					attachXrayOpt(fields, "xhttp-extra", string(encoded))
				}
			}
			if len(xhOpts) > 0 {
				fields["xhttp-opts"] = xhOpts
			}
		}
	case "xdrive":
		fields["network"] = "xdrive"
		if xd, ok := stream["xdriveSettings"]; ok && xd != nil {
			if encoded, err := json.Marshal(xd); err == nil {
				attachXrayOpt(fields, "xdrive-extra", string(encoded))
			}
		}
	case "grpc":
		fields["network"] = "grpc"
		if gr, ok := stream["grpcSettings"].(map[string]any); ok {
			if sn, ok := gr["serviceName"].(string); ok && sn != "" {
				fields["grpc-opts"] = map[string]any{"grpc-service-name": sn}
			}
		}
	default:
		fields["network"] = "tcp"
	}

	sec, _ := stream["security"].(string)
	sec = strings.ToLower(strings.TrimSpace(sec))
	switch sec {
	case "tls":
		fields["tls"] = true
		if tlsCfg, ok := stream["tlsSettings"].(map[string]any); ok {
			if sn, ok := tlsCfg["serverName"].(string); ok && sn != "" {
				if fields["type"] == "trojan" {
					fields["sni"] = sn
				} else {
					fields["servername"] = sn
				}
			}
			if fp, ok := tlsCfg["fingerprint"].(string); ok && fp != "" {
				fields["client-fingerprint"] = fp
			}
			if pcs, ok := tlsCfg["pinnedPeerCertSha256"].(string); ok && pcs != "" {
				attachXrayOpt(fields, "pinned-ca256", pcs)
			}
			if ech, ok := tlsCfg["echConfigList"].(string); ok && ech != "" {
				attachXrayOpt(fields, "ech-config-list", ech)
			}
			if parseFlexibleBool(tlsCfg["allowInsecure"]) {
				fields["skip-cert-verify"] = true
			}
		}
	case "reality":
		fields["tls"] = true
		if rlCfg, ok := stream["realitySettings"].(map[string]any); ok {
			ro := make(map[string]any)
			if pk, ok := rlCfg["publicKey"].(string); ok && pk != "" {
				ro["public-key"] = pk
			}
			if sid, ok := rlCfg["shortId"].(string); ok && sid != "" {
				ro["short-id"] = sid
			}
			fields["reality-opts"] = ro
			if sn, ok := rlCfg["serverName"].(string); ok && sn != "" {
				fields["servername"] = sn
			}
			fp, _ := rlCfg["fingerprint"].(string)
			fields["client-fingerprint"] = firstNonEmpty(fp, "chrome")
			if spx, ok := rlCfg["spiderX"].(string); ok && spx != "" {
				attachXrayOpt(fields, "spider-x", spx)
			}
			if pqv, ok := rlCfg["mldsa65Verify"].(string); ok && pqv != "" {
				attachXrayOpt(fields, "mldsa65-verify", pqv)
			}
		}
	}
	if fm, ok := stream["finalmask"]; ok && fm != nil {
		if encoded, err := json.Marshal(fm); err == nil {
			attachXrayOpt(fields, "finalmask", string(encoded))
		}
	}
}
