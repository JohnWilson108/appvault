// Package gui serves the AppVault desktop window: an embedded web UI talking
// to a loopback-only HTTP API. It keeps the single-binary promise — no
// runtime, no installer, no external assets.
package gui

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/JohnWilson108/appvault/internal/core"
	"github.com/JohnWilson108/appvault/internal/settings"
	"github.com/JohnWilson108/appvault/internal/vault"
)

//go:embed all:assets
var assets embed.FS

// Options configures Serve.
type Options struct {
	VaultDir string
	Port     int
	Open     bool // open the default browser
}

type server struct {
	// vaultDir is set only when the user passed --vault; otherwise the saved
	// preference decides, so the Settings tab can move the repository.
	vaultDir string
	port     int

	mu   sync.Mutex
	jobs map[string]*packJob

	disc discoveryCache
}

// root resolves the active vault directory for this request.
func (s *server) root() string {
	if s.vaultDir != "" {
		return s.vaultDir
	}
	if p := settings.Load().VaultDir; p != "" {
		return p
	}
	if p, err := vault.DefaultRoot(); err == nil {
		return p
	}
	return s.vaultDir
}

type packJob struct {
	mu     sync.Mutex
	events []core.PackEvent
	done   bool
	err    string
	result *core.PackResult
}

func (j *packJob) push(ev core.PackEvent) {
	j.mu.Lock()
	defer j.mu.Unlock()
	// Replace the "packing" placeholder for the same app with its result.
	if n := len(j.events); n > 0 && j.events[n-1].ID == ev.ID && j.events[n-1].Status == "packing" {
		j.events[n-1] = ev
		return
	}
	j.events = append(j.events, ev)
}

func (j *packJob) finish(err error, res *core.PackResult) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.done = true
	if err != nil {
		j.err = err.Error()
	}
	j.result = res
}

func (j *packJob) snapshot() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := map[string]any{
		"events": j.events,
		"done":   j.done,
		"error":  j.err,
	}
	if j.result != nil && j.result.Snapshot != nil {
		s := j.result.Snapshot
		out["snapshot"] = map[string]any{
			"id":      s.ID,
			"apps":    len(s.Apps),
			"files":   s.TotalFiles(),
			"size":    s.TotalSize(),
			"skipped": j.result.Skipped,
		}
	}
	return out
}

// Instance is a running server. The desktop shell starts one and hands its URL
// to a window; `appvault gui` starts one and opens the default browser.
type Instance struct {
	URL  string
	Port int
	Root string

	srv *http.Server
	ln  net.Listener
}

// Stop shuts the listener down.
func (i *Instance) Stop() error {
	if i == nil || i.srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return i.srv.Shutdown(ctx)
}

// Start binds the loopback port and begins serving. It never prints.
func Start(opts Options) (*Instance, error) {
	s := &server{vaultDir: strings.TrimSpace(opts.VaultDir), jobs: map[string]*packJob{}}
	root := s.root()
	if _, err := core.Open(root); err != nil {
		// A first run has no vault yet: create one so the window is usable.
		if _, ierr := core.Init(root); ierr != nil {
			return nil, fmt.Errorf("cannot open or create vault at %s: %w", root, ierr)
		}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(opts.Port))
	if err != nil {
		return nil, err
	}
	s.port = ln.Addr().(*net.TCPAddr).Port
	inst := &Instance{
		URL:  fmt.Sprintf("http://127.0.0.1:%d/", s.port),
		Port: s.port,
		Root: root,
		ln:   ln,
		srv:  &http.Server{Handler: s.routes(), ReadHeaderTimeout: 5 * time.Second},
	}
	go inst.srv.Serve(ln)
	return inst, nil
}

// Serve starts the local server and blocks until the process is interrupted.
func Serve(opts Options) error {
	inst, err := Start(opts)
	if err != nil {
		return err
	}
	host, _ := os.Hostname()
	fmt.Printf("\n  AppVault %s\n", core.Version)
	fmt.Printf("  仓库  %s\n", inst.Root)
	fmt.Printf("  机器  %s\n\n", host)
	fmt.Printf("  界面  %s\n", inst.URL)
	fmt.Printf("  关闭这个窗口即可退出\n\n")

	if opts.Open {
		go func() {
			time.Sleep(150 * time.Millisecond)
			openBrowser(inst.URL)
		}()
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	return inst.Stop()
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()

	static, _ := fs.Sub(assets, "assets")
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		raw, err := assets.ReadFile("assets/index.html")
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(raw)
	})

	mux.HandleFunc("/api/state", s.handleState)
	mux.HandleFunc("/api/pack", s.handlePack)
	mux.HandleFunc("/api/job", s.handleJob)
	mux.HandleFunc("/api/plan", s.handlePlan)
	mux.HandleFunc("/api/restore", s.handleRestore)
	mux.HandleFunc("/api/verify", s.handleVerify)
	mux.HandleFunc("/api/reveal", s.handleReveal)
	mux.HandleFunc("/api/paths", s.handlePaths)
	mux.HandleFunc("/api/discover", s.handleDiscover)
	mux.HandleFunc("/api/profile", s.handleProfile)
	mux.HandleFunc("/api/profile/add", s.handleAddProfile)
	mux.HandleFunc("/api/profile/remove", s.handleRemoveProfile)
	mux.HandleFunc("/api/tree", s.handleTree)
	mux.HandleFunc("/api/file", s.handleFile)
	mux.HandleFunc("/api/file/push", s.handlePush)
	mux.HandleFunc("/api/export", s.handleExport)
	mux.HandleFunc("/api/settings", s.handleSettings)
	mux.HandleFunc("/api/pick", s.handlePick)
	mux.HandleFunc("/api/search", s.handleSearch)
	mux.HandleFunc("/api/audit", s.handleAudit)
	mux.HandleFunc("/api/ai/test", s.handleAITest)
	mux.HandleFunc("/api/mcp", s.handleMCP)
	mux.HandleFunc("/api/mcp/register", s.handleMCPRegister)
	mux.HandleFunc("/api/shortcut", s.handleShortcut)

	// The window takes its taskbar icon from the page favicon.
	mux.HandleFunc("/favicon.ico", s.asset("assets/favicon.ico", "image/x-icon"))
	mux.HandleFunc("/icon.png", s.asset("assets/icon-256.png", "image/png"))

	return s.guard(mux)
}

