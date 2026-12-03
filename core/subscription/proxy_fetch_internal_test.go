package subscription

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestFetchRemoteSubscriptionThroughHTTPConnectProxy(t *testing.T) {
	// 1. Upstream HTTPS subscription + provider server (TLS 1.2+)
	var providerServer *httptest.Server
	providerServer = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("proxies:\n  - {name: Tunnel-Prov-HK, type: trojan, server: hk.example.com, port: 443, password: p1}\n"))
	}))
	defer providerServer.Close()

	subServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=1024; download=2048; total=1048576; expire=1999999999")
		w.Header().Set("Profile-Update-Interval", "6")
		w.WriteHeader(http.StatusOK)
		body := "proxies:\n  - {name: Tunnel-Main-JP, type: anytls, server: jp.example.com, port: 443, password: p2}\n" +
			"proxy-providers:\n  ext:\n    type: http\n    url: " + providerServer.URL + "/prov.yaml\n"
		_, _ = w.Write([]byte(body))
	}))
	defer subServer.Close()

	// Trust both ephemeral httptest TLS server certificates in the test client pool
	pool := subServer.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs.Clone()
	pool.AddCert(providerServer.Certificate())
	tlsCfg := subServer.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tlsCfg.RootCAs = pool

	// 2. Local HTTP CONNECT Proxy (simulating Clash/Mihomo 127.0.0.1:7897)
	var connectHits atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "expected CONNECT", http.StatusMethodNotAllowed)
			return
		}
		connectHits.Add(1)
		upstreamConn, err := net.Dial("tcp", r.Host)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			upstreamConn.Close()
			http.Error(w, "hijack unsupported", http.StatusInternalServerError)
			return
		}
		clientConn, _, err := hijacker.Hijack()
		if err != nil {
			upstreamConn.Close()
			return
		}
		_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
		go func() {
			defer upstreamConn.Close()
			defer clientConn.Close()
			_, _ = io.Copy(upstreamConn, clientConn)
		}()
		go func() {
			defer upstreamConn.Close()
			defer clientConn.Close()
			_, _ = io.Copy(clientConn, upstreamConn)
		}()
	}))
	defer proxySrv.Close()

	res, err := fetchRemoteSubscriptionInternal(context.Background(), subServer.URL+"/sub", true, proxySrv.URL, tlsCfg)
	if err != nil {
		t.Fatalf("fetchRemoteSubscriptionInternal through HTTP CONNECT proxy failed: %v", err)
	}
	if connectHits.Load() < 2 {
		t.Fatalf("expected both subscription and provider fetches to tunnel via HTTP CONNECT proxy, got %d hits", connectHits.Load())
	}
	if len(res.Nodes) != 2 || res.FlattenedProviders != 1 {
		t.Fatalf("unexpected imported nodes via proxy: nodes=%d flattened=%d", len(res.Nodes), res.FlattenedProviders)
	}
	if res.Metadata.TotalBytes != 1048576 || res.Metadata.UpdateIntervalHours != 6 {
		t.Fatalf("unexpected subscription metadata via proxy: %+v", res.Metadata)
	}
}
