package sync

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/metacubex/mihomo/component/ca"
	"github.com/omniproxy/core/subscription"
	"github.com/omniproxy/core/xray"
	"golang.org/x/crypto/argon2"
)

const (
	EnvelopeMagic   = "OMNISYNC1"
	argonTime       = 3
	argonMemoryKiB  = 64 * 1024
	argonThreads    = 4
	argonKeyLen     = 32
	maxBundleBytes  = 16 * 1024 * 1024
)

// OmniSyncPayload is the cross-platform configuration state shared between Desktop and Android.
type OmniSyncPayload struct {
	SchemaVersion   int                 `json:"schemaVersion"`
	ExportedAt      string              `json:"exportedAt"`
	Mode            string              `json:"mode"` // "single" or "chain"
	Preset          string              `json:"preset"`
	SelectedHops    []string            `json:"selectedHops,omitempty"`
	Nodes           []subscription.Node `json:"nodes,omitempty"`
	ExitHost        string              `json:"exitHost,omitempty"`
	ExitPort        int                 `json:"exitPort,omitempty"`
	ExitUsername    string              `json:"exitUsername,omitempty"`
	ExitPassword    string              `json:"exitPassword,omitempty"`
	ExpectedIPv4    string              `json:"expectedIpv4,omitempty"`
	AntiDPI         *xray.AntiDPIConfig `json:"antiDpi,omitempty"`
	PerAppMode       string              `json:"perAppMode,omitempty"` // "off", "allow", "disallow"
	PerAppPackages   []string            `json:"perAppPackages,omitempty"`
	EnableUDP        bool                `json:"enableUdp,omitempty"`
	AllowInsecureTLS bool                `json:"allowInsecureTls,omitempty"`
}

type EncryptedEnvelope struct {
	Magic      string `json:"magic"`
	KDF        string `json:"kdf"`
	Time       uint32 `json:"time"`
	MemoryKiB  uint32 `json:"memoryKiB"`
	Threads    uint8  `json:"threads"`
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// Seal encrypts an OmniSyncPayload using Argon2id + AES-256-GCM with authenticated header metadata.
func Seal(payload OmniSyncPayload, passphrase string) ([]byte, error) {
	if len(passphrase) < 8 || len(passphrase) > 512 {
		return nil, errors.New("SYNC_PASSPHRASE_INVALID")
	}
	if payload.SchemaVersion == 0 {
		payload.SchemaVersion = 1
	}
	if payload.ExportedAt == "" {
		payload.ExportedAt = time.Now().UTC().Format(time.RFC3339)
	}
	plaintext, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.New("SYNC_ENCODE_FAILED")
	}
	if len(plaintext) > maxBundleBytes {
		return nil, errors.New("SYNC_PAYLOAD_TOO_LARGE")
	}

	var salt [16]byte
	var nonce [12]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return nil, errors.New("SYNC_CSPRNG_FAILED")
	}
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, errors.New("SYNC_CSPRNG_FAILED")
	}

	key := argon2.IDKey([]byte(passphrase), salt[:], argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	defer zeroBytes(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("SYNC_CIPHER_FAILED")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("SYNC_CIPHER_FAILED")
	}

	aad := buildAAD(EnvelopeMagic, argonTime, argonMemoryKiB, argonThreads, salt[:])
	sealed := aead.Seal(nil, nonce[:], plaintext, aad)

	env := EncryptedEnvelope{
		Magic:      EnvelopeMagic,
		KDF:        "argon2id",
		Time:       argonTime,
		MemoryKiB:  argonMemoryKiB,
		Threads:    argonThreads,
		Salt:       base64.StdEncoding.EncodeToString(salt[:]),
		Nonce:      base64.StdEncoding.EncodeToString(nonce[:]),
		Ciphertext: base64.StdEncoding.EncodeToString(sealed),
	}
	return json.Marshal(env)
}

