package core

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JohnWilson108/appvault/internal/library"
	"github.com/JohnWilson108/appvault/internal/reg"
	"github.com/JohnWilson108/appvault/internal/vars"
	"github.com/JohnWilson108/appvault/internal/vault"
)

// Change states used by Plan.
const (
	StateNew      = "new"
	StateChanged  = "changed"
	StateSame     = "same"
	StateRedacted = "redacted"
	StateError    = "error"
)

// FileChange is one file that a restore would touch.
type FileChange struct {
	App      string `json:"app"`
	Rel      string `json:"rel"`
	Source   string `json:"source"`
	Dest     string `json:"dest"`
	Path     string `json:"-"` // snapshot-relative stored path
	State    string `json:"state"`
	Size     int64  `json:"size"`
	OldSize  int64  `json:"old_size"`
	Redacted bool   `json:"redacted"`
	Err      string `json:"error,omitempty"`
}

// RegChange is one registry key that a restore would import.
type RegChange struct {
	App   string `json:"app"`
	Key   string `json:"key"`
	Path  string `json:"-"`
	State string `json:"state"`
	Size  int64  `json:"size"`
	Err   string `json:"error,omitempty"`
}

// Plan is a dry-run of a restore.
type Plan struct {
	SnapshotID string       `json:"snapshot_id"`
	Created    time.Time    `json:"created"`
	Note       string       `json:"note,omitempty"`
	Files      []FileChange `json:"files"`
	Registry   []RegChange  `json:"registry"`
	Added      int          `json:"added"`
	Changed    int          `json:"changed"`
	Same       int          `json:"same"`
	Redacted   int          `json:"redacted"`
	Errors     int          `json:"errors"`
}

// Pending reports how many records would actually be written.
func (p *Plan) Pending() int { return p.Added + p.Changed }

// Plan compares a snapshot with the current state of this machine.
func (s *Service) Plan(ref string, ids []string) (*Plan, error) {
	snap, err := s.LoadSnapshot(ref)
	if err != nil {
		return nil, err
	}
	include := map[string]bool{}
	for _, id := range NormalizeIDs(ids) {
		include[id] = true
	}
	p := &Plan{
		SnapshotID: snap.ID,
		Created:    snap.Created,
		Note:       snap.Note,
		Files:      []FileChange{},
		Registry:   []RegChange{},
	}

	for _, app := range snap.Apps {
		if len(include) > 0 && !include[app.ID] {
			continue
		}
		for _, rec := range app.Files {
			ch := FileChange{App: app.ID, Rel: rec.Rel, Source: rec.Source, Path: rec.Path, Size: rec.Size, Redacted: rec.Redacted}
			if missing := vars.Unresolved(rec.Source); len(missing) > 0 {
				ch.State = StateError
				ch.Err = "未知变量 %" + missing[0] + "%"
				p.Errors++
				p.Files = append(p.Files, ch)
				continue
			}
			ch.Dest = resolveDest(rec)
			fi, err := os.Stat(ch.Dest)
			switch {
			case os.IsNotExist(err):
				ch.State = StateNew
			case err != nil:
				ch.State = StateError
				ch.Err = err.Error()
				p.Errors++
			default:
				ch.OldSize = fi.Size()
				sum, herr := hashFile(ch.Dest)
				switch {
				case herr != nil:
					ch.State = StateError
					ch.Err = herr.Error()
					p.Errors++
				case sum == rec.SHA256:
					ch.State = StateSame
				default:
					ch.State = StateChanged
				}
			}
			// A redacted file holds a mask instead of the real credential;
			// writing it back would destroy the secret.
			if rec.Redacted && ch.State != StateSame && ch.State != StateError {
				ch.State = StateRedacted
				p.Redacted++
			}
			switch ch.State {
			case StateNew:
				p.Added++
			case StateChanged:
				p.Changed++
			case StateSame:
				p.Same++
			}
			p.Files = append(p.Files, ch)
		}
		for _, rec := range app.Registry {
			rc := RegChange{App: app.ID, Key: rec.Key, Path: rec.Path, Size: rec.Size}
			tmp, err := os.MkdirTemp("", "appvault-reg")
			if err != nil {
				rc.State = StateError
				rc.Err = err.Error()
				p.Errors++
				p.Registry = append(p.Registry, rc)
				continue
			}
			out := filepath.Join(tmp, reg.SanitizeName(rec.Key)+".reg")
			switch err := reg.Export(rec.Key, out); {
			case err != nil:
				rc.State = StateNew
			default:
				if sum, herr := hashFile(out); herr != nil {
					rc.State = StateError
					rc.Err = herr.Error()
					p.Errors++
				} else if sum == rec.SHA256 {
					rc.State = StateSame
					p.Same++
				} else {
					rc.State = StateChanged
					p.Changed++
				}
			}
			os.RemoveAll(tmp)
			if rc.State == StateNew {
				p.Added++
			}
			p.Registry = append(p.Registry, rc)
		}
	}
	return p, nil
}

