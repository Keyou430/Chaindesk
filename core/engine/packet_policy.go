package engine

import (
	"net"
	"net/netip"
	"strings"
)

func (p *SocketProtector) packetConn(network string, remote netip.AddrPort, create func() (net.PacketConn, error)) (net.PacketConn, error) {
	p.mu.RLock()
	epoch := p.epoch
	active := p.protect != nil
	unboundAllowed := p.multiUDP && strings.HasPrefix(network, "udp") && (!remote.IsValid() || remote.Addr().IsUnspecified())
	allowed := unboundAllowed || p.destinationAllowed(network, remote.String())
	p.mu.RUnlock()
	if !active {
		return nil, ErrSocketProtectionUnavailable
	}
	if !allowed {
		return nil, ErrSocketDestinationRejected
	}
	connection, err := create()
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	current := p.epoch == epoch && p.protect != nil
	if !current {
		p.mu.Unlock()
		connection.Close()
		return nil, ErrSocketProtectionUnavailable
	}
	wrapped := &protectedPacketConn{PacketConn: connection, protector: p, epoch: epoch, network: network}
	if p.packets == nil {
		p.packets = make(map[*protectedPacketConn]struct{})
	}
	p.packets[wrapped] = struct{}{}
	p.mu.Unlock()
	return wrapped, nil
}

func closePacketConns(connections map[*protectedPacketConn]struct{}) {
	for connection := range connections {
		connection.PacketConn.Close()
	}
}

// Exposing only PacketConn prevents raw/OOB writes bypassing destination checks.
type protectedPacketConn struct {
	net.PacketConn
	protector *SocketProtector
	epoch     uint64
	network   string
}

func (c *protectedPacketConn) WriteTo(packet []byte, address net.Addr) (int, error) {
	c.protector.mu.RLock()
	err := c.allowed(address)
	c.protector.mu.RUnlock()
	if err != nil {
		return 0, err
	}
	return c.PacketConn.WriteTo(packet, address)
}

func (c *protectedPacketConn) Close() error {
	err := c.PacketConn.Close()
	c.protector.mu.Lock()
	delete(c.protector.packets, c)
	c.protector.mu.Unlock()
	return err
}

func (c *protectedPacketConn) ReadFrom(packet []byte) (int, net.Addr, error) {
	n, address, err := c.PacketConn.ReadFrom(packet)
	if err != nil {
		return n, address, err
	}
	c.protector.mu.RLock()
	defer c.protector.mu.RUnlock()
	if err := c.allowed(address); err != nil {
		return 0, nil, err
	}
	return n, address, nil
}

func (c *protectedPacketConn) allowed(address net.Addr) error {
	if c.protector.protect == nil || c.protector.epoch != c.epoch {
		return ErrSocketProtectionUnavailable
	}
	if address == nil || !c.protector.destinationAllowed(c.network, address.String()) {
		return ErrSocketDestinationRejected
	}
	return nil
}
