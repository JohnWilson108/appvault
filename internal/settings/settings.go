// Package settings stores machine-wide preferences for the current user:
// where the vault lives, where exports go, and the last used options.
// It is deliberately tiny and human-editable JSON.
package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// AISettings is the endpoint used by the audit feature. Any OpenAI-compatible
// service works (DeepSeek, OpenAI, Kimi, GLM, Qwen, OpenRouter, Ollama).
type AISettings struct {
	Provider string `json:"provider,omitempty"`
	BaseURL  string `json:"base_url,omitempty"`
	// APIKey is stored in plain text in this file. Set the environment
	// variable APPVAULT_AI_KEY instead if that is not acceptable.
	APIKey string `json:"api_key,omitempty"`
	Model  string `json:"model,omitempty"`
}

// Settings is the persisted preference set.
type Settings struct {
	// VaultDir is the repository root. Empty means the default location.
	VaultDir string `json:"vault_dir,omitempty"`
	// ExportDir is the default destination for exported archives.
	ExportDir string `json:"export_dir,omitempty"`
	// ScanRoots are extra directories the discovery engine should look at.
	ScanRoots []string `json:"scan_roots,omitempty"`
	// AutoRedact is the default for new captures.
	AutoRedact bool `json:"auto_redact"`
	// LastSnapshot remembers what the UI was looking at.
	LastSnapshot string `json:"last_snapshot,omitempty"`
	// Lang is the interface language: "auto" follows the system, "zh" and
	// "en" pin it. Empty is treated as auto.
	Lang string `json:"lang,omitempty"`
	// Theme is the display mode: "auto" follows the system, "light" and
	// "dark" pin it. Empty is treated as auto.
	Theme string `json:"theme,omitempty"`
	// Accent is the Material 3 colour scheme: violet (default), blue, teal,
	// green, rose, amber, graphite.
	Accent string `json:"accent,omitempty"`
	// AI configures the optional audit assistant.
	AI AISettings `json:"ai"`
}

// Default returns the settings used when no file exists yet.
func Default() Settings { return Settings{AutoRedact: true} }

var (
	mu     sync.Mutex
	loaded *Settings
)

// Dir returns the directory holding settings.json: %APPDATA%\AppVault on
// Windows, $XDG_CONFIG_HOME/appvault elsewhere.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "AppVault"), nil
}

// Path is the settings file path.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// Load reads settings, returning defaults when the file is missing or broken.
func Load() Settings {
	mu.Lock()
	defer mu.Unlock()
	if loaded != nil {
		return *loaded
	}
	s := Default()
	path, err := Path()
	if err == nil {
		if raw, rerr := os.ReadFile(path); rerr == nil {
			_ = json.Unmarshal(raw, &s)
		}
	}
	loaded = &s
	return s
}

// Save writes settings atomically and refreshes the cache.
func Save(s Settings) error {
	mu.Lock()
	defer mu.Unlock()
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	// The file can hold an API key, so keep it owner-only.
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	loaded = &s
	return nil
}

// Reset drops the cache; used by tests and after an external edit.
func Reset() {
	mu.Lock()
	loaded = nil
	mu.Unlock()
}

// ExpandUser resolves a leading ~ and environment variables in a user-typed
// path, so "~/vault" or "%USERPROFILE%\vault" both work in the UI.
func ExpandUser(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), string(os.PathSeparator)))
		}
	}
	p = os.Expand(p, func(key string) string { return os.Getenv(key) })
	return filepath.Clean(p)
}