// guard rejects cross-site requests: this server has full access to the user's
// configuration files, so a random web page must not be able to drive it.
func (s *server) guard(next http.Handler) http.Handler {
	allowed := map[string]bool{
		fmt.Sprintf("http://127.0.0.1:%d", s.port): true,
		fmt.Sprintf("http://localhost:%d", s.port): true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && !allowed[origin] {
			http.Error(w, "cross-origin request refused", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost {
			// Requiring a JSON content type defeats simple form posts.
			if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				http.Error(w, "expected application/json", http.StatusUnsupportedMediaType)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) svc() (*core.Service, error) { return core.Open(s.root()) }

// asset serves one embedded binary file with a fixed content type.
func (s *server) asset(name, mime string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := assets.ReadFile(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Write(raw)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
}

func (s *server) handleState(w http.ResponseWriter, r *http.Request) {
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	apps := svc.Status(true)
	snaps, err := svc.Snapshots()
	if err != nil {
		snaps = nil
	}
	detected := 0
	for _, a := range apps {
		if a.Detected {
			detected++
		}
	}
	writeJSON(w, 200, map[string]any{
		"version":   core.Version,
		"vault":     svc.V.Root,
		"machine":   svc.V.Meta.Machine,
		"apps":      apps,
		"snapshots": snaps,
		"detected":  detected,
		"warnings":  svc.Warnings,
	})
}

type packReq struct {
	IDs  []string `json:"ids"`
	Note string   `json:"note"`
	All  bool     `json:"all"`
}

func (s *server) handlePack(w http.ResponseWriter, r *http.Request) {
	var req packReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request: " + err.Error()})
		return
	}
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	buf := make([]byte, 8)
	rand.Read(buf)
	id := hex.EncodeToString(buf)

	job := &packJob{}
	s.mu.Lock()
	s.jobs[id] = job
	s.mu.Unlock()

	go func() {
		res, err := svc.Pack(core.PackOptions{IDs: req.IDs, Note: req.Note, All: req.All}, job.push)
		job.finish(err, res)
	}()
	writeJSON(w, 200, map[string]string{"job": id})
}

func (s *server) handleJob(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	s.mu.Lock()
	job := s.jobs[id]
	s.mu.Unlock()
	if job == nil {
		writeJSON(w, 404, map[string]string{"error": "unknown job"})
		return
	}
	writeJSON(w, 200, job.snapshot())
}

type snapshotReq struct {
	Snapshot string   `json:"snapshot"`
	IDs      []string `json:"ids"`
}

func (s *server) handlePlan(w http.ResponseWriter, r *http.Request) {
	var req snapshotReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request: " + err.Error()})
		return
	}
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	p, err := svc.Plan(req.Snapshot, req.IDs)
	if err != nil {
		fail(w, err)
		return
	}
	names := map[string]string{}
	for _, a := range svc.Manifests {
		names[a.ID] = a.Name
	}
	writeJSON(w, 200, map[string]any{"plan": p, "names": names})
}

func (s *server) handleRestore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Snapshot string   `json:"snapshot"`
		IDs      []string `json:"ids"`
		Redacted bool     `json:"force_redacted"`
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
	p, err := svc.Plan(req.Snapshot, req.IDs)
	if err != nil {
		fail(w, err)
		return
	}
	res, err := svc.Apply(p, req.Redacted)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var req snapshotReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request: " + err.Error()})
		return
	}
	svc, err := s.svc()
	if err != nil {
		fail(w, err)
		return
	}
	res, err := svc.Verify(req.Snapshot)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *server) handleReveal(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string `json:"target"`
		ID     string `json:"id"`
		Path   string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request: " + err.Error()})
		return
	}
	if req.Target == "path" {
		p := settings.ExpandUser(strings.TrimSpace(req.Path))
		if p == "" {
			writeJSON(w, 400, map[string]string{"error": "没有给路径"})
			return
		}
		if err := revealPath(p); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	path := s.root()
	if req.Target == "snapshot" && req.ID != "" {
		path = filepath.Join(s.root(), vault.SnapshotsDir, req.ID)
	}
	if _, err := os.Stat(path); err != nil {
		fail(w, err)
		return
	}
	if err := openPath(path); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// revealPath shows a path in Explorer: a directory is opened, a file is
// selected inside its parent. Selecting rather than launching matters — the
// front end hands over configuration files, and some of them live next to
// executables.
func revealPath(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("这个路径已经不在了：%s", path)
		}
		return err
	}
	if fi.IsDir() || runtime.GOOS != "windows" {
		return openPath(path)
	}
	return exec.Command("explorer.exe", "/select,"+path).Start()
}

func openPath(path string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer.exe", path).Start()
	case "darwin":
		return exec.Command("open", path).Start()
	default:
		return exec.Command("xdg-open", path).Start()
	}
}

func openBrowser(url string) {
	switch runtime.GOOS {
	case "windows":
		// `cmd /c start` handles the default browser lookup reliably.
		exec.Command("cmd", "/c", "start", "", url).Start()
	case "darwin":
		exec.Command("open", url).Start()
	default:
		exec.Command("xdg-open", url).Start()
	}
}
