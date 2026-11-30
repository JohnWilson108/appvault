package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/appvault/appvault/internal/library"
	"github.com/appvault/appvault/internal/manifest"
	"github.com/appvault/appvault/internal/reg"
	"github.com/appvault/appvault/internal/vars"
	"github.com/appvault/appvault/internal/vault"
)

type fileChange struct {
	App   string
	Rec   vault.FileRecord
	Dest  string
	State string // new | changed | same
	OldSz int64
	Err   error
}

type regChange struct {
	App   string
	Rec   vault.RegRecord
	State string // new | changed | same
	Err   error
}

type plan struct {
	Files []fileChange
	Regs  []regChange
}

type planCounts struct {
	added, changed, same, redacted int
}

func (p plan) counts() planCounts {
	var c planCounts
	for _, f := range p.Files {
		switch f.State {
		case "new":
			c.added++
		case "changed":
			c.changed++
		case "redacted":
			c.redacted++
		default:
			c.same++
		}
	}
	for _, r := range p.Regs {
		switch r.State {
		case "new":
			c.added++
		case "changed":
			c.changed++
		default:
			c.same++
		}
	}
	return c
}

func cmdStatus(args []string) error {
	fs := newFlagSet("status", "Compare the newest snapshot with this machine.")
	vaultDir := fs.String("vault", "", "vault directory")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	v, err := vault.Discover(*vaultDir)
	if err != nil {
		return err
	}
	snap, ok := v.LatestSnapshot()
	if !ok {
		note("no snapshots yet — run `appvault pack`")
		return nil
	}
	p := buildPlan(snap, nil)
	renderPlan(snap, p)
	note("run `appvault diff latest` for a per-file view, `appvault restore latest --apply` to write")
	return nil
}

func cmdDiff(args []string) error {
	fs := newFlagSet("diff", "Preview what a restore would change.")
	vaultDir := fs.String("vault", "", "vault directory")
	var only multiFlag
	fs.Var(&only, "p", "only these profile ids")
	fs.Var(&only, "profile", "alias for -p")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	v, err := vault.Discover(*vaultDir)
	if err != nil {
		return err
	}
	ref := "latest"
	if len(pos) > 0 {
		ref = pos[0]
	}
	id, err := v.ResolveSnapshot(ref)
	if err != nil {
		return err
	}
	snap, err := v.LoadSnapshot(id)
	if err != nil {
		return err
	}
	renderPlan(snap, buildPlan(snap, only))
	return nil
}

func cmdRestore(args []string) error {
	fs := newFlagSet("restore", "Write a snapshot back (dry run unless --apply).")
	vaultDir := fs.String("vault", "", "vault directory")
	var only multiFlag
	fs.Var(&only, "p", "only these profile ids")
	fs.Var(&only, "profile", "alias for -p")
	apply := fs.Bool("apply", false, "actually write files and import registry keys")
	forceRedacted := fs.Bool("force-redacted", false, "also write files whose secrets were masked")
	pos, err := parse(fs, args, "apply", "force-redacted")
	if err != nil {
		return err
	}
	v, err := vault.Discover(*vaultDir)
	if err != nil {
		return err
	}
	ref := "latest"
	if len(pos) > 0 {
		ref = pos[0]
	}
	id, err := v.ResolveSnapshot(ref)
	if err != nil {
		return err
	}
	snap, err := v.LoadSnapshot(id)
	if err != nil {
		return err
	}
	p := buildPlan(snap, only)
	renderPlan(snap, p)

	if !*apply {
		fmt.Println()
		note("dry run — nothing was written")
		note("add --apply to restore, e.g. appvault restore %s --apply", id)
		return nil
	}

	manifests, _ := library.Load(v)
	snapDir := v.Path(vault.SnapshotsDir, id)
	if err := applyPlan(v, snap, snapDir, p, manifests, *forceRedacted); err != nil {
		return err
	}
	return nil
}

// resolveDest maps a snapshot record back to an absolute path on this machine.
// A source that points at a single file must not have its file name appended
// twice, so those records resolve to the source path itself.
func resolveDest(rec vault.FileRecord) string {
	root := vars.Expand(rec.Source)
	if fi, err := os.Stat(root); err == nil && fi.IsDir() {
		return filepath.Join(root, filepath.FromSlash(rec.Rel))
	}
	if rec.Rel == filepath.Base(root) || rec.Rel == "" {
		return root
	}
	return filepath.Join(root, filepath.FromSlash(rec.Rel))
}

