package vault

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// SnapshotFile is the index written next to every snapshot.
const SnapshotFile = "snapshot.json"

// Snapshot is one point-in-time capture of every packed application.
type Snapshot struct {
	ID         string        `json:"id"`
	Created    time.Time     `json:"created"`
	Host       string        `json:"host"`
	AppVersion string        `json:"app_version"`
	Note       string        `json:"note,omitempty"`
	Apps       []AppSnapshot `json:"apps"`
}

// AppSnapshot is the capture of a single application.
type AppSnapshot struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Files    []FileRecord `json:"files,omitempty"`
	Registry []RegRecord  `json:"registry,omitempty"`
	Commands []CmdRecord  `json:"commands,omitempty"`
	Notes    []string     `json:"notes,omitempty"`
}

// FileRecord describes one captured file. Path is snapshot-relative and always
// uses forward slashes so the vault stays portable across machines.
type FileRecord struct {
	Source   string `json:"source"`       // original template, e.g. %APPDATA%\Code\User
	To       string `json:"to,omitempty"` // restore target override, when it differs from Source
	Rel      string `json:"rel"`          // path relative to Source
	Path     string `json:"path"`         // stored path inside the snapshot
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	Redacted bool   `json:"redacted,omitempty"`
}

// RegRecord describes an exported registry key.
type RegRecord struct {
	Key    string `json:"key"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// CmdRecord describes captured command output.
type CmdRecord struct {
	Name     string `json:"name"`
	Command  string `json:"command"`
	Path     string `json:"path"`
	ExitCode int    `json:"exit_code"`
}

// TotalFiles counts captured files.
func (s *Snapshot) TotalFiles() int {
	n := 0
	for _, a := range s.Apps {
		n += len(a.Files)
	}
	return n
}

// TotalSize sums captured bytes.
func (s *Snapshot) TotalSize() int64 {
	var n int64
	for _, a := range s.Apps {
		for _, f := range a.Files {
			n += f.Size
		}
		for _, r := range a.Registry {
			n += r.Size
		}
	}
	return n
}

// Save writes snapshot.json into dir.
func (s *Snapshot) Save(dir string) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, SnapshotFile), append(raw, '\n'), 0o644)
}

// LoadSnapshot reads a snapshot index by id.
func (v *Vault) LoadSnapshot(id string) (*Snapshot, error) {
	dir := v.Path(SnapshotsDir, id)
	raw, err := os.ReadFile(filepath.Join(dir, SnapshotFile))
	if err != nil {
		return nil, err
	}
	var s Snapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	if s.ID == "" {
		s.ID = id
	}
	return &s, nil
}

// LatestSnapshot loads the newest snapshot, if any.
func (v *Vault) LatestSnapshot() (*Snapshot, bool) {
	ids, err := v.SnapshotIDs()
	if err != nil || len(ids) == 0 {
		return nil, false
	}
	s, err := v.LoadSnapshot(ids[0])
	if err != nil {
		return nil, false
	}
	return s, true
}
