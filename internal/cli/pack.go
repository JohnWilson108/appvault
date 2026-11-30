package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/appvault/appvault/internal/library"
	"github.com/appvault/appvault/internal/manifest"
	"github.com/appvault/appvault/internal/reg"
	"github.com/appvault/appvault/internal/scan"
	"github.com/appvault/appvault/internal/vault"
)

func cmdPack(args []string) error {
	fs := newFlagSet("pack", "Capture installed apps into a new snapshot.")
	vaultDir := fs.String("vault", "", "vault directory")
	var only multiFlag
	fs.Var(&only, "p", "only these profile ids")
	fs.Var(&only, "profile", "alias for -p")
	all := fs.Bool("all", false, "include apps that are not detected on this machine")
	noteFlag := fs.String("note", "", "note stored with the snapshot")
	noRedact := fs.Bool("no-redact", false, "store secrets verbatim (not recommended)")
	maxSize := fs.Int64("max-size", 0, "override the per-file size limit in bytes")
	pos, err := parse(fs, args, "all", "no-redact")
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected argument %q", pos[0])
	}

	v, err := vault.Discover(*vaultDir)
	if err != nil {
		return err
	}
	manifests, warnings := library.Load(v)
	for _, w := range warnings {
		warnLine("%s", w)
	}
	selected, err := selectProfiles(manifests, only)
	if err != nil {
		return err
	}

	id := v.NewSnapshotID()
	dir := v.Path(vault.SnapshotsDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	snap := &vault.Snapshot{
		ID:         id,
		Created:    time.Now(),
		Host:       v.Meta.Machine,
		AppVersion: Version,
		Note:       *noteFlag,
	}

	fmt.Printf("\n%s %s · %s\n", bold("AppVault"), Version, dim(v.Root))
	fmt.Printf("\n%s\n", bold("packing → snapshots/"+id))

	packed, skipped := 0, 0
	for _, m := range selected {
		if m.Disabled {
			continue
		}
		if ok, _ := detect(m); !ok && !*all {
			skipped++
			continue
		}
		app, err := packApp(dir, m, *noRedact, *maxSize)
		if err != nil {
			failLine("%s  %v", pad(m.ID, 16), err)
			continue
		}
		if app == nil || len(app.Files)+len(app.Registry)+len(app.Commands) == 0 {
			warnLine("%s  nothing to capture", pad(m.ID, 16))
			skipped++
			continue
		}
		printPackLine(app)
		snap.Apps = append(snap.Apps, *app)
		packed++
	}

	if packed == 0 {
		os.RemoveAll(dir)
		return fmt.Errorf("nothing was packed — run `appvault doctor` to see why")
	}
	if err := snap.Save(dir); err != nil {
		return err
	}

	fmt.Printf("\n  %s %d apps · %s · %s\n",
		green("done"), packed, plural(snap.TotalFiles(), "file", "files"), vault.HumanSize(snap.TotalSize()))
	if skipped > 0 {
		note("skipped %d profile(s) not installed here (use --all to force)", skipped)
	}
	note("inspect: appvault diff %s", id)
	note("version it: cd %s && git add -A && git commit -m \"pack %s\"", v.Root, id)
	return nil
}

func printPackLine(app *vault.AppSnapshot) {
	var parts []string
	if n := len(app.Files); n > 0 {
		parts = append(parts, plural(n, "file", "files"))
	}
	if n := len(app.Registry); n > 0 {
		parts = append(parts, fmt.Sprintf("%d reg", n))
	}
	if n := len(app.Commands); n > 0 {
		parts = append(parts, fmt.Sprintf("%d cmd", n))
	}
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
	line := fmt.Sprintf("  %s %s %s", green("ok"), pad(app.ID, 16), pad(strings.Join(parts, " · "), 24))
	line += dim(pad(vault.HumanSize(size), 10))
	if redacted > 0 {
		line += yellow(fmt.Sprintf("%d redacted", redacted))
	}
	fmt.Println(strings.TrimRight(line, " "))
	for _, n := range app.Notes {
		note("    %s", n)
	}
}

func selectProfiles(manifests []*manifest.Manifest, only []string) ([]*manifest.Manifest, error) {
	if len(only) == 0 {
		var out []*manifest.Manifest
		for _, m := range manifests {
			if !m.Disabled {
				out = append(out, m)
			}
		}
		return out, nil
	}
	var out []*manifest.Manifest
	for _, id := range only {
		m, ok := library.Find(manifests, id)
		if !ok {
			return nil, fmt.Errorf("unknown profile %q — run `appvault list`", id)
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
		for _, n := range notes {
			app.Notes = append(app.Notes, n)
		}
		if err != nil {
			if os.IsNotExist(err) && src.Optional {
				// Optional source that simply is not there: stay quiet.
				continue
			}
			if src.Optional || os.IsNotExist(err) {
				app.Notes = append(app.Notes, "skipped "+src.From+": "+err.Error())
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
				app.Notes = append(app.Notes, "registry key missing: "+r.Key)
			}
			continue
		}
		rel := filepath.ToSlash(filepath.Join("registry", m.ID, reg.SanitizeName(r.Key)+".reg"))
		dest := filepath.Join(snapDir, filepath.FromSlash(rel))
		if err := reg.Export(r.Key, dest); err != nil {
			if r.Optional {
				app.Notes = append(app.Notes, "skipped registry "+r.Key+": "+err.Error())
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
		out, code := runShell(c.Run)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dest, []byte(out), 0o644); err != nil {
			return nil, err
		}
		if code != 0 {
			app.Notes = append(app.Notes, fmt.Sprintf("command %q exited %d", c.Run, code))
		}
		app.Commands = append(app.Commands, vault.CmdRecord{Name: c.Name, Command: c.Run, Path: rel, ExitCode: code})
	}
	return app, nil
}

func runShell(cmdline string) (string, int) {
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
