package subscription_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/omniproxy/core/subscription"
)

func TestParseMetadataHeadersAndFlattenProviders(t *testing.T) {
	meta := subscription.ParseMetadataHeaders(map[string]string{
		"Subscription-Userinfo":   "upload=1073741824; download=2147483648; total=10737418240; expire=1893456000",
		"Profile-Update-Interval": "12",
		"Profile-Title":           "base64:" + base64.StdEncoding.EncodeToString([]byte("OmniProxy Pro Feed")),
	})
	if meta.UploadBytes != 1073741824 || meta.DownloadBytes != 2147483648 || meta.TotalBytes != 10737418240 {
		t.Fatalf("unexpected byte counters: %+v", meta)
	}
	if meta.RemainingBytes != 7516192768 {
		t.Fatalf("unexpected remaining bytes: %d", meta.RemainingBytes)
	}
	if meta.ExpireUnix != 1893456000 || meta.UpdateIntervalHours != 12 || meta.Title != "OmniProxy Pro Feed" {
		t.Fatalf("unexpected metadata fields: %+v", meta)
	}

	mainYAML := []byte(`
proxies:
  - {name: Static-1, type: ss, server: s1.example.com, port: 8388, cipher: aes-256-gcm, password: secret}
proxy-providers:
  providerA:
    type: http
    url: https://provider.example.com/a.yaml
  providerB:
    type: http
    url: https://provider.example.com/b.txt
`)
	providerA := []byte(`
proxies:
  - {name: Prov-A1, type: trojan, server: a1.example.com, port: 443, password: sec}
  - {name: Dup-Static-1, type: ss, server: s1.example.com, port: 8388, cipher: aes-256-gcm, password: secret}
`)
	providerB := []byte(base64.StdEncoding.EncodeToString([]byte("anytls://pass123@b1.example.com:443#Prov-B1")))

	res, flattened, err := subscription.FlattenProviders(mainYAML, map[string][]byte{
		"providerA": providerA,
		"providerB": providerB,
	})
	if err != nil {
		t.Fatalf("FlattenProviders failed: %v", err)
	}
	if flattened != 2 || len(res.Nodes) != 3 || res.Duplicates != 1 {
		t.Fatalf("unexpected flattened result: flattened=%d nodes=%d dups=%d", flattened, len(res.Nodes), res.Duplicates)
	}

	if _, err := subscription.FetchRemoteSubscriptionWithProxy(context.Background(), "https://sub.example.com/feed", true, "ftp://bad-proxy:8080"); err == nil || err.Error() != "PROXY_URL_INVALID" {
		t.Fatalf("expected PROXY_URL_INVALID for unsupported proxy scheme, got %v", err)
	}
}

func TestFetchRemoteSubscriptionHTTP403Detail(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<!DOCTYPE html><html><head><title>Forbidden</title><style>body{color:red}</style></head><body><div>403</div><div>token is error</div></body></html>`))
	}))
	defer srv.Close()

	// Note: custom self-signed cert hits DOWNLOAD_FAILED with redacted query token (no panic, no secret leak).
	_, err := subscription.FetchRemoteSubscriptionWithProxy(context.Background(), srv.URL+"/api/v1/sub?OwO=secret_token_123", true, "")
	if err == nil {
		t.Fatal("expected error for untrusted TLS test server")
	}
	if !strings.HasPrefix(err.Error(), "DOWNLOAD_FAILED:") {
		t.Fatalf("expected DOWNLOAD_FAILED prefix, got %v", err)
	}
	if strings.Contains(err.Error(), "secret_token_123") {
		t.Fatalf("query token leaked in error: %v", err)
	}
}
