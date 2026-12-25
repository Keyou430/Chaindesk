package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/component/ca"
	C "github.com/metacubex/mihomo/constant"
	"github.com/omniproxy/core/subscription"
)

type NodeDelayResult struct {
	NodeID    string `json:"nodeId"`
	Name      string `json:"name"`
	DelayMs   int64  `json:"delayMs"`
	Healthy   bool   `json:"healthy"`
	ErrorCode string `json:"errorCode,omitempty"`
}

var pingDialerRefs int

// EnableStandaloneCLIDialer enables direct outbound socket dialing for standalone Desktop CLI invocations
// where no Android VpnService TUN descriptor exists.
func EnableStandaloneCLIDialer() {
	_ = socketProtector.Enable(func(int) bool { return true })
}

// AcquireStandalonePingDialer temporarily enables outbound socket dialing when
// BatchMeasureDelay runs outside an active VpnService session (such as in the Android UI process),
// and safely restores the default blocked state once all concurrent ping calls release.
func AcquireStandalonePingDialer() func() {
	coreMutex.Lock()
	defer coreMutex.Unlock()
	if session.id != 0 {
		return func() {}
	}
	socketProtector.mu.RLock()
	alreadyProtected := socketProtector.protect != nil
	socketProtector.mu.RUnlock()
	if alreadyProtected && pingDialerRefs == 0 {
		return func() {}
	}
	if pingDialerRefs == 0 {
		_ = socketProtector.Enable(func(int) bool { return true })
	}
	pingDialerRefs++
	var once sync.Once
	return func() {
		once.Do(func() {
			coreMutex.Lock()
			defer coreMutex.Unlock()
			if pingDialerRefs > 0 {
				pingDialerRefs--
			}
			if pingDialerRefs == 0 && session.id == 0 {
				socketProtector.Block()
			}
		})
	}
}

// ComputeBatchPingBudget scales batch timeout across concurrency batches while bounding total wait time.
func ComputeBatchPingBudget(nodeCount, concurrency int, perNodeTimeout time.Duration) time.Duration {
	if concurrency <= 0 || concurrency > 16 {
		concurrency = 10
	}
	if perNodeTimeout <= 0 || perNodeTimeout > 15*time.Second {
		perNodeTimeout = 4 * time.Second
	}
	if nodeCount <= 0 {
		return 25 * time.Second
	}
	batches := (nodeCount + concurrency - 1) / concurrency
	budget := time.Duration(batches)*perNodeTimeout + 5*time.Second
	if budget < 25*time.Second {
		return 25 * time.Second
	}
	if budget > 90*time.Second {
		return 90 * time.Second
	}
	return budget
}

type BatchPingOptions struct {
	ResolvedHosts    map[string]string
	TargetURL        string
	Concurrency      int
	Timeout          time.Duration
	AllowInsecureTLS bool
}

// BatchMeasureDelay performs inbound-less concurrent real-connection HTTPS 204 latency checks
// directly over each node's Mihomo ProxyAdapter (matching v2rayNG Real-Ping without opening local ports).
func BatchMeasureDelay(ctx context.Context, nodes []subscription.Node, rawTargetURL string, concurrency int, timeout time.Duration) []NodeDelayResult {
	return BatchMeasureDelayWithResolvedHosts(ctx, nodes, nil, rawTargetURL, concurrency, timeout)
}

// BatchMeasureDelayWithResolvedHosts performs BatchMeasureDelay with pre-resolved server IPs
// so platforms without /etc/resolv.conf (Android UI process) preserve TLS SNI/Host and avoid local DNS failures.
func BatchMeasureDelayWithResolvedHosts(ctx context.Context, nodes []subscription.Node, resolvedHosts map[string]string, rawTargetURL string, concurrency int, timeout time.Duration) []NodeDelayResult {
	return BatchMeasureDelayWithOptions(ctx, nodes, BatchPingOptions{
		ResolvedHosts:    resolvedHosts,
		TargetURL:        rawTargetURL,
		Concurrency:      concurrency,
		Timeout:          timeout,
		AllowInsecureTLS: false,
	})
}

// BatchMeasureDelayWithOptions performs inbound-less concurrent delay measurements with explicit TLS/DNS options.
func BatchMeasureDelayWithOptions(ctx context.Context, nodes []subscription.Node, batchOpts BatchPingOptions) []NodeDelayResult {
	targetURL := strings.TrimSpace(batchOpts.TargetURL)
	if targetURL == "" {
		targetURL = "https://cp.cloudflare.com/generate_204"
	}
	parsedTarget, err := url.Parse(targetURL)
	if err != nil || (parsedTarget.Scheme != "https" && parsedTarget.Scheme != "http") || parsedTarget.Host == "" {
		out := make([]NodeDelayResult, len(nodes))
		for i, n := range nodes {
			out[i] = NodeDelayResult{NodeID: n.ID, Name: n.Name, DelayMs: -1, ErrorCode: "PING_URL_INVALID"}
		}
		return out
	}
	concurrency := batchOpts.Concurrency
	if concurrency <= 0 || concurrency > 16 {
		concurrency = 10
	}
	timeout := batchOpts.Timeout
	if timeout <= 0 || timeout > 15*time.Second {
		timeout = 4 * time.Second
	}

	results := make([]NodeDelayResult, len(nodes))
	jobs := make(chan int, len(nodes))
	for i := range nodes {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	workers := concurrency
	if len(nodes) < workers {
		workers = len(nodes)
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				results[idx] = measureSingleNodeDelay(ctx, nodes[idx], batchOpts.ResolvedHosts, targetURL, timeout, batchOpts.AllowInsecureTLS)
			}
		}()
	}
	wg.Wait()
	return results
}

