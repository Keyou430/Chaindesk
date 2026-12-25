//go:build android && cgo

package main

/*
#include <stdlib.h>
#include <stdint.h>
typedef int (*protect_callback)(int);
static int invoke_protect(uintptr_t callback, int fd) {
    return ((protect_callback)callback)(fd);
}
*/
import "C"

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"time"
	"unsafe"

	"github.com/omniproxy/core/chain"
	"github.com/omniproxy/core/engine"
	"github.com/omniproxy/core/qrcode"
	"github.com/omniproxy/core/rulesupdate"
	"github.com/omniproxy/core/subscription"
	omnisync "github.com/omniproxy/core/sync"
	"github.com/omniproxy/core/unlock"
)

//export ChainDeskSelfCheck
func ChainDeskSelfCheck() *C.char {
	encoded, _ := json.Marshal(engine.NativeSelfCheck())
	return C.CString(string(encoded))
}

//export ChainDeskValidateFixture
func ChainDeskValidateFixture(data *C.char, length C.int) C.int {
	if length <= 0 || length > 16*1024 {
		return 0
	}
	if engine.ValidateFixture(C.GoBytes(unsafe.Pointer(data), length)) != nil {
		return 0
	}
	return 1
}

//export ChainDeskStart
func ChainDeskStart(data *C.char, length C.int, fd C.int, callback C.uintptr_t) C.ulonglong {
	var protect func(int) bool
	if callback != 0 {
		protect = func(socket int) bool { return C.invoke_protect(callback, C.int(socket)) != 0 }
	}
	id, err := engine.StartSession(C.GoBytes(unsafe.Pointer(data), length), int(fd), protect)
	if err != nil {
		return 0
	}
	return C.ulonglong(id)
}

//export ChainDeskStop
func ChainDeskStop(id C.ulonglong) C.int {
	if engine.StopSession(uint64(id)) != nil {
		return 0
	}
	return 1
}

//export ChainDeskBlockSockets
func ChainDeskBlockSockets(id C.ulonglong) { engine.BlockSockets(uint64(id)) }

//export ChainDeskCancelProbe
func ChainDeskCancelProbe(id C.ulonglong) { engine.CancelProbe(uint64(id)) }

//export ChainDeskActivate
func ChainDeskActivate(id C.ulonglong) C.int {
	if engine.ActivateSession(uint64(id)) {
		return 1
	}
	return 0
}

func jsonResult(value any, err error) *C.char {
	if err != nil {
		value = map[string]string{"errorCode": err.Error()}
	}
	encoded, encodeErr := json.Marshal(value)
	if encodeErr != nil {
		encoded = []byte(`{"errorCode":"CORE_ENCODING_FAILED"}`)
	}
	return C.CString(string(encoded))
}

//export ChainDeskImportSubscription
func ChainDeskImportSubscription(data *C.char, length C.int) *C.char {
	result, err := subscription.Parse(C.GoBytes(unsafe.Pointer(data), length))
	return jsonResult(result, err)
}

