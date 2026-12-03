package rulesupdate

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/metacubex/mihomo/component/ca"
)

const (
	maxManifestBytes = 64 * 1024
	maxSigBytes      = 4 * 1024
	maxRuleFileBytes = 64 * 1024 * 1024
)

type UpdateRequest struct {
	ManifestURL  string         `json:"manifestUrl"`
	SignatureURL string         `json:"signatureUrl,omitempty"`
	GeoIPURL     string         `json:"geoipUrl"`
	GeositeURL   string         `json:"geositeUrl"`
	PublicKey    string         `json:"publicKey"`
	TargetDir    string         `json:"targetDir"`
	RootCAs      *x509.CertPool `json:"-"`
}

type UpdateResult struct {
	Updated          bool   `json:"updated"`
	AlreadyUpToDate  bool   `json:"alreadyUpToDate"`
	TrustedComment   string `json:"trustedComment"`
	GeoIPSHA256      string `json:"geoipSha256"`
	GeositeSHA256    string `json:"geositeSha256"`
	InstalledDir     string `json:"installedDir"`
}

// UpdateSignedRules fetches SHA256SUMS.txt + .minisig over HTTPS, verifies the Ed25519 Minisign
// signature + global trusted-comment signature BEFORE touching disk, and atomically installs
// hash-verified geoip.dat and geosite.dat into req.TargetDir.
func UpdateSignedRules(ctx context.Context, req UpdateRequest) (UpdateResult, error) {
	if !isHTTPS(req.ManifestURL) || !isHTTPS(req.GeoIPURL) || !isHTTPS(req.GeositeURL) {
		return UpdateResult{}, errors.New("RULE_HTTPS_REQUIRED")
	}
	if strings.TrimSpace(req.PublicKey) == "" || strings.TrimSpace(req.TargetDir) == "" {
		return UpdateResult{}, errors.New("RULE_UPDATE_INPUT_INVALID")
	}
	sigURL := strings.TrimSpace(req.SignatureURL)
	if sigURL == "" {
		sigURL = req.ManifestURL + ".minisig"
	}
	if !isHTTPS(sigURL) {
		return UpdateResult{}, errors.New("RULE_HTTPS_REQUIRED")
	}

	client := newHTTPSClient(req.RootCAs)
	manifestBytes, err := fetchBounded(ctx, client, req.ManifestURL, maxManifestBytes)
	if err != nil {
		return UpdateResult{}, errors.New("RULE_MANIFEST_DOWNLOAD_FAILED")
	}
	sigBytes, err := fetchBounded(ctx, client, sigURL, maxSigBytes)
	if err != nil {
		return UpdateResult{}, errors.New("RULE_SIGNATURE_DOWNLOAD_FAILED")
	}

	trustedComment, err := VerifyMinisignEd25519(manifestBytes, string(sigBytes), req.PublicKey)
	if err != nil {
		return UpdateResult{}, errors.New("RULE_SIGNATURE_INVALID")
	}

	expectedGeoIP, expectedGeosite, err := parseRuleSums(string(manifestBytes))
	if err != nil {
		return UpdateResult{}, err
	}

	if err := os.MkdirAll(req.TargetDir, 0o700); err != nil {
		return UpdateResult{}, errors.New("RULE_DIR_CREATE_FAILED")
	}

	geoipDest := filepath.Join(req.TargetDir, "geoip.dat")
	geositeDest := filepath.Join(req.TargetDir, "geosite.dat")

	if fileMatchesSHA256(geoipDest, expectedGeoIP) && fileMatchesSHA256(geositeDest, expectedGeosite) {
		return UpdateResult{
			Updated:         false,
			AlreadyUpToDate: true,
			TrustedComment:  trustedComment,
			GeoIPSHA256:     expectedGeoIP,
			GeositeSHA256:   expectedGeosite,
			InstalledDir:    req.TargetDir,
		}, nil
	}

	geoipTmp := geoipDest + ".verified.tmp"
	geositeTmp := geositeDest + ".verified.tmp"
	defer func() {
		_ = os.Remove(geoipTmp)
		_ = os.Remove(geositeTmp)
	}()

	if err := downloadAndVerifyFile(ctx, client, req.GeoIPURL, geoipTmp, expectedGeoIP); err != nil {
		return UpdateResult{}, err
	}
	if err := downloadAndVerifyFile(ctx, client, req.GeositeURL, geositeTmp, expectedGeosite); err != nil {
		return UpdateResult{}, err
	}

	if err := atomicReplaceWithRollback(geoipTmp, geoipDest, geositeTmp, geositeDest); err != nil {
		return UpdateResult{}, errors.New("RULE_INSTALL_COMMIT_FAILED")
	}

	return UpdateResult{
		Updated:         true,
		AlreadyUpToDate: false,
		TrustedComment:  trustedComment,
		GeoIPSHA256:     expectedGeoIP,
		GeositeSHA256:   expectedGeosite,
		InstalledDir:    req.TargetDir,
	}, nil
}

