package rulesupdate

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func signForTest(t *testing.T, data []byte, comment string) (pubText string, sigText string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	var keyID [8]byte
	_, _ = rand.Read(keyID[:])
	var pubBin [42]byte
	pubBin[0], pubBin[1] = 'E', 'd'
	copy(pubBin[2:10], keyID[:])
	copy(pubBin[10:42], pub)

	fileSig := ed25519.Sign(priv, data)
	var sigBox [74]byte
	sigBox[0], sigBox[1] = 'E', 'd'
	copy(sigBox[2:10], keyID[:])
	copy(sigBox[10:74], fileSig)

	var globalMsg bytes.Buffer
	globalMsg.Write(fileSig)
	globalMsg.WriteString(comment)
	globalSig := ed25519.Sign(priv, globalMsg.Bytes())

	pubText = fmt.Sprintf("untrusted comment: test pub\n%s\n", base64.StdEncoding.EncodeToString(pubBin[:]))
	sigText = fmt.Sprintf("untrusted comment: test sig\n%s\ntrusted comment: %s\n%s\n",
		base64.StdEncoding.EncodeToString(sigBox[:]),
		comment,
		base64.StdEncoding.EncodeToString(globalSig),
	)
	return pubText, sigText
}

func shaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestUpdateSignedRulesEndToEndAndTamperRejection(t *testing.T) {
	geoipPayload := []byte("MOCK_GEOIP_DAT_V2_PAYLOAD")
	geositePayload := []byte("MOCK_GEOSITE_DAT_V2_PAYLOAD")
	manifest := fmt.Sprintf("%s  geoip.dat\n%s  geosite.dat\n", shaHex(geoipPayload), shaHex(geositePayload))
	pubKey, sigText := signForTest(t, []byte(manifest), "timestamp:1795000000\tfile:SHA256SUMS.txt")

	corruptMode := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SHA256SUMS.txt":
			_, _ = w.Write([]byte(manifest))
		case "/SHA256SUMS.txt.minisig":
			_, _ = w.Write([]byte(sigText))
		case "/geoip.dat":
			if corruptMode {
				_, _ = w.Write([]byte("TAMPERED_GEOIP_BYTES"))
				return
			}
			_, _ = w.Write(geoipPayload)
		case "/geosite.dat":
			_, _ = w.Write(geositePayload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())

	targetDir := t.TempDir()
	req := UpdateRequest{
		ManifestURL: srv.URL + "/SHA256SUMS.txt",
		GeoIPURL:    srv.URL + "/geoip.dat",
		GeositeURL:  srv.URL + "/geosite.dat",
		PublicKey:   pubKey,
		TargetDir:   targetDir,
		RootCAs:     roots,
	}

	// 1. Fresh verified install succeeds
	res, err := UpdateSignedRules(context.Background(), req)
	if err != nil {
		t.Fatalf("UpdateSignedRules failed: %v", err)
	}
	if !res.Updated || res.AlreadyUpToDate {
		t.Fatalf("expected Updated=true on fresh dir, got %+v", res)
	}

	// 2. Second run detects files already match signed manifest
	res2, err := UpdateSignedRules(context.Background(), req)
	if err != nil {
		t.Fatalf("idempotent UpdateSignedRules failed: %v", err)
	}
	if res2.Updated || !res2.AlreadyUpToDate {
		t.Fatalf("expected AlreadyUpToDate=true, got %+v", res2)
	}

	// 3. Wrong public key is rejected with RULE_SIGNATURE_INVALID before touching existing files
	otherPub, _ := signForTest(t, []byte("other"), "timestamp:1\tfile:x")
	badKeyReq := req
	badKeyReq.PublicKey = otherPub
	if _, err := UpdateSignedRules(context.Background(), badKeyReq); err == nil || err.Error() != "RULE_SIGNATURE_INVALID" {
		t.Fatalf("expected RULE_SIGNATURE_INVALID, got %v", err)
	}

	// 4. Tampered .dat binary is rejected and preserves previously verified files intact
	freshDir2 := t.TempDir()
	existingGeoip := filepath.Join(freshDir2, "geoip.dat")
	_ = os.WriteFile(existingGeoip, []byte("ORIGINAL_SAFE_GEOIP"), 0o600)
	corruptMode = true
	tamperedReq := req
	tamperedReq.TargetDir = freshDir2
	if _, err := UpdateSignedRules(context.Background(), tamperedReq); err == nil || err.Error() != "RULE_HASH_MISMATCH" {
		t.Fatalf("expected RULE_HASH_MISMATCH, got %v", err)
	}
	afterBytes, _ := os.ReadFile(existingGeoip)
	if string(afterBytes) != "ORIGINAL_SAFE_GEOIP" {
		t.Fatalf("tampered update overwrote existing geoip.dat!")
	}
}
