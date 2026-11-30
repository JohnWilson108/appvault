package cli

import (
	"fmt"
	"time"

	"github.com/JohnWilson108/appvault/internal/core"
	"github.com/JohnWilson108/appvault/internal/vault"
)

func cmdStatus(args []string) error {
	fs := newFlagSet("status", "Compare the newest snapshot with this machine.")
	vaultDir := fs.String("vault", "", "vault directory")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	svc, err := core.Open(*vaultDir)
	if err != nil {
		return err
	}
	p, err := svc.Plan("latest", nil)
	if err != nil {
		note("no snapshots yet — run `appvault pack`")
		return nil
	}
	renderPlan(p)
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
	svc, err := core.Open(*vaultDir)
	if err != nil {
		return err
	}
	ref := "latest"
	if len(pos) > 0 {
		ref = pos[0]
	}
	p, err := svc.Plan(ref, only)
	if err != nil {
		return err
	}
	renderPlan(p)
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
	svc, err := core.Open(*vaultDir)
	if err != nil {
		return err
	}
	ref := "latest"
	if len(pos) > 0 {
		ref = pos[0]
	}
	p, err := svc.Plan(ref, only)
	if err != nil {
		return err
	}
	renderPlan(p)

	if !*apply {
		fmt.Println()
		note("dry run — nothing was written")
		note("add --apply to restore, e.g. appvault restore %s --apply", p.SnapshotID)
		return nil
	}

	res, err := svc.Apply(p, *forceRedacted)
	if err != nil {
		return err
	}
	fmt.Println()
	okLine("restored %s, %s", plural(res.Written, "file", "files"), plural(res.Imported, "registry key", "registry keys"))
	if res.Skipped > 0 {
		warnLine("%s skipped — masked secrets cannot be restored", plural(res.Skipped, "file", "files"))
		note("re-enter those credentials by hand, or pass --force-redacted to write the mask itself")
	}
	for _, f := range res.Failed {
		failLine("%s", f)
	}
	if res.BackedUp > 0 {
		note("replaced files were backed up to %s", res.BackupDir)
	}
	return nil
}

func renderPlan(p *core.Plan) {
	fmt.Printf("\n%s\n", bold(fmt.Sprintf("snapshot %s · %s · %s", p.SnapshotID, p.Created.Format("2006-01-02 15:04"), ago(p.Created))))
	if p.Note != "" {
		note("%s", p.Note)
	}
	lastApp := ""
	for _, f := range p.Files {
		if f.App != lastApp {
			fmt.Printf("\n  %s\n", bold(f.App))
			lastApp = f.App
		}
		if f.State == core.StateError {
			failLine("%s %s: %s", pad("error", 8), f.Rel, f.Err)
			continue
		}
		switch f.State {
		case core.StateNew:
			fmt.Printf("    %s %s %s\n", green(pad("new", 8)), pad(shorten(f.Rel, 42), 42), dim(vault.HumanSize(f.Size)))
		case core.StateChanged:
			fmt.Printf("    %s %s %s\n", yellow(pad("changed", 8)), pad(shorten(f.Rel, 42), 42),
				dim(fmt.Sprintf("%s → %s", vault.HumanSize(f.OldSize), vault.HumanSize(f.Size))))
		case core.StateRedacted:
			fmt.Printf("    %s %s %s\n", yellow(pad("redacted", 8)), pad(shorten(f.Rel, 42), 42),
				dim("masked secret — skipped"))
		default:
			fmt.Printf("    %s %s\n", dim(pad("same", 8)), dim(shorten(f.Rel, 42)))
		}
	}
	for _, r := range p.Registry {
		if r.App != lastApp {
			fmt.Printf("\n  %s\n", bold(r.App))
			lastApp = r.App
		}
		if r.State == core.StateError {
			failLine("%s %s: %s", pad("error", 8), r.Key, r.Err)
			continue
		}
		switch r.State {
		case core.StateNew:
			fmt.Printf("    %s %s %s\n", green(pad("new", 8)), pad(shorten(r.Key, 46), 46), dim("registry"))
		case core.StateChanged:
			fmt.Printf("    %s %s %s\n", yellow(pad("changed", 8)), pad(shorten(r.Key, 46), 46), dim("registry"))
		default:
			fmt.Printf("    %s %s\n", dim(pad("same", 8)), dim(shorten(r.Key, 46)))
		}
	}
	line := fmt.Sprintf("  %s new · %s changed · %s unchanged",
		green(fmt.Sprint(p.Added)), yellow(fmt.Sprint(p.Changed)), dim(fmt.Sprint(p.Same)))
	if p.Redacted > 0 {
		line += fmt.Sprintf(" · %s redacted", yellow(fmt.Sprint(p.Redacted)))
	}
	fmt.Println("\n" + line)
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
