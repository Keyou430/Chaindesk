package subscription

import (
	"encoding/base64"
	"encoding/json"
	"net"
	"net/url"
	"strconv"
	"strings"
)

var supportedURISchemes = map[string]bool{
	"vless": true, "vmess": true, "ss": true, "ssr": true,
	"trojan": true, "anytls": true, "hysteria2": true, "hy2": true,
	"hysteria": true, "hy": true, "tuic": true, "wireguard": true,
	"wg": true, "masque": true, "socks5": true, "socks": true,
	"https": true, "http": true,
}

func decodeBase64Flexible(input string) ([]byte, bool) {
	cleaned := strings.TrimSpace(input)
	cleaned = strings.ReplaceAll(cleaned, "\r", "")
	cleaned = strings.ReplaceAll(cleaned, "\n", "")
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	if cleaned == "" {
		return nil, false
	}
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		if decoded, err := enc.DecodeString(cleaned); err == nil && len(decoded) > 0 {
			return decoded, true
		}
	}
	return nil, false
}

func looksLikeURIList(text string) bool {
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		scheme, _, hasSep := strings.Cut(line, "://")
		if !hasSep {
			return false
		}
		return supportedURISchemes[strings.ToLower(scheme)]
	}
	return false
}

// ParseURI parses a single proxy share URI (v2rayNG / Clash Verge Rev compatible) into a validated Node.
func ParseURI(rawURI string) (Node, bool) {
	trimmed := strings.TrimSpace(rawURI)
	schemeRaw, _, ok := strings.Cut(trimmed, "://")
	if !ok {
		return Node{}, false
	}
	scheme := strings.ToLower(schemeRaw)
	if !supportedURISchemes[scheme] {
		return Node{}, false
	}
	if scheme == "vmess" {
		if node, ok := parseVMessLegacyURI(trimmed); ok {
			return node, true
		}
	}
	if scheme == "ssr" {
		return parseSSRURI(trimmed)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return Node{}, false
	}
	var fields map[string]any
	switch scheme {
	case "vless":
		fields = fieldsFromVLESSURI(u)
	case "vmess":
		fields = fieldsFromStandardVMessURI(u)
	case "ss":
		fields = fieldsFromShadowsocksURI(trimmed, u)
	case "trojan":
		fields = fieldsFromTrojanURI(u)
	case "anytls":
		fields = fieldsFromAnyTLSURI(u)
	case "hysteria2", "hy2":
		fields = fieldsFromHysteria2URI(u)
	case "hysteria", "hy":
		fields = fieldsFromHysteria1URI(u)
	case "tuic":
		fields = fieldsFromTUICURI(u)
	case "wireguard", "wg":
		fields = fieldsFromWireGuardURI(u)
	case "masque":
		fields = fieldsFromMasqueURI(u)
	case "socks5", "socks":
		fields = fieldsFromSOCKSURI(u)
	case "https", "http":
		fields = fieldsFromHTTPURI(u, scheme == "https")
	default:
		return Node{}, false
	}
	if fields == nil {
		return Node{}, false
	}
	insecureHint := queryHasInsecureTLS(u.Query())
	node := parseNode(fields)
	node.DeclaredInsecureTLS = insecureHint
	return node, true
}

func parseURIList(text string, format Format) (Result, bool) {
	lines := strings.Split(text, "\n")
	if len(lines) > 10000 {
		return Result{}, false
	}
	result := Result{CapabilityVersion: CapabilityVersion, Format: format, Nodes: []Node{}}
	var deferredInsecure []Node
	identities := make(map[string]bool)
	parsedCount := 0
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		if parsedCount >= 5000 {
			break
		}
		schemeRaw, _, ok := strings.Cut(line, "://")
		if !ok || !supportedURISchemes[strings.ToLower(schemeRaw)] {
			return Result{}, false
		}
		node, ok := ParseURI(line)
		if !ok {
			continue
		}
		parsedCount++
		if identities[node.ID] {
			result.Duplicates++
		} else {
			identities[node.ID] = true
			if node.Rejection == "" && node.DeclaredInsecureTLS {
				deferredInsecure = append(deferredInsecure, node)
			} else {
				result.Nodes = append(result.Nodes, node)
			}
		}
	}
	if parsedCount == 0 {
		return Result{}, false
	}
	result.Nodes = append(result.Nodes, deferredInsecure...)
	return result, true
}

