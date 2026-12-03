package engine

import (
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"syscall"
)

var (
	ErrSocketProtectionUnavailable = errors.New("platform socket protection is unavailable")
	ErrSocketProtectionFailed      = errors.New("platform socket protection failed")
	ErrSocketDestinationRejected   = errors.New("outer socket destination is not the fixed front")
)

type portRange struct {
	start uint16
	end   uint16
}

type endpointRule struct {
	addr netip.Addr
	tcp  []portRange
	udp  []portRange
}

type SocketProtector struct {
	mu           sync.RWMutex
	protect      func(int) bool
	endpoints    []endpointRule
	generation   uint64
	epoch        uint64
	multiUDP     bool
	packets      map[*protectedPacketConn]struct{}
	allowLocal   bool
	splitRouting bool
}

func (p *SocketProtector) Enable(protect func(int) bool) error {
	return p.enableSessionPolicy(protect, nil, 0, false)
}

func (p *SocketProtector) enableSession(protect func(int) bool, endpoint string, generation uint64, outerUDP ...bool) error {
	var rules []endpointRule
	if endpoint != "" {
		parsed, err := netip.ParseAddrPort(endpoint)
		if err != nil {
			return ErrSocketDestinationRejected
		}
		rule := endpointRule{
			addr: parsed.Addr(),
			tcp:  []portRange{{start: parsed.Port(), end: parsed.Port()}},
		}
		if len(outerUDP) == 1 && outerUDP[0] {
			rule.udp = []portRange{{start: parsed.Port(), end: parsed.Port()}}
		}
		rules = []endpointRule{rule}
	}
	return p.enableSessionPolicy(protect, rules, generation, false)
}

func (p *SocketProtector) enableSessionPolicy(protect func(int) bool, endpoints []endpointRule, generation uint64, multiUDP bool) error {
	if protect == nil {
		return ErrSocketProtectionUnavailable
	}
	copied := make([]endpointRule, len(endpoints))
	for i, rule := range endpoints {
		copied[i] = endpointRule{
			addr: rule.addr,
			tcp:  append([]portRange(nil), rule.tcp...),
			udp:  append([]portRange(nil), rule.udp...),
		}
	}
	p.mu.Lock()
	previous := p.packets
	p.packets = nil
	p.protect = protect
	p.endpoints = copied
	p.generation = generation
	p.epoch++
	p.multiUDP = multiUDP
	p.allowLocal = false
	p.splitRouting = false
	p.mu.Unlock()
	closePacketConns(previous)
	return nil
}

func (p *SocketProtector) setLocalPolicy(allowed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.allowLocal = allowed
}

func (p *SocketProtector) setSplitRouting(allowed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.splitRouting = allowed
}

func (p *SocketProtector) blockSession(generation uint64) {
	p.mu.Lock()
	if generation == 0 || p.generation != generation {
		p.mu.Unlock()
		return
	}
	p.protect = nil
	p.endpoints = nil
	p.multiUDP = false
	p.epoch++
	previous := p.packets
	p.packets = nil
	p.mu.Unlock()
	closePacketConns(previous)
}

// Block waits for active callbacks before their JNI references may be released.
func (p *SocketProtector) Block() {
	p.mu.Lock()
	p.protect = nil
	p.endpoints = nil
	p.multiUDP = false
	p.epoch++
	previous := p.packets
	p.packets = nil
	p.mu.Unlock()
	closePacketConns(previous)
}

func (p *SocketProtector) Control(network, address string, connection syscall.RawConn) error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.protect == nil {
		return ErrSocketProtectionUnavailable
	}
	if !(p.multiUDP && strings.HasPrefix(network, "udp") && isUnboundBindAddress(address)) && !p.destinationAllowed(network, address) {
		return ErrSocketDestinationRejected
	}
	var protectionErr error
	if err := connection.Control(func(fd uintptr) {
		if !p.protect(int(fd)) {
			protectionErr = ErrSocketProtectionFailed
		}
	}); err != nil {
		return err
	}
	return protectionErr
}

func isUnboundBindAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "0" {
		return false
	}
	return host == "" || host == "0.0.0.0" || host == "::"
}

func portAllowed(ranges []portRange, port uint16) bool {
	for _, r := range ranges {
		if port >= r.start && port <= r.end {
			return true
		}
	}
	return false
}

func (p *SocketProtector) destinationAllowed(network, address string) bool {
	if len(p.endpoints) == 0 {
		return true
	}
	endpoint, err := netip.ParseAddrPort(address)
	if err != nil || !endpoint.Addr().Is4() || endpoint.Addr().IsUnspecified() || endpoint.Addr().IsMulticast() || endpoint.Port() == 0 {
		return false
	}
	isTCP := strings.HasPrefix(network, "tcp")
	isUDP := strings.HasPrefix(network, "udp")
	for _, rule := range p.endpoints {
		if rule.addr != endpoint.Addr() {
			continue
		}
		if isTCP && portAllowed(rule.tcp, endpoint.Port()) {
			return true
		}
		if isUDP && portAllowed(rule.udp, endpoint.Port()) {
			return true
		}
	}
	if isTCP && p.allowLocal && localTCPDestination(address) {
		return true
	}
	if p.splitRouting {
		return isTCP || isUDP && (address == "223.5.5.5:53" || address == "119.29.29.29:53")
	}
	return false
}

func localTCPDestination(value string) bool {
	endpoint, err := netip.ParseAddrPort(value)
	if err != nil || !endpoint.Addr().Is4() || endpoint.Port() == 0 {
		return false
	}
	for _, prefix := range []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16"} {
		if netip.MustParsePrefix(prefix).Contains(endpoint.Addr()) {
			return true
		}
	}
	return false
}
