package qrcode_test

import (
	"strings"
	"testing"

	"github.com/omniproxy/core/qrcode"
)

func TestQRCodeEncodePNGAndDecodeImageRoundTrip(t *testing.T) {
	samples := []string{
		"ss://YWVzLTI1Ni1nY206cGFzczEyMw@ss.example.com:8388#ShortURI",
		"vless://11111111-2222-3333-4444-555555555555@vless.example.com:443?type=xhttp&security=reality&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=01ab&fp=chrome&sni=www.microsoft.com#LongRealityURI",
		"OMNISYNC1:" + strings.Repeat("AbCdEf0123456789", 22),
	}
	for _, want := range samples {
		pngBytes, err := qrcode.EncodePNG(want, 6)
		if err != nil {
			t.Fatalf("EncodePNG(%d bytes) failed: %v", len(want), err)
		}
		got, err := qrcode.DecodeImage(pngBytes)
		if err != nil {
			t.Fatalf("DecodeImage(%d bytes) failed: %v", len(want), err)
		}
		if got != want {
			t.Fatalf("QR roundtrip mismatch:\ngot:  %q\nwant: %q", got, want)
		}
	}
}
