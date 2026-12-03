package engine

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/subscription"
	"github.com/coder/websocket"
	"github.com/metacubex/mihomo/component/auth"
	"github.com/metacubex/mihomo/component/ca"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/transport/anytls/padding"
	anytlssess "github.com/metacubex/mihomo/transport/anytls/session"
	"github.com/metacubex/mihomo/transport/socks5"
	"github.com/metacubex/mihomo/transport/trojan"
	"github.com/metacubex/mihomo/tunnel"
	vmess "github.com/metacubex/sing-vmess"
	"github.com/metacubex/sing-vmess/vless"
	M "github.com/metacubex/sing/common/metadata"
	"golang.org/x/crypto/ssh"
)

func TestVLESSWebSocketChainPreservesDomainHostAndRejectsFailures(t *testing.T) {
	var targetHits, exitHits atomic.Int32
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		io.WriteString(w, "vless-chain-ok")
	}))
	t.Cleanup(target.Close)
	exit := listenFixture(t, func(connection net.Conn) {
		address, command, _, err := socks5.ServerHandshake(connection, auth.NewAuthenticator([]auth.AuthUser{{User: "fixture", Pass: "exit-secret"}}))
		if err != nil || command != socks5.CmdConnect || address.String() != target.Listener.Addr().String() {
			return
		}
		exitHits.Add(1)
		remote, err := net.DialTimeout("tcp4", target.Listener.Addr().String(), time.Second)
		if err == nil {
			relayFixture(connection, remote)
		}
	})
	handler := &frontFixture{exit: exit.Addr().String()}
	service := vless.NewService[string](nil, handler)
	service.UpdateUsers([]string{"fixture"}, []string{"11111111-1111-1111-1111-111111111111"}, []string{""})
	front := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.com" || r.URL.Path != "/fixture" {
			http.NotFound(w, r)
			return
		}
		connection, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer connection.CloseNow()
		stream := websocket.NetConn(r.Context(), connection, websocket.MessageBinary)
		stream.SetDeadline(time.Now().Add(3 * time.Second))
		service.NewConnection(r.Context(), stream, M.Metadata{})
	}))
	t.Cleanup(front.Close)
	rootCAs := x509.NewCertPool()
	rootCAs.AddCert(target.Certificate())
	for _, scenario := range []string{"default-host", "explicit-host", "wrong-front-identity", "wrong-exit-auth", "protect-denied", "front-down"} {
		t.Run(scenario, func(t *testing.T) {
			if scenario == "front-down" {
				front.Close()
			}
			source := fmt.Sprintf("proxies: [{type: vless, server: example.com, port: %d, uuid: 11111111-1111-1111-1111-111111111111, tls: true, network: ws, ws-opts: {path: /fixture%s}%s}]", front.Listener.Addr().(*net.TCPAddr).Port,
				map[bool]string{true: ", headers: {Host: example.com}"}[scenario == "explicit-host"],
				map[bool]string{true: ", servername: wrong.example"}[scenario == "wrong-front-identity"])
			parsed, err := subscription.Parse([]byte(source))
			if err != nil {
				t.Fatal(err)
			}
			input := runtimeChainInput{
				Input:     chain.Input{Front: parsed.Nodes[0], Exit: chain.Endpoint{Host: "127.0.0.1", Port: exit.Addr().(*net.TCPAddr).Port, Username: "fixture", Password: "exit-secret"}, Preset: "allProxy"},
				FrontIPv4: "127.0.0.1", ExitIPv4: "127.0.0.1",
			}
			if scenario == "wrong-exit-auth" {
				input.Input.Exit.Password = "wrong"
			}
			certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: front.Certificate().Raw})
			if err := ca.AddCertificate(string(certificate)); err != nil {
				t.Fatal(err)
			}
			defer ca.ResetCertificate()
			encoded, _ := json.Marshal(input)
			id, err := startConfiguredSession(encoded, ownedPipe(t), func() (io.Closer, error) { return &countedTunnel{}, nil }, func(int) bool { return scenario != "protect-denied" }, parseRuntimeChain)
			if err != nil {
				t.Fatal(err)
			}
			defer StopSession(id)
			if err := ca.AddCertificate(string(certificate)); err != nil {
				t.Fatal(err)
			}
			client := fixedExitHTTPClient(t, rootCAs)
			targetBefore, exitBefore, frontBefore := targetHits.Load(), exitHits.Load(), handler.hits.Load()
			response, err := client.Get(target.URL)
			if response != nil {
				defer response.Body.Close()
			}
			if scenario == "default-host" || scenario == "explicit-host" {
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(response.Body)
				if err != nil || string(body) != "vless-chain-ok" || targetHits.Load() != targetBefore+1 || exitHits.Load() != exitBefore+1 || handler.hits.Load() != frontBefore+1 {
					t.Fatal("HTTPS did not traverse both constrained hops")
				}
			} else if err == nil || targetHits.Load() != targetBefore {
				t.Fatal("failed chain reached the target")
			}
			if (scenario == "protect-denied" || scenario == "wrong-front-identity") && handler.hits.Load() != frontBefore {
				t.Fatal("failed protection or trust reached front protocol")
			}
		})
	}
}

