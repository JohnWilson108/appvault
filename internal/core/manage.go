package core

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/JohnWilson108/appvault/internal/discover"
	"github.com/JohnWilson108/appvault/internal/library"
	"github.com/JohnWilson108/appvault/internal/manifest"
	"github.com/JohnWilson108/appvault/internal/sources"
	"github.com/JohnWilson108/appvault/internal/vars"
	"github.com/JohnWilson108/appvault/internal/vault"
)

// ── discovery ────────────────────────────────────────────────────────────

// Discover scans this machine for applications that are not covered yet.
func (s *Service) Discover(extraRoots []string) (*discover.Result, error) {
	covered := map[string]string{}
	for _, m := range s.Manifests {
		for _, src := range m.Sources.Files {
			p := vars.Expand(src.From)
			if p == "" || p == src.From {
				continue
			}
			covered[strings.ToLower(filepath.Clean(p))] = m.ID
		}
	}
	res, err := s.scanWithSources(discover.Options{Covered: covered, ExtraRoots: extraRoots})
	if err != nil {
		return nil, err
	}
	// Ship the generated profile text with the suggestion so every front end
	// saves exactly what the scan promised.
	for i := range res.Suggestions {
		res.Suggestions[i].YAML = res.Suggestions[i].ProfileYAML()
	}
	return res, nil
}

// scanWithSources runs the directory scan and the source scan together: one
// walks thousands of folders, the other may call winget, and neither needs the
// other's output.
func (s *Service) scanWithSources(opts discover.Options) (*discover.Result, error) {
	// The package list is cheap — it reads one registry branch — and the
	// directory scan needs it up front: an MSIX application keeps its settings
	// in a folder named after the package, not the program. The full source
	// scan, which may call winget, keeps running in parallel.
	opts.Packages = sources.StorePackages()

	type scanOut struct {
		res *discover.Result
		err error
	}
	done := make(chan scanOut, 1)
	go func() {
		res, err := discover.Scan(opts)
		done <- scanOut{res, err}
	}()

	snap := sources.Collect(sources.Options{})

	out := <-done
	if out.err != nil {
		return nil, out.err
	}
	discover.Attach(out.res, snap)
	return out.res, nil
}

// AddProfileOptions describes a hand-made profile.
type AddProfileOptions struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	From  string `json:"from"` // existing folder or file to capture
	To    string `json:"to"`   // optional restore target
	Note  string `json:"note,omitempty"`
	YAML  string `json:"yaml,omitempty"`  // full profile text, overrides the fields
	Force bool   `json:"force,omitempty"` // overwrite an existing user profile
}

// AddProfile validates and writes a profile into the vault. It returns the
// effective profile so the caller can capture it right away.
func (s *Service) AddProfile(opts AddProfileOptions) (*manifest.Manifest, error) {
	id := strings.ToLower(strings.TrimSpace(opts.ID))
	raw := opts.YAML
	if strings.TrimSpace(raw) == "" {
		if id == "" {
			return nil, fmt.Errorf("需要填写应用 id")
		}
		from := strings.TrimSpace(opts.From)
		if from == "" {
			return nil, fmt.Errorf("需要指定要备份的目录或文件")
		}
		if strings.Contains(from, "%") {
			// keep templates as typed
		} else {
			abs, err := filepath.Abs(from)
			if err != nil {
				return nil, err
			}
			from = abs
		}
		fi, err := os.Stat(vars.Expand(from))
		if err != nil {
			return nil, fmt.Errorf("路径不可读：%w", err)
		}
		name := strings.TrimSpace(opts.Name)
		if name == "" {
			name = id
		}
		raw = discover.ManualYAML(id, name, from, opts.To, fi.IsDir())
	}

	m, err := manifest.Parse([]byte(raw))
	if err != nil {
		return nil, err
	}
	if existing, ok := library.Find(s.Manifests, m.ID); ok && existing.Origin == "builtin" && !opts.Force {
		return nil, fmt.Errorf("id %q 与内置 profile 冲突，换一个 id 即可", m.ID)
	}
	if _, err := os.Stat(s.profilePath(m.ID)); err == nil && !opts.Force {
		return nil, fmt.Errorf("profile %q 已存在；勾选覆盖或换一个 id", m.ID)
	}
	dir := s.V.UserProfilesDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(s.profilePath(m.ID), []byte(raw), 0o644); err != nil {
		return nil, err
	}
	// Reload so the caller sees the merged library.
	ms, warnings := library.Load(s.V)
	s.Manifests = ms
	s.Warnings = warnings
	saved, _ := library.Find(s.Manifests, m.ID)
	if saved == nil {
		return m, nil
	}
	return saved, nil
}