//export ChainDeskImportRemote
func ChainDeskImportRemote(data *C.char, length C.int) *C.char {
	var req struct {
		URL              string `json:"url"`
		FlattenProviders bool   `json:"flattenProviders"`
	}
	if json.Unmarshal(C.GoBytes(unsafe.Pointer(data), length), &req) != nil || req.URL == "" {
		return jsonResult(nil, errCode("DOWNLOAD_URL_INVALID"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := subscription.FetchRemoteSubscription(ctx, req.URL, req.FlattenProviders)
	return jsonResult(res, err)
}

//export ChainDeskBatchPing
func ChainDeskBatchPing(data *C.char, length C.int) *C.char {
	var req struct {
		Nodes            []subscription.Node `json:"nodes"`
		ResolvedHosts    map[string]string   `json:"resolvedHosts,omitempty"`
		TargetURL        string              `json:"targetUrl"`
		Concurrency      int                 `json:"concurrency"`
		TimeoutMs        int                 `json:"timeoutMs"`
		AllowInsecureTLS bool                `json:"allowInsecureTls,omitempty"`
	}
	if json.Unmarshal(C.GoBytes(unsafe.Pointer(data), length), &req) != nil {
		return jsonResult(nil, errCode("PING_INPUT_INVALID"))
	}
	concurrency := req.Concurrency
	if concurrency <= 0 || concurrency > 16 {
		concurrency = 10
	}
	perNodeTimeout := time.Duration(req.TimeoutMs) * time.Millisecond
	if perNodeTimeout <= 0 || perNodeTimeout > 15*time.Second {
		perNodeTimeout = 4 * time.Second
	}
	budget := engine.ComputeBatchPingBudget(len(req.Nodes), concurrency, perNodeTimeout)
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	release := engine.AcquireStandalonePingDialer()
	defer release()
	results := engine.BatchMeasureDelayWithOptions(ctx, req.Nodes, engine.BatchPingOptions{
		ResolvedHosts:    req.ResolvedHosts,
		TargetURL:        req.TargetURL,
		Concurrency:      concurrency,
		Timeout:          perNodeTimeout,
		AllowInsecureTLS: req.AllowInsecureTLS,
	})
	return jsonResult(map[string]any{"results": results}, nil)
}

//export ChainDeskEncodeQR
func ChainDeskEncodeQR(data *C.char, length C.int) *C.char {
	var req struct {
		Text         string `json:"text"`
		ModulePixels int    `json:"modulePixels"`
	}
	if json.Unmarshal(C.GoBytes(unsafe.Pointer(data), length), &req) != nil {
		return jsonResult(nil, errCode("QR_INPUT_INVALID"))
	}
	pngBytes, err := qrcode.EncodePNG(req.Text, req.ModulePixels)
	if err != nil {
		return jsonResult(nil, err)
	}
	return jsonResult(map[string]string{"pngBase64": base64.StdEncoding.EncodeToString(pngBytes)}, nil)
}

//export ChainDeskDecodeQR
func ChainDeskDecodeQR(data *C.char, length C.int) *C.char {
	rawImg := C.GoBytes(unsafe.Pointer(data), length)
	text, err := qrcode.DecodeImage(rawImg)
	return jsonResult(map[string]string{"text": text}, err)
}

//export ChainDeskExportURI
func ChainDeskExportURI(data *C.char, length C.int) *C.char {
	var node subscription.Node
	if json.Unmarshal(C.GoBytes(unsafe.Pointer(data), length), &node) != nil {
		return jsonResult(nil, errCode("EXPORT_INPUT_INVALID"))
	}
	uri, err := subscription.ExportURI(node)
	return jsonResult(map[string]string{"uri": uri}, err)
}

//export ChainDeskCompileChain
func ChainDeskCompileChain(data *C.char, length C.int) *C.char {
	result, err := engine.CompileChain(C.GoBytes(unsafe.Pointer(data), length))
	return jsonResult(result, err)
}

//export ChainDeskCompileOmni
func ChainDeskCompileOmni(data *C.char, length C.int) *C.char {
	var input chain.OmniInput
	if json.Unmarshal(C.GoBytes(unsafe.Pointer(data), length), &input) != nil {
		return jsonResult(nil, errCode("CHAIN_INPUT_INVALID"))
	}
	result, err := chain.CompileOmni(input)
	return jsonResult(result, err)
}

//export ChainDeskStartChain
func ChainDeskStartChain(data *C.char, length C.int, fd C.int, callback C.uintptr_t) C.ulonglong {
	var protect func(int) bool
	if callback != 0 {
		protect = func(socket int) bool { return C.invoke_protect(callback, C.int(socket)) != 0 }
	}
	id, err := engine.StartChain(C.GoBytes(unsafe.Pointer(data), length), int(fd), protect)
	if err != nil {
		return 0
	}
	return C.ulonglong(id)
}

//export ChainDeskStartOmni
func ChainDeskStartOmni(data *C.char, length C.int, fd C.int, callback C.uintptr_t) *C.char {
	var protect func(int) bool
	if callback != 0 {
		protect = func(socket int) bool { return C.invoke_protect(callback, C.int(socket)) != 0 }
	}
	info, err := engine.StartOmni(C.GoBytes(unsafe.Pointer(data), length), int(fd), protect)
	return jsonResult(info, err)
}

//export ChainDeskProbe
func ChainDeskProbe(id C.ulonglong, data *C.char, length C.int) *C.char {
	var input struct {
		Path         string `json:"path"`
		ExpectedIPv4 string `json:"expectedIpv4"`
		BudgetMillis int    `json:"budgetMillis"`
	}
	if json.Unmarshal(C.GoBytes(unsafe.Pointer(data), length), &input) != nil || input.BudgetMillis < 1 || input.BudgetMillis > 30000 {
		return jsonResult(map[string]string{"errorCode": "PROBE_INPUT_INVALID"}, nil)
	}
	return jsonResult(engine.ProbeSession(uint64(id), input.Path, input.ExpectedIPv4, time.Duration(min(input.BudgetMillis, 30000))*time.Millisecond), nil)
}

//export ChainDeskProbeUnlock
func ChainDeskProbeUnlock(data *C.char, length C.int) *C.char {
	var input struct {
		SocksAddr string `json:"socksAddr"`
		TimeoutMs int    `json:"timeoutMs"`
	}
	if json.Unmarshal(C.GoBytes(unsafe.Pointer(data), length), &input) != nil || input.SocksAddr == "" {
		return jsonResult(nil, errCode("UNLOCK_INPUT_INVALID"))
	}
	timeout := time.Duration(input.TimeoutMs) * time.Millisecond
	if timeout <= 0 || timeout > 25*time.Second {
		timeout = 12 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	dialer := socks5DialFunc(input.SocksAddr)
	return jsonResult(map[string]any{"results": unlock.CheckAll(ctx, dialer, nil, nil)}, nil)
}

//export ChainDeskSealSync
func ChainDeskSealSync(data *C.char, length C.int) *C.char {
	var req struct {
		Payload    omnisync.OmniSyncPayload `json:"payload"`
		Passphrase string                   `json:"passphrase"`
	}
	if json.Unmarshal(C.GoBytes(unsafe.Pointer(data), length), &req) != nil {
		return jsonResult(nil, errCode("SYNC_INPUT_INVALID"))
	}
	sealed, err := omnisync.Seal(req.Payload, req.Passphrase)
	return jsonResult(map[string]string{"bundle": string(sealed)}, err)
}

//export ChainDeskOpenSync
func ChainDeskOpenSync(data *C.char, length C.int) *C.char {
	var req struct {
		Bundle     string `json:"bundle"`
		Passphrase string `json:"passphrase"`
	}
	if json.Unmarshal(C.GoBytes(unsafe.Pointer(data), length), &req) != nil {
		return jsonResult(nil, errCode("SYNC_INPUT_INVALID"))
	}
	opened, err := omnisync.Open([]byte(req.Bundle), req.Passphrase)
	return jsonResult(opened, err)
}

//export ChainDeskSetPerAppPolicy
func ChainDeskSetPerAppPolicy(data *C.char, length C.int) *C.char {
	var policy engine.PerAppPolicy
	if json.Unmarshal(C.GoBytes(unsafe.Pointer(data), length), &policy) != nil {
		return jsonResult(nil, errCode("PER_APP_INPUT_INVALID"))
	}
	err := engine.SetPerAppPolicy(policy)
	return jsonResult(map[string]bool{"success": err == nil}, err)
}

//export ChainDeskRuleManifest
func ChainDeskRuleManifest() *C.char {
	return jsonResult(map[string]any{"ruleVersion": chain.RuleVersion, "files": chain.RuleFiles()}, nil)
}

//export ChainDeskSetRulesDirectory
func ChainDeskSetRulesDirectory(data *C.char, length C.int) *C.char {
	var input struct {
		Path string `json:"path"`
	}
	if json.Unmarshal(C.GoBytes(unsafe.Pointer(data), length), &input) != nil {
		return jsonResult(map[string]string{"errorCode": "RULE_RESOURCE_UNAVAILABLE"}, nil)
	}
	err := engine.SetRulesDirectory(input.Path)
	return jsonResult(map[string]bool{"success": err == nil}, err)
}

//export ChainDeskUpdateSignedRules
func ChainDeskUpdateSignedRules(data *C.char, length C.int) *C.char {
	var req rulesupdate.UpdateRequest
	if json.Unmarshal(C.GoBytes(unsafe.Pointer(data), length), &req) != nil {
		return jsonResult(nil, errCode("RULE_UPDATE_INPUT_INVALID"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	res, err := rulesupdate.UpdateSignedRules(ctx, req)
	return jsonResult(res, err)
}

//export ChainDeskTrimMemory
func ChainDeskTrimMemory() {
	engine.TrimMemory()
}

//export ChainDeskResetConnections
func ChainDeskResetConnections() {
	engine.ResetStaleConnections()
}

//export ChainDeskFree
func ChainDeskFree(value *C.char) {
	C.free(unsafe.Pointer(value))
}

type staticErr string

func (e staticErr) Error() string { return string(e) }
func errCode(c string) error     { return staticErr(c) }

func socks5DialFunc(socksAddr string) unlock.DialFunc {
	return func(ctx context.Context, network, targetAddr string) (net.Conn, error) {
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
		var port int
		for i := 0; i < len(portStr); i++ {
			port = port*10 + int(portStr[i]-'0')
		}
		if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
			conn.Close()
			return nil, err
		}
		var reply [2]byte
		if _, err := conn.Read(reply[:]); err != nil || reply[1] != 0x00 {
			conn.Close()
			return nil, errCode("SOCKS5_HANDSHAKE_FAILED")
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
		if _, err := conn.Read(hdr[:]); err != nil || hdr[1] != 0x00 {
			conn.Close()
			return nil, errCode("SOCKS5_CONNECT_FAILED")
		}
		skip := 0
		switch hdr[3] {
		case 0x01:
			skip = 4 + 2
		case 0x04:
			skip = 16 + 2
		case 0x03:
			var l [1]byte
			if _, err := conn.Read(l[:]); err != nil {
				conn.Close()
				return nil, err
			}
			skip = int(l[0]) + 2
		}
		if skip > 0 {
			buf := make([]byte, skip)
			_, _ = conn.Read(buf)
		}
		return conn, nil
	}
}

func main() {}
