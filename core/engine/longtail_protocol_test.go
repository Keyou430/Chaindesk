package engine

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/metacubex/mihomo/component/auth"
	"github.com/metacubex/mihomo/component/ca"
	"github.com/metacubex/mihomo/component/resolver"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/transport/socks5"
	M "github.com/metacubex/sing/common/metadata"
	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/subscription"
)

func generateTestECKeyAndCert(t *testing.T) (privB64, pubB64, certPEM, keyPEM string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	derPriv, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	derPub, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "vpn.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		IsCA:         true,
		BasicConstraintsValid: true,
	}
	certDER, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	cPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}))
	kPEM := string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: derPriv}))
	return base64.StdEncoding.EncodeToString(derPriv), base64.StdEncoding.EncodeToString(derPub), cPEM, kPEM
}

func TestLongTailProtocolMatrixRuntimePolicyAndOverlayRejection(t *testing.T) {
	// 1. Blocked overlay protocols (tailscale, zerotier, easytier) MUST be deterministically rejected
	for _, blockedProto := range []string{"tailscale", "zerotier", "easytier"} {
		yamlSrc := fmt.Sprintf("proxies: [{name: mesh, type: %s, server: mesh.example.com, port: 443}]", blockedProto)
		parsed, err := subscription.Parse([]byte(yamlSrc))
		if err != nil || len(parsed.Nodes) != 1 || parsed.Nodes[0].Rejection == "" {
			t.Fatalf("expected overlay protocol %q to be rejected at import, got %+v (err=%v)", blockedProto, parsed, err)
		}
	}

	wgKey := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	wgPeer1 := base64.StdEncoding.EncodeToString([]byte("abcdef0123456789abcdef0123456789"))
	wgPeer2 := base64.StdEncoding.EncodeToString([]byte("fedcba9876543210fedcba9876543210"))
	ecPrivB64, ecPubB64, caPEM, _ := generateTestECKeyAndCert(t)

	cases := []struct {
		name          string
		yaml          string
		resolved      map[string]string
		wantTCPAddr   string
		wantUDPAddr   string
		wantMultiUDP  bool
	}{
		{
			name:        "SSR",
			yaml:        "proxies: [{name: ssr1, type: ssr, server: ssr.example.com, port: 8388, cipher: chacha20-ietf, password: sec, obfs: tls1.2_ticket_auth, protocol: auth_aes128_md5}]",
			resolved:    map[string]string{"ssr.example.com": "198.51.100.11"},
			wantTCPAddr: "198.51.100.11:8388",
		},
		{
			name:        "Snell",
			yaml:        "proxies: [{name: snell1, type: snell, server: snell.example.com, port: 9443, psk: snellsecret123456, version: 4, obfs-opts: {mode: tls, host: snell.example.com}}]",
			resolved:    map[string]string{"snell.example.com": "198.51.100.12"},
			wantTCPAddr: "198.51.100.12:9443",
		},
		{
			name:        "Mieru-UDP-Range",
			yaml:        "proxies: [{name: mieru1, type: mieru, server: mieru.example.com, port-range: 20000-20010, transport: UDP, username: u1, password: p1}]",
			resolved:    map[string]string{"mieru.example.com": "198.51.100.13"},
			wantUDPAddr: "198.51.100.13:20005",
		},
		{
			name:        "Sudoku",
			yaml:        "proxies: [{name: sudoku1, type: sudoku, server: sudoku.example.com, port: 8443, key: sudokukey123, aead-method: chacha20-poly1305}]",
			resolved:    map[string]string{"sudoku.example.com": "198.51.100.14"},
			wantTCPAddr: "198.51.100.14:8443",
		},
		{
			name:        "TrustTunnel",
			yaml:        "proxies: [{name: tt1, type: trusttunnel, server: tt.example.com, port: 443, username: u1, password: p1, tls: true}]",
			resolved:    map[string]string{"tt.example.com": "198.51.100.15"},
			wantTCPAddr: "198.51.100.15:443",
		},
		{
			name:         "Hysteria1-PortHop",
			yaml:         "proxies: [{name: hy1, type: hysteria, server: hy1.example.com, port: 443, ports: 30000-30010, auth-str: secret, up: 50 Mbps, down: 200 Mbps}]",
			resolved:     map[string]string{"hy1.example.com": "198.51.100.16"},
			wantUDPAddr:  "198.51.100.16:30005",
			wantMultiUDP: true,
		},
		{
			name:        "Hysteria2",
			yaml:        "proxies: [{name: hy2, type: hysteria2, server: hy2.example.com, port: 443, ports: 40000-40005, password: secret, obfs: salamander, obfs-password: obfspw}]",
			resolved:    map[string]string{"hy2.example.com": "198.51.100.17"},
			wantUDPAddr: "198.51.100.17:40002",
		},
		{
			name:        "TUIC",
			yaml:        "proxies: [{name: tuic1, type: tuic, server: tuic.example.com, port: 443, uuid: 11111111-1111-1111-1111-111111111111, password: secret}]",
			resolved:    map[string]string{"tuic.example.com": "198.51.100.18"},
			wantUDPAddr: "198.51.100.18:443",
		},
		{
			name:        "ShadowQUIC",
			yaml:        "proxies: [{name: sq1, type: shadowquic, server: sq.example.com, port: 443, username: u1, password: p1}]",
			resolved:    map[string]string{"sq.example.com": "198.51.100.19"},
			wantUDPAddr: "198.51.100.19:443",
		},
		{
			name:        "MASQUE-H3",
			yaml:        fmt.Sprintf("proxies: [{name: mq1, type: masque, server: mq.example.com, port: 443, ip: 10.0.0.2, private-key: '%s', public-key: '%s'}]", ecPrivB64, ecPubB64),
			resolved:    map[string]string{"mq.example.com": "198.51.100.20"},
			wantUDPAddr: "198.51.100.20:443",
		},
		{
			name: "OpenVPN-UDP",
			yaml: fmt.Sprintf("proxies:\n  - name: ovpn1\n    type: openvpn\n    server: ovpn.example.com\n    port: 1194\n    proto: udp\n    username: u1\n    password: p1\n    ca: |\n      %s\n", indentLines(caPEM, "      ")),
			resolved:    map[string]string{"ovpn.example.com": "198.51.100.21"},
			wantUDPAddr: "198.51.100.21:1194",
		},
		{
			name: "WireGuard-MultiPeer",
			yaml: fmt.Sprintf("proxies:\n  - name: wg1\n    type: wireguard\n    server: wg1.example.com\n    port: 51820\n    ip: 10.0.0.2\n    private-key: '%s'\n    peers:\n      - {server: wg1.example.com, port: 51820, public-key: '%s', allowed-ips: ['0.0.0.0/0']}\n      - {server: wg2.example.com, port: 51821, public-key: '%s', allowed-ips: ['0.0.0.0/0']}\n", wgKey, wgPeer1, wgPeer2),
			resolved:     map[string]string{"wg1.example.com": "198.51.100.22", "wg2.example.com": "198.51.100.23"},
			wantUDPAddr:  "198.51.100.23:51821",
			wantMultiUDP: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := subscription.Parse([]byte(tc.yaml))
			if err != nil || len(parsed.Nodes) != 1 || parsed.Nodes[0].Rejection != "" {
				t.Fatalf("import failed for %s: %+v (err=%v)", tc.name, parsed, err)
			}
			rawReq, _ := json.Marshal(OmniRuntimeInput{
				Omni: chain.OmniInput{
					Topology: chain.TopologySingle,
					Hops:     parsed.Nodes,
					Preset:   "allProxy",
				},
				ResolvedHosts: tc.resolved,
				TunStack:      "proxy_only",
			})
			prep, err := parseRuntimeOmni(rawReq)
			if err != nil {
				t.Fatalf("parseRuntimeOmni failed for %s: %v", tc.name, err)
			}
			for _, p := range prep.cfg.Proxies {
				p.Close()
			}
			if prep.policy.multiUDP != tc.wantMultiUDP {
				t.Fatalf("multiUDP mismatch for %s: got %v, want %v", tc.name, prep.policy.multiUDP, tc.wantMultiUDP)
			}
			var sp SocketProtector
			_ = sp.enableSessionPolicy(func(int) bool { return true }, prep.policy.endpoints, 1, prep.policy.multiUDP)
			if tc.wantTCPAddr != "" && !sp.destinationAllowed("tcp4", tc.wantTCPAddr) {
				t.Fatalf("expected TCP %s allowed for %s", tc.wantTCPAddr, tc.name)
			}
			if tc.wantUDPAddr != "" && !sp.destinationAllowed("udp4", tc.wantUDPAddr) {
				t.Fatalf("expected UDP %s allowed for %s", tc.wantUDPAddr, tc.name)
			}
			if sp.destinationAllowed("tcp4", "203.0.113.250:443") || sp.destinationAllowed("udp4", "203.0.113.250:53") {
				t.Fatalf("unexpected non-allowlisted destination permitted for %s", tc.name)
			}
		})
	}
}

