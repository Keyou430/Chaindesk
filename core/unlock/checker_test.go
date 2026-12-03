package unlock_test

import (
	"context"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/omniproxy/core/unlock"
)

func TestUnlockCheckerClassifiesUnlockedRestrictedAndBotChallenge(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ai-us":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("fl=1\nloc=US\nip=198.51.100.9\n"))
		case "/ai-cn":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("fl=1\nloc=CN\n"))
		case "/challenge":
			w.Header().Set("cf-mitigated", "challenge")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("<html>cf-turnstile</html>"))
		}
	}))
	defer srv.Close()

	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())

	dialCount := 0
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		dialCount++
		var d net.Dialer
		return d.DialContext(ctx, network, srv.Listener.Addr().String())
	}

	baseTargets := unlock.DefaultTargets()
	targets := []unlock.ProbeTarget{
		{Service: "ChatGPT-US", Category: "ai", URL: srv.URL + "/ai-us", Evaluate: baseTargets[0].Evaluate},
		{Service: "ChatGPT-CN", Category: "ai", URL: srv.URL + "/ai-cn", Evaluate: baseTargets[0].Evaluate},
		{Service: "Challenge-Gate", Category: "ai", URL: srv.URL + "/challenge", Evaluate: baseTargets[0].Evaluate},
	}

	results := unlock.CheckAll(context.Background(), dial, targets, pool)
	if len(results) != 3 || dialCount < 1 {
		t.Fatalf("unexpected probe results len=%d dials=%d", len(results), dialCount)
	}
	if results[0].Status != unlock.StatusUnlocked || results[0].Region != "US" {
		t.Fatalf("expected US unlocked, got %+v", results[0])
	}
	if results[1].Status != unlock.StatusRestricted || results[1].Region != "CN" {
		t.Fatalf("expected CN restricted, got %+v", results[1])
	}
	if results[2].Status != unlock.StatusRiskyChallenge {
		t.Fatalf("expected challenge gate reported as risky_challenge, got %+v", results[2])
	}
}
