package engine

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/metacubex/mihomo/component/dialer"
)

type blockedPacketWrite struct {
	net.PacketConn
	writing chan struct{}
	closed  chan struct{}
	once    sync.Once
}

func (p *blockedPacketWrite) WriteTo([]byte, net.Addr) (int, error) {
	close(p.writing)
	<-p.closed
	return 0, net.ErrClosed
}

func (p *blockedPacketWrite) Close() error { p.once.Do(func() { close(p.closed) }); return nil }

func TestRevokingPacketPolicyUnblocksAnOutstandingWrite(t *testing.T) {
	var protector SocketProtector
	if err := protector.enableSession(func(int) bool { return true }, "127.0.0.1:443", 1, true); err != nil {
		t.Fatal(err)
	}
	underlying := &blockedPacketWrite{writing: make(chan struct{}), closed: make(chan struct{})}
	defer underlying.Close()
	connection, err := protector.packetConn("udp4", netip.MustParseAddrPort("127.0.0.1:443"), func() (net.PacketConn, error) { return underlying, nil })
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		connection.WriteTo([]byte("blocked"), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 443})
		close(done)
	}()
	select {
	case <-underlying.writing:
	case <-time.After(time.Second):
		t.Fatal("write did not start")
	}
	stopped := make(chan struct{})
	go func() { protector.Block(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("session revocation deadlocked behind packet write")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("revoked packet write did not exit")
	}
}

func TestOuterUDPPacketsStayAtTheFrontAndExpireWithSession(t *testing.T) {
	front, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer front.Close()
	other, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := socketProtector.enableSession(func(int) bool { return true }, front.LocalAddr().String(), 900, true); err != nil {
		t.Fatal(err)
	}
	defer socketProtector.Block()
	connection, err := dialer.ListenPacket(context.Background(), "udp4", "127.0.0.1:0", netip.MustParseAddrPort(front.LocalAddr().String()))
	if err != nil {
		t.Fatalf("required outer UDP was rejected: %v", err)
	}
	defer connection.Close()
	if _, err := connection.WriteTo([]byte("front-only"), front.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	front.SetReadDeadline(time.Now().Add(time.Second))
	buffer := make([]byte, 64)
	if n, _, err := front.ReadFrom(buffer); err != nil || string(buffer[:n]) != "front-only" {
		t.Fatal("authorized front did not receive packet")
	}
	if _, err := connection.WriteTo([]byte("bypass"), other.LocalAddr()); !errors.Is(err, ErrSocketDestinationRejected) {
		t.Fatalf("foreign UDP destination accepted: %v", err)
	}
	if err := socketProtector.enableSession(func(int) bool { return true }, front.LocalAddr().String(), 901, true); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.WriteTo([]byte("old-generation"), front.LocalAddr()); !errors.Is(err, ErrSocketProtectionUnavailable) {
		t.Fatalf("old UDP socket survived replacement: %v", err)
	}
	other.SetReadDeadline(time.Now().Add(30 * time.Millisecond))
	if _, _, err := other.ReadFrom(buffer); err == nil {
		t.Fatal("packet escaped to an unauthorized destination")
	}
}

func TestMultiEndpointPortRangePolicyRestrictsPeersAndUnboundSockets(t *testing.T) {
	peer1, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer peer1.Close()
	peer2, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer peer2.Close()
	unauthorized, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer unauthorized.Close()

	p1 := uint16(peer1.LocalAddr().(*net.UDPAddr).Port)
	p2 := uint16(peer2.LocalAddr().(*net.UDPAddr).Port)
	rules := []endpointRule{{
		addr: netip.MustParseAddr("127.0.0.1"),
		udp:  []portRange{{start: p1, end: p1}, {start: p2, end: p2}},
	}}
	// Single-endpoint mode (multiUDP=false) must still reject unbound packet creation.
	if err := socketProtector.enableSessionPolicy(func(int) bool { return true }, rules, 910, false); err != nil {
		t.Fatal(err)
	}
	defer socketProtector.Block()
	if _, err := dialer.ListenPacket(context.Background(), "udp4", "0.0.0.0:0", netip.AddrPort{}); !errors.Is(err, ErrSocketDestinationRejected) {
		t.Fatalf("unbound packet socket allowed without multiUDP: %v", err)
	}

	// Multi-endpoint mode (multiUDP=true) permits unbound socket creation while enforcing finite per-packet destinations.
	if err := socketProtector.enableSessionPolicy(func(int) bool { return true }, rules, 911, true); err != nil {
		t.Fatal(err)
	}
	conn, err := dialer.ListenPacket(context.Background(), "udp4", "0.0.0.0:0", netip.AddrPort{})
	if err != nil {
		t.Fatalf("multiUDP unbound packet socket failed: %v", err)
	}
	defer conn.Close()
	if _, err := conn.WriteTo([]byte("peer1"), peer1.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.WriteTo([]byte("peer2"), peer2.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.WriteTo([]byte("escape"), unauthorized.LocalAddr()); !errors.Is(err, ErrSocketDestinationRejected) {
		t.Fatalf("unauthorized UDP port accepted: %v", err)
	}
	unauthorized.SetReadDeadline(time.Now().Add(30 * time.Millisecond))
	buf := make([]byte, 32)
	if _, _, err := unauthorized.ReadFrom(buf); err == nil {
		t.Fatal("packet reached unauthorized UDP endpoint")
	}
	if err := socketProtector.enableSessionPolicy(func(int) bool { return true }, rules, 912, true); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.WriteTo([]byte("stale"), peer1.LocalAddr()); !errors.Is(err, ErrSocketProtectionUnavailable) {
		t.Fatalf("old generation packet socket survived replacement: %v", err)
	}
}