// RemoveProfile deletes a user profile. Built-ins cannot be removed, only
// disabled.
func (s *Service) RemoveProfile(id string) error {
	m, ok := s.Find(id)
	if !ok {
		return fmt.Errorf("unknown profile %q", id)
	}
	if m.Origin == "builtin" {
		return fmt.Errorf("%q 是内置 profile，不能删除；可以在设置里停用它", id)
	}
	if err := os.Remove(s.profilePath(m.ID)); err != nil {
		return err
	}
	ms, warnings := library.Load(s.V)
	s.Manifests = ms
	s.Warnings = warnings
	return nil
}

// SetProfileDisabled turns a profile off without deleting its file.
func (s *Service) SetProfileDisabled(id string, disabled bool) error {
	m, ok := s.Find(id)
	if !ok {
		return fmt.Errorf("unknown profile %q", id)
	}
	raw := m.Raw
	var node map[string]any
	if err := yamlUnmarshal(raw, &node); err != nil {
		return err
	}
	if disabled {
		node["disabled"] = true
	} else {
		delete(node, "disabled")
	}
	out, err := yamlMarshal(node)
	if err != nil {
		return err
	}
	// A builtin profile cannot be edited in place, so shadow it with a user
	// copy that carries the disabled flag.
	if m.Origin == "builtin" {
		path := s.profilePath(m.ID)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, out, 0o644); err != nil {
			return err
		}
	} else if err := os.WriteFile(m.Origin, out, 0o644); err != nil {
		return err
	}
	ms, warnings := library.Load(s.V)
	s.Manifests = ms
	s.Warnings = warnings
	return nil
}

// ProfileSource returns the YAML text of a profile for display and editing.
func (s *Service) ProfileSource(id string) (origin, path, text string, err error) {
	m, ok := s.Find(id)
	if !ok {
		return "", "", "", fmt.Errorf("unknown profile %q", id)
	}
	return m.Origin, s.profilePath(m.ID), string(m.Raw), nil
}

// SaveProfileSource replaces a profile with edited YAML.
func (s *Service) SaveProfileSource(id, text string) error {
	m, err := manifest.Parse([]byte(text))
	if err != nil {
		return err
	}
	if m.ID != strings.ToLower(strings.TrimSpace(id)) && id != "" {
		return fmt.Errorf("id 不能改名（当前 %s）", m.ID)
	}
	path := s.profilePath(m.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body, err := encodeProfileBody(path, text)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		return err
	}
	ms, warnings := library.Load(s.V)
	s.Manifests = ms
	s.Warnings = warnings
	return nil
}

