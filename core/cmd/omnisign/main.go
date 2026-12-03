package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// omnisign implements standard pure-Ed25519 Minisign ("Ed" algorithm ID 0x45,0x64) key generation,
// manifest signing, and signature verification compatible with jedisct1/minisign and Rust minisign-verify.
func main() {
	if len(os.Args) < 2 {
		fatalf("usage: omnisign <keygen|sign|verify> [flags]")
	}
	switch os.Args[1] {
	case "keygen":
		fs := flag.NewFlagSet("keygen", flag.ExitOnError)
		pubOut := fs.String("pub", "", "output Minisign public key file (.pub)")
		secOut := fs.String("sec", "", "output secret key file (.sec)")
		comment := fs.String("comment", "OmniProxy Release Signing Key", "untrusted key comment")
		_ = fs.Parse(os.Args[2:])
		if *pubOut == "" || *secOut == "" {
			fatalf("keygen requires -pub and -sec")
		}
		pubText, secText, err := generateMinisignKeypair(*comment)
		if err != nil {
			fatalf("keygen failed: %v", err)
		}
		if err := os.WriteFile(*pubOut, []byte(pubText), 0o644); err != nil {
			fatalf("write pubkey: %v", err)
		}
		if err := os.WriteFile(*secOut, []byte(secText), 0o600); err != nil {
			fatalf("write seckey: %v", err)
		}
	case "sign":
		fs := flag.NewFlagSet("sign", flag.ExitOnError)
		secPath := fs.String("sec", "", "secret key file path (or set OMNIPROXY_MINISIGN_SEC)")
		inPath := fs.String("in", "", "file to sign (e.g. SHA256SUMS.txt)")
		outPath := fs.String("out", "", "signature output file (defaults to <in>.minisig)")
		trusted := fs.String("trusted-comment", "", "custom trusted comment")
		_ = fs.Parse(os.Args[2:])
		if *inPath == "" {
			fatalf("sign requires -in")
		}
		secRaw := strings.TrimSpace(os.Getenv("OMNIPROXY_MINISIGN_SEC"))
		if *secPath != "" {
			b, err := os.ReadFile(*secPath)
			if err != nil {
				fatalf("read secret key: %v", err)
			}
			secRaw = string(b)
		}
		if secRaw == "" {
			fatalf("sign requires -sec or OMNIPROXY_MINISIGN_SEC")
		}
		data, err := os.ReadFile(*inPath)
		if err != nil {
			fatalf("read input: %v", err)
		}
		tc := *trusted
		if tc == "" {
			tc = fmt.Sprintf("timestamp:%d\tfile:%s", time.Now().UTC().Unix(), filepath.Base(*inPath))
		}
		sigText, err := signMinisign(data, secRaw, tc)
		if err != nil {
			fatalf("sign failed: %v", err)
		}
		dest := *outPath
		if dest == "" {
			dest = *inPath + ".minisig"
		}
		if err := os.WriteFile(dest, []byte(sigText), 0o644); err != nil {
			fatalf("write signature: %v", err)
		}
	case "verify":
		fs := flag.NewFlagSet("verify", flag.ExitOnError)
		pubArg := fs.String("pub", "", "Minisign .pub file path or base64 public key line")
		inPath := fs.String("in", "", "signed file to verify")
		sigPath := fs.String("sig", "", "signature file (defaults to <in>.minisig)")
		_ = fs.Parse(os.Args[2:])
		if *pubArg == "" || *inPath == "" {
			fatalf("verify requires -pub and -in")
		}
		pubText := *pubArg
		if b, err := os.ReadFile(*pubArg); err == nil {
			pubText = string(b)
		}
		sPath := *sigPath
		if sPath == "" {
			sPath = *inPath + ".minisig"
		}
		data, err := os.ReadFile(*inPath)
		if err != nil {
			fatalf("read input: %v", err)
		}
		sigBytes, err := os.ReadFile(sPath)
		if err != nil {
			fatalf("read signature: %v", err)
		}
		tc, err := verifyMinisign(data, string(sigBytes), pubText)
		if err != nil {
			fatalf("verification failed: %v", err)
		}
		fmt.Printf("Signature verified (trusted comment: %s)\n", tc)
	default:
		fatalf("unknown command %q (expected keygen, sign, or verify)", os.Args[1])
	}
}

func generateMinisignKeypair(comment string) (pubFile string, secFile string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	var keyID [8]byte
	if _, err := rand.Read(keyID[:]); err != nil {
		return "", "", err
	}
	// Public key binary layout: "Ed" (2B) || keyID (8B) || ed25519.PublicKey (32B) = 42B
	var pubBin [42]byte
	pubBin[0] = 'E'
	pubBin[1] = 'd'
	copy(pubBin[2:10], keyID[:])
	copy(pubBin[10:42], pub)

	// Unencrypted secret key envelope: "Ed" (2B) || keyID (8B) || ed25519.PrivateKey (64B) = 74B
	var secBin [74]byte
	secBin[0] = 'E'
	secBin[1] = 'd'
	copy(secBin[2:10], keyID[:])
	copy(secBin[10:74], priv)

	keyHex := fmt.Sprintf("%X", binary.LittleEndian.Uint64(keyID[:]))
	pubText := fmt.Sprintf("untrusted comment: %s (%s)\n%s\n",
		comment, keyHex, base64.StdEncoding.EncodeToString(pubBin[:]))
	secText := fmt.Sprintf("untrusted comment: omnisign secret key (%s)\n%s\n",
		keyHex, base64.StdEncoding.EncodeToString(secBin[:]))
	return pubText, secText, nil
}

func signMinisign(data []byte, secText string, trustedComment string) (string, error) {
	secLine, err := extractPayloadLine(secText)
	if err != nil {
		return "", err
	}
	secBin, err := base64.StdEncoding.DecodeString(secLine)
	if err != nil || len(secBin) != 74 || secBin[0] != 'E' || secBin[1] != 'd' {
		return "", errors.New("INVALID_SECRET_KEY")
	}
	keyID := secBin[2:10]
	priv := ed25519.PrivateKey(secBin[10:74])

	fileSig := ed25519.Sign(priv, data)
	var sigBox [74]byte
	sigBox[0] = 'E'
	sigBox[1] = 'd'
	copy(sigBox[2:10], keyID)
	copy(sigBox[10:74], fileSig)

	var globalMsg bytes.Buffer
	globalMsg.Write(fileSig)
	globalMsg.WriteString(trustedComment)
	globalSig := ed25519.Sign(priv, globalMsg.Bytes())

	return fmt.Sprintf(
		"untrusted comment: signature from OmniProxy omnisign\n%s\ntrusted comment: %s\n%s\n",
		base64.StdEncoding.EncodeToString(sigBox[:]),
		trustedComment,
		base64.StdEncoding.EncodeToString(globalSig),
	), nil
}

func verifyMinisign(data []byte, sigText string, pubText string) (string, error) {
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

func fatalf(format string, args ...any) {
	_, _ = fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
