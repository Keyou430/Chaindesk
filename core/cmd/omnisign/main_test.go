package main

import (
	"strings"
	"testing"
)

func TestMinisignKeygenSignVerifyAndTamperDetection(t *testing.T) {
	pub, sec, err := generateMinisignKeypair("Test Release Key")
	if err != nil {
		t.Fatalf("generateMinisignKeypair: %v", err)
	}
	manifest := []byte("0b4c7353057a78de8a09db445351aadec7d72a4f48adc7d99691f3c5ff74d3da  core/mihomo.exe\n")
	sig, err := signMinisign(manifest, sec, "timestamp:1700000000\tfile:SHA256SUMS.txt")
	if err != nil {
		t.Fatalf("signMinisign: %v", err)
	}

	tc, err := verifyMinisign(manifest, sig, pub)
	if err != nil {
		t.Fatalf("verifyMinisign failed on valid signature: %v", err)
	}
	if !strings.Contains(tc, "file:SHA256SUMS.txt") {
		t.Fatalf("unexpected trusted comment: %s", tc)
	}

	// 1. Tamper signed file bytes
	if _, err := verifyMinisign(append([]byte(nil), append(manifest, ' ')...), sig, pub); err == nil {
		t.Fatalf("expected tampered manifest to fail verification")
	}

	// 2. Tamper trusted comment
	tamperedCommentSig := strings.Replace(sig, "file:SHA256SUMS.txt", "file:EVIL.txt", 1)
	if _, err := verifyMinisign(manifest, tamperedCommentSig, pub); err == nil {
		t.Fatalf("expected tampered trusted comment to fail global signature verification")
	}

	// 3. Verify with wrong public key
	otherPub, _, err := generateMinisignKeypair("Other Key")
	if err != nil {
		t.Fatalf("generate second keypair: %v", err)
	}
	if _, err := verifyMinisign(manifest, sig, otherPub); err == nil {
		t.Fatalf("expected mismatched public key to fail verification")
	}
}
