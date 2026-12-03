package subscription

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ExportURI exports a validated Node into a standard v2rayNG / Clash share URI for clipboard or QR sharing.
func ExportURI(node Node) (string, error) {
	if node.Server == "" || node.Port <= 0 {
		return "", errors.New("EXPORT_ENDPOINT_INVALID")
	}
	hostPort := net.JoinHostPort(node.Server, strconv.Itoa(node.Port))
	remark := url.PathEscape(node.Name)
	strOpt := func(key string) string {
		val, _ := node.Options[key].(string)
		return val
	}
	switch node.Protocol {
	case "vless":
		q := url.Values{}
		exportStreamQuery(node, q)
		if flow := strOpt("flow"); flow != "" {
			q.Set("flow", flow)
		}
		q.Set("encryption", "none")
		return fmt.Sprintf("vless://%s@%s?%s#%s", url.PathEscape(strOpt("uuid")), hostPort, q.Encode(), remark), nil
	case "vmess":
		q := url.Values{}
		exportStreamQuery(node, q)
		if cipher := strOpt("cipher"); cipher != "" {
			q.Set("encryption", cipher)
		}
		return fmt.Sprintf("vmess://%s@%s?%s#%s", url.PathEscape(strOpt("uuid")), hostPort, q.Encode(), remark), nil
	case "ss":
		cred := base64.RawURLEncoding.EncodeToString([]byte(strOpt("cipher") + ":" + strOpt("password")))
		return fmt.Sprintf("ss://%s@%s#%s", cred, hostPort, remark), nil
	case "trojan":
		q := url.Values{}
		exportStreamQuery(node, q)
		return fmt.Sprintf("trojan://%s@%s?%s#%s", url.PathEscape(strOpt("password")), hostPort, q.Encode(), remark), nil
	case "anytls":
		q := url.Values{}
		if sni := strOpt("sni"); sni != "" {
			q.Set("sni", sni)
		}
		if fp := strOpt("client-fingerprint"); fp != "" {
			q.Set("fp", fp)
		}
		return fmt.Sprintf("anytls://%s@%s?%s#%s", url.PathEscape(strOpt("password")), hostPort, q.Encode(), remark), nil
	case "hysteria2":
		q := url.Values{}
		if sni := strOpt("sni"); sni != "" {
			q.Set("sni", sni)
		}
		if obfs := strOpt("obfs"); obfs != "" {
			q.Set("obfs", obfs)
			if op := strOpt("obfs-password"); op != "" {
				q.Set("obfs-password", op)
			}
		}
		if ports := strOpt("ports"); ports != "" {
			q.Set("mport", ports)
		}
		return fmt.Sprintf("hysteria2://%s@%s?%s#%s", url.PathEscape(strOpt("password")), hostPort, q.Encode(), remark), nil
	case "tuic":
		q := url.Values{}
		if sni := strOpt("sni"); sni != "" {
			q.Set("sni", sni)
		}
		if cc := strOpt("congestion-controller"); cc != "" {
			q.Set("congestion_control", cc)
		}
		userPart := url.PathEscape(strOpt("token"))
		if strOpt("uuid") != "" {
			userPart = url.PathEscape(strOpt("uuid")) + ":" + url.PathEscape(strOpt("password"))
		}
		return fmt.Sprintf("tuic://%s@%s?%s#%s", userPart, hostPort, q.Encode(), remark), nil
	case "wireguard":
		q := url.Values{}
		if pk := strOpt("public-key"); pk != "" {
			q.Set("publickey", pk)
		}
		if ip := strOpt("ip"); ip != "" {
			q.Set("address", ip)
		}
		return fmt.Sprintf("wireguard://%s@%s?%s#%s", url.QueryEscape(strOpt("private-key")), hostPort, q.Encode(), remark), nil
	case "masque":
		q := url.Values{}
		if pk := strOpt("public-key"); pk != "" {
			q.Set("publicKey", pk)
		}
		if ip := strOpt("ip"); ip != "" {
			q.Set("ip", ip)
		}
		if sni := strOpt("sni"); sni != "" {
			q.Set("sni", sni)
		}
		return fmt.Sprintf("masque://%s@%s?%s#%s", url.QueryEscape(strOpt("private-key")), hostPort, q.Encode(), remark), nil
	case "socks5":
		q := url.Values{}
		if node.Options["tls"] == true {
			q.Set("tls", "true")
		}
		if sni := strOpt("sni"); sni != "" {
			q.Set("sni", sni)
		}
		auth := ""
		if u := strOpt("username"); u != "" {
			auth = url.PathEscape(u) + ":" + url.PathEscape(strOpt("password")) + "@"
		}
		raw := fmt.Sprintf("socks5://%s%s", auth, hostPort)
		if len(q) > 0 {
			raw += "?" + q.Encode()
		}
		return raw + "#" + remark, nil
	case "http":
		scheme := "http"
		if node.Options["tls"] == true {
			scheme = "https"
		}
		auth := ""
		if u := strOpt("username"); u != "" {
			auth = url.PathEscape(u) + ":" + url.PathEscape(strOpt("password")) + "@"
		}
		return fmt.Sprintf("%s://%s%s#%s", scheme, auth, hostPort, remark), nil
	default:
		return "", errors.New("EXPORT_PROTOCOL_UNSUPPORTED")
	}
}