func fixedExitHTTPClient(t *testing.T, roots *x509.CertPool) *http.Client {
	t.Helper()
	transport := &http.Transport{
		DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			value, _ := strconv.ParseUint(port, 10, 16)
			return tunnel.Proxies()["CHAIN_DESK_EXIT"].DialContext(ctx, &C.Metadata{NetWork: C.TCP, DstIP: netip.MustParseAddr(host), DstPort: uint16(value)})
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 2 * time.Second}
}

func TestTLSSocksFrontPreservesDomainSNI(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		io.WriteString(w, "tls-socks-chain-ok")
	}))
	t.Cleanup(target.Close)
	exit := listenFixture(t, func(connection net.Conn) {
		address, command, _, err := socks5.ServerHandshake(connection, auth.NewAuthenticator([]auth.AuthUser{{User: "fixture", Pass: "exit-secret"}}))
		if err != nil || command != socks5.CmdConnect || address.String() != target.Listener.Addr().String() {
			return
		}
		remote, err := net.DialTimeout("tcp4", target.Listener.Addr().String(), time.Second)
		if err == nil {
			relayFixture(connection, remote)
		}
	})
	seed := httptest.NewTLSServer(nil)
	certificates, certificate := seed.TLS.Certificates, seed.Certificate()
	seed.Close()
	tlsConfig := &tls.Config{Certificates: certificates, MinVersion: tls.VersionTLS12,
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			if hello.ServerName != "example.com" {
				return nil, fmt.Errorf("unexpected fixture SNI")
			}
			return nil, nil
		},
	}
	handler := &frontFixture{exit: exit.Addr().String()}
	front := listenFixture(t, func(connection net.Conn) {
		secure := tls.Server(connection, tlsConfig)
		if err := secure.Handshake(); err != nil {
			return
		}
		address, command, _, err := socks5.ServerHandshake(secure, auth.NewAuthenticator([]auth.AuthUser{{User: "front", Pass: "front-secret"}}))
		if err != nil || command != socks5.CmdConnect || address.String() != exit.Addr().String() {
			return
		}
		handler.NewConnection(context.Background(), secure, M.Metadata{Destination: M.ParseSocksaddr(address.String())})
	})
	rootCAs := x509.NewCertPool()
	rootCAs.AddCert(target.Certificate())
	for _, scenario := range []string{"retained-sni", "wrong-sni"} {
		t.Run(scenario, func(t *testing.T) {
			sni := ""
			if scenario == "wrong-sni" {
				sni = ", sni: wrong.example"
			}
			source := fmt.Sprintf("proxies: [{type: socks5, server: example.com, port: %d, tls: true, username: front, password: front-secret%s}]", front.Addr().(*net.TCPAddr).Port, sni)
			parsed, err := subscription.Parse([]byte(source))
			if err != nil {
				t.Fatal(err)
			}
			input := runtimeChainInput{Input: chain.Input{Front: parsed.Nodes[0], Exit: chain.Endpoint{Host: "127.0.0.1", Port: exit.Addr().(*net.TCPAddr).Port, Username: "fixture", Password: "exit-secret"}, Preset: "allProxy"}, FrontIPv4: "127.0.0.1", ExitIPv4: "127.0.0.1"}
			ca.AddCertificate(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Raw})))
			defer ca.ResetCertificate()
			encoded, _ := json.Marshal(input)
			id, err := startConfiguredSession(encoded, ownedPipe(t), func() (io.Closer, error) { return &countedTunnel{}, nil }, func(int) bool { return true }, parseRuntimeChain)
			if err != nil {
				t.Fatal(err)
			}
			defer StopSession(id)
			before := targetHits.Load()
			response, err := fixedExitHTTPClient(t, rootCAs).Get(target.URL)
			if response != nil {
				defer response.Body.Close()
			}
			if scenario == "retained-sni" {
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(response.Body)
				if err != nil || string(body) != "tls-socks-chain-ok" || targetHits.Load() != before+1 || handler.hits.Load() == 0 {
					t.Fatal("TLS SOCKS front did not carry the fixed-exit request")
				}
			} else if err == nil || targetHits.Load() != before {
				t.Fatal("wrong front SNI reached target")
			}
		})
	}
}

