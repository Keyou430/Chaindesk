package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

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
