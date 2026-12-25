//go:build windows

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestEphemeralNamedPipeRoundtrip(t *testing.T) {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &tok); err != nil {
		t.Fatalf("open process token: %v", err)
	}
	defer tok.Close()
	tu, err := tok.GetTokenUser()
	if err != nil {
		t.Fatalf("get token user: %v", err)
	}
	ownerSID := tu.User.Sid.String()
	secretToken := strings.Repeat("f", 64)
	pipeName := fmt.Sprintf(`\\.\pipe\omniproxy-tun-service-test-%d-%d`, os.Getpid(), time.Now().UnixNano())

	srv, err := newPipeServer(pipeName, ownerSID, secretToken, t.TempDir(), t.TempDir(), &managedCore{})
	if err != nil {
		t.Fatalf("newPipeServer: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.run()
	}()
	defer func() {
		srv.stop()
		<-done
	}()

	time.Sleep(100 * time.Millisecond)

	callPipe := func(req IPCRequest) IPCResponse {
		t.Helper()
		f, err := os.OpenFile(pipeName, os.O_RDWR, 0)
		if err != nil {
			t.Fatalf("open pipe %s: %v", pipeName, err)
		}
		defer f.Close()

		data, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, '\n')
		if _, err := f.Write(data); err != nil {
			t.Fatalf("write pipe: %v", err)
		}
		line, err := bufio.NewReader(f).ReadBytes('\n')
		if err != nil {
			t.Fatalf("read pipe: %v", err)
		}
		var resp IPCResponse
		if err := json.Unmarshal(line, &resp); err != nil {
			t.Fatalf("unmarshal response: %v (raw=%q)", err, string(line))
		}
		return resp
	}

	pingResp := callPipe(IPCRequest{Action: "ping"})
	if !pingResp.OK || pingResp.ProtocolVersion != ProtocolVersion || pingResp.CoreRunning {
		t.Fatalf("unexpected ping response: %#v", pingResp)
	}

	unauthResp := callPipe(IPCRequest{Action: "start", Token: strings.Repeat("0", 64), ConfigYAML: "mixed-port: 7897"})
	if unauthResp.OK || unauthResp.ErrorCode != "INVALID_TOKEN" {
		t.Fatalf("expected INVALID_TOKEN, got: %#v", unauthResp)
	}

	statusResp := callPipe(IPCRequest{Action: "status"})
	if !statusResp.OK || statusResp.Version != ServiceVersion {
		t.Fatalf("unexpected status response: %#v", statusResp)
	}
}