type bufferedNetConn struct {
	net.Conn
	r io.Reader
}

func (b bufferedNetConn) Read(p []byte) (int, error) { return b.r.Read(p) }

type chainFixturePair struct {
	target     *httptest.Server
	targetHits *atomic.Int32
	exit       net.Listener
	exitHits   *atomic.Int32
	handler    *frontFixture
	rootCAs    *x509.CertPool
}

func newChainFixturePair(t *testing.T, marker string) chainFixturePair {
	t.Helper()
	var targetHits, exitHits atomic.Int32
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		io.WriteString(w, marker)
	}))
	t.Cleanup(target.Close)
	targetAddr := target.Listener.Addr().String()
	exit := listenFixture(t, func(connection net.Conn) {
		address, command, _, err := socks5.ServerHandshake(connection, auth.NewAuthenticator([]auth.AuthUser{{User: "fixture", Pass: "exit-secret"}}))
		if err != nil || command != socks5.CmdConnect || address.String() != targetAddr {
			return
		}
		exitHits.Add(1)
		remote, err := net.DialTimeout("tcp4", targetAddr, time.Second)
		if err == nil {
			relayFixture(connection, remote)
		}
	})
	rootCAs := x509.NewCertPool()
	rootCAs.AddCert(target.Certificate())
	return chainFixturePair{
		target:     target,
		targetHits: &targetHits,
		exit:       exit,
		exitHits:   &exitHits,
		handler:    &frontFixture{exit: exit.Addr().String()},
		rootCAs:    rootCAs,
	}
}

func assertTwoHopChainScenario(t *testing.T, pair chainFixturePair, yamlSource string, frontCert *x509.Certificate, exitPass string, allowProtect bool, expectHealthy bool, expectFrontZero bool, wantBody string) {
	t.Helper()
	parsed, err := subscription.Parse([]byte(yamlSource))
	if err != nil || len(parsed.Nodes) != 1 || parsed.Nodes[0].Rejection != "" {
		t.Fatalf("fixture parse failed: %+v (%v)", parsed, err)
	}
	input := runtimeChainInput{
		Input: chain.Input{
			Front:  parsed.Nodes[0],
			Exit:   chain.Endpoint{Host: "127.0.0.1", Port: pair.exit.Addr().(*net.TCPAddr).Port, Username: "fixture", Password: exitPass},
			Preset: "allProxy",
		},
		FrontIPv4: "127.0.0.1", ExitIPv4: "127.0.0.1",
	}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: frontCert.Raw}))
	if err := ca.AddCertificate(certPEM); err != nil {
		t.Fatal(err)
	}
	defer ca.ResetCertificate()
	encoded, _ := json.Marshal(input)
	id, err := startConfiguredSession(encoded, ownedPipe(t), func() (io.Closer, error) { return &countedTunnel{}, nil }, func(int) bool { return allowProtect }, parseRuntimeChain)
	if err != nil {
		t.Fatal(err)
	}
	defer StopSession(id)
	if err := ca.AddCertificate(certPEM); err != nil {
		t.Fatal(err)
	}
	targetBefore, exitBefore, frontBefore := pair.targetHits.Load(), pair.exitHits.Load(), pair.handler.hits.Load()
	response, err := fixedExitHTTPClient(t, pair.rootCAs).Get(pair.target.URL)
	if response != nil {
		defer response.Body.Close()
	}
	if expectHealthy {
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(response.Body)
		if readErr != nil || string(body) != wantBody || pair.targetHits.Load() != targetBefore+1 || pair.exitHits.Load() != exitBefore+1 || pair.handler.hits.Load() != frontBefore+1 {
			t.Fatalf("two-hop HTTPS mismatch: body=%q err=%v target=%d->%d exit=%d->%d front=%d->%d",
				string(body), readErr, targetBefore, pair.targetHits.Load(), exitBefore, pair.exitHits.Load(), frontBefore, pair.handler.hits.Load())
		}
	} else {
		if err == nil || pair.targetHits.Load() != targetBefore {
			t.Fatal("failed chain reached target")
		}
		if expectFrontZero && pair.handler.hits.Load() != frontBefore {
			t.Fatal("failed protection or trust reached front handler")
		}
	}
}

