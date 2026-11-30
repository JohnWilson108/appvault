package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JohnWilson108/appvault/internal/ai"
	"github.com/JohnWilson108/appvault/internal/core"
	"github.com/JohnWilson108/appvault/internal/search"
	"github.com/JohnWilson108/appvault/internal/settings"
	"github.com/JohnWilson108/appvault/internal/shortcut"
)

// ── search ───────────────────────────────────────────────────────────────

func (s *server) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Query    string   `json:"query"`
		Snapshot string   `json:"snapshot"`
		Content  *bool    `json:"content"`
		Regex    bool     `json:"regex"`
		Profiles bool     `json:"profiles"`
		Exts     []string `json:"exts"`
		Limit    int      `json:"limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request: " + err.Error()})
		return
	}
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	content := true
	if req.Content != nil {
		content = *req.Content
	}
	res, err := svc.Search(req.Snapshot, search.Options{
		Query:    req.Query,
		Content:  content,
		Regex:    req.Regex,
		Profiles: req.Profiles,
		Exts:     req.Exts,
		Limit:    req.Limit,
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, res)
}

// ── audit ────────────────────────────────────────────────────────────────

func (s *server) handleAudit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Snapshot string  `json:"snapshot"`
		App      string  `json:"app"`
		Rel      string  `json:"rel"`
		Name     string  `json:"name"`
		Content  *string `json:"content"`
		WithAI   bool    `json:"with_ai"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request: " + err.Error()})
		return
	}
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}

	content := ""
	name := req.Name
	if req.Content != nil {
		content = *req.Content
	}
	if name == "" && req.Rel != "" {
		name = req.Rel
	}
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	appName := req.App
	if m, ok := svc.Find(req.App); ok {
		appName = m.Name
	}
	if content == "" && req.Rel != "" {
		v, rerr := svc.ReadFile(req.Snapshot, req.App, req.Rel)
		if rerr != nil {
			fail(w, rerr)
			return
		}
		content = v.Content
		if name == "" {
			name = v.Rel
			if i := strings.LastIndexAny(name, `/\`); i >= 0 {
				name = name[i+1:]
			}
		}
	}
	if name == "" {
		name = "config"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	res, err := core.Audit(ctx, core.AuditRequest{
		App: req.App, AppName: appName, Name: name, Content: content, WithAI: req.WithAI,
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, res)
}

// ── AI configuration ─────────────────────────────────────────────────────

// aiView is what the settings screen is allowed to see: never the raw key.
type aiView struct {
	Provider   string `json:"provider"`
	BaseURL    string `json:"base_url"`
	Model      string `json:"model"`
	KeySet     bool   `json:"key_set"`
	KeyHint    string `json:"key_hint,omitempty"`
	KeyFromEnv bool   `json:"key_from_env"`
	Ready      bool   `json:"ready"`
}

func viewAI(cur settings.AISettings) aiView {
	cfg := ai.ConfigFromSettings()
	view := aiView{
		Provider: cur.Provider,
		BaseURL:  cfg.BaseURL,
		Model:    cfg.Model,
		KeySet:   cfg.APIKey != "",
		Ready:    cfg.Ready() && cfg.APIKey != "",
	}
	if cfg.APIKey != "" {
		if n := len(cfg.APIKey); n > 4 {
			view.KeyHint = "…" + cfg.APIKey[n-4:]
		} else {
			view.KeyHint = "已保存"
		}
	}
	if strings.TrimSpace(os.Getenv("APPVAULT_AI_KEY")) != "" && cur.APIKey == "" {
		view.KeyFromEnv = true
	}
	return view
}

// handleAITest checks an endpoint before it is saved.
func (s *server) handleAITest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Provider string `json:"provider"`
		BaseURL  string `json:"base_url"`
		APIKey   string `json:"api_key"`
		Model    string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request"})
		return
	}
	cfg := ai.Config{
		Provider: req.Provider,
		BaseURL:  req.BaseURL,
		APIKey:   req.APIKey,
		Model:    req.Model,
	}
	if cfg.APIKey == "" {
		// Fall back to the saved key so "test" works without retyping it.
		if saved := ai.ConfigFromSettings(); saved.Provider == req.Provider || req.Provider == "" {
			cfg.APIKey = saved.APIKey
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	reply, err := ai.Ping(ctx, cfg)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "reply": reply, "endpoint": cfg.Endpoint()})
}

// ── MCP helper ───────────────────────────────────────────────────────────

// mcpSnippet is the JSON block a user pastes into an MCP client.
func (s *server) mcpSnippet() map[string]any {
	exe, err := os.Executable()
	if err != nil {
		exe = "appvault"
	}
	exe, _ = filepath.Abs(exe)
	entry := map[string]any{
		"command": exe,
		"args":    []string{"mcp"},
	}
	// A relative vault path would break when the client starts us from another
	// working directory, so it only travels if it is absolute.
	if s.vaultDir != "" && filepath.IsAbs(s.vaultDir) {
		entry["args"] = []string{"mcp", "--vault", s.vaultDir}
	}
	config := map[string]any{"mcpServers": map[string]any{"appvault": entry}}
	raw, _ := json.MarshalIndent(config, "", "  ")
	return map[string]any{
		"command": exe,
		"args":    entry["args"],
		"json":    string(raw),
		"targets": mcpTargets(),
	}
}

type mcpTarget struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	// Exists tells the UI whether this client is installed on this machine.
	Exists bool `json:"exists"`
}

func mcpTargets() []mcpTarget {
	home, _ := os.UserHomeDir()
	appdata := os.Getenv("APPDATA")
	list := []mcpTarget{
		{ID: "workbuddy", Name: "WorkBuddy / CodeBuddy", Path: filepath.Join(home, ".workbuddy", "mcp.json")},
		{ID: "claude", Name: "Claude Desktop", Path: filepath.Join(appdata, "Claude", "claude_desktop_config.json")},
		{ID: "cursor", Name: "Cursor", Path: filepath.Join(home, ".cursor", "mcp.json")},
		{ID: "vscode", Name: "VS Code", Path: filepath.Join(home, ".vscode", "mcp.json")},
	}
	for i := range list {
		if fi, err := os.Stat(filepath.Dir(list[i].Path)); err == nil && fi.IsDir() {
			list[i].Exists = true
		}
	}
	return list
}

func (s *server) handleMCP(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.mcpSnippet())
}

// handleMCPRegister merges the appvault entry into a client's config file,
// keeping a .bak of whatever was there before.
func (s *server) handleMCPRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string `json:"target"`
		Path   string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request"})
		return
	}
	var path string
	for _, t := range mcpTargets() {
		if t.ID == req.Target {
			path = t.Path
			break
		}
	}
	if req.Path != "" {
		path = settings.ExpandUser(req.Path)
	}
	if path == "" {
		writeJSON(w, 400, map[string]string{"error": "不知道要写入哪个客户端"})
		return
	}

	existing := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &existing); err != nil {
			writeJSON(w, 400, map[string]string{"error": "现有配置不是合法 JSON，先手动修一下：" + path})
			return
		}
		if err := os.WriteFile(path+".bak", raw, 0o600); err != nil {
			fail(w, err)
			return
		}
	}

	servers, _ := existing["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	snippet := s.mcpSnippet()
	exe, _ := os.Executable()
	exe, _ = filepath.Abs(exe)
	args := []any{"mcp"}
	if s.vaultDir != "" && filepath.IsAbs(s.vaultDir) {
		args = append(args, "--vault", s.vaultDir)
	}
	servers["appvault"] = map[string]any{"command": exe, "args": args}
	existing["mcpServers"] = servers

	raw, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		fail(w, err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fail(w, err)
		return
	}
	if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "path": path, "snippet": snippet})
}

// ── shortcut ─────────────────────────────────────────────────────────────

func (s *server) handleShortcut(w http.ResponseWriter, r *http.Request) {
	path, err := shortcut.Create("")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"path": path})
}
