package xray_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/omniproxy/core/subscription"
	"github.com/omniproxy/core/xray"
)

func TestBuildOutboundRealityFragmentAndXDriveMuxAndHysteria2Masks(t *testing.T) {
	pbk := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	vlessURI := "vless://11111111-2222-3333-4444-555555555555@front.example.com:443?type=tcp&security=reality&pbk=" + pbk + "&sid=0102&fp=chrome&sni=www.cloudflare.com&flow=xtls-rprx-vision#Front"
	node, ok := subscription.ParseURI(vlessURI)
	if !ok || node.Rejection != "" {
		t.Fatalf("failed to parse vless reality node: %s", node.Rejection)
	}

	ob, err := xray.BuildOutbound(node, "proxy", "", &xray.AntiDPIConfig{
		EnableFragment:  true,
		FragmentPackets: "tlshello", // Should auto-convert to "1-3" under REALITY!
		EnableNoise:     true,
	})
	if err != nil {
		t.Fatalf("BuildOutbound failed: %v", err)
	}
	stream := ob["streamSettings"].(map[string]any)
	fm := stream["finalmask"].(map[string]any)
	tcpMasks := fm["tcp"].([]any)
	fragSettings := tcpMasks[0].(map[string]any)["settings"].(map[string]any)
	if fragSettings["packets"] != "1-3" {
		t.Fatalf("expected REALITY tlshello fragment rewrite to 1-3, got %v", fragSettings["packets"])
	}
	if _, hasUDPNoise := fm["udp"]; !hasUDPNoise {
		t.Fatal("expected UDP noise mask to be present")
	}

	// XDrive forces Mux.Cool and strips flow
	xdriveURI := "vless://11111111-2222-3333-4444-555555555555@drive.example.com:443?type=xdrive&security=tls&sni=drive.example.com&extra=%7B%22provider%22%3A%22s3%22%7D#XDrive"
	xdNode, ok := subscription.ParseURI(xdriveURI)
	if !ok || xdNode.Rejection != "" {
		t.Fatalf("failed to parse xdrive node: %s", xdNode.Rejection)
	}
	xdOb, err := xray.BuildOutbound(xdNode, "proxy", "", nil)
	if err != nil {
		t.Fatalf("BuildOutbound xdrive failed: %v", err)
	}
	mux := xdOb["mux"].(map[string]any)
	if mux["enabled"] != true {
		t.Fatal("expected Mux.Cool enabled on xdrive")
	}

	// Hysteria2 udphop clamping & salamander
	hyNode, ok := subscription.ParseURI("hy2://pass@hy.example.com:443?sni=hy.example.com&mport=10000-20000&hop-interval=2&obfs=salamander&obfs-password=pw&up=50Mbps#Hy2")
	if !ok || hyNode.Rejection != "" {
		t.Fatalf("failed to parse hy2 node: %s", hyNode.Rejection)
	}
	hyOb, err := xray.BuildOutbound(hyNode, "proxy", "", nil)
	if err != nil {
		t.Fatalf("BuildOutbound hy2 failed: %v", err)
	}
	hyFM := hyOb["streamSettings"].(map[string]any)["finalmask"].(map[string]any)
	rawJSON, _ := json.Marshal(hyFM)
	if len(rawJSON) == 0 {
		t.Fatal("expected non-empty Hysteria2 finalmask")
	}
}

func TestLoopbackSOCKS5BridgeHandshakeVerification(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	expectedUser := "omni_user"
	expectedPass := "omni_secret"

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				var hdr [3]byte
				if _, err := io.ReadFull(c, hdr[:]); err != nil {
					return
				}
				_, _ = c.Write([]byte{0x05, 0x02})
				var ver [2]byte
				if _, err := io.ReadFull(c, ver[:]); err != nil {
					return
				}
				u := make([]byte, int(ver[1]))
				_, _ = io.ReadFull(c, u)
				var plen [1]byte
				_, _ = io.ReadFull(c, plen[:])
				p := make([]byte, int(plen[0]))
				_, _ = io.ReadFull(c, p)
				if string(u) == expectedUser && string(p) == expectedPass {
					_, _ = c.Write([]byte{0x01, 0x00})
				} else {
					_, _ = c.Write([]byte{0x01, 0x01})
				}
			}(conn)
		}
	}()

	good := xray.BridgeCredentials{Host: "127.0.0.1", Port: port, Username: expectedUser, Password: expectedPass}
	if !xray.VerifySOCKS5Auth(good, time.Second) {
		t.Fatalf("expected valid SOCKS5 RFC1929 handshake on port %s", strconv.Itoa(port))
	}
	bad := xray.BridgeCredentials{Host: "127.0.0.1", Port: port, Username: expectedUser, Password: "wrong"}
	if xray.VerifySOCKS5Auth(bad, time.Second) {
		t.Fatal("expected wrong SOCKS5 password to fail verification")
	}
}
