package vault

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInitAndOpen(t *testing.T) {
	dir := t.TempDir()
	v, err := Init(dir)
	if err != nil {
		t.Fatal(err)
	}
	if v.Meta.Schema != SchemaVersion {
		t.Errorf("schema = %d", v.Meta.Schema)
	}
	for _, sub := range []string{ProfilesDir, SnapshotsDir, BackupsDir} {
		if _, err := os.Stat(filepath.Join(dir, sub)); err != nil {
			t.Errorf("%s was not created: %v", sub, err)
		}
	}
	if _, err := Open(dir); err != nil {
		t.Errorf("Open failed: %v", err)
	}
}

func TestOpenMissingVault(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected an error for a missing vault")
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	v, err := Init(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := v.NewSnapshotID()
	dir := v.Path(SnapshotsDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	snap := &Snapshot{
		ID:      id,
		Created: time.Now(),
		Apps: []AppSnapshot{{
			ID:   "demo",
			Name: "Demo",
			Files: []FileRecord{
				{Source: `%APPDATA%\Demo`, Rel: "a.json", Path: "files/demo/a.json", Size: 2, SHA256: "abc"},
			},
			Registry: []RegRecord{{Key: `HKEY_CURRENT_USER\Software\Demo`, Path: "registry/demo/x.reg", Size: 10}},
		}},
	}
	if err := snap.Save(dir); err != nil {
		t.Fatal(err)
	}
	loaded, err := v.LoadSnapshot(id)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.TotalFiles() != 1 {
		t.Errorf("TotalFiles = %d", loaded.TotalFiles())
	}
	if loaded.TotalSize() != 12 {
		t.Errorf("TotalSize = %d", loaded.TotalSize())
	}

	if got, err := v.ResolveSnapshot("latest"); err != nil || got != id {
		t.Errorf("ResolveSnapshot(latest) = %q, %v", got, err)
	}
	if got, err := v.ResolveSnapshot(id[:8]); err != nil || got != id {
		t.Errorf("ResolveSnapshot(prefix) = %q, %v", got, err)
	}
	if _, err := v.ResolveSnapshot("19990101-000000"); err == nil {
		t.Error("expected an error for an unknown snapshot")
	}
}

func TestHumanSize(t *testing.T) {
	cases := map[int64]string{
		0:       "0 B",
		512:     "512 B",
		1024:    "1.0 KB",
		1536:    "1.5 KB",
		1048576: "1.0 MB",
	}
	for in, want := range cases {
		if got := HumanSize(in); got != want {
			t.Errorf("HumanSize(%d) = %q, want %q", in, got, want)
		}
	}
}