func TestGostRelayChainAndControlledUDPModeAndBatchDelay(t *testing.T) {
	// 1. Live two-hop flow for Gost-Relay (TLS SOCKS5 relay)
	pair := newChainFixturePair(t, "gost-relay-ok")
	seed := httptest.NewTLSServer(nil)
	certs, frontCert := seed.TLS.Certificates, seed.Certificate()
	seed.Close()

	front := listenFixture(t, func(raw net.Conn) {
		secure := tls.Server(raw, &tls.Config{
			Certificates: certs,
			MinVersion:   tls.VersionTLS12,
			GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
				if hello.ServerName != "example.com" {
					return nil, fmt.Errorf("unexpected sni %s", hello.ServerName)
				}
				return nil, nil
			},
		})
		if err := secure.Handshake(); err != nil {
			return
		}
		user, pass, targetAddr, ok := readGostRelayV1Connect(secure)
		if !ok || user != "gost" || pass != "gost-secret" {
			_, _ = secure.Write([]byte{0x01, 0x02, 0x00, 0x00})
			return
		}
		if _, err := secure.Write([]byte{0x01, 0x00, 0x00, 0x00}); err != nil {
			return
		}
		pair.handler.NewConnection(context.Background(), secure, M.Metadata{Destination: M.ParseSocksaddr(targetAddr)})
	})
	gostPort := front.Addr().(*net.TCPAddr).Port
	gostYAML := fmt.Sprintf("proxies: [{name: gost1, type: gost-relay, server: example.com, port: %d, tls: true, username: gost, password: gost-secret}]", gostPort)
	assertTwoHopChainScenario(t, pair, gostYAML, frontCert, "exit-secret", true, true, false, "gost-relay-ok")

	// 2. Controlled UDP mode: default REJECT vs EnableUDP == true -> CHAIN_DESK_EXIT
	nodeParsed, err := subscription.Parse([]byte("ss://YWVzLTI1Ni1nY206cGFzczEyMw@198.51.100.55:8388#UDPTest"))
	if err != nil {
		t.Fatal(err)
	}
	for _, enableUDP := range []bool{false, true} {
		rawReq, _ := json.Marshal(OmniRuntimeInput{
			Omni: chain.OmniInput{
				Topology:  chain.TopologySingle,
				Hops:      nodeParsed.Nodes,
				Preset:    "allProxy",
				EnableUDP: enableUDP,
			},
			TunStack: "proxy_only",
		})
		prep, err := parseRuntimeOmni(rawReq)
		if err != nil {
			t.Fatal(err)
		}
		meta := &C.Metadata{NetWork: C.UDP, DstIP: netip.MustParseAddr("8.8.8.8"), DstPort: 443}
		matched := ""
		for _, r := range prep.cfg.Rules {
			if ok, adapterName := r.Match(meta, C.RuleMatchHelper{}); ok {
				matched = adapterName
				break
			}
		}
		for _, p := range prep.cfg.Proxies {
			p.Close()
		}
		want := "REJECT"
		if enableUDP {
			want = "CHAIN_DESK_EXIT"
		}
		if matched != want {
			t.Fatalf("EnableUDP=%v: UDP packet matched %q, want %q", enableUDP, matched, want)
		}
	}

	// 3. BatchMeasureDelay (inbound-less Real-Ping) against local TLS SOCKS5 proxy + local 204 HTTP server
	pingTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		_, _ = io.WriteString(w, "")
	}))
	t.Cleanup(pingTarget.Close)

	socksFront := listenFixture(t, func(raw net.Conn) {
		secure := tls.Server(raw, &tls.Config{Certificates: certs, MinVersion: tls.VersionTLS12})
		if secure.Handshake() != nil {
			return
		}
		addr, cmd, _, err := socks5.ServerHandshake(secure, auth.NewAuthenticator(nil))
		if err != nil || cmd != socks5.CmdConnect {
			return
		}
		remote, err := net.DialTimeout("tcp4", addr.String(), time.Second)
		if err == nil {
			relayFixture(secure, remote)
		}
	})
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: frontCert.Raw}))
	_ = ca.AddCertificate(certPEM)
	defer ca.ResetCertificate()
	_ = socketProtector.Enable(func(int) bool { return true })
	defer socketProtector.Block()

	pingNodes, err := subscription.Parse([]byte(fmt.Sprintf(
		"proxies:\n  - {name: GoodPing, type: socks5, server: 127.0.0.1, port: %d, tls: true}\n  - {name: DeadPing, type: socks5, server: 127.0.0.1, port: 1, tls: true}\n",
		socksFront.Addr().(*net.TCPAddr).Port,
	)))
	if err != nil {
		t.Fatal(err)
	}
	delays := BatchMeasureDelay(context.Background(), pingNodes.Nodes, pingTarget.URL, 4, 2*time.Second)
	if len(delays) != 2 || !delays[0].Healthy || delays[0].DelayMs <= 0 || delays[1].Healthy {
		t.Fatalf("unexpected BatchMeasureDelay results: %+v", delays)
	}
}

