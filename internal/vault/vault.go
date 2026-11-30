// Package vault owns the on-disk layout: where snapshots live, how they are
// named, and how they are indexed.
package vault

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/JohnWilson108/appvault/internal/settings"
)

const (
	// SchemaVersion is bumped when the vault layout changes incompatibly.
	SchemaVersion = 1

	MetaFile     = "vault.json"
	ProfilesDir  = "profiles"
	SnapshotsDir = "snapshots"
	BackupsDir   = "backups"
)

// Meta is the vault manifest stored at the root.
type Meta struct {
	Schema  int       `json:"schema"`
	Created time.Time `json:"created"`
	Machine string    `json:"machine"`
}

// Vault is an initialized configuration repository.
type Vault struct {
	Root string
	Meta Meta
}

// DefaultRoot returns %USERPROFILE%\.appvault.
func DefaultRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".appvault"), nil
}

// Rebind points the vault at a different directory. Used when the user changes
// the repository location from the interface.
func Rebind(root string) (*Vault, error) {
	return Init(root)
}

// Discover resolves the vault directory from a flag value, then APPVAULT_DIR,
// then the saved preference, then the default location, and verifies it is
// initialized.
func Discover(flagValue string) (*Vault, error) {
	root := strings.TrimSpace(flagValue)
	if root == "" {
		root = strings.TrimSpace(os.Getenv("APPVAULT_DIR"))
	}
	if root == "" {
		root = strings.TrimSpace(settings.Load().VaultDir)
	}
	if root == "" {
		var err error
		if root, err = DefaultRoot(); err != nil {
			return nil, err
		}
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return Open(abs)
}

// Open loads an existing vault.
func Open(root string) (*Vault, error) {
	raw, err := os.ReadFile(filepath.Join(root, MetaFile))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("no vault at %s (run `appvault init %s` first)", root, root)
		}
		return nil, err
	}
	var meta Meta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, fmt.Errorf("%s is corrupt: %w", filepath.Join(root, MetaFile), err)
	}
	if meta.Schema > SchemaVersion {
		return nil, fmt.Errorf("vault schema %d is newer than this build (%d); upgrade appvault", meta.Schema, SchemaVersion)
	}
	return &Vault{Root: root, Meta: meta}, nil
}

// Init creates the directory skeleton and returns the new vault.
func Init(root string) (*Vault, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{abs, filepath.Join(abs, ProfilesDir), filepath.Join(abs, SnapshotsDir), filepath.Join(abs, BackupsDir)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	metaPath := filepath.Join(abs, MetaFile)
	if _, err := os.Stat(metaPath); err == nil {
		return Open(abs)
	}
	host, _ := os.Hostname()
	meta := Meta{Schema: SchemaVersion, Created: time.Now(), Machine: host}
	raw, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(metaPath, append(raw, '\n'), 0o644); err != nil {
		return nil, err
	}
	return &Vault{Root: abs, Meta: meta}, nil
}

// Path joins components onto the vault root.
func (v *Vault) Path(parts ...string) string {
	return filepath.Join(append([]string{v.Root}, parts...)...)
}

// UserProfilesDir is where user-supplied profiles live and override builtins.
func (v *Vault) UserProfilesDir() string { return v.Path(ProfilesDir) }

// SnapshotIDs lists snapshot directory names, newest first.
func (v *Vault) SnapshotIDs() ([]string, error) {
	entries, err := os.ReadDir(v.Path(SnapshotsDir))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	return ids, nil
}

// NewSnapshotID returns a unique timestamp-based id.
func (v *Vault) NewSnapshotID() string {
	base := time.Now().Format("20060102-150405")
	id := base
	for i := 2; ; i++ {
		if _, err := os.Stat(v.Path(SnapshotsDir, id)); os.IsNotExist(err) {
			return id
		}
		id = fmt.Sprintf("%s-%d", base, i)
	}
}

// ResolveSnapshot accepts "latest", an exact id, or a unique prefix.
func (v *Vault) ResolveSnapshot(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	ids, err := v.SnapshotIDs()
	if err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", fmt.Errorf("no snapshots yet (run `appvault pack`)")
	}
	switch strings.ToLower(ref) {
	case "", "latest", "last":
		return ids[0], nil
	}
	for _, id := range ids {
		if id == ref {
			return id, nil
		}
	}
	var matches []string
	for _, id := range ids {
		if strings.HasPrefix(id, ref) {
			matches = append(matches, id)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return "", fmt.Errorf("snapshot %q not found", ref)
	default:
		return "", fmt.Errorf("snapshot prefix %q is ambiguous: %s", ref, strings.Join(matches, ", "))
	}
}

// HumanSize formats a byte count compactly.
func HumanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
