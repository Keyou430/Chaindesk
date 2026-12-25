package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestServeStdioBoundsRequestsAndAcceptsCancellationWhenFull(t *testing.T) {
	// 只监听本机，不完成 TLS 握手，让首批请求一直占用执行名额。
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var input strings.Builder
	for id := 1; id <= 8; id++ {
		fmt.Fprintf(&input, "{\"id\":%d,\"cmd\":\"import-remote\",\"payload\":{\"url\":\"https://%s/sub\"}}\n", id, ln.Addr())
	}
	input.WriteString("{\"id\":9,\"cmd\":\"ping-worker\"}\n")
	for id := 1; id <= 8; id++ {
		fmt.Fprintf(&input, "{\"id\":%d,\"cmd\":\"cancel\"}\n", id)
	}
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- serveStdio(strings.NewReader(input.String()), &out) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not release blocked requests on cancellation")
	}
	decoder := json.NewDecoder(&out)
	seen := map[uint64]string{}
	for decoder.More() {
		var resp rpcResponse
		if err := decoder.Decode(&resp); err != nil {
			t.Fatal(err)
		}
		if _, exists := seen[resp.ID]; exists || resp.OK {
			t.Fatalf("unexpected reply: %+v", resp)
		}
		seen[resp.ID] = resp.ErrorCode
	}
	if seen[9] != "RPC_BUSY" {
		t.Fatalf("excess request was not rejected: %v", seen)
	}
	for id := uint64(1); id <= 8; id++ {
		if seen[id] != "RPC_CANCELLED" {
			t.Fatalf("missing cancellation for %d: %v", id, seen)
		}
	}
}

func TestServeStdioMultiplexedRequests(t *testing.T) {
	uri := "anytls://secretpass@edge.example.com:443?sni=edge.example.com#WinFastNode"
	req1, _ := json.Marshal(rpcRequest{
		ID:     101,
		Cmd:    "ping-worker",
		Payload: json.RawMessage(`{}`),
	})
	req2, _ := json.Marshal(rpcRequest{
		ID:     102,
		Cmd:    "import",
		RawB64: base64.StdEncoding.EncodeToString([]byte(uri)),
	})
	req3, _ := json.Marshal(rpcRequest{
		ID:     103,
		Cmd:    "unknown-cmd",
		Payload: json.RawMessage(`{}`),
	})

	input := strings.Join([]string{string(req1), string(req2), string(req3)}, "\n") + "\n"
	var out bytes.Buffer
	if err := serveStdio(strings.NewReader(input), &out); err != nil {
		t.Fatalf("serveStdio returned error: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 responses, got %d: %s", len(lines), out.String())
	}

	seen := map[uint64]rpcResponse{}
	for _, line := range lines {
		var resp rpcResponse
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("unmarshal response line %q: %v", line, err)
		}
		seen[resp.ID] = resp
	}

	if !seen[101].OK {
		t.Fatalf("expected request 101 to succeed: %+v", seen[101])
	}
	if !seen[102].OK {
		t.Fatalf("expected request 102 (import) to succeed: %+v", seen[102])
	}
	if seen[103].OK || seen[103].ErrorCode != "UNKNOWN_COMMAND" {
		t.Fatalf("expected request 103 to return UNKNOWN_COMMAND, got %+v", seen[103])
	}
}
