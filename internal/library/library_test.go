package library

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/JohnWilson108/appvault/internal/vault"
)

func TestHasProfileExt(t *testing.T) {
	accept := []string{"demo.yaml", "demo.yml", "demo.json", "DEMO.JSON", "my.app.json"}
	reject := []string{"README.md", "demo.yaml.bak", "demo.jsonc", "demo", "demo.yaml.txt"}

	for _, name := range accept {
		if !hasProfileExt(name) {
			t.Errorf("%s should be loaded as a profile", name)
		}
	}
	for _, name := range reject {
		if hasProfileExt(name) {
			t.Errorf("%s should be ignored", name)
		}
	}
}

// A profile dropped into the user directory as JSON must be picked up like any
// YAML one, and it must override a built-in with the same id.
func TestLoadAcceptsJSONProfile(t *testing.T) {
	v, err := vault.Init(t.TempDir())
	if err != nil {
		t.Fatalf("init vault: %v", err)
	}

	body := `{
  "id": "vscode",
  "name": "VS Code（JSON 覆盖）",
  "sources": { "files": [ { "from": "%APPDATA%\\Code\\User" } ] }
}`
	path := filepath.Join(v.UserProfilesDir(), "vscode.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	list, warnings := Load(v)
	if len(warnings) > 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	m, ok := Find(list, "vscode")
	if !ok {
		t.Fatal("json profile was not loaded")
	}
	if m.Name != "VS Code（JSON 覆盖）" {
		t.Errorf("user json profile did not override the built-in: name = %q", m.Name)
	}
	if m.Origin != path {
		t.Errorf("origin = %q, want %q", m.Origin, path)
	}
	if len(list) < 2 {
		t.Errorf("built-in profiles disappeared: %d entries", len(list))
	}
}
