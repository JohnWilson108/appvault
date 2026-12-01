package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/JohnWilson108/appvault/internal/ai"
	"github.com/JohnWilson108/appvault/internal/core"
	"github.com/JohnWilson108/appvault/internal/discover"
	"github.com/JohnWilson108/appvault/internal/reg"
	"github.com/JohnWilson108/appvault/internal/settings"
	"github.com/JohnWilson108/appvault/internal/vars"
	"github.com/JohnWilson108/appvault/internal/vault"
)

// ── discovery ────────────────────────────────────────────────────────────

type discoveryCache struct {
	mu      sync.Mutex
	result  *discover.Result
	at      time.Time
	vaultID string
}

// handleDiscover scans the machine. Results are cached for a minute unless the
// caller asks for a refresh, because a full scan touches hundreds of folders.
func (s *server) handleDiscover(w http.ResponseWriter, r *http.Request) {
	refresh := r.URL.Query().Get("refresh") != ""
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	s.disc.mu.Lock()
	if !refresh && s.disc.result != nil && s.disc.vaultID == svc.V.Root &&
		time.Since(s.disc.at) < time.Minute {
		res := s.disc.result
		s.disc.mu.Unlock()
		writeJSON(w, 200, res)
		return
	}
	s.disc.mu.Unlock()

	res, err := svc.Discover(settings.Load().ScanRoots)
	if err != nil {
		fail(w, err)
		return
	}
	s.disc.mu.Lock()
	s.disc.result, s.disc.at, s.disc.vaultID = res, time.Now(), svc.V.Root
	s.disc.mu.Unlock()
	writeJSON(w, 200, res)
}

// handleAddProfile creates a profile from a hand-picked folder, a file, or a
// generated YAML document.
func (s *server) handleAddProfile(w http.ResponseWriter, r *http.Request) {
	var req core.AddProfileOptions
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request: " + err.Error()})
		return
	}
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	m, err := svc.AddProfile(req)
	if err != nil {
		fail(w, err)
		return
	}
	// Invalidate the discovery cache: coverage just changed.
	s.disc.mu.Lock()
	s.disc.result = nil
	s.disc.mu.Unlock()
	writeJSON(w, 200, map[string]any{"id": m.ID, "name": m.Name})
}

func (s *server) handleRemoveProfile(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID      string `json:"id"`
		Disable *bool  `json:"disabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request"})
		return
	}
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	if req.Disable != nil {
		err = svc.SetProfileDisabled(req.ID, *req.Disable)
	} else {
		err = svc.RemoveProfile(req.ID)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleProfile reads or writes the YAML text of a profile.
func (s *server) handleProfile(w http.ResponseWriter, r *http.Request) {
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	if r.Method == http.MethodGet {
		id := r.URL.Query().Get("id")
		origin, path, text, err := svc.ProfileSource(id)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"id": id, "origin": origin, "path": path, "yaml": text})
		return
	}
	var req struct {
		ID   string `json:"id"`
		YAML string `json:"yaml"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request"})
		return
	}
	if err := svc.SaveProfileSource(req.ID, req.YAML); err != nil {
		fail(w, err)
		return
	}
	s.disc.mu.Lock()
	s.disc.result = nil
	s.disc.mu.Unlock()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ── snapshot browsing ────────────────────────────────────────────────────