func TestTrojanTCPAndWSChainPreservesIdentityAndBlocksFailures(t *testing.T) {
	pair := newChainFixturePair(t, "trojan-chain-ok")
	seed := httptest.NewTLSServer(nil)
	certs, frontCert := seed.TLS.Certificates, seed.Certificate()
	seed.Close()
	expectedKey := trojan.Key("front-secret")
	serveTrojanStream := func(conn net.Conn) {
		header := make([]byte, trojan.KeyLength+2)
		if _, err := io.ReadFull(conn, header); err != nil {
			return
		}
		if !bytes.Equal(header[:trojan.KeyLength], expectedKey[:]) || header[trojan.KeyLength] != '\r' || header[trojan.KeyLength+1] != '\n' {
			return
		}
		var cmd [1]byte
		if _, err := io.ReadFull(conn, cmd[:]); err != nil || cmd[0] != trojan.CommandTCP {
			return
		}
		addr, err := socks5.ReadAddr0(conn)
		if err != nil {
			return
		}
		var crlf [2]byte
		if _, err := io.ReadFull(conn, crlf[:]); err != nil {
			return
		}
		pair.handler.NewConnection(context.Background(), conn, M.Metadata{Destination: M.ParseSocksaddr(addr.String())})
	}
	tcpFront := listenFixture(t, func(raw net.Conn) {
		tlsConfig := &tls.Config{
			Certificates: certs, MinVersion: tls.VersionTLS12,
			GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
				if hello.ServerName != "example.com" {
					return nil, fmt.Errorf("unexpected sni")
				}
				return nil, nil
			},
		}
		secure := tls.Server(raw, tlsConfig)
		if err := secure.Handshake(); err != nil {
			return
		}
		serveTrojanStream(secure)
	})
	wsFront := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.com" || r.URL.Path != "/trojan-ws" {
			http.NotFound(w, r)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		stream := websocket.NetConn(r.Context(), conn, websocket.MessageBinary)
		stream.SetDeadline(time.Now().Add(3 * time.Second))
		serveTrojanStream(stream)
	}))
	t.Cleanup(wsFront.Close)

	tcpPort := tcpFront.Addr().(*net.TCPAddr).Port
	wsPort := wsFront.Listener.Addr().(*net.TCPAddr).Port
	for _, sc := range []struct {
		name, yaml, exitPass string
		cert                 *x509.Certificate
		protect, ok, zero    bool
	}{
		{"tcp-healthy", fmt.Sprintf("proxies: [{type: trojan, server: example.com, port: %d, password: front-secret}]", tcpPort), "exit-secret", frontCert, true, true, false},
		{"ws-healthy", fmt.Sprintf("proxies: [{type: trojan, server: example.com, port: %d, password: front-secret, network: ws, ws-opts: {path: /trojan-ws}}]", wsPort), "exit-secret", wsFront.Certificate(), true, true, false},
		{"wrong-password", fmt.Sprintf("proxies: [{type: trojan, server: example.com, port: %d, password: wrong}]", tcpPort), "exit-secret", frontCert, true, false, true},
		{"wrong-sni", fmt.Sprintf("proxies: [{type: trojan, server: example.com, port: %d, password: front-secret, sni: bad.example}]", tcpPort), "exit-secret", frontCert, true, false, true},
		{"wrong-exit-auth", fmt.Sprintf("proxies: [{type: trojan, server: example.com, port: %d, password: front-secret}]", tcpPort), "wrong", frontCert, true, false, false},
		{"protect-denied", fmt.Sprintf("proxies: [{type: trojan, server: example.com, port: %d, password: front-secret}]", tcpPort), "exit-secret", frontCert, false, false, true},
	} {
		t.Run(sc.name, func(t *testing.T) {
			assertTwoHopChainScenario(t, pair, sc.yaml, sc.cert, sc.exitPass, sc.protect, sc.ok, sc.zero, "trojan-chain-ok")
		})
	}
}

