// Package mcp exposes the vault to other agents over the Model Context
// Protocol, using the stdio transport: one JSON object per line on stdin,
// one per line on stdout, nothing else on stdout.
//
//	appvault mcp
//
// Register it in any MCP client with command "appvault" and args ["mcp"].
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/JohnWilson108/appvault/internal/core"
)

// protocolVersion is the revision this server implements.
const protocolVersion = "2025-06-18"

// Request is one JSON-RPC call.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Server serves one stdio session.
type Server struct {
	vaultDir string
	version  string

	mu sync.Mutex
}

// New builds a server. vaultDir may be empty, in which case the saved
// preference or the default location is used.
func New(vaultDir, version string) *Server {
	return &Server{vaultDir: vaultDir, version: version}
}

// Serve runs until stdin closes.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 32<<20)
	w := bufio.NewWriter(out)
	defer w.Flush()

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req Request
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			write(w, response{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error: " + err.Error()}})
			continue
		}
		// Notifications carry no id and expect no answer.
		notification := len(req.ID) == 0

		resp, ok := s.handle(ctx, req)
		if ok && !notification {
			write(w, resp)
		}
	}
	return sc.Err()
}

func write(w *bufio.Writer, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		raw, _ = json.Marshal(response{JSONRPC: "2.0", Error: &rpcError{Code: -32603, Message: err.Error()}})
	}
	w.Write(raw)
	w.WriteByte('\n')
	w.Flush()
}

func (s *Server) handle(ctx context.Context, req Request) (response, bool) {
	reply := func(result any) (response, bool) {
		return response{JSONRPC: "2.0", ID: req.ID, Result: result}, true
	}
	fail := func(code int, msg string) (response, bool) {
		return response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: code, Message: msg}}, true
	}

	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		version := protocolVersion
		if p.ProtocolVersion != "" && p.ProtocolVersion < protocolVersion {
			// Answer with what the client asked for when it is older; the tool
			// surface here has not changed across revisions.
			version = p.ProtocolVersion
		}
		return reply(map[string]any{
			"protocolVersion": version,
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "appvault",
				"version": s.version,
				"title":   "AppVault",
			},
			"instructions": "AppVault 备份与还原 Windows 软件配置。先用 vault_status 看有哪些应用和快照，" +
				"list_files 看快照里存了什么，read_config 读内容，audit_config 检查配置有没有写错。",
		})

	case "notifications/initialized", "initialized", "notifications/cancelled":
		return response{}, false

	case "ping":
		return reply(map[string]any{})

	case "tools/list":
		return reply(map[string]any{"tools": s.toolList()})

	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(-32602, "invalid params: "+err.Error())
		}
		tool, ok := s.tools()[p.Name]
		if !ok {
			return fail(-32602, "unknown tool "+p.Name)
		}
		if p.Arguments == nil {
			p.Arguments = map[string]any{}
		}
		result, err := tool.run(ctx, s, p.Arguments)
		if err != nil {
			return reply(map[string]any{
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
				"isError": true,
			})
		}
		text := format(result)
		return reply(map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": false,
		})

	case "resources/list":
		return reply(map[string]any{"resources": []any{}})

	case "prompts/list":
		return reply(map[string]any{"prompts": []any{}})
	}
	return fail(-32601, "method not found: "+req.Method)
}

func format(v any) string {
	switch s := v.(type) {
	case string:
		return s
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(raw)
}

// service opens the vault for one call so profile edits made in between are
// always visible.
func (s *Server) service() (*core.Service, error) {
	root := s.vaultDir
	if root == "" {
		return core.Open("")
	}
	return core.Open(root)
}

// Main is the entry point used by the CLI.
func Main(vaultDir, version string) error {
	return New(vaultDir, version).Serve(context.Background(), os.Stdin, os.Stdout)
}
