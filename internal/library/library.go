// Package library resolves the effective set of profiles: built-in profiles
// embedded in the binary, overlaid by any user profiles in the vault.
package library

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/JohnWilson108/appvault/internal/manifest"
	"github.com/JohnWilson108/appvault/internal/vault"
	"github.com/JohnWilson108/appvault/profiles"
)

// Load returns every available profile sorted by id, plus warnings for
// profiles that failed to parse. A user profile with the same id as a built-in
// one replaces it entirely.
func Load(v *vault.Vault) ([]*manifest.Manifest, []string) {
	byID := map[string]*manifest.Manifest{}
	var warnings []string

	entries, err := profiles.FS.ReadDir(".")
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !hasProfileExt(e.Name()) {
				continue
			}
			raw, err := profiles.FS.ReadFile(e.Name())
			if err != nil {
				continue
			}
			m, err := manifest.Parse(raw)
			if err != nil {
				warnings = append(warnings, "builtin "+e.Name()+": "+err.Error())
				continue
			}
			m.Origin = "builtin"
			m.Raw = raw
			byID[m.ID] = m
		}
	}

	dir := v.UserProfilesDir()
	files, err := os.ReadDir(dir)
	if err == nil {
		for _, f := range files {
			if f.IsDir() || !hasProfileExt(f.Name()) {
				continue
			}
			path := filepath.Join(dir, f.Name())
			m, err := manifest.Load(path)
			if err != nil {
				warnings = append(warnings, err.Error())
				continue
			}
			byID[m.ID] = m
		}
	}

	out := make([]*manifest.Manifest, 0, len(byID))
	for _, m := range byID {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, warnings
}

// Find returns the profile with the given id.
func Find(list []*manifest.Manifest, id string) (*manifest.Manifest, bool) {
	for _, m := range list {
		if strings.EqualFold(m.ID, id) {
			return m, true
		}
	}
	return nil, false
}

// hasProfileExt reports whether a file in the user profile directory should be
// loaded. Both YAML and JSON are accepted: the decoder handles either, and JSON
// is what people reach for when a profile is generated rather than handwritten.
func hasProfileExt(name string) bool {
	lower := strings.ToLower(name)
	for _, ext := range []string{".yaml", ".yml", ".json"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}