func TestHTTPSProxyFrontCarriesFixedExitAndRejectsFailures(t *testing.T) {
	pair := newChainFixturePair(t, "https-proxy-ok")
	seed := httptest.NewTLSServer(nil)
	certs, frontCert := seed.TLS.Certificates, seed.Certificate()
	seed.Close()
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("front:front-secret"))
	front := listenFixture(t, func(raw net.Conn) {
		secure := tls.Server(raw, &tls.Config{
			Certificates: certs, MinVersion: tls.VersionTLS12,
			GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
				if hello.ServerName != "example.com" {
					return nil, fmt.Errorf("unexpected sni")
				}
				return nil, nil
			},
		})
		if err := secure.Handshake(); err != nil {
			return
		}
		reader := bufio.NewReader(secure)
		req, err := http.ReadRequest(reader)
		if err != nil || req.Method != http.MethodConnect || req.Host != pair.exit.Addr().String() || req.Header.Get("Proxy-Authorization") != wantAuth {
			io.WriteString(secure, "HTTP/1.1 407 Proxy Authentication Required\r\n\r\n")
			return
		}
		if _, err := io.WriteString(secure, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			return
		}
		pair.handler.NewConnection(context.Background(), bufferedNetConn{Conn: secure, r: reader}, M.Metadata{Destination: M.ParseSocksaddr(req.Host)})
	})
	port := front.Addr().(*net.TCPAddr).Port
	for _, sc := range []struct {
		name, pass, sni, exitPass string
		protect, ok, zero         bool
	}{
		{"healthy", "front-secret", "", "exit-secret", true, true, false},
		{"wrong-auth", "wrong", "", "exit-secret", true, false, true},
		{"wrong-sni", "front-secret", ", sni: wrong.example", "exit-secret", true, false, true},
		{"wrong-exit-auth", "front-secret", "", "wrong", true, false, false},
		{"protect-denied", "front-secret", "", "exit-secret", false, false, true},
	} {
		t.Run(sc.name, func(t *testing.T) {
			yamlSrc := fmt.Sprintf("proxies: [{type: http, server: example.com, port: %d, tls: true, username: front, password: %s%s}]", port, sc.pass, sc.sni)
			assertTwoHopChainScenario(t, pair, yamlSrc, frontCert, sc.exitPass, sc.protect, sc.ok, sc.zero, "https-proxy-ok")
		})
	}
}

