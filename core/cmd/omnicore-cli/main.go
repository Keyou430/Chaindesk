package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/engine"
	"github.com/omniproxy/core/qrcode"
	"github.com/omniproxy/core/rulesupdate"
	"github.com/omniproxy/core/subscription"
	omnisync "github.com/omniproxy/core/sync"
	"github.com/omniproxy/core/unlock"
	"github.com/omniproxy/core/xray"
)

const maxInputBytes = 16 * 1024 * 1024
const maxWorkerRequests = 8

type rpcRequest struct {
	ID      uint64          `json:"id"`
	Cmd     string          `json:"cmd"`
	Payload json.RawMessage `json:"payload,omitempty"`
	RawB64  string          `json:"rawBase64,omitempty"`
}

type rpcResponse struct {
	ID        uint64 `json:"id"`
	OK        bool   `json:"ok"`
	Result    any    `json:"result,omitempty"`
	ErrorCode string `json:"errorCode,omitempty"`
}

// omnicore-cli exposes the Go Unified Core in two modes:
//  1. Persistent multiplexed worker (`serve-stdio`): eliminates Windows CreateProcessW + Defender AMSI
//     startup overhead across all IPC calls while keeping zero secrets on command-line arguments.
//  2. One-shot stdin/stdout JSON envelope (`<subcommand>`): stateless fallback and CLI scripting mode.
func main() {
	if len(os.Args) < 2 {
		writeErr("COMMAND_REQUIRED")
		os.Exit(1)
	}
	cmd := os.Args[1]
	if cmd == "serve-stdio" {
		if err := serveStdio(os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		return
	}

	input, err := io.ReadAll(io.LimitReader(os.Stdin, maxInputBytes+1))
	if err != nil || len(input) > maxInputBytes {
		writeErr("INPUT_TOO_LARGE")
		os.Exit(1)
	}
	res, dispatchErr := dispatchCommand(context.Background(), cmd, input)
	writeJSON(res, dispatchErr)
}

func serveStdio(r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), maxInputBytes+256*1024)

	var writeMu sync.Mutex
	var inflight sync.WaitGroup
	var activeMu sync.Mutex
	active := make(map[uint64]context.CancelFunc)

	send := func(resp rpcResponse) {
		encoded, err := json.Marshal(resp)
		if err != nil {
			encoded = []byte(`{"id":0,"ok":false,"errorCode":"ENCODE_FAILED"}`)
		}
		encoded = append(encoded, '\n')
		writeMu.Lock()
		_, _ = w.Write(encoded)
		writeMu.Unlock()
	}

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil || req.Cmd == "" {
			send(rpcResponse{ID: req.ID, OK: false, ErrorCode: "RPC_REQUEST_INVALID"})
			continue
		}
		// 不能在读循环等待执行名额，否则满载时排在后面的取消消息也无法处理。
		activeMu.Lock()
		cancelActive := active[req.ID]
		if req.Cmd == "cancel" {
			activeMu.Unlock()
			if cancelActive != nil {
				cancelActive()
			}
			continue
		}
		if cancelActive != nil || len(active) >= maxWorkerRequests {
			activeMu.Unlock()
			send(rpcResponse{ID: req.ID, ErrorCode: "RPC_BUSY"})
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		active[req.ID] = cancel
		activeMu.Unlock()
		inflight.Add(1)
		go func(req rpcRequest) {
			defer inflight.Done()
			defer func() {
				cancel()
				activeMu.Lock()
				delete(active, req.ID)
				activeMu.Unlock()
			}()
			var payload []byte
			if req.RawB64 != "" {
				decoded, err := base64.StdEncoding.DecodeString(req.RawB64)
				if err != nil {
					send(rpcResponse{ID: req.ID, OK: false, ErrorCode: "RPC_BASE64_INVALID"})
					return
				}
				payload = decoded
			} else {
				payload = req.Payload
			}
			res, err := dispatchCommand(ctx, req.Cmd, payload)
			if ctx.Err() != nil {
				send(rpcResponse{ID: req.ID, ErrorCode: "RPC_CANCELLED"})
				return
			}
			if err != nil {
				send(rpcResponse{ID: req.ID, OK: false, ErrorCode: err.Error()})
				return
			}
			send(rpcResponse{ID: req.ID, OK: true, Result: res})
		}(req)
	}
	inflight.Wait()
	return scanner.Err()
}