func TestAcquireStandalonePingDialerAndResolvedHosts(t *testing.T) {
	pingTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(pingTarget.Close)

	seed := httptest.NewTLSServer(nil)
	certs, frontCert := seed.TLS.Certificates, seed.Certificate()
	seed.Close()

	var observedSNI string
	socksFront := listenFixture(t, func(raw net.Conn) {
		secure := tls.Server(raw, &tls.Config{
			Certificates: certs,
			MinVersion:   tls.VersionTLS12,
			GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
				observedSNI = hello.ServerName
				return nil, nil
			},
		})
		if secure.Handshake() != nil {
			return
		}
		addr, cmd, _, err := socks5.ServerHandshake(secure, auth.NewAuthenticator(nil))
		if err != nil || cmd != socks5.CmdConnect {
			return
		}
		remote, err := net.DialTimeout("tcp4", addr.String(), time.Second)
		if err == nil {
			relayFixture(secure, remote)
		}
	})
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: frontCert.Raw}))
	_ = ca.AddCertificate(certPEM)
	defer ca.ResetCertificate()

	domainNodes, err := subscription.Parse([]byte(fmt.Sprintf(
		"proxies:\n  - {name: DomainResolved, type: socks5, server: example.com, port: %d, tls: true}\n",
		socksFront.Addr().(*net.TCPAddr).Port,
	)))
	if err != nil {
		t.Fatal(err)
	}

	// Simulate Android UI process where socketProtector has never been enabled (protect == nil)
	socketProtector.Block()
	blocked := BatchMeasureDelayWithResolvedHosts(
		context.Background(),
		domainNodes.Nodes,
		map[string]string{"example.com": "127.0.0.1"},
		pingTarget.URL,
		2,
		2*time.Second,
	)
	if len(blocked) != 1 || blocked[0].Healthy || blocked[0].ErrorCode != "PING_SOCKET_BLOCKED" {
		t.Fatalf("expected PING_SOCKET_BLOCKED before AcquireStandalonePingDialer, got %+v", blocked)
	}

	// Acquire standalone ping dialer (must allow dialing AND preserve SNI = example.com)
	release := AcquireStandalonePingDialer()
	okRes := BatchMeasureDelayWithResolvedHosts(
		context.Background(),
		domainNodes.Nodes,
		map[string]string{"example.com": "127.0.0.1"},
		pingTarget.URL,
		2,
		2*time.Second,
	)
	release()

	if len(okRes) != 1 || !okRes[0].Healthy || okRes[0].DelayMs <= 0 {
		t.Fatalf("expected healthy ping with AcquireStandalonePingDialer + resolvedHosts, got %+v", okRes)
	}
	if observedSNI != "example.com" {
		t.Fatalf("expected SNI preserved as example.com, got %q", observedSNI)
	}

	// Verify socketProtector returned to blocked state and global resolver stays nil
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, dialErr := (&net.Dialer{Control: socketProtector.Control}).DialContext(context.Background(), "tcp4", ln.Addr().String())
	if !errors.Is(dialErr, ErrSocketProtectionUnavailable) {
		t.Fatalf("expected socketProtector restored to blocked after release(), got %v", dialErr)
	}
	if resolver.DefaultResolver != nil {
		t.Fatalf("expected resolver.DefaultResolver to remain nil")
	}
}

