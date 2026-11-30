package scan

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/JohnWilson108/appvault/internal/manifest"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func rels(entries []Entry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Rel)
	}
	sort.Strings(out)
	return out
}

func TestEvaluateFilters(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.json"), "{}")
	writeFile(t, filepath.Join(dir, "b.log"), "log")
	writeFile(t, filepath.Join(dir, "sub", "c.json"), "{}")
	writeFile(t, filepath.Join(dir, "Cache", "d.json"), "{}")

	entries, _, err := Evaluate(manifest.FileSource{
		From:    dir,
		Include: []string{"**/*.json"},
		Exclude: []string{"Cache/**"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := rels(entries)
	want := []string{"a.json", "sub/c.json"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("entries = %v, want %v", got, want)
	}
}

func TestEvaluateMaxSize(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "small.json"), "{}")
	writeFile(t, filepath.Join(dir, "big.json"), string(make([]byte, 2048)))

	entries, notes, err := Evaluate(manifest.FileSource{From: dir, MaxSize: 1024})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Rel != "small.json" {
		t.Fatalf("entries = %v", rels(entries))
	}
	if len(notes) != 1 {
		t.Errorf("expected a skip note, got %v", notes)
	}
}

func TestEvaluateSingleFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".gitconfig")
	writeFile(t, path, "[core]\n")

	entries, _, err := Evaluate(manifest.FileSource{From: path})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Rel != ".gitconfig" {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestReadHashesAndRedacts(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "settings.json"), `{"apiKey":"secret-value"}`)

	items, _, err := Read(manifest.FileSource{From: dir}, patterns(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %d", len(items))
	}
	if !items[0].Redacted {
		t.Error("expected the file to be marked redacted")
	}
	if items[0].SHA256 == "" {
		t.Error("expected a hash")
	}
	if items[0].Entry.Size != int64(len(items[0].Content)) {
		t.Error("size must reflect the stored content")
	}
}

func TestEvaluateMissingPath(t *testing.T) {
	_, _, err := Evaluate(manifest.FileSource{From: filepath.Join(t.TempDir(), "nope")})
	if err == nil {
		t.Fatal("expected an error for a missing path")
	}
	if !os.IsNotExist(err) {
		t.Errorf("expected a not-exist error, got %v", err)
	}
}