func uriRemark(u *url.URL, fallback string) string {
	if u.Fragment != "" {
		if decoded, err := url.QueryUnescape(u.Fragment); err == nil && strings.TrimSpace(decoded) != "" {
			return strings.TrimSpace(decoded)
		}
		return strings.TrimSpace(u.Fragment)
	}
	return fallback
}

func uriHostPort(u *url.URL) (string, int) {
	host := u.Hostname()
	port, _ := strconv.Atoi(u.Port())
	return host, port
}

func splitCSV(raw string) []string {
	var out []string
	for _, item := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func applyCommonStreamQuery(fields map[string]any, q url.Values, defaultTLS bool) {
	netType := strings.ToLower(strings.TrimSpace(firstNonEmpty(q.Get("type"), q.Get("network"), "tcp")))
	switch netType {
	case "splithttp", "xhttp":
		fields["network"] = "xhttp"
		xhttpOpts := make(map[string]any)
		if path := q.Get("path"); path != "" {
			xhttpOpts["path"] = path
		}
		if host := q.Get("host"); host != "" {
			xhttpOpts["host"] = host
		}
		if mode := q.Get("mode"); mode != "" {
			xhttpOpts["mode"] = mode
		}
		if extra := q.Get("extra"); extra != "" {
			var parsedExtra map[string]any
			if json.Unmarshal([]byte(extra), &parsedExtra) == nil && len(parsedExtra) > 0 {
				attachXrayOpt(fields, "xhttp-extra", extra)
				if ds, ok := parsedExtra["downloadSettings"].(map[string]any); ok {
					if mapped := convertXrayDownloadSettings(ds); len(mapped) > 0 {
						xhttpOpts["download-settings"] = mapped
					}
				}
			}
		}
		if len(xhttpOpts) > 0 {
			fields["xhttp-opts"] = xhttpOpts
		}
	case "xdrive":
		fields["network"] = "xdrive"
		if extra := q.Get("extra"); extra != "" {
			attachXrayOpt(fields, "xdrive-extra", extra)
		}
	case "ws", "websocket":
		fields["network"] = "ws"
		wsOpts := make(map[string]any)
		if path := q.Get("path"); path != "" {
			wsOpts["path"] = path
		}
		if host := q.Get("host"); host != "" {
			wsOpts["headers"] = map[string]any{"Host": host}
		}
		if ed, err := strconv.Atoi(q.Get("ed")); err == nil && ed > 0 {
			wsOpts["max-early-data"] = ed
		}
		if len(wsOpts) > 0 {
			fields["ws-opts"] = wsOpts
		}
	case "httpupgrade":
		fields["network"] = "ws"
		wsOpts := map[string]any{"v2ray-http-upgrade": true}
		if path := q.Get("path"); path != "" {
			wsOpts["path"] = path
		}
		if host := q.Get("host"); host != "" {
			wsOpts["headers"] = map[string]any{"Host": host}
		}
		fields["ws-opts"] = wsOpts
		attachXrayOpt(fields, "httpupgrade", true)
	case "grpc":
		fields["network"] = "grpc"
		grpcOpts := make(map[string]any)
		if sn := firstNonEmpty(q.Get("serviceName"), q.Get("path")); sn != "" {
			grpcOpts["grpc-service-name"] = sn
		}
		if len(grpcOpts) > 0 {
			fields["grpc-opts"] = grpcOpts
		}
	case "h2", "http":
		fields["network"] = "h2"
		h2Opts := make(map[string]any)
		if path := q.Get("path"); path != "" {
			h2Opts["path"] = path
		}
		if hosts := splitCSV(q.Get("host")); len(hosts) > 0 {
			h2Opts["host"] = hosts
		}
		if len(h2Opts) > 0 {
			fields["h2-opts"] = h2Opts
		}
	default:
		fields["network"] = "tcp"
	}

	security := strings.ToLower(strings.TrimSpace(q.Get("security")))
	if security == "" && defaultTLS {
		security = "tls"
	}
	switch security {
	case "tls":
		fields["tls"] = true
	case "reality":
		fields["tls"] = true
		reality := make(map[string]any)
		if pbk := firstNonEmpty(q.Get("pbk"), q.Get("publicKey")); pbk != "" {
			reality["public-key"] = pbk
		}
		if sid := firstNonEmpty(q.Get("sid"), q.Get("shortId")); sid != "" {
			reality["short-id"] = sid
		}
		fields["reality-opts"] = reality
		if spx := q.Get("spx"); spx != "" {
			attachXrayOpt(fields, "spider-x", spx)
		}
		if pqv := q.Get("pqv"); pqv != "" {
			attachXrayOpt(fields, "mldsa65-verify", pqv)
		}
	}

	if sni := firstNonEmpty(q.Get("sni"), q.Get("peer")); sni != "" {
		if fields["type"] == "trojan" || fields["type"] == "anytls" || fields["type"] == "hysteria2" || fields["type"] == "tuic" {
			fields["sni"] = sni
		} else {
			fields["servername"] = sni
		}
	}
	if fp := firstNonEmpty(q.Get("fp"), q.Get("client-fingerprint")); fp != "" {
		fields["client-fingerprint"] = fp
	} else if security == "reality" {
		fields["client-fingerprint"] = "chrome"
	}
	if alpn := splitCSV(q.Get("alpn")); len(alpn) > 0 {
		fields["alpn"] = alpn
	}
	if fm := q.Get("fm"); fm != "" {
		attachXrayOpt(fields, "finalmask", fm)
	}
	if pcs := q.Get("pcs"); pcs != "" {
		attachXrayOpt(fields, "pinned-ca256", pcs)
	}
	if vcn := q.Get("vcn"); vcn != "" {
		attachXrayOpt(fields, "verify-peer-cert-by-name", vcn)
	}
	if ech := q.Get("ech"); ech != "" {
		attachXrayOpt(fields, "ech-config-list", ech)
	}
}

func attachXrayOpt(fields map[string]any, key string, value any) {
	xrayOpts, ok := fields["xray-opts"].(map[string]any)
	if !ok {
		xrayOpts = make(map[string]any)
		fields["xray-opts"] = xrayOpts
	}
	xrayOpts[key] = value
}

func convertXrayDownloadSettings(ds map[string]any) map[string]any {
	out := make(map[string]any)
	if addr, ok := ds["address"].(string); ok && addr != "" {
		out["server"] = addr
	}
	if portVal, ok := ds["port"].(float64); ok && portVal >= 1 && portVal <= 65535 {
		out["port"] = int(portVal)
	}
	if sec, ok := ds["security"].(string); ok {
		if sec == "tls" || sec == "reality" {
			out["tls"] = true
		}
	}
	if xhttpCfg, ok := ds["xhttpSettings"].(map[string]any); ok {
		if p, ok := xhttpCfg["path"].(string); ok && p != "" {
			out["path"] = p
		}
		if h, ok := xhttpCfg["host"].(string); ok && h != "" {
			out["host"] = h
		}
	}
	if tlsCfg, ok := ds["tlsSettings"].(map[string]any); ok {
		if sn, ok := tlsCfg["serverName"].(string); ok && sn != "" {
			out["servername"] = sn
		}
		if fp, ok := tlsCfg["fingerprint"].(string); ok && fp != "" {
			out["client-fingerprint"] = fp
		}
	}
	if realityCfg, ok := ds["realitySettings"].(map[string]any); ok {
		ro := make(map[string]any)
		if pk, ok := realityCfg["publicKey"].(string); ok && pk != "" {
			ro["public-key"] = pk
		}
		if sid, ok := realityCfg["shortId"].(string); ok && sid != "" {
			ro["short-id"] = sid
		}
		if len(ro) > 0 {
			out["reality-opts"] = ro
		}
		if sn, ok := realityCfg["serverName"].(string); ok && sn != "" {
			out["servername"] = sn
		}
		if fp, ok := realityCfg["fingerprint"].(string); ok && fp != "" {
			out["client-fingerprint"] = fp
		}
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func fieldsFromVLESSURI(u *url.URL) map[string]any {
	host, port := uriHostPort(u)
	q := u.Query()
	fields := map[string]any{
		"name":   uriRemark(u, host),
		"type":   "vless",
		"server": host,
		"port":   port,
		"uuid":   u.User.Username(),
	}
	if flow := q.Get("flow"); flow != "" {
		fields["flow"] = flow
	}
	if enc := q.Get("encryption"); enc != "" && enc != "none" {
		fields["encryption"] = enc
	}
	applyCommonStreamQuery(fields, q, false)
	return fields
}

func fieldsFromStandardVMessURI(u *url.URL) map[string]any {
	host, port := uriHostPort(u)
	q := u.Query()
	fields := map[string]any{
		"name":    uriRemark(u, host),
		"type":    "vmess",
		"server":  host,
		"port":    port,
		"uuid":    u.User.Username(),
		"cipher":  firstNonEmpty(q.Get("encryption"), "auto"),
		"alterId": 0,
	}
	applyCommonStreamQuery(fields, q, false)
	return fields
}

func parseVMessLegacyURI(raw string) (Node, bool) {
	payload := strings.TrimPrefix(raw, "vmess://")
	payload = strings.TrimPrefix(payload, "VMESS://")
	decoded, ok := decodeBase64Flexible(payload)
	if !ok {
		return Node{}, false
	}
	var v struct {
		PS             string `json:"ps"`
		Add            string `json:"add"`
		Port           any    `json:"port"`
		ID             string `json:"id"`
		Aid            any    `json:"aid"`
		Scy            string `json:"scy"`
		Net            string `json:"net"`
		Type           string `json:"type"`
		Host           string `json:"host"`
		Path           string `json:"path"`
		TLS            string `json:"tls"`
		SNI            string `json:"sni"`
		ALPN           string `json:"alpn"`
		FP             string `json:"fp"`
		AllowInsecure  any    `json:"allowInsecure"`
		SkipCertVerify any    `json:"skip-cert-verify"`
		Insecure       any    `json:"insecure"`
	}
	if json.Unmarshal(decoded, &v) != nil || v.Add == "" {
		return Node{}, false
	}
	port := parseFlexibleInt(v.Port)
	aid := parseFlexibleInt(v.Aid)
	fields := map[string]any{
		"name":    firstNonEmpty(v.PS, v.Add),
		"type":    "vmess",
		"server":  v.Add,
		"port":    port,
		"uuid":    v.ID,
		"cipher":  firstNonEmpty(v.Scy, "auto"),
		"alterId": aid,
	}
	q := url.Values{}
	q.Set("type", firstNonEmpty(v.Net, "tcp"))
	if v.Path != "" {
		q.Set("path", v.Path)
	}
	if v.Host != "" {
		q.Set("host", v.Host)
	}
	if strings.EqualFold(v.TLS, "tls") {
		q.Set("security", "tls")
	}
	if v.SNI != "" {
		q.Set("sni", v.SNI)
	}
	if v.FP != "" {
		q.Set("fp", v.FP)
	}
	if v.ALPN != "" {
		q.Set("alpn", v.ALPN)
	}
	applyCommonStreamQuery(fields, q, false)
	node := parseNode(fields)
	node.DeclaredInsecureTLS = parseFlexibleBool(v.AllowInsecure) || parseFlexibleBool(v.SkipCertVerify) || parseFlexibleBool(v.Insecure)
	return node, true
}

func queryHasInsecureTLS(q url.Values) bool {
	for k, vals := range q {
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "allowinsecure", "insecure", "skip-cert-verify":
			for _, raw := range vals {
				v := strings.TrimSpace(raw)
				if v == "1" || strings.EqualFold(v, "true") {
					return true
				}
			}
		}
	}
	return false
}

func parseFlexibleBool(v any) bool {
	switch val := v.(type) {
	case bool:
		return val
	case float64:
		return val == 1
	case int:
		return val == 1
	case string:
		trimmed := strings.TrimSpace(val)
		return trimmed == "1" || strings.EqualFold(trimmed, "true")
	}
	return false
}

func parseFlexibleInt(v any) int {
	switch val := v.(type) {
	case float64:
		return int(val)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(val))
		return n
	case int:
		return val
	}
	return 0
}

func fieldsFromShadowsocksURI(raw string, u *url.URL) map[string]any {
	// Supports SIP002 ss://BASE64(method:password)@host:port#name and legacy ss://BASE64(method:password@host:port)#name
	if u.Hostname() == "" || u.Port() == "" {
		body := raw[len("ss://"):]
		body, fragment, _ := strings.Cut(body, "#")
		if decoded, ok := decodeBase64Flexible(body); ok {
			if parsed, err := url.Parse("ss://" + string(decoded) + "#" + fragment); err == nil {
				u = parsed
			}
		}
	}
	host, port := uriHostPort(u)
	var method, password string
	if u.User != nil {
		if p, hasPass := u.User.Password(); hasPass {
			method = u.User.Username()
			password = p
		} else if decoded, ok := decodeBase64Flexible(u.User.Username()); ok {
			method, password, _ = strings.Cut(string(decoded), ":")
		}
	}
	return map[string]any{
		"name":     uriRemark(u, host),
		"type":     "ss",
		"server":   host,
		"port":     port,
		"cipher":   method,
		"password": password,
	}
}

func parseSSRURI(raw string) (Node, bool) {
	body := raw[len("ssr://"):]
	decoded, ok := decodeBase64Flexible(body)
	if !ok {
		return Node{}, false
	}
	mainPart, queryPart, _ := strings.Cut(string(decoded), "/?")
	parts := strings.Split(mainPart, ":")
	if len(parts) < 6 {
		return Node{}, false
	}
	port, _ := strconv.Atoi(parts[1])
	passDecoded, _ := decodeBase64Flexible(parts[5])
	q, _ := url.ParseQuery(queryPart)
	remarks, _ := decodeBase64Flexible(q.Get("remarks"))
	obfsParam, _ := decodeBase64Flexible(q.Get("obfsparam"))
	protoParam, _ := decodeBase64Flexible(q.Get("protoparam"))
	fields := map[string]any{
		"name":           firstNonEmpty(string(remarks), parts[0]),
		"type":           "ssr",
		"server":         parts[0],
		"port":           port,
		"protocol":       parts[2],
		"cipher":         parts[3],
		"obfs":           parts[4],
		"password":       string(passDecoded),
		"obfs-param":     string(obfsParam),
		"protocol-param": string(protoParam),
	}
	return parseNode(fields), true
}

func fieldsFromTrojanURI(u *url.URL) map[string]any {
	host, port := uriHostPort(u)
	q := u.Query()
	fields := map[string]any{
		"name":     uriRemark(u, host),
		"type":     "trojan",
		"server":   host,
		"port":     port,
		"password": u.User.Username(),
	}
	applyCommonStreamQuery(fields, q, true)
	return fields
}

func fieldsFromAnyTLSURI(u *url.URL) map[string]any {
	host, port := uriHostPort(u)
	q := u.Query()
	fields := map[string]any{
		"name":     uriRemark(u, host),
		"type":     "anytls",
		"server":   host,
		"port":     port,
		"password": u.User.Username(),
		"tls":      true,
	}
	if sni := firstNonEmpty(q.Get("sni"), q.Get("peer")); sni != "" {
		fields["sni"] = sni
	}
	if fp := q.Get("fp"); fp != "" {
		fields["client-fingerprint"] = fp
	}
	if alpn := splitCSV(q.Get("alpn")); len(alpn) > 0 {
		fields["alpn"] = alpn
	}
	return fields
}

func fieldsFromHysteria2URI(u *url.URL) map[string]any {
	host, port := uriHostPort(u)
	if port == 0 {
		port = 443
	}
	q := u.Query()
	pass := u.User.Username()
	if p, has := u.User.Password(); has && p != "" {
		pass = pass + ":" + p
	}
	fields := map[string]any{
		"name":     uriRemark(u, host),
		"type":     "hysteria2",
		"server":   host,
		"port":     port,
		"password": pass,
	}
	if sni := q.Get("sni"); sni != "" {
		fields["sni"] = sni
	}
	if obfs := q.Get("obfs"); obfs != "" && obfs != "none" {
		fields["obfs"] = obfs
		if op := q.Get("obfs-password"); op != "" {
			fields["obfs-password"] = op
		}
	}
	if ports := firstNonEmpty(q.Get("mport"), q.Get("ports")); ports != "" {
		fields["ports"] = ports
	}
	if hop := q.Get("hop-interval"); hop != "" {
		fields["hop-interval"] = hop
	}
	if up := q.Get("up"); up != "" {
		fields["up"] = up
	}
	if down := q.Get("down"); down != "" {
		fields["down"] = down
	}
	if alpn := splitCSV(q.Get("alpn")); len(alpn) > 0 {
		fields["alpn"] = alpn
	}
	if pcs := q.Get("pinSHA256"); pcs != "" {
		attachXrayOpt(fields, "pinned-ca256", pcs)
	}
	return fields
}

func fieldsFromHysteria1URI(u *url.URL) map[string]any {
	host, port := uriHostPort(u)
	q := u.Query()
	fields := map[string]any{
		"name":     uriRemark(u, host),
		"type":     "hysteria",
		"server":   host,
		"port":     port,
		"auth-str": firstNonEmpty(q.Get("auth"), u.User.Username()),
		"up":       firstNonEmpty(q.Get("upmbps"), q.Get("up"), "50 Mbps"),
		"down":     firstNonEmpty(q.Get("downmbps"), q.Get("down"), "100 Mbps"),
	}
	if sni := firstNonEmpty(q.Get("peer"), q.Get("sni")); sni != "" {
		fields["sni"] = sni
	}
	if obfs := q.Get("obfsParam"); obfs != "" {
		fields["obfs"] = obfs
	}
	if ports := q.Get("mport"); ports != "" {
		fields["ports"] = ports
	}
	return fields
}

func fieldsFromTUICURI(u *url.URL) map[string]any {
	host, port := uriHostPort(u)
	q := u.Query()
	pass, hasPass := u.User.Password()
	fields := map[string]any{
		"name":   uriRemark(u, host),
		"type":   "tuic",
		"server": host,
		"port":   port,
	}
	if hasPass {
		fields["uuid"] = u.User.Username()
		fields["password"] = pass
	} else {
		fields["token"] = u.User.Username()
	}
	if sni := q.Get("sni"); sni != "" {
		fields["sni"] = sni
	}
	if cc := q.Get("congestion_control"); cc != "" {
		fields["congestion-controller"] = cc
	}
	if urm := q.Get("udp_relay_mode"); urm != "" {
		fields["udp-relay-mode"] = urm
	}
	if alpn := splitCSV(q.Get("alpn")); len(alpn) > 0 {
		fields["alpn"] = alpn
	}
	return fields
}

func fieldsFromWireGuardURI(u *url.URL) map[string]any {
	host, port := uriHostPort(u)
	q := u.Query()
	privKey, _ := url.QueryUnescape(u.User.Username())
	if q.Get("privateKey") != "" {
		privKey = q.Get("privateKey")
	}
	ipAddr := "172.16.0.2/32"
	for _, candidate := range splitCSV(q.Get("address")) {
		hostOnly := candidate
		if strings.Contains(hostOnly, "/") {
			hostOnly, _, _ = strings.Cut(hostOnly, "/")
		}
		if parsed := net.ParseIP(hostOnly); parsed != nil && parsed.To4() != nil {
			ipAddr = candidate
			break
		}
	}
	fields := map[string]any{
		"name":        uriRemark(u, host),
		"type":        "wireguard",
		"server":      host,
		"port":        port,
		"ip":          ipAddr,
		"private-key": privKey,
		"public-key":  firstNonEmpty(q.Get("publickey"), q.Get("publicKey")),
	}
	if psk := firstNonEmpty(q.Get("presharedkey"), q.Get("preSharedKey")); psk != "" {
		fields["pre-shared-key"] = psk
	}
	if mtu, err := strconv.Atoi(q.Get("mtu")); err == nil && mtu > 0 {
		fields["mtu"] = mtu
	}
	if reserved := splitCSV(q.Get("reserved")); len(reserved) == 3 {
		var nums []any
		for _, r := range reserved {
			if n, err := strconv.Atoi(r); err == nil {
				nums = append(nums, n)
			}
		}
		if len(nums) == 3 {
			fields["reserved"] = nums
		}
	}
	return fields
}

func fieldsFromMasqueURI(u *url.URL) map[string]any {
	host, port := uriHostPort(u)
	q := u.Query()
	fields := map[string]any{
		"name":        uriRemark(u, host),
		"type":        "masque",
		"server":      host,
		"port":        port,
		"ip":          firstNonEmpty(q.Get("address"), q.Get("ip"), "172.16.0.2"),
		"private-key": firstNonEmpty(q.Get("privateKey"), u.User.Username()),
		"public-key":  firstNonEmpty(q.Get("publicKey"), q.Get("pbk")),
	}
	if netMode := q.Get("network"); netMode != "" {
		fields["network"] = netMode
	}
	if sni := q.Get("sni"); sni != "" {
		fields["sni"] = sni
	}
	if uriVal := q.Get("uri"); uriVal != "" {
		fields["uri"] = uriVal
	}
	return fields
}

func fieldsFromSOCKSURI(u *url.URL) map[string]any {
	host, port := uriHostPort(u)
	q := u.Query()
	fields := map[string]any{
		"name":   uriRemark(u, host),
		"type":   "socks5",
		"server": host,
		"port":   port,
	}
	if u.User != nil && u.User.Username() != "" {
		if pass, hasPass := u.User.Password(); hasPass {
			fields["username"] = u.User.Username()
			fields["password"] = pass
		} else if decoded, ok := decodeBase64Flexible(u.User.Username()); ok {
			user, p, has := strings.Cut(string(decoded), ":")
			if has {
				fields["username"] = user
				fields["password"] = p
			}
		}
	}
	if q.Get("tls") == "1" || q.Get("tls") == "true" || strings.EqualFold(q.Get("security"), "tls") {
		fields["tls"] = true
	}
	if sni := q.Get("sni"); sni != "" {
		fields["sni"] = sni
	}
	return fields
}

func fieldsFromHTTPURI(u *url.URL, tlsEnabled bool) map[string]any {
	host, port := uriHostPort(u)
	q := u.Query()
	fields := map[string]any{
		"name":   uriRemark(u, host),
		"type":   "http",
		"server": host,
		"port":   port,
	}
	if tlsEnabled || q.Get("tls") == "1" || q.Get("tls") == "true" {
		fields["tls"] = true
	}
	if u.User != nil && u.User.Username() != "" {
		fields["username"] = u.User.Username()
		if pass, ok := u.User.Password(); ok {
			fields["password"] = pass
		}
	}
	if sni := q.Get("sni"); sni != "" {
		fields["sni"] = sni
	}
	return fields
}
