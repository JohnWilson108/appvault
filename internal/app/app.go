// Package app is the desktop shell. It keeps the single-binary promise: one
// exe starts the local engine, opens a window that has no browser chrome, and
// exits when that window closes. Nothing is installed and nothing is written
// outside the vault and %LOCALAPPDATA%.
package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/JohnWilson108/appvault/internal/gui"
	"github.com/JohnWilson108/appvault/internal/settings"
)

// Options configures a launch.
type Options struct {
	VaultDir string
	Port     int
	// Browser skips the app window and uses the default browser instead.
	Browser bool
	// WindowSize overrides the default 1280x880.
	WindowSize string
}

// Run opens the window and blocks until it is closed.
func Run(o Options) error {
	hideConsole()

	// A second double-click should surface the window that already exists
	// instead of starting a rival server.
	if url := liveInstance(); url != "" {
		// The window that is already running owns the server; this launch only
		// asks for another view of it.
		openWindow(url, o.WindowSize)
		return nil
	}

	inst, err := gui.Start(gui.Options{VaultDir: o.VaultDir, Port: o.Port})
	if err != nil {
		notifyError("AppVault 启动失败", err.Error())
		return err
	}
	defer inst.Stop()
	writeLock(inst.URL)

	if o.Browser || !hasWindowHost() {
		openDefaultBrowser(inst.URL)
		waitForInterrupt()
		return nil
	}
	if err := openWindow(inst.URL, o.WindowSize); err != nil {
		// No Chromium engine: fall back to the default browser, and say where
		// to go in case that fails too.
		openDefaultBrowser(inst.URL)
		notifyError("AppVault 窗口打不开",
			"没找到 Edge / Chrome 来承载窗口，已经改用默认浏览器打开：\n\n"+inst.URL+
				"\n\n也可以直接在浏览器里访问这个地址。")
		waitForInterrupt()
	}
	return nil
}

// ── the window ──────────────────────────────────────────────────────────

// windowArgs are the flags that make a Chromium-based browser behave like a
// single-purpose app: no tabs, no address bar, its own profile so it never
// mixes with the user's browsing.
func windowArgs(url, size string) []string {
	if size == "" {
		size = "1280,880"
	}
	return []string{
		"--app=" + url,
		"--user-data-dir=" + profileDir(),
		"--window-size=" + size,
		"--no-first-run",
		"--no-default-browser-check",
		"--noerrdialogs",
		"--disable-features=Translate,MediaRouter,msEdgeSidebarV2,msEdgeFirstRunExperience",
		"--disable-sync",
		"--disable-background-mode",
		"--no-service-autorun",
		"--hide-crash-restore-bubble",
	}
}

func profileDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		if dir, err := os.UserConfigDir(); err == nil {
			base = dir
		}
	}
	dir := filepath.Join(base, "AppVault", "window")
	os.MkdirAll(dir, 0o755)
	return dir
}

// windowHost returns the browser that will host the window.
func windowHost() string {
	if custom := strings.TrimSpace(os.Getenv("APPVAULT_BROWSER")); custom != "" {
		if isFile(custom) {
			return custom
		}
	}
	candidates := []string{}
	switch runtime.GOOS {
	case "windows":
		for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
			if root == "" {
				continue
			}
			candidates = append(candidates,
				filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(root, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
			)
		}
	case "darwin":
		candidates = append(candidates,
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		)
	default:
		for _, name := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"} {
			if p, err := exec.LookPath(name); err == nil {
				return p
			}
		}
	}
	for _, c := range candidates {
		if c != "" && isFile(c) {
			return c
		}
	}
	return ""
}

func hasWindowHost() bool { return windowHost() != "" }

// openWindow starts the app window and waits for it to close. A browser that
// exits immediately means the window never appeared, which is reported as an
// error so the caller can fall back.
func openWindow(url, size string) error {
	host := windowHost()
	if host == "" {
		return fmt.Errorf("no browser engine found")
	}
	cmd := exec.Command(host, windowArgs(url, size)...)
	cmd.Dir = filepath.Dir(host)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		// A clean, instant exit means the running browser took the window over
		// and this process was only the launcher: the window is already up.
		if err == nil {
			return nil
		}
		return fmt.Errorf("window closed immediately: %v", err)
	case <-time.After(2500 * time.Millisecond):
		<-done // the user closed the window: the app is done too
		return nil
	}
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