func lookupResolvedPingIP(server string, resolvedHosts map[string]string) string {
	if len(resolvedHosts) == 0 || server == "" {
		return ""
	}
	candidates := []string{resolvedHosts[server]}
	if normalized, err := subscription.NormalizeHost(server); err == nil {
		candidates = append(candidates, resolvedHosts[normalized])
	}
	for _, raw := range candidates {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if addr, err := netip.ParseAddr(trimmed); err == nil && !addr.IsUnspecified() && !addr.IsMulticast() {
			return addr.String()
		}
	}
	return ""
}

func resolveAndroidFallbackDNS(ctx context.Context, host string) string {
	servers := []string{"223.5.5.5:53", "119.29.29.29:53", "8.8.8.8:53"}
	for _, dnsServer := range servers {
		dnsCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		r := &net.Resolver{
			PreferGo: true,
			Dial: func(dCtx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(dCtx, network, dnsServer)
			},
		}
		ips, err := r.LookupIP(dnsCtx, "ip4", host)
		if err != nil || len(ips) == 0 {
			ips, err = r.LookupIP(dnsCtx, "ip", host)
		}
		cancel()
		if err == nil {
			for _, ip := range ips {
				if addr, ok := netip.AddrFromSlice(ip); ok && !addr.IsUnspecified() && !addr.IsMulticast() {
					return addr.Unmap().String()
				}
			}
		}
	}
	return ""
}

func classifyPingError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrSocketProtectionUnavailable) || errors.Is(err, ErrSocketProtectionFailed) {
		return "PING_SOCKET_BLOCKED"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "PING_TIMEOUT"
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "no such host") || strings.Contains(msg, "dns") || strings.Contains(msg, "lookup ") {
		return "PING_DNS_FAILED"
	}
	if strings.Contains(msg, "tls") || strings.Contains(msg, "x509") || strings.Contains(msg, "certificate") {
		return "PING_TLS_FAILED"
	}
	return "PING_TIMEOUT_OR_FAILED"
}

func isUDPOnlyTransport(protocol string) bool {
	switch strings.ToLower(protocol) {
	case "hysteria2", "hysteria", "tuic", "wireguard", "masque":
		return true
	default:
		return false
	}
}

func measureSingleNodeDelay(parentCtx context.Context, node subscription.Node, resolvedHosts map[string]string, targetURL string, timeout time.Duration, allowInsecureTLS bool) NodeDelayResult {
	validated, err := subscription.Validate(node)
	if err != nil || validated.Rejection != "" {
		code := validated.Rejection
		if code == "" && err != nil {
			code = err.Error()
		}
		return NodeDelayResult{NodeID: node.ID, Name: node.Name, DelayMs: -1, ErrorCode: code}
	}
	opts := make(map[string]any, len(validated.Options)+3)
	for k, v := range validated.Options {
		if k != "xray-opts" {
			opts[k] = v
		}
	}
	if validated.Server != "" {
		if _, ipErr := netip.ParseAddr(validated.Server); ipErr != nil {
			resolvedIP := lookupResolvedPingIP(validated.Server, resolvedHosts)
			if resolvedIP == "" && runtime.GOOS == "android" {
				resolvedIP = resolveAndroidFallbackDNS(parentCtx, validated.Server)
			}
			if resolvedIP != "" {
				preserveTLSIdentityBeforeIPRewrite(opts, validated.Protocol, validated.Server)
				opts["server"] = resolvedIP
			}
		}
	}
	opts["name"] = "PING_" + validated.ID
	if !isUDPOnlyTransport(validated.Protocol) {
		opts["udp"] = false
	}
	if allowInsecureTLS && validated.DeclaredInsecureTLS {
		opts["skip-cert-verify"] = true
	}

	proxyAdapter, err := adapter.ParseProxy(opts)
	if err != nil {
		return NodeDelayResult{NodeID: node.ID, Name: node.Name, DelayMs: -1, ErrorCode: "ADAPTER_UNSUPPORTED"}
	}
	defer proxyAdapter.Close()

	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	transport := &http.Transport{
		TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: ca.GetCertPool()},
		DisableKeepAlives: true,
		DialContext: func(dialCtx context.Context, _, address string) (net.Conn, error) {
			host, portStr, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			portNum, err := strconv.ParseUint(portStr, 10, 16)
			if err != nil {
				return nil, err
			}
			meta := &C.Metadata{NetWork: C.TCP, Type: C.INNER, Host: host, DstPort: uint16(portNum)}
			if ip, ipErr := netip.ParseAddr(host); ipErr == nil {
				meta.DstIP, meta.Host = ip, ""
			}
			return proxyAdapter.DialContext(dialCtx, meta)
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return NodeDelayResult{NodeID: node.ID, Name: node.Name, DelayMs: -1, ErrorCode: "PING_REQUEST_INVALID"}
	}
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return NodeDelayResult{NodeID: node.ID, Name: node.Name, DelayMs: -1, ErrorCode: classifyPingError(err)}
	}
	_ = resp.Body.Close()
	elapsed := time.Since(started).Milliseconds()
	if elapsed == 0 {
		elapsed = 1
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		return NodeDelayResult{NodeID: node.ID, Name: node.Name, DelayMs: elapsed, Healthy: true}
	}
	return NodeDelayResult{NodeID: node.ID, Name: node.Name, DelayMs: elapsed, ErrorCode: "PING_HTTP_STATUS"}
}