func indentLines(s, prefix string) string {
	var out []byte
	for i := 0; i < len(s); i++ {
		out = append(out, s[i])
		if s[i] == '\n' && i+1 < len(s) {
			out = append(out, prefix...)
		}
	}
	return string(out)
}

func readGostRelayV1Connect(r io.Reader) (user, pass, target string, ok bool) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil || hdr[0] != 0x01 || hdr[1] != 0x01 {
		return "", "", "", false
	}
	featLen := int(hdr[2])<<8 | int(hdr[3])
	buf := make([]byte, featLen)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", "", "", false
	}
	off := 0
	for off+3 <= len(buf) {
		fType := buf[off]
		fLen := int(buf[off+1])<<8 | int(buf[off+2])
		off += 3
		if off+fLen > len(buf) {
			return "", "", "", false
		}
		val := buf[off : off+fLen]
		off += fLen
		switch fType {
		case 0x01: // UserAuth
			if len(val) < 2 {
				return "", "", "", false
			}
			uLen := int(val[0])
			if 1+uLen+1 > len(val) {
				return "", "", "", false
			}
			user = string(val[1 : 1+uLen])
			pLen := int(val[1+uLen])
			if 2+uLen+pLen > len(val) {
				return "", "", "", false
			}
			pass = string(val[2+uLen : 2+uLen+pLen])
		case 0x02: // Addr
			if len(val) < 4 {
				return "", "", "", false
			}
			switch val[0] {
			case 0x01:
				if len(val) != 7 {
					return "", "", "", false
				}
				ip := net.IP(val[1:5]).String()
				port := int(val[5])<<8 | int(val[6])
				target = fmt.Sprintf("%s:%d", ip, port)
			case 0x03:
				dLen := int(val[1])
				if len(val) != 2+dLen+2 {
					return "", "", "", false
				}
				host := string(val[2 : 2+dLen])
				port := int(val[2+dLen])<<8 | int(val[3+dLen])
				target = fmt.Sprintf("%s:%d", host, port)
			}
		}
	}
	return user, pass, target, target != ""
}
