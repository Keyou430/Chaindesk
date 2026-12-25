package xray

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/omniproxy/core/subscription"
)

type EngineMode string

const (
	ModeMihomoOnly       EngineMode = "mihomo_only"
	ModeXrayDirect       EngineMode = "xray_direct"
	ModeHybridXrayMihomo EngineMode = "hybrid_xray_mihomo"
)

// DecideEngineMode selects the optimal execution engine mode for the given node chain and anti-DPI settings.
func DecideEngineMode(hops []subscription.Node, antiDPI *AntiDPIConfig, preferXrayDirect bool) EngineMode {
	if len(hops) == 0 {
		return ModeMihomoOnly
	}
	if preferXrayDirect && len(hops) == 1 && CanCompileToXray(hops[0].Protocol) {
		return ModeXrayDirect
	}
	if RequiresXrayCoProcessor(hops[0], antiDPI) {
		return ModeHybridXrayMihomo
	}
	return ModeMihomoOnly
}

// BridgeCredentials describes the ephemeral loopback SOCKS5 bridge exposed by the Xray co-processor.
type BridgeCredentials struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// AllocateBridge generates a random loopback port and 32-hex-char CSPRNG SOCKS5 credentials.
func AllocateBridge() (BridgeCredentials, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return BridgeCredentials{}, errors.New("XRAY_PORT_ALLOC_FAILED")
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()

	var userBuf, passBuf [16]byte
	if _, err := rand.Read(userBuf[:]); err != nil {
		return BridgeCredentials{}, errors.New("XRAY_CSPRNG_FAILED")
	}
	if _, err := rand.Read(passBuf[:]); err != nil {
		return BridgeCredentials{}, errors.New("XRAY_CSPRNG_FAILED")
	}
	return BridgeCredentials{
		Host:     "127.0.0.1",
		Port:     port,
		Username: "omni_" + hex.EncodeToString(userBuf[:]),
		Password: hex.EncodeToString(passBuf[:]),
	}, nil
}

// CoProcessorOptions configures an Xray anti-DPI co-processor session.
type CoProcessorOptions struct {
	BinaryPath        string
	AssetDirectory    string
	BrowserDialerAddr string
	AntiDPI           *AntiDPIConfig
	AllowInsecureTLS  bool
	ReadinessTimeout  time.Duration
}

// CoProcessor manages a single controlled Xray child process with stdin-delivered config
// (zero plaintext credentials written to disk) and sanitized environment variables.
type CoProcessor struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	cancel context.CancelFunc
	bridge BridgeCredentials
	done   chan struct{}
}

func StartCoProcessor(hops []subscription.Node, opts CoProcessorOptions) (*CoProcessor, error) {
	if opts.BinaryPath == "" {
		return nil, errors.New("XRAY_BINARY_NOT_FOUND")
	}
	cleanBin, err := filepath.Abs(opts.BinaryPath)
	if err != nil {
		return nil, errors.New("XRAY_BINARY_INVALID")
	}
	info, err := os.Stat(cleanBin)
	if err != nil || info.IsDir() {
		return nil, errors.New("XRAY_BINARY_NOT_FOUND")
	}

	const maxAttempts = 5
	for attempt := 0; attempt < maxAttempts; attempt++ {
		bridge, err := AllocateBridge()
		if err != nil {
			return nil, err
		}
		configJSON, err := BuildCoProcessorConfigWithOptions(hops, opts.AntiDPI, bridge.Port, bridge.Username, bridge.Password, opts.AllowInsecureTLS)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithCancel(context.Background())
		cmd := exec.CommandContext(ctx, cleanBin, "run", "-c", "stdin:")
		cmd.Stdin = bytes.NewReader([]byte(configJSON))
		cmd.Env = sanitizedXrayEnv(opts.AssetDirectory, opts.BrowserDialerAddr)

		done := make(chan struct{})
		if err := cmd.Start(); err != nil {
			cancel()
			return nil, errors.New("XRAY_START_FAILED")
		}
		go func() {
			_ = cmd.Wait()
			close(done)
		}()

		timeout := opts.ReadinessTimeout
		if timeout <= 0 {
			timeout = 4 * time.Second
		}
		if waitForLoopbackSOCKS5(bridge, timeout, done) {
			return &CoProcessor{
				cmd:    cmd,
				cancel: cancel,
				bridge: bridge,
				done:   done,
			}, nil
		}
		cancel()
		<-done
	}
	return nil, errors.New("XRAY_BRIDGE_NOT_READY")
}

func (c *CoProcessor) Bridge() BridgeCredentials {
	return c.bridge
}

func (c *CoProcessor) Running() bool {
	if c == nil {
		return false
	}
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

func (c *CoProcessor) Stop() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	select {
	case <-c.done:
	case <-time.After(3 * time.Second):
		if c.cmd != nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		<-c.done
	}
	return nil
}

func sanitizedXrayEnv(assetDir, browserDialerAddr string) []string {
	var env []string
	whitelist := map[string]bool{
		"SYSTEMROOT": true, "WINDIR": true, "PATH": true,
		"TMP": true, "TEMP": true, "HOME": true,
	}
	if runtime.GOOS == "android" {
		whitelist["ANDROID_DATA"] = true
		whitelist["ANDROID_ROOT"] = true
	}
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if ok && whitelist[strings.ToUpper(key)] {
			env = append(env, entry)
		}
	}
	if assetDir != "" {
		env = append(env, "xray.location.asset="+assetDir, "xray.location.cert="+assetDir)
	}
	if browserDialerAddr != "" {
		env = append(env, "xray.browser.dialer="+browserDialerAddr)
	}
	return env
}

// VerifySOCKS5Auth performs an RFC 1928 + RFC 1929 greeting & authentication handshake
// against the local loopback SOCKS5 bridge to confirm readiness before Mihomo attaches.
func VerifySOCKS5Auth(bridge BridgeCredentials, timeout time.Duration) bool {
	addr := net.JoinHostPort(bridge.Host, strconv.Itoa(bridge.Port))
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	// Method negotiation: VER=5, NMETHODS=1, METHOD=0x02 (Username/Password)
	if _, err := conn.Write([]byte{0x05, 0x01, 0x02}); err != nil {
		return false
	}
	var methodReply [2]byte
	if _, err := ioReadFull(conn, methodReply[:]); err != nil || methodReply[0] != 0x05 || methodReply[1] != 0x02 {
		return false
	}
	// RFC 1929 Subnegotiation: VER=1, ULEN, UNAME, PLEN, PASSWD
	uBytes := []byte(bridge.Username)
	pBytes := []byte(bridge.Password)
	if len(uBytes) == 0 || len(uBytes) > 255 || len(pBytes) == 0 || len(pBytes) > 255 {
		return false
	}
	authPacket := make([]byte, 0, 3+len(uBytes)+len(pBytes))
	authPacket = append(authPacket, 0x01, byte(len(uBytes)))
	authPacket = append(authPacket, uBytes...)
	authPacket = append(authPacket, byte(len(pBytes)))
	authPacket = append(authPacket, pBytes...)
	if _, err := conn.Write(authPacket); err != nil {
		return false
	}
	var authReply [2]byte
	if _, err := ioReadFull(conn, authReply[:]); err != nil {
		return false
	}
	return authReply[0] == 0x01 && authReply[1] == 0x00
}

func waitForLoopbackSOCKS5(bridge BridgeCredentials, budget time.Duration, exited <-chan struct{}) bool {
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			return false
		default:
		}
		if VerifySOCKS5Auth(bridge, 400*time.Millisecond) {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func ioReadFull(r net.Conn, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}
