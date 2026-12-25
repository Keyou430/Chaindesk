package subscription

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"
)

var (
	htmlNoiseBlockRE = regexp.MustCompile(`(?is)<(style|script|head)\b[^>]*>.*?</(style|script|head)>`)
	htmlTagRE        = regexp.MustCompile(`(?s)<[^>]+>`)
	urlQueryRE       = regexp.MustCompile(`(https?://[^\s"'<>?#]+)\?[^\s"'<>#]+`)
)

func redactErrorURL(msg string) string {
	return urlQueryRE.ReplaceAllString(msg, "$1?***")
}

func extractHTTPErrorSnippet(body []byte) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return ""
	}
	// Check simple JSON {"message":"..."} / {"error":"..."} / {"msg":"..."} first.
	var obj map[string]any
	if json.Unmarshal([]byte(trimmed), &obj) == nil {
		for _, k := range []string{"message", "error", "msg"} {
			if s, ok := obj[k].(string); ok && strings.TrimSpace(s) != "" {
				trimmed = s
				break
			}
		}
	}
	cleaned := htmlNoiseBlockRE.ReplaceAllString(trimmed, " ")
	cleaned = htmlTagRE.ReplaceAllString(cleaned, " ")
	var b strings.Builder
	b.Grow(len(cleaned))
	for _, r := range cleaned {
		if unicode.IsPrint(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	collapsed := strings.Join(strings.Fields(b.String()), " ")
	runes := []rune(collapsed)
	if len(runes) > 160 {
		return string(runes[:160]) + "..."
	}
	return collapsed
}

type Metadata struct {
	UploadBytes         int64  `json:"uploadBytes"`
	DownloadBytes       int64  `json:"downloadBytes"`
	TotalBytes          int64  `json:"totalBytes"`
	RemainingBytes      int64  `json:"remainingBytes"`
	ExpireUnix          int64  `json:"expireUnix,omitempty"`
	UpdateIntervalHours int    `json:"updateIntervalHours,omitempty"`
	Title               string `json:"title,omitempty"`
}

type RemoteImportResult struct {
	Result
	Metadata           Metadata `json:"metadata"`
	FlattenedProviders int      `json:"flattenedProviders"`
}

// ParseMetadataHeaders extracts Subscription-Userinfo, profile-update-interval, and profile-title headers.
func ParseMetadataHeaders(headers map[string]string) Metadata {
	var meta Metadata
	for rawKey, rawVal := range headers {
		switch strings.ToLower(strings.TrimSpace(rawKey)) {
		case "subscription-userinfo":
			for _, part := range strings.Split(rawVal, ";") {
				k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
				if !ok {
					continue
				}
				num, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
				if err != nil || num < 0 {
					continue
				}
				switch strings.ToLower(strings.TrimSpace(k)) {
				case "upload":
					meta.UploadBytes = num
				case "download":
					meta.DownloadBytes = num
				case "total":
					meta.TotalBytes = num
				case "expire":
					meta.ExpireUnix = num
				}
			}
		case "profile-update-interval":
			if hrs, err := strconv.Atoi(strings.TrimSpace(rawVal)); err == nil && hrs > 0 && hrs <= 8760 {
				meta.UpdateIntervalHours = hrs
			}
		case "profile-title":
			val := strings.TrimSpace(rawVal)
			if strings.HasPrefix(strings.ToLower(val), "base64:") {
				if decoded, ok := decodeBase64Flexible(val[7:]); ok {
					val = strings.TrimSpace(string(decoded))
				}
			}
			if len(val) > 128 {
				val = val[:128]
			}
			meta.Title = val
		}
	}
	if meta.TotalBytes > 0 {
		used := meta.UploadBytes + meta.DownloadBytes
		if meta.TotalBytes > used {
			meta.RemainingBytes = meta.TotalBytes - used
		}
	}
	return meta
}

// FlattenProviders parses a Clash YAML subscription and merges pre-fetched or remote proxy-providers
// into validated static Node entries while ensuring zero live provider URLs survive into runtime.
func FlattenProviders(yamlSource []byte, providerPayloads map[string][]byte) (Result, int, error) {
	var root map[string]any
	if err := yaml.Unmarshal(yamlSource, &root); err != nil {
		res, parseErr := Parse(yamlSource)
		return res, 0, parseErr
	}
	rawProviders, _ := root["proxy-providers"].(map[string]any)
	baseRes, baseErr := Parse(yamlSource)
	if baseErr != nil && len(rawProviders) == 0 {
		return Result{}, 0, baseErr
	}
	if baseErr != nil {
		baseRes = Result{CapabilityVersion: CapabilityVersion, Format: FormatClashYAML, Nodes: []Node{}}
	}

	seen := make(map[string]bool, len(baseRes.Nodes))
	for _, n := range baseRes.Nodes {
		seen[n.ID] = true
	}

	flattened := 0
	for name := range rawProviders {
		payload, ok := providerPayloads[name]
		if !ok || len(payload) == 0 {
			continue
		}
		subRes, err := Parse(payload)
		if err != nil {
			continue
		}
		flattened++
		for _, node := range subRes.Nodes {
			if seen[node.ID] {
				baseRes.Duplicates++
			} else {
				seen[node.ID] = true
				baseRes.Nodes = append(baseRes.Nodes, node)
			}
		}
	}
	if len(baseRes.Nodes) == 0 {
		return Result{}, 0, errors.New("SUBSCRIPTION_UNSUPPORTED")
	}
	return baseRes, flattened, nil
}

// FetchRemoteSubscription downloads an HTTPS subscription URL with strict TLS 1.2+, parses headers,
// and optionally flattens up to 5 HTTPS proxy-providers offline during import.
func FetchRemoteSubscription(ctx context.Context, rawURL string, flattenProviders bool) (RemoteImportResult, error) {
	return FetchRemoteSubscriptionWithProxy(ctx, rawURL, flattenProviders, "")
}

// FetchRemoteSubscriptionWithProxy downloads an HTTPS subscription URL directly or through an explicit
// HTTP/SOCKS5 proxy URL (falling back to HTTP_PROXY/HTTPS_PROXY environment variables when proxyURL is empty).
func FetchRemoteSubscriptionWithProxy(ctx context.Context, rawURL string, flattenProviders bool, proxyURL string) (RemoteImportResult, error) {
	return fetchRemoteSubscriptionInternal(ctx, rawURL, flattenProviders, proxyURL, nil)
}

func fetchRemoteSubscriptionInternal(ctx context.Context, rawURL string, flattenProviders bool, proxyURL string, customTLS *tls.Config) (RemoteImportResult, error) {
	parsedURL, err := validateHTTPSURL(rawURL)
	if err != nil {
		return RemoteImportResult{}, err
	}
	proxySelector := http.ProxyFromEnvironment
	if trimmedProxy := strings.TrimSpace(proxyURL); trimmedProxy != "" {
		pURL, pErr := url.Parse(trimmedProxy)
		if pErr != nil || pURL.Host == "" || (pURL.Scheme != "http" && pURL.Scheme != "https" && pURL.Scheme != "socks5" && pURL.Scheme != "socks5h") {
			return RemoteImportResult{}, errors.New("PROXY_URL_INVALID")
		}
		proxySelector = http.ProxyURL(pURL)
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if customTLS != nil {
		tlsCfg = customTLS.Clone()
		tlsCfg.MinVersion = tls.VersionTLS12
	}
	client := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			Proxy:             proxySelector,
			TLSClientConfig:   tlsCfg,
			DisableKeepAlives: true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("DOWNLOAD_REDIRECT_LIMIT")
			}
			if _, err := validateHTTPSURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}

	body, hdrs, err := fetchBounded(ctx, client, parsedURL.String(), 10*1024*1024)
	if err != nil {
		return RemoteImportResult{}, err
	}
	meta := ParseMetadataHeaders(hdrs)

	providerPayloads := make(map[string][]byte)
	if flattenProviders {
		var doc map[string]any
		if yaml.Unmarshal(body, &doc) == nil {
			if providers, ok := doc["proxy-providers"].(map[string]any); ok {
				count := 0
				for name, rawItem := range providers {
					if count >= 5 {
						break
					}
					item, _ := rawItem.(map[string]any)
					provURL, _ := item["url"].(string)
					if _, uErr := validateHTTPSURL(provURL); uErr != nil {
						continue
					}
					if pBytes, _, pErr := fetchBounded(ctx, client, provURL, 2*1024*1024); pErr == nil {
						providerPayloads[name] = pBytes
						count++
					}
				}
			}
		}
	}

	res, flatCount, err := FlattenProviders(body, providerPayloads)
	if err != nil {
		return RemoteImportResult{}, err
	}
	return RemoteImportResult{
		Result:             res,
		Metadata:           meta,
		FlattenedProviders: flatCount,
	}, nil
}

func validateHTTPSURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 8192 {
		return nil, errors.New("DOWNLOAD_URL_INVALID")
	}
	u, err := url.Parse(trimmed)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil {
		return nil, errors.New("DOWNLOAD_URL_INVALID")
	}
	return u, nil
}

func fetchBounded(ctx context.Context, client *http.Client, targetURL string, maxBytes int64) ([]byte, map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, nil, errors.New("DOWNLOAD_URL_INVALID")
	}
	req.Header.Set("User-Agent", "clash.meta/OmniProxy")
	req.Header.Set("Accept", "application/yaml, text/yaml, text/plain, */*")
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("DOWNLOAD_FAILED: %s", redactErrorURL(err.Error()))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		snippet := extractHTTPErrorSnippet(errBody)
		if snippet != "" {
			return nil, nil, fmt.Errorf("DOWNLOAD_HTTP_FAILED: HTTP %d (%s)", resp.StatusCode, snippet)
		}
		return nil, nil, fmt.Errorf("DOWNLOAD_HTTP_FAILED: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, nil, errors.New("DOWNLOAD_FAILED")
	}
	if int64(len(data)) > maxBytes {
		return nil, nil, errors.New("SUBSCRIPTION_TOO_LARGE")
	}
	hdrs := make(map[string]string)
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			hdrs[k] = vals[0]
		}
	}
	return data, hdrs, nil
}
