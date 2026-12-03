package engine

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/subscription"
	"github.com/gofrs/uuid/v5"
	"github.com/metacubex/mihomo/adapter/inbound"
	"github.com/metacubex/mihomo/component/auth"
	"github.com/metacubex/mihomo/component/ca"
	"github.com/metacubex/mihomo/component/dialer"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/transport/socks5"
	"github.com/metacubex/mihomo/transport/tuic"
	"github.com/metacubex/quic-go"
	"github.com/metacubex/sing-quic/hysteria2"
	"github.com/metacubex/sing/common/logger"
	M "github.com/metacubex/sing/common/metadata"
	metaTLS "github.com/metacubex/tls"
)

func TestHysteria2FixedExitCarriesHTTPSAndBlocksFailures(t *testing.T) {
	var targetHits, exitHits atomic.Int32
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { targetHits.Add(1); io.WriteString(w, "quic-chain-ok") }))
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
	seed := httptest.NewTLSServer(nil)
	certificate, keyPair := seed.Certificate(), seed.TLS.Certificates[0]
	seed.Close()
	handler := &frontFixture{exit: exit.Addr().String()}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	service, err := hysteria2.NewService[string](hysteria2.ServiceOptions{
		Context: ctx, Logger: logger.NOP(), Handler: handler, UDPDisabled: true,
		TLSConfig: &metaTLS.Config{Certificates: []metaTLS.Certificate{{Certificate: keyPair.Certificate, PrivateKey: keyPair.PrivateKey}}, MinVersion: metaTLS.VersionTLS13},
	})
	if err != nil {
		t.Fatal(err)
	}
	service.UpdateUsers([]string{"fixture"}, []string{"front-secret"})
	front, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer front.Close()
	if err := service.Start(front); err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	port := front.LocalAddr().(*net.UDPAddr).Port
	rootCAs := x509.NewCertPool()
	rootCAs.AddCert(target.Certificate())
	for _, scenario := range []string{"healthy", "wrong-front-auth", "wrong-front-identity", "wrong-exit-auth", "protect-denied", "front-down"} {
		t.Run(scenario, func(t *testing.T) {
			if scenario == "front-down" {
				service.Close()
				front.Close()
			}
			password, sni := "front-secret", "example.com"
			if scenario == "wrong-front-auth" {
				password = "wrong"
			}
			if scenario == "wrong-front-identity" {
				sni = "wrong.example"
			}
			source := fmt.Sprintf("proxies: [{type: hysteria2, server: example.com, port: %d, password: %s, sni: %s}]", port, password, sni)
			parsed, err := subscription.Parse([]byte(source))
			if err != nil {
				t.Fatal(err)
			}
			input := runtimeChainInput{Input: chain.Input{Front: parsed.Nodes[0], Exit: chain.Endpoint{Host: "127.0.0.1", Port: exit.Addr().(*net.TCPAddr).Port, Username: "fixture", Password: "exit-secret"}, Preset: "allProxy"}, FrontIPv4: "127.0.0.1", ExitIPv4: "127.0.0.1"}
			if scenario == "wrong-exit-auth" {
				input.Input.Exit.Password = "wrong"
			}
			if err := ca.AddCertificate(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Raw}))); err != nil {
				t.Fatal(err)
			}
			defer ca.ResetCertificate()
			encoded, _ := json.Marshal(input)
			var protectCalls atomic.Int32
			id, err := startConfiguredSession(encoded, ownedPipe(t), func() (io.Closer, error) { return &countedTunnel{}, nil }, func(int) bool { protectCalls.Add(1); return scenario != "protect-denied" }, parseRuntimeChain)
			if err != nil {
				t.Fatal(err)
			}
			defer StopSession(id)
			before, frontBefore, exitBefore := targetHits.Load(), handler.hits.Load(), exitHits.Load()
			response, err := fixedExitHTTPClient(t, rootCAs).Get(target.URL)
			if response != nil {
				defer response.Body.Close()
			}
			if scenario == "healthy" {
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(response.Body)
				if err != nil || string(body) != "quic-chain-ok" || targetHits.Load() != before+1 || handler.hits.Load() != frontBefore+1 || exitHits.Load() != exitBefore+1 || protectCalls.Load() == 0 {
					t.Fatal("protected QUIC front did not carry HTTPS through fixed exit")
				}
			} else if err == nil || targetHits.Load() != before {
				t.Fatal("failed QUIC chain reached target")
			}
			if scenario == "protect-denied" && handler.hits.Load() != frontBefore {
				t.Fatal("failed protection reached the QUIC front")
			}
		})
	}
}

