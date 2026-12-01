package discover

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/JohnWilson108/appvault/internal/sources"
)

// A packaged application keeps its settings in a folder named after the
// package, so the scan has to be told which folder belongs to which program.
func TestStoreCandidatesUsePackageName(t *testing.T) {
	data := filepath.Join(t.TempDir(), "Packages", "SpotifyAB.SpotifyMusic_zpdnekdrzrea0")
	local := filepath.Join(data, "LocalState")
	cache := filepath.Join(data, "LocalCache")
	for _, dir := range []string{local, cache} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(local, "settings.json"), []byte(`{"a":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "cache.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	got := storeCandidates([]sources.App{{
		Name:    "Spotify",
		ID:      "SpotifyAB.SpotifyMusic_zpdnekdrzrea0",
		Manager: "store",
		DataDir: data,
	}})

	if len(got) != 1 {
		t.Fatalf("candidates = %d, want 1 (LocalCache must be ignored): %+v", len(got), got)
	}
	if got[0].Name != "Spotify" {
		t.Errorf("candidate name = %q, want the package display name", got[0].Name)
	}
	if got[0].Path != local {
		t.Errorf("candidate path = %q", got[0].Path)
	}
	if got[0].ConfigFiles != 1 {
		t.Errorf("config files = %d", got[0].ConfigFiles)
	}
}

func TestStoreCandidatesSkipEmptyPackages(t *testing.T) {
	data := filepath.Join(t.TempDir(), "Packages", "Contoso.App_abc")
	if err := os.MkdirAll(filepath.Join(data, "TempState"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := storeCandidates([]sources.App{{Name: "Contoso", DataDir: data}}); len(got) != 0 {
		t.Errorf("a package with no state folder must produce nothing: %+v", got)
	}
}

func TestMergePackagesAddsPrograms(t *testing.T) {
	installs := []*install{{Key: "spotify", Name: "Spotify"}}
	merged := mergePackages(installs, []sources.App{
		{Name: "Spotify", Publisher: "Spotify AB"},
		{Name: "WhatsApp", Publisher: "WhatsApp LLC"},
	})
	if len(merged) != 2 {
		t.Fatalf("installs = %d, want 2 (Spotify merged, WhatsApp added)", len(merged))
	}
	if merged[0].Publisher != "Spotify AB" {
		t.Errorf("existing entry did not gain a publisher: %+v", merged[0])
	}
	if merged[1].Name != "WhatsApp" {
		t.Errorf("new entry = %+v", merged[1])
	}
}