func exportStreamQuery(node Node, q url.Values) {
	network, _ := node.Options["network"].(string)
	if network == "" {
		network = "tcp"
	}
	q.Set("type", network)
	switch network {
	case "ws":
		if ws, ok := node.Options["ws-opts"].(map[string]any); ok {
			if ws["v2ray-http-upgrade"] == true {
				q.Set("type", "httpupgrade")
			}
			if p, ok := ws["path"].(string); ok && p != "" {
				q.Set("path", p)
			}
			if h, ok := ws["headers"].(map[string]any); ok {
				if host, ok := h["Host"].(string); ok && host != "" {
					q.Set("host", host)
				}
			}
		}
	case "xhttp":
		if xh, ok := node.Options["xhttp-opts"].(map[string]any); ok {
			if p, ok := xh["path"].(string); ok && p != "" {
				q.Set("path", p)
			}
			if h, ok := xh["host"].(string); ok && h != "" {
				q.Set("host", h)
			}
			if m, ok := xh["mode"].(string); ok && m != "" {
				q.Set("mode", m)
			}
		}
	case "grpc":
		if gr, ok := node.Options["grpc-opts"].(map[string]any); ok {
			if sn, ok := gr["grpc-service-name"].(string); ok && sn != "" {
				q.Set("serviceName", sn)
			}
		}
	case "h2":
		if h2, ok := node.Options["h2-opts"].(map[string]any); ok {
			if p, ok := h2["path"].(string); ok && p != "" {
				q.Set("path", p)
			}
		}
	}
	if reality, ok := node.Options["reality-opts"].(map[string]any); ok {
		q.Set("security", "reality")
		if pbk, ok := reality["public-key"].(string); ok && pbk != "" {
			q.Set("pbk", pbk)
		}
		if sid, ok := reality["short-id"].(string); ok && sid != "" {
			q.Set("sid", sid)
		}
	} else if node.Options["tls"] == true {
		q.Set("security", "tls")
	}
	if sni, ok := node.Options["servername"].(string); ok && sni != "" {
		q.Set("sni", sni)
	} else if sni, ok := node.Options["sni"].(string); ok && sni != "" {
		q.Set("sni", sni)
	}
	if fp, ok := node.Options["client-fingerprint"].(string); ok && fp != "" {
		q.Set("fp", fp)
	}
	if alpnList := extractStrings(node.Options["alpn"]); len(alpnList) > 0 {
		q.Set("alpn", strings.Join(alpnList, ","))
	}
	if xrayOpts, ok := node.Options["xray-opts"].(map[string]any); ok {
		if extra, ok := xrayOpts["xhttp-extra"].(string); ok && extra != "" {
			q.Set("extra", extra)
		} else if extra, ok := xrayOpts["xdrive-extra"].(string); ok && extra != "" {
			q.Set("extra", extra)
		}
		if fm, ok := xrayOpts["finalmask"].(string); ok && fm != "" {
			q.Set("fm", fm)
		}
		if pcs, ok := xrayOpts["pinned-ca256"].(string); ok && pcs != "" {
			q.Set("pcs", pcs)
		}
		if ech, ok := xrayOpts["ech-config-list"].(string); ok && ech != "" {
			q.Set("ech", ech)
		}
		if pqv, ok := xrayOpts["mldsa65-verify"].(string); ok && pqv != "" {
			q.Set("pqv", pqv)
		}
		if spx, ok := xrayOpts["spider-x"].(string); ok && spx != "" {
			q.Set("spx", spx)
		}
	}
	_ = json.Marshal
}

// ExportSubscriptionBase64 encodes all exportable nodes as a standard Base64 URI feed.
func ExportSubscriptionBase64(nodes []Node) string {
	var lines []string
	for _, n := range nodes {
		if uri, err := ExportURI(n); err == nil {
			lines = append(lines, uri)
		}
	}
	return base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n")))
}

func extractStrings(val any) []string {
	switch list := val.(type) {
	case []string:
		return list
	case []any:
		var out []string
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