func (s *server) handleTree(w http.ResponseWriter, r *http.Request) {
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	tree, err := svc.Tree(r.URL.Query().Get("snapshot"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, tree)
}

func (s *server) handleFile(w http.ResponseWriter, r *http.Request) {
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	if r.Method == http.MethodGet {
		q := r.URL.Query()
		v, err := svc.ReadFile(q.Get("snapshot"), q.Get("app"), q.Get("rel"))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, v)
		return
	}
	var req struct {
		Snapshot string `json:"snapshot"`
		App      string `json:"app"`
		Rel      string `json:"rel"`
		Content  string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request"})
		return
	}
	v, err := svc.SaveFile(req.Snapshot, req.App, req.Rel, req.Content)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *server) handlePush(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Snapshot string `json:"snapshot"`
		App      string `json:"app"`
		Rel      string `json:"rel"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request"})
		return
	}
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	dest, err := svc.PushFile(req.Snapshot, req.App, req.Rel)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"dest": dest})
}

// ── where an application keeps its settings ──────────────────────────────

// pathInfo is one place a profile reads from, resolved for this machine.
type pathInfo struct {
	Label    string `json:"label,omitempty"`
	Template string `json:"template"` // as written in the profile, %APPDATA%\…
	Path     string `json:"path"`     // expanded
	Kind     string `json:"kind"`     // dir | file
	Exists   bool   `json:"exists"`
}

// handlePaths answers "where does this application keep its settings". The
// profile text already says so, but a path with %APPDATA% in it is not
// something the user can paste into Explorer, and a profile may read five
// directories at once.
func (s *server) handlePaths(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	m, ok := svc.Find(id)
	if !ok {
		writeJSON(w, 404, map[string]string{"error": "没有这个 profile：" + id})
		return
	}

	paths := make([]pathInfo, 0, len(m.Sources.Files))
	for _, f := range m.Sources.Files {
		expanded := vars.Expand(f.From)
		info := pathInfo{Label: f.Label, Template: f.From, Path: expanded, Kind: "dir"}
		if fi, err := os.Stat(expanded); err == nil {
			info.Exists = true
			if !fi.IsDir() {
				info.Kind = "file"
			}
		}
		paths = append(paths, info)
	}

	keys := make([]string, 0, len(m.Sources.Registry))
	for _, k := range m.Sources.Registry {
		keys = append(keys, reg.NormalizeKey(k.Key))
	}

	writeJSON(w, 200, map[string]any{
		"id":       m.ID,
		"name":     m.Name,
		"origin":   m.Origin,
		"paths":    paths,
		"registry": keys,
	})
}

// ── export ───────────────────────────────────────────────────────────────

func (s *server) handleExport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Snapshot string `json:"snapshot"`
		Target   string `json:"target"`
		Folder   bool   `json:"folder"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request"})
		return
	}
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	target := settings.ExpandUser(req.Target)
	if target == "" {
		target = settings.Load().ExportDir
	}
	if target == "" {
		if home, err := os.UserHomeDir(); err == nil {
			target = filepath.Join(home, "Desktop")
		}
	}
	var out string
	if req.Folder {
		out, err = svc.ExportDir(req.Snapshot, target)
	} else {
		out, err = svc.ExportZip(req.Snapshot, target)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"path": out})
}

// ── settings ─────────────────────────────────────────────────────────────