func TestSSHFrontWithHostKeyCarriesFixedExitAndBlocksFailures(t *testing.T) {
	pair := newChainFixturePair(t, "ssh-chain-ok")
	_, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(privKey)
	if err != nil {
		t.Fatal(err)
	}
	goodHostKey := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	otherSSHPub, _ := ssh.NewPublicKey(otherPub)
	wrongHostKey := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(otherSSHPub)))
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == "front" && string(pass) == "front-secret" {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
	}
	cfg.AddHostKey(signer)
	front := listenFixture(t, func(raw net.Conn) {
		serverConn, chans, reqs, err := ssh.NewServerConn(raw, cfg)
		if err != nil {
			return
		}
		defer serverConn.Close()
		go ssh.DiscardRequests(reqs)
		for newChan := range chans {
			if newChan.ChannelType() != "direct-tcpip" {
				newChan.Reject(ssh.UnknownChannelType, "unsupported")
				continue
			}
			var target struct {
				Host       string
				Port       uint32
				OriginHost string
				OriginPort uint32
			}
			if err := ssh.Unmarshal(newChan.ExtraData(), &target); err != nil {
				newChan.Reject(ssh.Prohibited, "bad")
				continue
			}
			ch, chReqs, err := newChan.Accept()
			if err != nil {
				continue
			}
			go ssh.DiscardRequests(chReqs)
			dest := net.JoinHostPort(target.Host, strconv.Itoa(int(target.Port)))
			go func() {
				defer ch.Close()
				remote, err := net.DialTimeout("tcp4", pair.exit.Addr().String(), time.Second)
				if err != nil || dest != pair.exit.Addr().String() {
					return
				}
				pair.handler.hits.Add(1)
				done := make(chan struct{})
				go func() { io.Copy(remote, ch); remote.Close(); close(done) }()
				io.Copy(ch, remote)
				ch.Close()
				<-done
			}()
		}
	})
	seed := httptest.NewTLSServer(nil)
	dummyCert := seed.Certificate()
	seed.Close()
	port := front.Addr().(*net.TCPAddr).Port
	for _, sc := range []struct {
		name, pass, hostKey, exitPass string
		protect, ok, zero             bool
	}{
		{"healthy", "front-secret", goodHostKey, "exit-secret", true, true, false},
		{"wrong-host-key", "front-secret", wrongHostKey, "exit-secret", true, false, true},
		{"wrong-password", "wrong", goodHostKey, "exit-secret", true, false, true},
		{"wrong-exit-auth", "front-secret", goodHostKey, "wrong", true, false, false},
		{"protect-denied", "front-secret", goodHostKey, "exit-secret", false, false, true},
	} {
		t.Run(sc.name, func(t *testing.T) {
			yamlSrc := fmt.Sprintf("proxies: [{type: ssh, server: 127.0.0.1, port: %d, username: front, password: %s, host-key: ['%s']}]", port, sc.pass, sc.hostKey)
			assertTwoHopChainScenario(t, pair, yamlSrc, dummyCert, sc.exitPass, sc.protect, sc.ok, sc.zero, "ssh-chain-ok")
		})
	}
}

func TestVMessTLSWebSocketPreservesHostAndRejectsFailures(t *testing.T) {
	pair := newChainFixturePair(t, "vmess-ws-ok")
	uuid := "22222222-2222-2222-2222-222222222222"
	service := vmess.NewService[string](pair.handler, vmess.ServiceWithDisableHeaderProtection())
	if err := service.UpdateUsers([]string{"fixture"}, []string{uuid}, []int{0}); err != nil {
		t.Fatal(err)
	}
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.Close() })
	front := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.com" || r.URL.Path != "/vmess-ws" {
			http.NotFound(w, r)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		stream := websocket.NetConn(r.Context(), conn, websocket.MessageBinary)
		stream.SetDeadline(time.Now().Add(3 * time.Second))
		service.NewConnection(r.Context(), stream, M.Metadata{})
	}))
	t.Cleanup(front.Close)
	port := front.Listener.Addr().(*net.TCPAddr).Port
	for _, sc := range []struct {
		name, extra, exitPass string
		protect, ok, zero     bool
	}{
		{"default-host", "", "exit-secret", true, true, false},
		{"explicit-host", ", headers: {Host: example.com}", "exit-secret", true, true, false},
		{"wrong-sni", ", headers: {Host: bad.example}", "exit-secret", true, false, true},
		{"wrong-exit-auth", "", "wrong", true, false, false},
		{"protect-denied", "", "exit-secret", false, false, true},
	} {
		t.Run(sc.name, func(t *testing.T) {
			yamlSrc := fmt.Sprintf("proxies: [{type: vmess, server: example.com, port: %d, uuid: %s, alterId: 0, cipher: auto, tls: true, network: ws, ws-opts: {path: /vmess-ws%s}}]", port, uuid, sc.extra)
			assertTwoHopChainScenario(t, pair, yamlSrc, front.Certificate(), sc.exitPass, sc.protect, sc.ok, sc.zero, "vmess-ws-ok")
		})
	}
}