func buildPlan(snap *vault.Snapshot, only []string) plan {
	var p plan
	include := func(id string) bool {
		if len(only) == 0 {
			return true
		}
		return containsFold(only, id)
	}
	for _, app := range snap.Apps {
		if !include(app.ID) {
			continue
		}
		for _, rec := range app.Files {
			ch := fileChange{App: app.ID, Rec: rec}
			if missing := vars.Unresolved(rec.Source); len(missing) > 0 {
				ch.Err = fmt.Errorf("unknown variable %%%s%%", missing[0])
				p.Files = append(p.Files, ch)
				continue
			}
			ch.Dest = resolveDest(rec)
			fi, err := os.Stat(ch.Dest)
			switch {
			case os.IsNotExist(err):
				ch.State = "new"
			case err != nil:
				ch.Err = err
			default:
				ch.OldSz = fi.Size()
				sum, err := hashFile(ch.Dest)
				switch {
				case err != nil:
					ch.Err = err
				case sum == rec.SHA256:
					ch.State = "same"
				default:
					ch.State = "changed"
				}
			}
			p.Files = append(p.Files, ch)
		}
		// A redacted file holds ***REDACTED*** instead of the real credential.
		// Writing it back would destroy the secret, so it is skipped by default.
		for i := range p.Files {
			if p.Files[i].App == app.ID && p.Files[i].Rec.Redacted && p.Files[i].State != "same" && p.Files[i].Err == nil {
				p.Files[i].State = "redacted"
			}
		}
		if len(app.Registry) > 0 {
			tmp, err := os.MkdirTemp("", "appvault-reg")
			if err == nil {
				for _, rec := range app.Registry {
					rc := regChange{App: app.ID, Rec: rec}
					out := filepath.Join(tmp, reg.SanitizeName(rec.Key)+".reg")
					if err := reg.Export(rec.Key, out); err != nil {
						rc.State = "new"
					} else if sum, err := hashFile(out); err != nil {
						rc.Err = err
					} else if sum == rec.SHA256 {
						rc.State = "same"
					} else {
						rc.State = "changed"
					}
					p.Regs = append(p.Regs, rc)
				}
				os.RemoveAll(tmp)
			}
		}
	}
	return p
}

func renderPlan(snap *vault.Snapshot, p plan) {
	c := p.counts()
	fmt.Printf("\n%s\n", bold(fmt.Sprintf("snapshot %s · %s · %s", snap.ID, snap.Created.Format("2006-01-02 15:04"), ago(snap.Created))))
	if snap.Note != "" {
		note("%s", snap.Note)
	}
	lastApp := ""
	for _, f := range p.Files {
		if f.App != lastApp {
			fmt.Printf("\n  %s\n", bold(f.App))
			lastApp = f.App
		}
		if f.Err != nil {
			failLine("%s %s: %v", pad("error", 8), f.Rec.Rel, f.Err)
			continue
		}
		switch f.State {
		case "new":
			fmt.Printf("    %s %s %s\n", green(pad("new", 8)), pad(shorten(f.Rec.Rel, 42), 42), dim(vault.HumanSize(f.Rec.Size)))
		case "changed":
			fmt.Printf("    %s %s %s\n", yellow(pad("changed", 8)), pad(shorten(f.Rec.Rel, 42), 42),
				dim(fmt.Sprintf("%s → %s", vault.HumanSize(f.OldSz), vault.HumanSize(f.Rec.Size))))
		case "redacted":
			fmt.Printf("    %s %s %s\n", yellow(pad("redacted", 8)), pad(shorten(f.Rec.Rel, 42), 42),
				dim("masked secret — skipped"))
		default:
			fmt.Printf("    %s %s\n", dim(pad("same", 8)), dim(shorten(f.Rec.Rel, 42)))
		}
	}
	for _, r := range p.Regs {
		if r.App != lastApp {
			fmt.Printf("\n  %s\n", bold(r.App))
			lastApp = r.App
		}
		if r.Err != nil {
			failLine("%s %s: %v", pad("error", 8), r.Rec.Key, r.Err)
			continue
		}
		switch r.State {
		case "new":
			fmt.Printf("    %s %s %s\n", green(pad("new", 8)), pad(shorten(r.Rec.Key, 46), 46), dim("registry"))
		case "changed":
			fmt.Printf("    %s %s %s\n", yellow(pad("changed", 8)), pad(shorten(r.Rec.Key, 46), 46), dim("registry"))
		default:
			fmt.Printf("    %s %s\n", dim(pad("same", 8)), dim(shorten(r.Rec.Key, 46)))
		}
	}
	line := fmt.Sprintf("  %s new · %s changed · %s unchanged",
		green(fmt.Sprint(c.added)), yellow(fmt.Sprint(c.changed)), dim(fmt.Sprint(c.same)))
	if c.redacted > 0 {
		line += fmt.Sprintf(" · %s redacted", yellow(fmt.Sprint(c.redacted)))
	}
	fmt.Println("\n" + line)
}