// Open verifies and decrypts an EncryptedEnvelope back into an OmniSyncPayload.
func Open(bundle []byte, passphrase string) (OmniSyncPayload, error) {
	if len(bundle) == 0 || len(bundle) > maxBundleBytes {
		return OmniSyncPayload{}, errors.New("SYNC_BUNDLE_INVALID")
	}
	if len(passphrase) < 8 || len(passphrase) > 512 {
		return OmniSyncPayload{}, errors.New("SYNC_PASSPHRASE_INVALID")
	}
	var env EncryptedEnvelope
	if err := json.Unmarshal(bundle, &env); err != nil {
		return OmniSyncPayload{}, errors.New("SYNC_BUNDLE_INVALID")
	}
	if env.Magic != EnvelopeMagic || env.KDF != "argon2id" ||
		env.Time < 1 || env.Time > 10 || env.MemoryKiB < 16*1024 || env.MemoryKiB > 256*1024 ||
		env.Threads < 1 || env.Threads > 16 {
		return OmniSyncPayload{}, errors.New("SYNC_BUNDLE_INVALID")
	}
	salt, err := base64.StdEncoding.DecodeString(env.Salt)
	if err != nil || len(salt) != 16 {
		return OmniSyncPayload{}, errors.New("SYNC_BUNDLE_INVALID")
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil || len(nonce) != 12 {
		return OmniSyncPayload{}, errors.New("SYNC_BUNDLE_INVALID")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil || len(ciphertext) < 16 {
		return OmniSyncPayload{}, errors.New("SYNC_BUNDLE_INVALID")
	}

	key := argon2.IDKey([]byte(passphrase), salt, env.Time, env.MemoryKiB, env.Threads, argonKeyLen)
	defer zeroBytes(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return OmniSyncPayload{}, errors.New("SYNC_CIPHER_FAILED")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return OmniSyncPayload{}, errors.New("SYNC_CIPHER_FAILED")
	}
	aad := buildAAD(env.Magic, env.Time, env.MemoryKiB, env.Threads, salt)
	plaintext, err := aead.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return OmniSyncPayload{}, errors.New("SYNC_DECRYPT_FAILED")
	}
	var payload OmniSyncPayload
	if err := json.Unmarshal(plaintext, &payload); err != nil {
		return OmniSyncPayload{}, errors.New("SYNC_BUNDLE_INVALID")
	}
	return payload, nil
}

type WebDAVConfig struct {
	EndpointURL string // Full HTTPS file URL e.g. https://dav.example.com/omniproxy/sync.enc
	Username    string
	Password    string
	RootCAs     *x509.CertPool
}

// PushWebDAV uploads an encrypted sync bundle via HTTPS PUT (never transmits plaintext).
func PushWebDAV(ctx context.Context, cfg WebDAVConfig, encryptedBundle []byte) error {
	if !strings.HasPrefix(strings.ToLower(cfg.EndpointURL), "https://") {
		return errors.New("WEBDAV_HTTPS_REQUIRED")
	}
	if _, err := validateEnvelopeHeader(encryptedBundle); err != nil {
		return err
	}
	client := newWebDAVClient(cfg.RootCAs)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, cfg.EndpointURL, bytes.NewReader(encryptedBundle))
	if err != nil {
		return errors.New("WEBDAV_URL_INVALID")
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	if cfg.Username != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("WEBDAV_UPLOAD_FAILED")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New("WEBDAV_UPLOAD_REJECTED")
	}
	return nil
}

// PullWebDAV downloads an encrypted sync bundle via HTTPS GET with strict size limits.
func PullWebDAV(ctx context.Context, cfg WebDAVConfig) ([]byte, error) {
	if !strings.HasPrefix(strings.ToLower(cfg.EndpointURL), "https://") {
		return nil, errors.New("WEBDAV_HTTPS_REQUIRED")
	}
	client := newWebDAVClient(cfg.RootCAs)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.EndpointURL, nil)
	if err != nil {
		return nil, errors.New("WEBDAV_URL_INVALID")
	}
	if cfg.Username != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("WEBDAV_DOWNLOAD_FAILED")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("WEBDAV_DOWNLOAD_REJECTED")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBundleBytes+1))
	if err != nil || len(body) > maxBundleBytes {
		return nil, errors.New("WEBDAV_PAYLOAD_TOO_LARGE")
	}
	if _, err := validateEnvelopeHeader(body); err != nil {
		return nil, err
	}
	return body, nil
}

func validateEnvelopeHeader(bundle []byte) (EncryptedEnvelope, error) {
	var env EncryptedEnvelope
	if json.Unmarshal(bundle, &env) != nil || env.Magic != EnvelopeMagic {
		return EncryptedEnvelope{}, errors.New("SYNC_BUNDLE_INVALID")
	}
	return env, nil
}

func newWebDAVClient(roots *x509.CertPool) *http.Client {
	if roots == nil {
		roots = ca.GetCertPool()
	}
	return &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			TLSHandshakeTimeout: 8 * time.Second,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
				RootCAs:    roots,
			},
		},
	}
}

func buildAAD(magic string, t, mem uint32, threads uint8, salt []byte) []byte {
	var buf bytes.Buffer
	buf.WriteString(magic)
	buf.WriteByte(':')
	buf.Write([]byte{byte(t), byte(mem >> 16), byte(mem >> 8), byte(mem), threads})
	buf.Write(salt)
	return buf.Bytes()
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