// profilePath returns the file that backs a user profile. An existing file wins
// over the default name so editing or deleting keeps the original syntax and
// never leaves a second copy of the same id behind.
func (s *Service) profilePath(id string) string {
	dir := s.V.UserProfilesDir()
	for _, ext := range []string{".yaml", ".yml", ".json"} {
		p := filepath.Join(dir, id+ext)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return filepath.Join(dir, id+".yaml")
}

// encodeProfileBody keeps a stored profile in the syntax it was authored in.
// The editor works in YAML, so a .json profile is re-encoded rather than
// silently replaced by a YAML document with a misleading extension.
func encodeProfileBody(path, text string) ([]byte, error) {
	if !strings.EqualFold(filepath.Ext(path), ".json") {
		return []byte(text), nil
	}
	var doc map[string]any
	if err := manifest.Unmarshal([]byte(text), &doc); err != nil {
		return nil, fmt.Errorf("JSON profile: %w", err)
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// ── browsing a snapshot ──────────────────────────────────────────────────

// TreeFile is one stored file as the UI sees it.
type TreeFile struct {
	Rel      string `json:"rel"`
	Source   string `json:"source"`
	To       string `json:"to,omitempty"`
	Size     int64  `json:"size"`
	Redacted bool   `json:"redacted,omitempty"`
	Lang     string `json:"lang"`
}

// TreeApp groups one application's records.
type TreeApp struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Files    []TreeFile        `json:"files"`
	Registry []vault.RegRecord `json:"registry"`
	Commands []vault.CmdRecord `json:"commands"`
	Notes    []string          `json:"notes,omitempty"`
}

// SnapshotTree is the full browse view of a snapshot.
type SnapshotTree struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	Host    string    `json:"host"`
	Note    string    `json:"note,omitempty"`
	Apps    []TreeApp `json:"apps"`
	Total   int       `json:"total"`
	Size    int64     `json:"size"`
}

// Tree returns a snapshot grouped for display.
func (s *Service) Tree(ref string) (*SnapshotTree, error) {
	snap, err := s.LoadSnapshot(ref)
	if err != nil {
		return nil, err
	}
	out := &SnapshotTree{ID: snap.ID, Created: snap.Created, Host: snap.Host, Note: snap.Note, Apps: []TreeApp{}}
	for _, a := range snap.Apps {
		app := TreeApp{
			ID: a.ID, Name: a.Name, Files: []TreeFile{},
			Registry: []vault.RegRecord{}, Commands: []vault.CmdRecord{}, Notes: a.Notes,
		}
		// Nil slices encode as JSON null, which makes front-end loops throw.
		if len(a.Registry) > 0 {
			app.Registry = a.Registry
		}
		if len(a.Commands) > 0 {
			app.Commands = a.Commands
		}
		if len(a.Notes) == 0 {
			app.Notes = nil
		}
		for _, f := range a.Files {
			app.Files = append(app.Files, TreeFile{
				Rel: f.Rel, Source: f.Source, To: f.To, Size: f.Size, Redacted: f.Redacted, Lang: langOf(f.Rel),
			})
			out.Total++
			out.Size += f.Size
		}
		out.Size += regSize(a.Registry)
		out.Apps = append(out.Apps, app)
	}
	sort.Slice(out.Apps, func(i, j int) bool { return out.Apps[i].ID < out.Apps[j].ID })
	return out, nil
}

// FileView is a stored file opened for reading or editing.
type FileView struct {
	App      string    `json:"app"`
	Kind     string    `json:"kind"` // file | registry | command
	Rel      string    `json:"rel"`
	Source   string    `json:"source"`
	To       string    `json:"to,omitempty"`
	Dest     string    `json:"dest"`
	Size     int64     `json:"size"`
	SHA256   string    `json:"sha256"`
	Redacted bool      `json:"redacted,omitempty"`
	Binary   bool      `json:"binary,omitempty"`
	TooBig   bool      `json:"too_big,omitempty"`
	Lang     string    `json:"lang"`
	Content  string    `json:"content"`
	Modified time.Time `json:"modified"`
}

// maxViewSize caps what the editor will load; bigger files are shown as a
// summary instead of a hung tab.
const maxViewSize = 4 << 20

// ReadFile loads one stored file out of a snapshot. The record must exist in
// the snapshot index, which also prevents path traversal from the interface.
func (s *Service) ReadFile(ref, appID, rel string) (*FileView, error) {
	snap, rec, kind, err := s.findRecord(ref, appID, rel)
	if err != nil {
		return nil, err
	}
	abs := filepath.Join(s.V.Path(vault.SnapshotsDir, snap.ID), filepath.FromSlash(rec.Path))
	raw, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	v := &FileView{
		App: appID, Kind: kind, Rel: rec.Rel, Source: rec.Source, To: rec.To,
		Size: rec.Size, SHA256: rec.SHA256, Redacted: rec.Redacted, Lang: langOf(rec.Rel),
		Modified: snap.Created,
	}
	switch kind {
	case "registry":
		v.Lang = "reg"
		v.Dest = "注册表：" + rec.Rel
	case "command":
		v.Lang = "text"
		v.Dest = "命令输出"
	default:
		v.Dest = resolveDest(rec)
	}
	if fi, err := os.Stat(abs); err == nil {
		v.Modified = fi.ModTime()
	}
	if len(raw) > maxViewSize {
		v.TooBig = true
		return v, nil
	}
	if !isText(raw) {
		v.Binary = true
		return v, nil
	}
	v.Content = string(raw)
	return v, nil
}

// SaveFile writes edited content back into the snapshot and refreshes the
// recorded size and hash so verify stays green.
func (s *Service) SaveFile(ref, appID, rel, content string) (*FileView, error) {
	snap, rec, _, err := s.findRecord(ref, appID, rel)
	if err != nil {
		return nil, err
	}
	dir := s.V.Path(vault.SnapshotsDir, snap.ID)
	abs := filepath.Join(dir, filepath.FromSlash(rec.Path))
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(content))
	sumHex := hex.EncodeToString(sum[:])
	for i := range snap.Apps {
		if !strings.EqualFold(snap.Apps[i].ID, appID) {
			continue
		}
		for j := range snap.Apps[i].Files {
			if snap.Apps[i].Files[j].Path == rec.Path {
				snap.Apps[i].Files[j].Size = int64(len(content))
				snap.Apps[i].Files[j].SHA256 = sumHex
			}
		}
		for j := range snap.Apps[i].Registry {
			if snap.Apps[i].Registry[j].Path == rec.Path {
				snap.Apps[i].Registry[j].Size = int64(len(content))
				snap.Apps[i].Registry[j].SHA256 = sumHex
			}
		}
	}
	if err := snap.Save(dir); err != nil {
		return nil, err
	}
	return s.ReadFile(snap.ID, appID, rel)
}