func applyPlan(v *vault.Vault, snap *vault.Snapshot, snapDir string, p plan, manifests []*manifest.Manifest, includeRedacted bool) error {
	stamp := time.Now().Format("20060102-150405")
	backupDir := v.Path(vault.BackupsDir, "restore-"+stamp)

	byApp := map[string][]fileChange{}
	for _, c := range p.Files {
		byApp[c.App] = append(byApp[c.App], c)
	}
	regByApp := map[string][]regChange{}
	for _, c := range p.Regs {
		regByApp[c.App] = append(regByApp[c.App], c)
	}

	written, backedUp, imported, skippedRedacted := 0, 0, 0, 0
	for _, app := range snap.Apps {
		changes := byApp[app.ID]
		regs := regByApp[app.ID]
		if len(changes) == 0 && len(regs) == 0 {
			continue
		}
		m, _ := library.Find(manifests, app.ID)
		if m != nil {
			runHooks(app.ID, "pre", m.Restore.Pre)
		}
		for _, c := range changes {
			if c.Err != nil || c.State == "same" {
				continue
			}
			if c.State == "redacted" && !includeRedacted {
				skippedRedacted++
				continue
			}
			src := filepath.Join(snapDir, filepath.FromSlash(c.Rec.Path))
			raw, err := os.ReadFile(src)
			if err != nil {
				failLine("%s: %v", c.Rec.Rel, err)
				continue
			}
			if fileExists(c.Dest) {
				dest := filepath.Join(backupDir, app.ID, filepath.FromSlash(c.Rec.Rel))
				if err := copyFile(c.Dest, dest); err == nil {
					backedUp++
				}
			}
			if err := os.MkdirAll(filepath.Dir(c.Dest), 0o755); err != nil {
				failLine("%s: %v", c.Rec.Rel, err)
				continue
			}
			if err := os.WriteFile(c.Dest, raw, 0o644); err != nil {
				failLine("%s: %v", c.Rec.Rel, err)
				continue
			}
			written++
		}
		for _, c := range regs {
			if c.Err != nil || c.State == "same" {
				continue
			}
			src := filepath.Join(snapDir, filepath.FromSlash(c.Rec.Path))
			if err := reg.Import(src); err != nil {
				failLine("%s: %v", c.Rec.Key, err)
				continue
			}
			imported++
		}
		if m != nil {
			runHooks(app.ID, "post", m.Restore.Post)
		}
	}

	fmt.Println()
	okLine("restored %s, %s", plural(written, "file", "files"), plural(imported, "registry key", "registry keys"))
	if skippedRedacted > 0 {
		warnLine("%s skipped — masked secrets cannot be restored", plural(skippedRedacted, "file", "files"))
		note("re-enter those credentials by hand, or pass --force-redacted to write the mask itself")
	}
	if backedUp > 0 {
		note("replaced files were backed up to %s", backupDir)
	}
	return nil
}

func runHooks(appID, phase string, cmds []string) {
	for _, c := range cmds {
		out, code := runShell(c)
		if code != 0 {
			warnLine("%s %s hook failed (%d): %s", appID, phase, code, strings.TrimSpace(out))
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

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%d days ago", int(d.Hours()/24))
	}
}