// resolveDest maps a snapshot record back to an absolute path on this machine.
// A source that points at a single file must not have its file name appended
// twice, so those records resolve to the source path itself. A record carrying
// an explicit `to` is written there instead, which is how a hand-made export
// folder becomes a real config again.
func resolveDest(rec vault.FileRecord) string {
	target := rec.Source
	if strings.TrimSpace(rec.To) != "" {
		target = rec.To
	}
	root := vars.Expand(target)
	if fi, err := os.Stat(root); err == nil && !fi.IsDir() {
		return root
	}
	if rec.Rel == "" {
		return root
	}
	// A single-file source keeps its own name, so the destination is the target
	// itself rather than target/name/name.
	if !strings.Contains(rec.Rel, "/") && strings.EqualFold(rec.Rel, filepath.Base(root)) {
		return root
	}
	return filepath.Join(root, filepath.FromSlash(rec.Rel))
}

// RestoreResult reports what a restore actually did.
type RestoreResult struct {
	Written   int      `json:"written"`
	Imported  int      `json:"imported"`
	BackedUp  int      `json:"backed_up"`
	Skipped   int      `json:"skipped"`
	BackupDir string   `json:"backup_dir,omitempty"`
	Failed    []string `json:"failed,omitempty"`
}

// Apply writes a plan back to disk, backing up every file it replaces.
func (s *Service) Apply(p *Plan, includeRedacted bool) (*RestoreResult, error) {
	snap, err := s.V.LoadSnapshot(p.SnapshotID)
	if err != nil {
		return nil, err
	}
	snapDir := s.V.Path(vault.SnapshotsDir, p.SnapshotID)
	res := &RestoreResult{}
	backupDir := s.V.Path(vault.BackupsDir, "restore-"+time.Now().Format("20060102-150405"))

	byApp := map[string][]FileChange{}
	for _, c := range p.Files {
		byApp[c.App] = append(byApp[c.App], c)
	}
	regByApp := map[string][]RegChange{}
	for _, c := range p.Registry {
		regByApp[c.App] = append(regByApp[c.App], c)
	}

	for _, app := range snap.Apps {
		changes, regs := byApp[app.ID], regByApp[app.ID]
		if len(changes) == 0 && len(regs) == 0 {
			continue
		}
		if m, ok := library.Find(s.Manifests, app.ID); ok {
			runHooks(app.ID, "pre", m.Restore.Pre, res)
		}
		for _, c := range changes {
			if c.State == StateSame || c.State == StateError {
				continue
			}
			if c.State == StateRedacted && !includeRedacted {
				res.Skipped++
				continue
			}
			raw, err := os.ReadFile(filepath.Join(snapDir, filepath.FromSlash(c.Path)))
			if err != nil {
				res.Failed = append(res.Failed, c.Rel+": "+err.Error())
				continue
			}
			if fileExists(c.Dest) {
				dest := filepath.Join(backupDir, app.ID, filepath.FromSlash(c.Rel))
				if err := copyFile(c.Dest, dest); err == nil {
					res.BackedUp++
				}
			}
			if err := os.MkdirAll(filepath.Dir(c.Dest), 0o755); err != nil {
				res.Failed = append(res.Failed, c.Rel+": "+err.Error())
				continue
			}
			if err := os.WriteFile(c.Dest, raw, 0o644); err != nil {
				res.Failed = append(res.Failed, c.Rel+": "+err.Error())
				continue
			}
			res.Written++
		}
		for _, c := range regs {
			if c.State == StateSame || c.State == StateError {
				continue
			}
			if err := reg.Import(filepath.Join(snapDir, filepath.FromSlash(c.Path))); err != nil {
				res.Failed = append(res.Failed, c.Key+": "+err.Error())
				continue
			}
			res.Imported++
		}
		if m, ok := library.Find(s.Manifests, app.ID); ok {
			runHooks(app.ID, "post", m.Restore.Post, res)
		}
	}
	if res.BackedUp > 0 {
		res.BackupDir = backupDir
	}
	return res, nil
}

// VerifyResult reports hash verification for one snapshot.
type VerifyResult struct {
	SnapshotID string   `json:"snapshot_id"`
	Checked    int      `json:"checked"`
	Failed     []string `json:"failed,omitempty"`
}

// Verify checks stored files against the hashes recorded in the snapshot.
func (s *Service) Verify(ref string) (*VerifyResult, error) {
	snap, err := s.LoadSnapshot(ref)
	if err != nil {
		return nil, err
	}
	dir := s.V.Path(vault.SnapshotsDir, snap.ID)
	res := &VerifyResult{SnapshotID: snap.ID}
	check := func(label, rel, want string) {
		res.Checked++
		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			res.Failed = append(res.Failed, label+"：无法读取")
			return
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != want {
			res.Failed = append(res.Failed, label+"：校验和不匹配")
		}
	}
	for _, app := range snap.Apps {
		for _, f := range app.Files {
			check(app.ID+"/"+f.Rel, f.Path, f.SHA256)
		}
		for _, r := range app.Registry {
			check(r.Key, r.Path, r.SHA256)
		}
	}
	return res, nil
}

func runHooks(appID, phase string, cmds []string, res *RestoreResult) {
	for _, c := range cmds {
		if out, code := RunShell(c); code != 0 {
			res.Failed = append(res.Failed, fmt.Sprintf("%s %s 钩子失败(%d)：%s", appID, phase, code, trimSpace(out)))
		}
	}
}

func hashFile(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, raw, 0o644)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\n' || s[start] == '\r' || s[start] == '\t') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\n' || s[end-1] == '\r' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}