// PushFile writes one stored file to its live location on this machine,
// backing up whatever it replaces first.
func (s *Service) PushFile(ref, appID, rel string) (string, error) {
	snap, rec, kind, err := s.findRecord(ref, appID, rel)
	if err != nil {
		return "", err
	}
	if kind == "registry" {
		return "", fmt.Errorf("注册表导出要用「还原」导入，不能当文件写回")
	}
	if kind == "command" {
		return "", fmt.Errorf("命令输出只是记录，没有本机文件可以写回")
	}
	if rec.Redacted {
		return "", fmt.Errorf("这个文件在备份时被脱敏，写回去会覆盖真实密钥")
	}
	abs := filepath.Join(s.V.Path(vault.SnapshotsDir, snap.ID), filepath.FromSlash(rec.Path))
	raw, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	dest := resolveDest(rec)
	if fi, err := os.Stat(dest); err == nil && !fi.IsDir() {
		bdir := s.V.Path(vault.BackupsDir, "edit-"+time.Now().Format("20060102-150405"), appID)
		if err := os.MkdirAll(bdir, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(bdir, filepath.Base(dest)), mustRead(dest), 0o644); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(dest, raw, 0o644); err != nil {
		return "", err
	}
	return dest, nil
}

// findRecord locates one stored record by application and relative path. It
// also resolves registry exports and command transcripts, which are what a
// registry-only application (PotPlayer, for instance) stores.
func (s *Service) findRecord(ref, appID, rel string) (*vault.Snapshot, vault.FileRecord, string, error) {
	snap, err := s.LoadSnapshot(ref)
	if err != nil {
		return nil, vault.FileRecord{}, "", err
	}
	rel = filepath.ToSlash(strings.TrimPrefix(rel, "/"))
	for _, a := range snap.Apps {
		if !strings.EqualFold(a.ID, appID) {
			continue
		}
		for _, f := range a.Files {
			if f.Rel == rel || f.Path == rel {
				return snap, f, "file", nil
			}
		}
		for _, r := range a.Registry {
			if strings.EqualFold(r.Key, rel) || r.Path == rel {
				return snap, vault.FileRecord{
					Source: "registry", Rel: r.Key, Path: r.Path, Size: r.Size, SHA256: r.SHA256,
				}, "registry", nil
			}
		}
		for _, c := range a.Commands {
			if c.Name == rel || c.Path == rel {
				return snap, vault.FileRecord{
					Source: "command", Rel: c.Name, Path: c.Path, Size: 0,
				}, "command", nil
			}
		}
	}
	return nil, vault.FileRecord{}, "", fmt.Errorf("快照里没有 %s/%s", appID, rel)
}

// ── export ───────────────────────────────────────────────────────────────

// ExportZip writes a snapshot into a zip archive. target may be a directory
// or a full file name ending in .zip.
func (s *Service) ExportZip(ref, target string) (string, error) {
	snap, err := s.LoadSnapshot(ref)
	if err != nil {
		return "", err
	}
	src := s.V.Path(vault.SnapshotsDir, snap.ID)
	if strings.TrimSpace(target) == "" {
		return "", fmt.Errorf("需要指定导出位置")
	}
	info, statErr := os.Stat(target)
	isDir := statErr == nil && info.IsDir()
	if !isDir && !strings.EqualFold(filepath.Ext(target), ".zip") {
		isDir = true
	}
	outPath := target
	if isDir {
		if err := os.MkdirAll(target, 0o755); err != nil {
			return "", err
		}
		outPath = filepath.Join(target, "appvault-"+sanitizeHost(snap.Host)+"-"+snap.ID+".zip")
	} else if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	base := filepath.Base(src)
	err = filepath.Walk(src, func(path string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		w, err := zw.Create(base + "/" + filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(w, in)
		return err
	})
	if err != nil {
		zw.Close()
		return "", err
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	return outPath, nil
}

// ExportDir copies a snapshot into a plain folder, for people who want to
// drop it into a cloud drive without zipping.
func (s *Service) ExportDir(ref, target string) (string, error) {
	snap, err := s.LoadSnapshot(ref)
	if err != nil {
		return "", err
	}
	src := s.V.Path(vault.SnapshotsDir, snap.ID)
	dst := filepath.Join(target, "appvault-"+sanitizeHost(snap.Host)+"-"+snap.ID)
	if err := copyTree(src, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// ── small helpers ────────────────────────────────────────────────────────

var textExts = map[string]string{
	".json": "json", ".jsonc": "json", ".json5": "json", ".code-workspace": "json",
	".yaml": "yaml", ".yml": "yaml",
	".xml": "xml", ".xaml": "xml", ".config": "xml", ".csproj": "xml", ".svg": "xml",
	".ini": "ini", ".cfg": "ini", ".conf": "ini", ".properties": "ini", ".editorconfig": "ini",
	".toml": "toml",
	".reg":  "reg", ".txt": "text", ".log": "text", ".md": "text",
	".sql": "sql", ".css": "css", ".js": "js", ".ts": "js", ".sh": "sh", ".ps1": "sh",
}

func langOf(name string) string {
	lower := strings.ToLower(name)
	base := filepath.Base(lower)
	if l, ok := textExts[base]; ok {
		return l
	}
	if l, ok := textExts[filepath.Ext(lower)]; ok {
		return l
	}
	if strings.HasSuffix(lower, ".sublime-settings") || strings.HasSuffix(lower, ".tmTheme") {
		return "json"
	}
	return ""
}

func isText(raw []byte) bool {
	if len(raw) == 0 {
		return true
	}
	probe := raw
	if len(probe) > 8192 {
		probe = probe[:8192]
	}
	if !utf8.Valid(probe) {
		return false
	}
	for _, b := range probe {
		if b == 0 {
			return false
		}
	}
	return true
}

func regSize(list []vault.RegRecord) int64 {
	var n int64
	for _, r := range list {
		n += r.Size
	}
	return n
}

func sanitizeHost(h string) string {
	if h == "" {
		return "machine"
	}
	var b strings.Builder
	for _, r := range h {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "machine"
	}
	return b.String()
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if fi.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, mustRead(path), fi.Mode())
	})
}

func mustRead(path string) []byte {
	raw, _ := os.ReadFile(path)
	return raw
}

// yamlUnmarshal / yamlMarshal keep the yaml dependency out of this file's
// import list style consistent with manifest.
func yamlUnmarshal(raw []byte, into any) error { return manifest.Unmarshal(raw, into) }
func yamlMarshal(v any) ([]byte, error)        { return manifest.Marshal(v) }
