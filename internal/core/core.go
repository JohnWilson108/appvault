// Package core is the engine shared by every front end. It knows how to
// detect applications, capture them into a snapshot, and write a snapshot
// back, without printing anything or reading command line flags.
package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/JohnWilson108/appvault/internal/library"
	"github.com/JohnWilson108/appvault/internal/manifest"
	"github.com/JohnWilson108/appvault/internal/reg"
	"github.com/JohnWilson108/appvault/internal/scan"
	"github.com/JohnWilson108/appvault/internal/vars"
	"github.com/JohnWilson108/appvault/internal/vault"
)

// Version is stamped at build time.
var Version = "0.1.0-dev"

// Service is an open vault plus the effective profile library.
type Service struct {
	V         *vault.Vault
	Manifests []*manifest.Manifest
	Warnings  []string
}

// Open loads an existing vault.
func Open(vaultDir string) (*Service, error) {
	v, err := vault.Discover(vaultDir)
	if err != nil {
		return nil, err
	}
	return wrap(v), nil
}

// Init creates a vault if needed and loads it.
func Init(root string) (*Service, error) {
	v, err := vault.Init(root)
	if err != nil {
		return nil, err
	}
	return wrap(v), nil
}

func wrap(v *vault.Vault) *Service {
	ms, warnings := library.Load(v)
	return &Service{V: v, Manifests: ms, Warnings: warnings}
}

// Find returns a profile by id.
func (s *Service) Find(id string) (*manifest.Manifest, bool) {
	return library.Find(s.Manifests, id)
}

// AppStatus is what a front end needs to draw one application row.
type AppStatus struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	NameEN      string   `json:"name_en,omitempty"`
	Description string   `json:"description"`
	Homepage    string   `json:"homepage,omitempty"`
	Origin      string   `json:"origin"`
	Disabled    bool     `json:"disabled"`
	Detected    bool     `json:"detected"`
	Where       string   `json:"where,omitempty"`
	Files       int      `json:"files"`
	Size        int64    `json:"size"`
	Registry    int      `json:"registry"`
	Commands    int      `json:"commands"`
	Redacted    int      `json:"redacted"`
	Notes       []string `json:"notes,omitempty"`
	Missing     bool     `json:"missing,omitempty"` // detected but every source is empty
}

// Detect reports whether an application looks installed on this machine and
// where it was found. Profiles without a detect block fall back to checking
// their sources.
func Detect(m *manifest.Manifest) (bool, string) {
	for _, exe := range m.Detect.Exe {
		if p, err := exec.LookPath(exe); err == nil {
			return true, p
		}
	}
	for _, p := range m.Detect.Paths {
		full := vars.Expand(p)
		if _, err := os.Stat(full); err == nil {
			return true, full
		}
	}
	for _, k := range m.Detect.Registry {
		if reg.Exists(k) {
			return true, "registry " + k
		}
	}
	if m.HasDetect() {
		return false, ""
	}
	for _, f := range m.Sources.Files {
		full := vars.Expand(f.From)
		if _, err := os.Stat(full); err == nil {
			return true, full
		}
	}
	for _, r := range m.Sources.Registry {
		if reg.Exists(r.Key) {
			return true, "registry " + r.Key
		}
	}
	return false, ""
}

// Status describes every known profile. With deep set, source trees are walked
// so file counts and sizes are real; otherwise only detection runs.
func (s *Service) Status(deep bool) []AppStatus {
	out := make([]AppStatus, 0, len(s.Manifests))
	for _, m := range s.Manifests {
		st := AppStatus{
			ID:          m.ID,
			Name:        m.Name,
			NameEN:      m.NameEN,
			Description: m.Description,
			Homepage:    m.Homepage,
			Origin:      m.Origin,
			Disabled:    m.Disabled,
			Registry:    len(m.Sources.Registry),
			Commands:    len(m.Sources.Commands),
		}
		if m.Origin != "builtin" {
			st.Origin = "user"
		}
		st.Detected, st.Where = Detect(m)
		if deep && st.Detected {
			for _, src := range m.Sources.Files {
				entries, notes, err := scan.Evaluate(src)
				if err != nil {
					if !(src.Optional || os.IsNotExist(err)) {
						st.Notes = append(st.Notes, filepath.Base(src.From)+": "+err.Error())
					}
					continue
				}
				st.Files += len(entries)
				for _, e := range entries {
					st.Size += e.Size
				}
				st.Notes = append(st.Notes, notes...)
			}
			if st.Files == 0 && st.Registry == 0 && st.Commands == 0 {
				st.Missing = true
			}
		}
		out = append(out, st)
	}
	sortApps(out)
	return out
}

// sortApps groups the grid by how much attention a row deserves:
//
//  1. installed and has something to collect — the actual to-do list
//  2. installed but nothing found      — worth knowing, cannot be backed up
//  3. not installed                    — a catalogue, kept at the bottom
//  4. disabled by the user             — parked on purpose
//
// Name order inside each group keeps the grid from reshuffling between scans.
func sortApps(list []AppStatus) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := appRank(list[i]), appRank(list[j])
		if a != b {
			return a < b
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
}

func appRank(a AppStatus) int {
	switch {
	case a.Disabled:
		return 4
	case !a.Detected:
		return 3
	case a.Missing:
		return 2
	default:
		return 1
	}
}

// SnapshotInfo is a summary of one snapshot for list views.
type SnapshotInfo struct {
	ID       string    `json:"id"`
	Created  time.Time `json:"created"`
	Host     string    `json:"host"`
	Note     string    `json:"note,omitempty"`
	Apps     int       `json:"apps"`
	Files    int       `json:"files"`
	Size     int64     `json:"size"`
	Redacted int       `json:"redacted"`
	Records  int       `json:"records"`
}

// Snapshots lists snapshots newest first.
func (s *Service) Snapshots() ([]SnapshotInfo, error) {
	ids, err := s.V.SnapshotIDs()
	if err != nil {
		return nil, err
	}
	out := make([]SnapshotInfo, 0, len(ids))
	for _, id := range ids {
		snap, err := s.V.LoadSnapshot(id)
		if err != nil {
			continue
		}
		info := SnapshotInfo{
			ID:      snap.ID,
			Created: snap.Created,
			Host:    snap.Host,
			Note:    snap.Note,
			Apps:    len(snap.Apps),
			Files:   snap.TotalFiles(),
			Size:    snap.TotalSize(),
		}
		for _, a := range snap.Apps {
			info.Records += len(a.Files) + len(a.Registry)
			for _, f := range a.Files {
				if f.Redacted {
					info.Redacted++
				}
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// ResolveSnapshot accepts "latest", an exact id, or a unique prefix.
func (s *Service) ResolveSnapshot(ref string) (string, error) {
	return s.V.ResolveSnapshot(ref)
}

// LoadSnapshot reads a snapshot index by id or reference.
func (s *Service) LoadSnapshot(ref string) (*vault.Snapshot, error) {
	id, err := s.V.ResolveSnapshot(ref)
	if err != nil {
		return nil, err
	}
	return s.V.LoadSnapshot(id)
}

// NormalizeIDs lowercases and de-duplicates a list of profile ids.
func NormalizeIDs(ids []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