func TestHysteria2PortHoppingAuthorizesRangeAndRejectsOtherPorts(t *testing.T) {
	pair := newChainFixturePair(t, "hy2-hop-ok")
	seed := httptest.NewTLSServer(nil)
	certificate, keyPair := seed.Certificate(), seed.TLS.Certificates[0]
	seed.Close()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	service, err := hysteria2.NewService[string](hysteria2.ServiceOptions{
		Context: ctx, Logger: logger.NOP(), Handler: pair.handler, UDPDisabled: true,
		TLSConfig: &metaTLS.Config{Certificates: []metaTLS.Certificate{{Certificate: keyPair.Certificate, PrivateKey: keyPair.PrivateKey}}, MinVersion: metaTLS.VersionTLS13},
	})
	if err != nil {
		t.Fatal(err)
	}
	service.UpdateUsers([]string{"fixture"}, []string{"front-secret"})
	front1, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer front1.Close()
	if err := service.Start(front1); err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	unauthorized, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer unauthorized.Close()

	hopPort := front1.LocalAddr().(*net.UDPAddr).Port
	source := fmt.Sprintf("proxies: [{type: hysteria2, server: example.com, port: %d, ports: '%d', hop-interval: '30', password: front-secret, sni: example.com}]", hopPort, hopPort)
	parsed, err := subscription.Parse([]byte(source))
	if err != nil || parsed.Nodes[0].Rejection != "" {
		t.Fatalf("hysteria2 ports parse failed: %+v (%v)", parsed, err)
	}
	input := runtimeChainInput{
		Input:     chain.Input{Front: parsed.Nodes[0], Exit: chain.Endpoint{Host: "127.0.0.1", Port: pair.exit.Addr().(*net.TCPAddr).Port, Username: "fixture", Password: "exit-secret"}, Preset: "allProxy"},
		FrontIPv4: "127.0.0.1", ExitIPv4: "127.0.0.1",
	}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Raw}))
	ca.AddCertificate(certPEM)
	defer ca.ResetCertificate()
	encoded, _ := json.Marshal(input)
	id, err := startConfiguredSession(encoded, ownedPipe(t), func() (io.Closer, error) { return &countedTunnel{}, nil }, func(int) bool { return true }, parseRuntimeChain)
	if err != nil {
		t.Fatal(err)
	}
	defer StopSession(id)
	ca.AddCertificate(certPEM)
	if _, err := dialer.ListenPacket(context.Background(), "udp4", "127.0.0.1:0", netip.MustParseAddrPort(unauthorized.LocalAddr().String())); !errors.Is(err, ErrSocketDestinationRejected) {
		t.Fatalf("unauthorized UDP port allowed during port-hopping session: %v", err)
	}
	response, err := fixedExitHTTPClient(t, pair.rootCAs).Get(pair.target.URL)
	if response != nil {
		defer response.Body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	if string(body) != "hy2-hop-ok" || pair.targetHits.Load() != 1 || pair.exitHits.Load() != 1 || pair.handler.hits.Load() != 1 {
		t.Fatal("port-hopping hysteria2 failed two-hop verification")
	}
}

func TestTUICv5FixedExitCarriesHTTPSAndBlocksFailures(t *testing.T) {
	pair := newChainFixturePair(t, "tuic-chain-ok")
	seed := httptest.NewTLSServer(nil)
	certificate, keyPair := seed.Certificate(), seed.TLS.Certificates[0]
	seed.Close()
	userUUID := uuid.Must(uuid.FromString("33333333-3333-3333-3333-333333333333"))
	udpConn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udpConn.Close()
	server, err := tuic.NewServer(&tuic.ServerOption{
		HandleTcpFn: func(conn net.Conn, addr socks5.Addr, _ ...inbound.Addition) error {
			go pair.handler.NewConnection(context.Background(), conn, M.Metadata{Destination: M.ParseSocksaddr(addr.String())})
			return nil
		},
		HandleUdpFn: func(socks5.Addr, C.UDPPacket, ...inbound.Addition) error { return nil },
		TlsConfig:             &metaTLS.Config{Certificates: []metaTLS.Certificate{{Certificate: keyPair.Certificate, PrivateKey: keyPair.PrivateKey}}, MinVersion: metaTLS.VersionTLS13, NextProtos: []string{"h3"}},
		QuicConfig:            &quic.Config{EnableDatagrams: true, Allow0RTT: true, DisablePathManager: true},
		AuthenticationTimeout: time.Second,
		MaxUdpRelayPacketSize: 1400,
		CongestionController:  "cubic",
		CWND:                  32,
		Users:                 map[[16]byte]string{userUUID: "front-secret"},
	}, udpConn)
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve()
	port := udpConn.LocalAddr().(*net.UDPAddr).Port
	for _, sc := range []struct {
		name, pass, sni, exitPass string
		protect, ok, zero         bool
	}{
		{"healthy", "front-secret", "example.com", "exit-secret", true, true, false},
		{"wrong-auth", "wrong", "example.com", "exit-secret", true, false, true},
		{"wrong-sni", "front-secret", "wrong.example", "exit-secret", true, false, true},
		{"wrong-exit-auth", "front-secret", "example.com", "wrong", true, false, false},
		{"protect-denied", "front-secret", "example.com", "exit-secret", false, false, true},
	} {
		t.Run(sc.name, func(t *testing.T) {
			yamlSrc := fmt.Sprintf("proxies: [{type: tuic, server: example.com, port: %d, uuid: %s, password: %s, sni: %s}]", port, userUUID.String(), sc.pass, sc.sni)
			assertTwoHopChainScenario(t, pair, yamlSrc, certificate, sc.exitPass, sc.protect, sc.ok, sc.zero, "tuic-chain-ok")
		})
	}
}
