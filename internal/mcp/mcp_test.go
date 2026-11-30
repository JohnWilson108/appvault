package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// run feeds newline-delimited requests through Serve and returns the replies.
func run(t *testing.T, lines ...string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	srv := New("", "test")
	if err := srv.Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatalf("serve: %v", err)
	}
	var replies []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("reply is not JSON: %q", line)
		}
		replies = append(replies, m)
	}
	return replies
}

func TestInitializeAndToolList(t *testing.T) {
	replies := run(t,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	)
	// The notification must not produce a reply.
	if len(replies) != 2 {
		t.Fatalf("got %d replies, want 2", len(replies))
	}
	init := replies[0]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-06-18" {
		t.Errorf("protocolVersion = %v", init["protocolVersion"])
	}
	info := init["serverInfo"].(map[string]any)
	if info["name"] != "appvault" {
		t.Errorf("serverInfo.name = %v", info["name"])
	}

	tools := replies[1]["result"].(map[string]any)["tools"].([]any)
	if len(tools) < 15 {
		t.Fatalf("only %d tools", len(tools))
	}
	names := map[string]bool{}
	for _, raw := range tools {
		tool := raw.(map[string]any)
		names[tool["name"].(string)] = true
		if tool["inputSchema"] == nil || tool["description"] == "" {
			t.Errorf("tool %v is missing a schema or description", tool["name"])
		}
	}
	for _, want := range []string{"vault_status", "read_config", "audit_config", "search", "pack", "restore_snapshot"} {
		if !names[want] {
			t.Errorf("missing tool %q", want)
		}
	}
}

func TestUnknownMethodAndTool(t *testing.T) {
	replies := run(t,
		`{"jsonrpc":"2.0","id":1,"method":"nope/nope"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"nope","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
	)
	firstErr := replies[0]["error"].(map[string]any)
	if firstErr["code"].(float64) != -32601 {
		t.Errorf("unknown method code = %v", firstErr["code"])
	}
	if replies[2]["result"] == nil {
		t.Errorf("ping did not answer")
	}
}

func TestParseError(t *testing.T) {
	replies := run(t, `{not json}`)
	if len(replies) != 1 {
		t.Fatalf("got %d replies", len(replies))
	}
	errObj := replies[0]["error"].(map[string]any)
	if errObj["code"].(float64) != -32700 {
		t.Errorf("code = %v", errObj["code"])
	}
}
