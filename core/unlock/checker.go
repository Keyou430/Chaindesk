package unlock

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/component/ca"
)

type Status string

const (
	StatusUnlocked       Status = "unlocked"
	StatusRestricted     Status = "restricted"
	StatusRiskyChallenge Status = "risky_challenge" // Reports bot/Turnstile challenge without attempting to bypass
	StatusFailed         Status = "failed"
)

type ServiceResult struct {
	Service   string `json:"service"`
	Category  string `json:"category"` // "ai" or "media"
	Status    Status `json:"status"`
	Region    string `json:"region,omitempty"`
	LatencyMs int64  `json:"latencyMs"`
	Detail    string `json:"detail,omitempty"`
}

type ProbeTarget struct {
	Service  string
	Category string
	URL      string
	Evaluate func(statusCode int, headers http.Header, body string) (Status, string)
}

// DefaultTargets defines standard AI & streaming unlock probes inspired by clash-verge-media-unlock.
// Strictly observes HTTP status/headers/body; never solves or bypasses anti-bot challenges.
func DefaultTargets() []ProbeTarget {
	return []ProbeTarget{
		{
			Service:  "OpenAI / ChatGPT",
			Category: "ai",
			URL:      "https://chatgpt.com/cdn-cgi/trace",
			Evaluate: evaluateCloudflareTraceForAI,
		},
		{
			Service:  "Anthropic Claude",
			Category: "ai",
			URL:      "https://claude.ai/cdn-cgi/trace",
			Evaluate: evaluateCloudflareTraceForAI,
		},
		{
			Service:  "Google Gemini",
			Category: "ai",
			URL:      "https://gemini.google.com/app",
			Evaluate: func(code int, headers http.Header, body string) (Status, string) {
				if isBotChallenge(code, headers, body) {
					return StatusRiskyChallenge, ""
				}
				lower := strings.ToLower(body)
				if strings.Contains(lower, "isn't currently supported in your country") || code == http.StatusForbidden {
					return StatusRestricted, ""
				}
				if code >= 200 && code < 400 {
					return StatusUnlocked, ""
				}
				return StatusFailed, ""
			},
		},
		{
			Service:  "Netflix",
			Category: "media",
			URL:      "https://www.netflix.com/title/81280792",
			Evaluate: func(code int, headers http.Header, body string) (Status, string) {
				if isBotChallenge(code, headers, body) {
					return StatusRiskyChallenge, ""
				}
				loc := headers.Get("Location")
				if code == http.StatusNotFound || code == http.StatusForbidden {
					return StatusRestricted, ""
				}
				if code >= 200 && code < 400 {
					region := extractNetflixRegion(loc)
					return StatusUnlocked, region
				}
				return StatusFailed, ""
			},
		},
		{
			Service:  "YouTube Premium",
			Category: "media",
			URL:      "https://www.youtube.com/premium",
			Evaluate: func(code int, headers http.Header, body string) (Status, string) {
				if isBotChallenge(code, headers, body) {
					return StatusRiskyChallenge, ""
				}
				if strings.Contains(body, "YouTube Premium is not available in your country") {
					return StatusRestricted, ""
				}
				if code >= 200 && code < 400 {
					return StatusUnlocked, ""
				}
				return StatusFailed, ""
			},
		},
		{
			Service:  "Disney+",
			Category: "media",
			URL:      "https://www.disneyplus.com/",
			Evaluate: func(code int, headers http.Header, body string) (Status, string) {
				if isBotChallenge(code, headers, body) {
					return StatusRiskyChallenge, ""
				}
				loc := strings.ToLower(headers.Get("Location"))
				if strings.Contains(loc, "unavailable") || code == http.StatusForbidden {
					return StatusRestricted, ""
				}
				if code >= 200 && code < 400 {
					return StatusUnlocked, ""
				}
				return StatusFailed, ""
			},
		},
	}
}

type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// CheckAll runs unlock checks concurrently over an explicitly bound proxy DialFunc
// (never falling back to host environment proxies).
func CheckAll(ctx context.Context, dial DialFunc, targets []ProbeTarget, customRootPool *x509.CertPool) []ServiceResult {
	if len(targets) == 0 {
		targets = DefaultTargets()
	}
	roots := customRootPool
	if roots == nil {
		roots = ca.GetCertPool()
	}
	transport := &http.Transport{
		DialContext:           dial,
		Proxy:                 nil, // Explicitly disable environment proxy fallback
		TLSHandshakeTimeout:   6 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    roots,
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	results := make([]ServiceResult, len(targets))
	var wg sync.WaitGroup
	for idx, target := range targets {
		wg.Add(1)
		go func(i int, t ProbeTarget) {
			defer wg.Done()
			results[i] = probeOne(ctx, client, t)
		}(idx, target)
	}
	wg.Wait()
	return results
}

func probeOne(ctx context.Context, client *http.Client, target ProbeTarget) ServiceResult {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
	if err != nil {
		return ServiceResult{Service: target.Service, Category: target.Category, Status: StatusFailed, Detail: "REQUEST_INVALID"}
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")

	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return ServiceResult{
			Service:   target.Service,
			Category:  target.Category,
			Status:    StatusFailed,
			LatencyMs: latency,
			Detail:    "NETWORK_ERROR",
		}
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	status, region := target.Evaluate(resp.StatusCode, resp.Header, string(bodyBytes))
	return ServiceResult{
		Service:   target.Service,
		Category:  target.Category,
		Status:    status,
		Region:    region,
		LatencyMs: latency,
	}
}

func isBotChallenge(code int, headers http.Header, body string) bool {
	if strings.EqualFold(headers.Get("cf-mitigated"), "challenge") {
		return true
	}
	lower := strings.ToLower(body)
	if (code == http.StatusForbidden || code == http.StatusTooManyRequests || code == 503) &&
		(strings.Contains(lower, "cf-turnstile") || strings.Contains(lower, "challenge-platform") || strings.Contains(lower, "just a moment")) {
		return true
	}
	return false
}

var blockedAIRegions = map[string]bool{
	"CN": true, "HK": true, "MO": true, "RU": true, "BY": true, "IR": true, "KP": true, "SY": true, "CU": true,
}

func evaluateCloudflareTraceForAI(code int, headers http.Header, body string) (Status, string) {
	if isBotChallenge(code, headers, body) {
		return StatusRiskyChallenge, ""
	}
	if code != http.StatusOK {
		return StatusFailed, ""
	}
	var loc string
	for _, line := range strings.Split(body, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && k == "loc" {
			loc = strings.ToUpper(strings.TrimSpace(v))
			break
		}
	}
	if loc == "" {
		return StatusFailed, ""
	}
	if blockedAIRegions[loc] {
		return StatusRestricted, loc
	}
	return StatusUnlocked, loc
}

func extractNetflixRegion(location string) string {
	trimmed := strings.TrimPrefix(location, "https://www.netflix.com/")
	parts := strings.Split(trimmed, "/")
	if len(parts) >= 2 && len(parts[0]) >= 2 && len(parts[0]) <= 6 && parts[0] != "title" {
		return strings.ToUpper(parts[0])
	}
	return ""
}
