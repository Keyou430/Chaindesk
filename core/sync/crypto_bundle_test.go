package sync_test

import (
	"context"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/omniproxy/core/subscription"
	omnisync "github.com/omniproxy/core/sync"
	"github.com/omniproxy/core/xray"
)

func TestEncryptedSyncSealOpenTamperAndWebDAVRoundTrip(t *testing.T) {
	node, _ := subscription.ParseURI("anytls://secret@any.example.com:443?sni=any.example.com#SyncNode")
	payload := omnisync.OmniSyncPayload{
		Mode:           "chain",
		Preset:         "chinaDirect",
		Nodes:          []subscription.Node{node},
		SelectedHops:   []string{node.ID},
		ExitHost:       "exit.example.com",
		ExitPort:       1080,
		ExitUsername:   "alice",
		ExitPassword:   "s3cr3t!",
		AntiDPI:        &xray.AntiDPIConfig{EnableFragment: true, EnableNoise: true},
		PerAppMode:     "disallow",
		PerAppPackages: []string{"com.bank.example"},
	}

	sealed, err := omnisync.Seal(payload, "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("Seal failed: %v", err)
	}
	if strings.Contains(string(sealed), "s3cr3t!") || strings.Contains(string(sealed), "exit.example.com") {
		t.Fatal("plaintext leaked in encrypted envelope")
	}

	if _, err := omnisync.Open(sealed, "wrong-passphrase-123"); err == nil || err.Error() != "SYNC_DECRYPT_FAILED" {
		t.Fatalf("expected SYNC_DECRYPT_FAILED on wrong passphrase, got %v", err)
	}

	// Reject cleartext HTTP WebDAV
	if err := omnisync.PushWebDAV(context.Background(), omnisync.WebDAVConfig{EndpointURL: "http://insecure.example.com/sync.enc"}, sealed); err == nil {
		t.Fatal("expected cleartext HTTP WebDAV to be rejected")
	}

	// HTTPS WebDAV server round-trip
	var stored []byte
	dav := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "davuser" || p != "davpass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case http.MethodPut:
			stored, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(stored)
		}
	}))
	defer dav.Close()

	pool := x509.NewCertPool()
	pool.AddCert(dav.Certificate())
	cfg := omnisync.WebDAVConfig{
		EndpointURL: dav.URL + "/omniproxy/bundle.enc",
		Username:    "davuser",
		Password:    "davpass",
		RootCAs:     pool,
	}

	if err := omnisync.PushWebDAV(context.Background(), cfg, sealed); err != nil {
		t.Fatalf("PushWebDAV failed: %v", err)
	}
	pulled, err := omnisync.PullWebDAV(context.Background(), cfg)
	if err != nil {
		t.Fatalf("PullWebDAV failed: %v", err)
	}
	opened, err := omnisync.Open(pulled, "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("Open pulled bundle failed: %v", err)
	}
	if opened.ExitPassword != "s3cr3t!" || len(opened.Nodes) != 1 || !opened.AntiDPI.EnableFragment {
		t.Fatalf("unexpected decrypted payload: %+v", opened)
	}
}
