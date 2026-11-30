// Package app is the desktop shell. One exe starts the local engine, opens a
// window it owns itself, and exits when that window closes. There is no
// browser in the loop: the window is a Win32 window created by this process
// with a WebView2 control inside it, so the taskbar entry, the icon and the
// process all belong to AppVault.
package app

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/JohnWilson108/appvault/internal/gui"
	"github.com/JohnWilson108/appvault/internal/settings"
)

const (
	// windowTitle is also how a second launch finds the window to raise.
	windowTitle = "AppVault · 软件配置备份"
	defaultW    = 1280
	defaultH    = 880
)

// Options configures a launch.
type Options struct {
	VaultDir string
	Port     int
	// Browser opens the UI in the default browser instead of the app window.
	Browser bool
	// WindowSize overrides the default 1280x880, written as "width,height".
	WindowSize string
}

// Run opens the window and blocks until it is closed.
func Run(o Options) error {
	hideConsole()

	// A second double-click raises the window that already exists instead of
	// starting a rival server.
	if url := liveInstance(); url != "" {
		if o.Browser {
			openDefaultBrowser(url)
		} else {
			focusWindow(windowTitle)
		}
		return nil
	}

	inst, err := gui.Start(gui.Options{VaultDir: o.VaultDir, Port: o.Port})
	if err != nil {
		notifyError("AppVault 启动失败", err.Error())
		return err
	}
	defer inst.Stop()
	writeLock(inst.URL)

	if o.Browser {
		openDefaultBrowser(inst.URL)
		waitForInterrupt()
		return nil
	}

	// No fallback to a browser tab: opening the wrong kind of window and
	// calling it done is worse than saying what is missing.
	if err := runWindow(inst.URL, o.WindowSize); err != nil {
		notifyError("AppVault 打不开窗口", err.Error()+
			"\n\n如果只想在浏览器里用，加上参数：appvault --browser")
		return err
	}
	return nil
}

// parseSize turns "1280,880" into a width and height, falling back to the
// default when the string is missing or nonsensical.
func parseSize(s string) (uint, uint) {
	w, h := uint(defaultW), uint(defaultH)
	parts := strings.SplitN(strings.TrimSpace(s), ",", 2)
	if len(parts) != 2 {
		return w, h
	}
	if v, err := strconv.Atoi(strings.TrimSpace(parts[0])); err == nil && v >= 480 && v <= 10000 {
		w = uint(v)
	}
	if v, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && v >= 400 && v <= 10000 {
		h = uint(v)
	}
	return w, h
}

// dataDir is where the embedded engine keeps its profile: outside the vault,
// so a snapshot never captures the browser cache.
func dataDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		if dir, err := os.UserConfigDir(); err == nil {
			base = dir
		}
	}
	if base == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "AppVault", "webview")
	os.MkdirAll(dir, 0o755)
	return dir
}

func openDefaultBrowser(url string) {
	switch runtime.GOOS {
	case "windows":
		exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		exec.Command("open", url).Start()
	default:
		exec.Command("xdg-open", url).Start()
	}
}

// ── single instance ─────────────────────────────────────────────────────

func lockPath() string {
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(base, "AppVault")
	os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, "window.lock")
}

func writeLock(url string) {
	path := lockPath()
	if path == "" {
		return
	}
	raw, _ := json.Marshal(map[string]any{"url": url, "pid": os.Getpid(), "at": time.Now()})
	os.WriteFile(path, raw, 0o644)
}

// liveInstance returns the URL of a running window, or "".
func liveInstance() string {
	path := lockPath()
	if path == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var lock struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(raw, &lock) != nil || lock.URL == "" {
		return ""
	}
	client := &http.Client{Timeout: 400 * time.Millisecond}
	resp, err := client.Get(strings.TrimSuffix(lock.URL, "/") + "/api/state")
	if err != nil {
		return ""
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	return lock.URL
}

// VaultDirFor is a helper for callers that want the effective repository path
// before starting the server.
func VaultDirFor(flag string) string {
	if flag != "" {
		return flag
	}
	if p := settings.Load().VaultDir; p != "" {
		return p
	}
	return ""
}