func dispatchCommand(parent context.Context, cmd string, input []byte) (any, error) {
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if len(input) > maxInputBytes {
		return nil, errors.New("INPUT_TOO_LARGE")
	}
	switch cmd {
	case "ping-worker":
		return map[string]any{
			"pid":  os.Getpid(),
			"mode": "serve-stdio",
		}, nil
	case "import":
		return subscription.Parse(input)
	case "import-remote":
		var req struct {
			URL              string `json:"url"`
			FlattenProviders bool   `json:"flattenProviders"`
			ProxyURL         string `json:"proxyUrl,omitempty"`
		}
		if json.Unmarshal(input, &req) != nil || req.URL == "" {
			return nil, errors.New("DOWNLOAD_URL_INVALID")
		}
		ctx, cancel := context.WithTimeout(parent, 25*time.Second)
		defer cancel()
		return subscription.FetchRemoteSubscriptionWithProxy(ctx, req.URL, req.FlattenProviders, req.ProxyURL)
	case "batch-ping":
		var req struct {
			Nodes            []subscription.Node `json:"nodes"`
			ResolvedHosts    map[string]string   `json:"resolvedHosts,omitempty"`
			TargetURL        string              `json:"targetUrl,omitempty"`
			Concurrency      int                 `json:"concurrency,omitempty"`
			TimeoutMs        int                 `json:"timeoutMs,omitempty"`
			AllowInsecureTLS bool                `json:"allowInsecureTls,omitempty"`
		}
		if json.Unmarshal(input, &req) != nil {
			return nil, errors.New("PING_INPUT_INVALID")
		}
		concurrency := req.Concurrency
		if concurrency <= 0 || concurrency > 16 {
			concurrency = 10
		}
		timeout := time.Duration(req.TimeoutMs) * time.Millisecond
		if timeout <= 0 || timeout > 15*time.Second {
			timeout = 4 * time.Second
		}
		budget := engine.ComputeBatchPingBudget(len(req.Nodes), concurrency, timeout)
		ctx, cancel := context.WithTimeout(parent, budget)
		defer cancel()
		engine.EnableStandaloneCLIDialer()
		results := engine.BatchMeasureDelayWithOptions(ctx, req.Nodes, engine.BatchPingOptions{
			ResolvedHosts:    req.ResolvedHosts,
			TargetURL:        req.TargetURL,
			Concurrency:      concurrency,
			Timeout:          timeout,
			AllowInsecureTLS: req.AllowInsecureTLS,
		})
		return map[string]any{"results": results}, nil
	case "qr-encode":
		var req struct {
			Text         string `json:"text"`
			ModulePixels int    `json:"modulePixels,omitempty"`
		}
		if json.Unmarshal(input, &req) != nil {
			return nil, errors.New("QR_INPUT_INVALID")
		}
		pngBytes, err := qrcode.EncodePNG(req.Text, req.ModulePixels)
		if err != nil {
			return nil, err
		}
		return map[string]string{"pngBase64": base64.StdEncoding.EncodeToString(pngBytes)}, nil
	case "qr-decode":
		var req struct {
			ImageBase64 string `json:"imageBase64"`
		}
		if json.Unmarshal(input, &req) != nil {
			return nil, errors.New("QR_INPUT_INVALID")
		}
		rawImg, err := base64.StdEncoding.DecodeString(req.ImageBase64)
		if err != nil {
			return nil, errors.New("QR_IMAGE_DECODE_FAILED")
		}
		decodedText, err := qrcode.DecodeImage(rawImg)
		if err != nil {
			return nil, err
		}
		return map[string]string{"text": decodedText}, nil
	case "verify-enhanced":
		var req struct {
			OriginalJSON string                    `json:"originalJson"`
			EnhancedJSON string                    `json:"enhancedJson"`
			Options      chain.EnhanceGuardOptions `json:"options"`
		}
		if json.Unmarshal(input, &req) != nil {
			return nil, errors.New("GUARD_INPUT_INVALID")
		}
		if err := chain.ValidateEnhancedConfig(req.OriginalJSON, req.EnhancedJSON, req.Options); err != nil {
			return nil, err
		}
		return map[string]bool{"valid": true}, nil
	case "export-uri":
		var node subscription.Node
		if json.Unmarshal(input, &node) != nil {
			return nil, errors.New("EXPORT_INPUT_INVALID")
		}
		uri, err := subscription.ExportURI(node)
		if err != nil {
			return nil, err
		}
		return map[string]string{"uri": uri}, nil
	case "export-base64":
		var nodes []subscription.Node
		if json.Unmarshal(input, &nodes) != nil {
			return nil, errors.New("EXPORT_INPUT_INVALID")
		}
		return map[string]string{"base64": subscription.ExportSubscriptionBase64(nodes)}, nil
	case "compile-omni":
		var req chain.OmniInput
		if json.Unmarshal(input, &req) != nil {
			return nil, errors.New("CHAIN_INPUT_INVALID")
		}
		if req.Preset == "chinaDirect" && req.RuleVersion == "" {
			req.RuleVersion = chain.RuleVersion
		}
		return chain.CompileOmni(req)
	case "compile-xray":
		var req struct {
			Hops             []subscription.Node `json:"hops"`
			AntiDPI          *xray.AntiDPIConfig `json:"antiDpi"`
			Port             int                 `json:"port"`
			Username         string              `json:"username"`
			Password         string              `json:"password"`
			AllowInsecureTLS bool                `json:"allowInsecureTls,omitempty"`
		}
		if json.Unmarshal(input, &req) != nil {
			return nil, errors.New("XRAY_INPUT_INVALID")
		}
		cfg, err := xray.BuildCoProcessorConfigWithOptions(req.Hops, req.AntiDPI, req.Port, req.Username, req.Password, req.AllowInsecureTLS)
		if err != nil {
			return nil, err
		}
		return map[string]string{"config": cfg}, nil
	case "probe-unlock":
		var req struct {
			SocksAddr string `json:"socksAddr"`
			Username  string `json:"username,omitempty"`
			Password  string `json:"password,omitempty"`
			TimeoutMs int    `json:"timeoutMs,omitempty"`
		}
		if json.Unmarshal(input, &req) != nil || req.SocksAddr == "" {
			return nil, errors.New("UNLOCK_INPUT_INVALID")
		}
		timeout := time.Duration(req.TimeoutMs) * time.Millisecond
		if timeout <= 0 || timeout > 25*time.Second {
			timeout = 12 * time.Second
		}
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		results := unlock.CheckAll(ctx, socks5AuthDial(req.SocksAddr, req.Username, req.Password), nil, nil)
		return map[string]any{"results": results}, nil
	case "sync-seal":
		var req struct {
			Payload    omnisync.OmniSyncPayload `json:"payload"`
			Passphrase string                   `json:"passphrase"`
		}
		if json.Unmarshal(input, &req) != nil {
			return nil, errors.New("SYNC_INPUT_INVALID")
		}
		sealed, err := omnisync.Seal(req.Payload, req.Passphrase)
		if err != nil {
			return nil, err
		}
		return map[string]string{"bundle": string(sealed)}, nil
	case "sync-open":
		var req struct {
			Bundle     string `json:"bundle"`
			Passphrase string `json:"passphrase"`
		}
		if json.Unmarshal(input, &req) != nil {
			return nil, errors.New("SYNC_INPUT_INVALID")
		}
		return omnisync.Open([]byte(req.Bundle), req.Passphrase)
	case "sync-push-webdav":
		var req struct {
			EndpointURL string                   `json:"endpointUrl"`
			Username    string                   `json:"username"`
			Password    string                   `json:"password"`
			Passphrase  string                   `json:"passphrase"`
			Payload     omnisync.OmniSyncPayload `json:"payload"`
		}
		if json.Unmarshal(input, &req) != nil {
			return nil, errors.New("SYNC_INPUT_INVALID")
		}
		sealed, err := omnisync.Seal(req.Payload, req.Passphrase)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(parent, 20*time.Second)
		defer cancel()
		if err := omnisync.PushWebDAV(ctx, omnisync.WebDAVConfig{
			EndpointURL: req.EndpointURL,
			Username:    req.Username,
			Password:    req.Password,
		}, sealed); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil
	case "sync-pull-webdav":
		var req struct {
			EndpointURL string `json:"endpointUrl"`
			Username    string `json:"username"`
			Password    string `json:"password"`
			Passphrase  string `json:"passphrase"`
		}
		if json.Unmarshal(input, &req) != nil {
			return nil, errors.New("SYNC_INPUT_INVALID")
		}
		ctx, cancel := context.WithTimeout(parent, 20*time.Second)
		defer cancel()
		bundle, err := omnisync.PullWebDAV(ctx, omnisync.WebDAVConfig{
			EndpointURL: req.EndpointURL,
			Username:    req.Username,
			Password:    req.Password,
		})
		if err != nil {
			return nil, err
		}
		return omnisync.Open(bundle, req.Passphrase)
	case "migrate-file":
		var req struct {
			FilePath string `json:"filePath"`
		}
		if json.Unmarshal(input, &req) != nil || req.FilePath == "" {
			return nil, errors.New("MIGRATE_INPUT_INVALID")
		}
		return omnisync.MigrateFileWithBackup(req.FilePath)
	case "rollback-file":
		var req struct {
			FilePath   string `json:"filePath"`
			BackupPath string `json:"backupPath"`
		}
		if json.Unmarshal(input, &req) != nil || req.FilePath == "" || req.BackupPath == "" {
			return nil, errors.New("ROLLBACK_INPUT_INVALID")
		}
		if err := omnisync.RollbackFromBackup(req.FilePath, req.BackupPath); err != nil {
			return nil, err
		}
		return map[string]bool{"restored": true}, nil
	case "update-rules-signed":
		var req rulesupdate.UpdateRequest
		if json.Unmarshal(input, &req) != nil {
			return nil, errors.New("RULE_UPDATE_INPUT_INVALID")
		}
		ctx, cancel := context.WithTimeout(parent, 45*time.Second)
		defer cancel()
		return rulesupdate.UpdateSignedRules(ctx, req)
	default:
		return nil, errors.New("UNKNOWN_COMMAND")
	}
}