func TestAnyTLSChainCarriesFixedExitAndBlocksFailures(t *testing.T) {
	pair := newChainFixturePair(t, "anytls-chain-ok")
	seed := httptest.NewTLSServer(nil)
	certs, frontCert := seed.TLS.Certificates, seed.Certificate()
	seed.Close()
	wantPW := sha256.Sum256([]byte("front-secret"))
	var padFactory atomic.Pointer[padding.PaddingFactory]
	padding.UpdatePaddingScheme(padding.DefaultPaddingScheme, &padFactory)

	front := listenFixture(t, func(raw net.Conn) {
		secure := tls.Server(raw, &tls.Config{
			Certificates: certs, MinVersion: tls.VersionTLS12,
			GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
				if hello.ServerName != "example.com" {
					return nil, fmt.Errorf("unexpected sni")
				}
				return nil, nil
			},
		})
		if err := secure.Handshake(); err != nil {
			return
		}
		var pw [32]byte
		if _, err := io.ReadFull(secure, pw[:]); err != nil || pw != wantPW {
			return
		}
		var padLenBuf [2]byte
		if _, err := io.ReadFull(secure, padLenBuf[:]); err != nil {
			return
		}
		padLen := int(binary.BigEndian.Uint16(padLenBuf[:]))
		if padLen > 0 {
			if _, err := io.CopyN(io.Discard, secure, int64(padLen)); err != nil {
				return
			}
		}
		sess := anytlssess.NewServerSession(secure, func(stream *anytlssess.Stream) {
			go func() {
				defer stream.Close()
				dest, err := M.SocksaddrSerializer.ReadAddrPort(stream)
				if err != nil {
					return
				}
				pair.handler.NewConnection(context.Background(), stream, M.Metadata{Destination: dest})
			}()
		}, &padFactory)
		defer sess.Close()
		sess.Run()
	})
	port := front.Addr().(*net.TCPAddr).Port
	for _, sc := range []struct {
		name, pass, sni, exitPass string
		protect, trust, ok, zero  bool
	}{
		{"healthy", "front-secret", "", "exit-secret", true, true, true, false},
		{"skip-cert-verify-ignored-when-trusted", "front-secret", ", skip-cert-verify: true", "exit-secret", true, true, true, false},
		{"skip-cert-verify-ignored-when-untrusted", "front-secret", ", skip-cert-verify: true", "exit-secret", true, false, false, true},
		{"wrong-password", "wrong", "", "exit-secret", true, true, false, true},
		{"wrong-sni", "front-secret", ", sni: wrong.example", "exit-secret", true, true, false, true},
		{"wrong-exit-auth", "front-secret", "", "wrong", true, true, false, false},
		{"protect-denied", "front-secret", "", "exit-secret", false, true, false, true},
	} {
		t.Run(sc.name, func(t *testing.T) {
			yamlSrc := fmt.Sprintf("proxies: [{type: anytls, server: example.com, port: %d, password: %s%s}]", port, sc.pass, sc.sni)
			if !sc.trust {
				parsed, err := subscription.Parse([]byte(yamlSrc))
				if err != nil || len(parsed.Nodes) != 1 || parsed.Nodes[0].Rejection != "" {
					t.Fatalf("fixture parse failed: %+v (%v)", parsed, err)
				}
				input := runtimeChainInput{
					Input:     chain.Input{Front: parsed.Nodes[0], Exit: chain.Endpoint{Host: "127.0.0.1", Port: pair.exit.Addr().(*net.TCPAddr).Port, Username: "fixture", Password: sc.exitPass}, Preset: "allProxy"},
					FrontIPv4: "127.0.0.1", ExitIPv4: "127.0.0.1",
				}
				encoded, _ := json.Marshal(input)
				id, err := startConfiguredSession(encoded, ownedPipe(t), func() (io.Closer, error) { return &countedTunnel{}, nil }, func(int) bool { return sc.protect }, parseRuntimeChain)
				if err != nil {
					t.Fatal(err)
				}
				defer StopSession(id)
				targetBefore, exitBefore, frontBefore := pair.targetHits.Load(), pair.exitHits.Load(), pair.handler.hits.Load()
				response, err := fixedExitHTTPClient(t, pair.rootCAs).Get(pair.target.URL)
				if response != nil {
					defer response.Body.Close()
				}
				if err == nil || pair.targetHits.Load() != targetBefore || pair.exitHits.Load() != exitBefore || pair.handler.hits.Load() != frontBefore {
					t.Fatalf("untrusted front TLS bypassed with skip-cert-verify: true")
				}
				if code := probeFailureCode(err); code != "PROBE_TLS_FAILED" {
					t.Fatalf("expected PROBE_TLS_FAILED for untrusted front cert, got %q (err=%v)", code, err)
				}
				return
			}
			assertTwoHopChainScenario(t, pair, yamlSrc, frontCert, sc.exitPass, sc.protect, sc.ok, sc.zero, "anytls-chain-ok")
		})
	}
}
