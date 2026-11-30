package core

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/JohnWilson108/appvault/internal/manifest"
	"github.com/JohnWilson108/appvault/internal/reg"
	"github.com/JohnWilson108/appvault/internal/scan"
	"github.com/JohnWilson108/appvault/internal/vault"
)

// PackOptions controls a capture.
type PackOptions struct {
	IDs      []string // empty means every detected profile
	Note     string
	All      bool // include profiles that are not detected here
	NoRedact bool
	MaxSize  int64 // per-file ceiling override in bytes
}

// PackEvent is one progress tick. It is emitted before an application is
// captured and again after it finishes, so a UI can show live rows.
type PackEvent struct {
	Index    int    `json:"index"`
	Total    int    `json:"total"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Status   string `json:"status"` // packing | ok | skipped | error
	Files    int    `json:"files"`
	Registry int    `json:"registry"`
	Commands int    `json:"commands"`
	Size     int64  `json:"size"`
	Redacted int    `json:"redacted"`
	Message  string `json:"message,omitempty"`
}

// PackResult summarises a capture.
type PackResult struct {
	Snapshot *vault.Snapshot `json:"snapshot"`
	Skipped  int             `json:"skipped"`
	Failed   []string        `json:"failed,omitempty"`
}

// Pack captures the selected profiles into a new snapshot.
func (s *Service) Pack(opts PackOptions, emit func(PackEvent)) (*PackResult, error) {
	selected, err := s.selectProfiles(opts.IDs)
	if err != nil {
		return nil, err
	}

	id := s.V.NewSnapshotID()
	dir := s.V.Path(vault.SnapshotsDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	snap := &vault.Snapshot{
		ID:         id,
		Created:    time.Now(),
		Host:       s.V.Meta.Machine,
		AppVersion: Version,
		Note:       opts.Note,
	}
	result := &PackResult{Snapshot: snap}
	total := len(selected)

	for i, m := range selected {
		if m.Disabled {
			continue
		}
		if ok, _ := Detect(m); !ok && !opts.All {
			result.Skipped++
			if emit != nil {
				emit(PackEvent{Index: i + 1, Total: total, ID: m.ID, Name: m.Name, Status: "skipped", Message: "未安装"})
			}
			continue
		}
		if emit != nil {
			emit(PackEvent{Index: i + 1, Total: total, ID: m.ID, Name: m.Name, Status: "packing"})
		}
		app, err := packApp(dir, m, opts.NoRedact, opts.MaxSize)
		if err != nil {
			result.Failed = append(result.Failed, m.ID+": "+err.Error())
			if emit != nil {
				emit(PackEvent{Index: i + 1, Total: total, ID: m.ID, Name: m.Name, Status: "error", Message: err.Error()})
			}
			continue
		}
		if app == nil || len(app.Files)+len(app.Registry)+len(app.Commands) == 0 {
			result.Skipped++
			if emit != nil {
				emit(PackEvent{Index: i + 1, Total: total, ID: m.ID, Name: m.Name, Status: "skipped", Message: "没有可采集的配置"})
			}
			continue
		}
		snap.Apps = append(snap.Apps, *app)
		if emit != nil {
			var size int64
			redacted := 0
			for _, f := range app.Files {
				size += f.Size
				if f.Redacted {
					redacted++
				}
			}
			for _, r := range app.Registry {
				size += r.Size
			}
			emit(PackEvent{
				Index: i + 1, Total: total, ID: m.ID, Name: m.Name, Status: "ok",
				Files: len(app.Files), Registry: len(app.Registry), Commands: len(app.Commands),
				Size: size, Redacted: redacted,
			})
		}
	}

	if len(snap.Apps) == 0 {
		os.RemoveAll(dir)
		return nil, fmt.Errorf("没有采集到任何配置 —— 先运行 `appvault doctor` 看看路径是否匹配")
	}
	if err := snap.Save(dir); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	return result, nil
}

func (s *Service) selectProfiles(ids []string) ([]*manifest.Manifest, error) {
	if len(ids) == 0 {
		return append([]*manifest.Manifest(nil), s.Manifests...), nil
	}
	var out []*manifest.Manifest
	for _, id := range NormalizeIDs(ids) {
		m, ok := s.Find(id)
		if !ok {
			return nil, fmt.Errorf("unknown profile %q", id)
		}
		out = append(out, m)
	}
	return out, nil
}

// packApp collects one manifest into the snapshot directory.
func packApp(snapDir string, m *manifest.Manifest, noRedact bool, maxSize int64) (*vault.AppSnapshot, error) {
	app := &vault.AppSnapshot{ID: m.ID, Name: m.Name}
	patterns := m.SecretPatterns()
	redact := m.RedactionEnabled() && !noRedact

	for _, src := range m.Sources.Files {
		if maxSize > 0 {
			src.MaxSize = maxSize
		}
		items, notes, err := scan.Read(src, patterns, redact)
		app.Notes = append(app.Notes, notes...)
		if err != nil {
			if os.IsNotExist(err) && src.Optional {
				continue
			}
			if src.Optional || os.IsNotExist(err) {
				app.Notes = append(app.Notes, "跳过 "+src.From+"：目录不存在")
				continue
			}
			return nil, fmt.Errorf("%s: %w", src.From, err)
		}
		for _, it := range items {
			rel := filepath.ToSlash(filepath.Join("files", m.ID, it.Rel))
			dest := filepath.Join(snapDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(dest, it.Content, 0o644); err != nil {
				return nil, err
			}
			app.Files = append(app.Files, vault.FileRecord{
				Source:   src.From,
				To:       src.To,
				Rel:      it.Rel,
				Path:     rel,
				Size:     it.Entry.Size,
				SHA256:   it.SHA256,
				Redacted: it.Redacted,
			})
		}
	}

	for _, r := range m.Sources.Registry {
		if !reg.Exists(r.Key) {
			if !r.Optional {
				app.Notes = append(app.Notes, "注册表项不存在："+r.Key)
			}
			continue
		}
		rel := filepath.ToSlash(filepath.Join("registry", m.ID, reg.SanitizeName(r.Key)+".reg"))
		dest := filepath.Join(snapDir, filepath.FromSlash(rel))
		if err := reg.Export(r.Key, dest); err != nil {
			if r.Optional {
				app.Notes = append(app.Notes, "跳过注册表 "+r.Key+"："+err.Error())
				continue
			}
			return nil, err
		}
		raw, err := os.ReadFile(dest)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(raw)
		app.Registry = append(app.Registry, vault.RegRecord{
			Key:    reg.NormalizeKey(r.Key),
			Path:   rel,
			Size:   int64(len(raw)),
			SHA256: hex.EncodeToString(sum[:]),
		})
	}

	for _, c := range m.Sources.Commands {
		rel := filepath.ToSlash(filepath.Join("commands", m.ID, c.Name+".txt"))
		dest := filepath.Join(snapDir, filepath.FromSlash(rel))
		out, code := RunShell(c.Run)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dest, []byte(out), 0o644); err != nil {
			return nil, err
		}
		if code != 0 {
			app.Notes = append(app.Notes, fmt.Sprintf("命令 %q 退出码 %d", c.Run, code))
		}
		app.Commands = append(app.Commands, vault.CmdRecord{Name: c.Name, Command: c.Run, Path: rel, ExitCode: code})
	}
	return app, nil
}

// RunShell runs a command line through cmd.exe and returns its combined output.
func RunShell(cmdline string) (string, int) {
	c := exec.Command("cmd.exe", "/c", cmdline)
	out, err := c.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	code := -1
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	return string(out), code
}