func writeJSON(val any, err error) {
	if err != nil {
		writeErr(err.Error())
		return
	}
	encoded, encErr := json.Marshal(val)
	if encErr != nil {
		writeErr("ENCODE_FAILED")
		return
	}
	_, _ = os.Stdout.Write(encoded)
}

func writeErr(code string) {
	encoded, _ := json.Marshal(map[string]string{"errorCode": code})
	_, _ = os.Stdout.Write(encoded)
}

func socks5AuthDial(socksAddr, username, password string) unlock.DialFunc {
	return func(ctx context.Context, _ string, targetAddr string) (net.Conn, error) {
		var d net.Dialer
		conn, err := d.DialContext(ctx, "tcp", socksAddr)
		if err != nil {
			return nil, err
		}
		host, portStr, err := net.SplitHostPort(targetAddr)
		if err != nil {
			conn.Close()
			return nil, err
		}
		port, err := strconv.Atoi(portStr)
		if err != nil {
			conn.Close()
			return nil, err
		}
		method := byte(0x00)
		if username != "" {
			method = 0x02
		}
		if _, err := conn.Write([]byte{0x05, 0x01, method}); err != nil {
			conn.Close()
			return nil, err
		}
		var reply [2]byte
		if _, err := io.ReadFull(conn, reply[:]); err != nil || reply[0] != 0x05 || reply[1] != method {
			conn.Close()
			return nil, errors.New("SOCKS5_NEGOTIATION_FAILED")
		}
		if method == 0x02 {
			auth := make([]byte, 0, 3+len(username)+len(password))
			auth = append(auth, 0x01, byte(len(username)))
			auth = append(auth, username...)
			auth = append(auth, byte(len(password)))
			auth = append(auth, password...)
			if _, err := conn.Write(auth); err != nil {
				conn.Close()
				return nil, err
			}
			var authReply [2]byte
			if _, err := io.ReadFull(conn, authReply[:]); err != nil || authReply[1] != 0x00 {
				conn.Close()
				return nil, errors.New("SOCKS5_AUTH_FAILED")
			}
		}
		req := make([]byte, 0, 7+len(host))
		req = append(req, 0x05, 0x01, 0x00, 0x03, byte(len(host)))
		req = append(req, host...)
		req = append(req, byte(port>>8), byte(port))
		if _, err := conn.Write(req); err != nil {
			conn.Close()
			return nil, err
		}
		var hdr [4]byte
		if _, err := io.ReadFull(conn, hdr[:]); err != nil || hdr[1] != 0x00 {
			conn.Close()
			return nil, errors.New("SOCKS5_CONNECT_FAILED")
		}
		skip := 0
		switch hdr[3] {
		case 0x01:
			skip = 6
		case 0x04:
			skip = 18
		case 0x03:
			var l [1]byte
			if _, err := io.ReadFull(conn, l[:]); err != nil {
				conn.Close()
				return nil, err
			}
			skip = int(l[0]) + 2
		}
		if skip > 0 {
			_, _ = io.CopyN(io.Discard, conn, int64(skip))
		}
		return conn, nil
	}
}
