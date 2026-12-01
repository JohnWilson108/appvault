package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useTempConfig 把 os.UserConfigDir 指到临时目录，避免动到真实的 settings.json。
func useTempConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AppData", dir)         // Windows
	t.Setenv("XDG_CONFIG_HOME", dir) // Linux
	t.Setenv("HOME", dir)            // macOS
	Reset()
	t.Cleanup(Reset)
	return dir
}

func TestSaveLoadKeepsLookAndLang(t *testing.T) {
	dir := useTempConfig(t)

	s := Default()
	s.Lang = "en"
	s.Theme = "dark"
	s.Accent = "teal"
	if err := Save(s); err != nil {
		t.Fatalf("save: %v", err)
	}

	// 写到 %APPDATA%\AppVault\settings.json。
	path := filepath.Join(dir, "AppVault", "settings.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("settings file not written to %s: %v", path, err)
	}

	Reset()
	got := Load()
	if got.Lang != "en" || got.Theme != "dark" || got.Accent != "teal" {
		t.Fatalf("round trip lost values: %+v", got)
	}
}

func TestDefaultOmitLookKeys(t *testing.T) {
	useTempConfig(t)

	raw, err := json.Marshal(Default())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	// 空值不落盘，settings.json 才不会因为旧版本没有这些字段就写出空串。
	for _, key := range []string{"lang", "theme", "accent"} {
		if strings.Contains(string(raw), `"`+key+`"`) {
			t.Errorf("default settings should not serialise %q: %s", key, raw)
		}
	}
}

func TestLoadFallsBackOnBrokenFile(t *testing.T) {
	dir := useTempConfig(t)
	full := filepath.Join(dir, "AppVault")
	if err := os.MkdirAll(full, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(full, "settings.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	Reset()
	got := Load()
	if !got.AutoRedact {
		t.Fatalf("broken file should fall back to defaults, got %+v", got)
	}
}
