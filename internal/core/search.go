package core

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/JohnWilson108/appvault/internal/search"
	"github.com/JohnWilson108/appvault/internal/vault"
)

// Search runs the built-in fd/grep over one snapshot and, optionally, the
// profile library. Empty ref means "latest".
func (s *Service) Search(ref string, opts search.Options) (*search.Result, error) {
	started := time.Now()
	sr, err := search.New(opts)
	if err != nil {
		return nil, err
	}
	if sr.Empty() {
		return nil, fmt.Errorf("先输入要搜索的内容")
	}

	// Both the snapshot and the profile library are searched by default: one
	// box, everything the vault knows. A missing snapshot is only an error when
	// the caller asked for a specific one.
	snap, err := s.LoadSnapshot(ref)
	if err != nil {
		if strings.TrimSpace(ref) != "" {
			return nil, err
		}
		snap = nil
	}

	if snap != nil {
		base := s.V.Path(vault.SnapshotsDir, snap.ID)
		for _, a := range snap.Apps {
			for _, f := range a.Files {
				abs := filepath.Join(base, filepath.FromSlash(f.Path))
				sr.ScanFile("file", a.ID, f.Rel, abs)
			}
			for _, r := range a.Registry {
				abs := filepath.Join(base, filepath.FromSlash(r.Path))
				sr.ScanFile("file", a.ID, r.Key, abs)
			}
		}
	}

	if opts.Profiles {
		for _, m := range s.Manifests {
			sr.ScanText("profile", m.ID, "profiles/"+m.ID+".yaml", string(m.Raw))
		}
	}

	res := sr.Result(started)
	if snap != nil {
		res.Snapshot = snap.ID
	}
	return &res, nil
}

// SearchDir runs the same engine over any directory on this machine, which is
// what "look through my real config folders" needs.
func SearchDir(root string, opts search.Options) (*search.Result, error) {
	started := time.Now()
	sr, err := search.New(opts)
	if err != nil {
		return nil, err
	}
	if sr.Empty() {
		return nil, fmt.Errorf("先输入要搜索的内容")
	}
	if err := search.Walk(root, sr, "node_modules", "cache", "cacheddata", "gpucache", "crashpad", "logs"); err != nil {
		return nil, err
	}
	res := sr.Result(started)
	return &res, nil
}