func (s *server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		cur := settings.Load()
		root, _ := vault.DefaultRoot()
		path, _ := settings.Path()
		writeJSON(w, 200, map[string]any{
			"settings":   cur,
			"ai":         viewAI(cur.AI),
			"ai_presets": ai.Providers,
			"file":       path,
			"default":    root,
			"vault":      s.root(),
			"platform":   runtime.GOOS,
		})
		return
	}
	var req struct {
		VaultDir   *string  `json:"vault_dir"`
		ExportDir  *string  `json:"export_dir"`
		ScanRoots  []string `json:"scan_roots"`
		AutoRedact *bool    `json:"auto_redact"`
		Lang       *string  `json:"lang"`
		Theme      *string  `json:"theme"`
		Accent     *string  `json:"accent"`
		AI         *struct {
			Provider string `json:"provider"`
			BaseURL  string `json:"base_url"`
			APIKey   string `json:"api_key"`
			Model    string `json:"model"`
			ClearKey bool   `json:"clear_key"`
		} `json:"ai"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request"})
		return
	}
	cur := settings.Load()
	if req.VaultDir != nil {
		p := settings.ExpandUser(*req.VaultDir)
		if p != "" {
			if _, err := vault.Init(p); err != nil {
				fail(w, err)
				return
			}
		}
		cur.VaultDir = p
	}
	if req.ExportDir != nil {
		cur.ExportDir = settings.ExpandUser(*req.ExportDir)
	}
	if req.ScanRoots != nil {
		cur.ScanRoots = req.ScanRoots
	}
	if req.AutoRedact != nil {
		cur.AutoRedact = *req.AutoRedact
	}
	if req.Lang != nil {
		switch v := strings.ToLower(strings.TrimSpace(*req.Lang)); v {
		case "auto", "zh", "en":
			cur.Lang = v
		}
	}
	if req.Theme != nil {
		switch v := strings.ToLower(strings.TrimSpace(*req.Theme)); v {
		case "auto", "light", "dark":
			cur.Theme = v
		}
	}
	if req.Accent != nil {
		switch v := strings.ToLower(strings.TrimSpace(*req.Accent)); v {
		case "violet", "blue", "teal", "green", "rose", "amber", "graphite":
			cur.Accent = v
		}
	}
	if req.AI != nil {
		cur.AI.Provider = strings.TrimSpace(req.AI.Provider)
		cur.AI.BaseURL = settings.ExpandUser(req.AI.BaseURL)
		cur.AI.Model = strings.TrimSpace(req.AI.Model)
		switch {
		case req.AI.ClearKey:
			cur.AI.APIKey = ""
		case strings.TrimSpace(req.AI.APIKey) != "":
			cur.AI.APIKey = strings.TrimSpace(req.AI.APIKey)
		}
	}
	if err := settings.Save(cur); err != nil {
		fail(w, err)
		return
	}
	s.disc.mu.Lock()
	s.disc.result = nil
	s.disc.mu.Unlock()
	writeJSON(w, 200, map[string]any{"vault": s.root(), "ai": viewAI(cur.AI)})
}

// ── native pickers ───────────────────────────────────────────────────────

// handlePick opens the OS file dialog. The browser cannot hand back a real
// path, and a path is exactly what the profile needs.
func (s *server) handlePick(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind  string `json:"kind"` // folder | file
		Title string `json:"title"`
		Start string `json:"start"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	if runtime.GOOS != "windows" {
		writeJSON(w, 501, map[string]string{"error": "系统对话框仅在 Windows 上可用，请直接粘贴路径"})
		return
	}
	path, err := pickWindows(req.Kind, req.Title, req.Start)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"path": path})
}

const pickerScript = `
Add-Type -AssemblyName System.Windows.Forms | Out-Null
$d = New-Object System.Windows.Forms.@DIALOG@
$d.Description = '@TITLE@'
@START@
$f = $d.ShowDialog()
if ($f -eq [System.Windows.Forms.DialogResult]::OK) {
  [Console]::OutputEncoding = [System.Text.Encoding]::UTF8
  Write-Output $d.@RESULT@
}
`

func pickWindows(kind, title, start string) (string, error) {
	if title == "" {
		title = "选择文件夹"
	}
	dialog, result := "FolderBrowserDialog", "SelectedPath"
	if strings.EqualFold(kind, "file") {
		dialog, result = "OpenFileDialog", "FileName"
		title = strings.ReplaceAll(title, "文件夹", "文件")
	}
	script := strings.ReplaceAll(pickerScript, "@DIALOG@", dialog)
	script = strings.ReplaceAll(script, "@TITLE@", strings.ReplaceAll(title, "'", "''"))
	script = strings.ReplaceAll(script, "@RESULT@", result)
	start = strings.TrimSpace(start)
	if start != "" {
		if fi, err := os.Stat(start); err == nil {
			if !fi.IsDir() {
				start = filepath.Dir(start)
			}
			esc := strings.ReplaceAll(start, "'", "''")
			if dialog == "FolderBrowserDialog" {
				script = strings.Replace(script, "@START@", "$d.SelectedPath = '"+esc+"'", 1)
			} else {
				script = strings.Replace(script, "@START@", "$d.InitialDirectory = '"+esc+"'", 1)
			}
		}
	}
	script = strings.Replace(script, "@START@", "", 1)

	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-NonInteractive", "-Command", script)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("打开系统对话框失败：%v", err)
	}
	path := strings.TrimSpace(string(out))
	if path == "" {
		return "", fmt.Errorf("没有选择任何路径")
	}
	return path, nil
}