// VerifyMinisignEd25519 verifies pure-Ed25519 ("Ed", 0x45 0x64) Minisign signatures.
func VerifyMinisignEd25519(data []byte, sigText string, pubText string) (string, error) {
	pubLine, err := extractPayloadLine(pubText)
	if err != nil {
		return "", err
	}
	pubBin, err := base64.StdEncoding.DecodeString(pubLine)
	if err != nil || len(pubBin) != 42 || pubBin[0] != 'E' || pubBin[1] != 'd' {
		return "", errors.New("INVALID_PUBLIC_KEY")
	}
	expectedKeyID := pubBin[2:10]
	pub := ed25519.PublicKey(pubBin[10:42])

	lines := splitNonEmptyLines(sigText)
	if len(lines) != 4 ||
		!strings.HasPrefix(lines[0], "untrusted comment:") ||
		!strings.HasPrefix(lines[2], "trusted comment: ") {
		return "", errors.New("INVALID_SIGNATURE_FORMAT")
	}
	sigBox, err := base64.StdEncoding.DecodeString(lines[1])
	if err != nil || len(sigBox) != 74 || sigBox[0] != 'E' || sigBox[1] != 'd' {
		return "", errors.New("INVALID_SIGNATURE_BOX")
	}
	if !bytes.Equal(sigBox[2:10], expectedKeyID) {
		return "", errors.New("KEY_ID_MISMATCH")
	}
	fileSig := sigBox[10:74]
	if !ed25519.Verify(pub, data, fileSig) {
		return "", errors.New("FILE_SIGNATURE_INVALID")
	}
	trustedComment := strings.TrimPrefix(lines[2], "trusted comment: ")
	globalSig, err := base64.StdEncoding.DecodeString(lines[3])
	if err != nil || len(globalSig) != 64 {
		return "", errors.New("INVALID_GLOBAL_SIGNATURE")
	}
	var globalMsg bytes.Buffer
	globalMsg.Write(fileSig)
	globalMsg.WriteString(trustedComment)
	if !ed25519.Verify(pub, globalMsg.Bytes(), globalSig) {
		return "", errors.New("TRUSTED_COMMENT_SIGNATURE_INVALID")
	}
	return trustedComment, nil
}

func parseRuleSums(manifest string) (geoipSum string, geositeSum string, err error) {
	for _, line := range splitNonEmptyLines(manifest) {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(strings.TrimSpace(fields[0]))
		if len(hash) != 64 || !isHex(hash) {
			continue
		}
		name := filepath.Base(strings.TrimPrefix(fields[len(fields)-1], "*"))
		switch strings.ToLower(name) {
		case "geoip.dat":
			geoipSum = hash
		case "geosite.dat":
			geositeSum = hash
		}
	}
	if geoipSum == "" || geositeSum == "" {
		return "", "", errors.New("RULE_MANIFEST_MISSING_ENTRIES")
	}
	return geoipSum, geositeSum, nil
}

func downloadAndVerifyFile(ctx context.Context, client *http.Client, url string, tmpPath string, expectedHex string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return errors.New("RULE_DOWNLOAD_FAILED")
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("RULE_DOWNLOAD_FAILED")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("RULE_HTTP_%d", resp.StatusCode)
	}

	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return errors.New("RULE_TEMP_WRITE_FAILED")
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, maxRuleFileBytes+1))
	syncErr := f.Sync()
	closeErr := f.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil || written == 0 || written > maxRuleFileBytes {
		_ = os.Remove(tmpPath)
		return errors.New("RULE_DOWNLOAD_FAILED")
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	if actual != strings.ToLower(expectedHex) {
		_ = os.Remove(tmpPath)
		return errors.New("RULE_HASH_MISMATCH")
	}
	return nil
}

func atomicReplaceWithRollback(tmp1, dst1, tmp2, dst2 string) error {
	bak1 := dst1 + ".prev.bak"
	hasPrev1 := false
	if _, err := os.Stat(dst1); err == nil {
		_ = os.Remove(bak1)
		if err := os.Rename(dst1, bak1); err != nil {
			return err
		}
		hasPrev1 = true
	}
	if err := os.Rename(tmp1, dst1); err != nil {
		if hasPrev1 {
			_ = os.Rename(bak1, dst1)
		}
		return err
	}
	if err := os.Rename(tmp2, dst2); err != nil {
		if hasPrev1 {
			_ = os.Remove(dst1)
			_ = os.Rename(bak1, dst1)
		}
		return err
	}
	if hasPrev1 {
		_ = os.Remove(bak1)
	}
	return nil
}

func fileMatchesSHA256(path string, expectedHex string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == strings.ToLower(expectedHex)
}

func fetchBounded(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return nil, errors.New("bounded read failed")
	}
	return data, nil
}

func newHTTPSClient(roots *x509.CertPool) *http.Client {
	if roots == nil {
		roots = ca.GetCertPool()
	}
	return &http.Client{
		Timeout: 35 * time.Second,
		Transport: &http.Transport{
			TLSHandshakeTimeout: 8 * time.Second,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
				RootCAs:    roots,
			},
		},
	}
}

func isHTTPS(u string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(u)), "https://")
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func extractPayloadLine(text string) (string, error) {
	lines := splitNonEmptyLines(text)
	if len(lines) == 1 && !strings.HasPrefix(lines[0], "untrusted comment:") {
		return lines[0], nil
	}
	if len(lines) >= 2 && strings.HasPrefix(lines[0], "untrusted comment:") {
		return lines[1], nil
	}
	return "", errors.New("KEY_PAYLOAD_MISSING")
}

func splitNonEmptyLines(s string) []string {
	raw := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		trimmed := strings.TrimRight(line, " \t")
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
