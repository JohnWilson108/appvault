package cli

import (
	"fmt"
	"strings"

	"github.com/JohnWilson108/appvault/internal/core"
	"github.com/JohnWilson108/appvault/internal/vault"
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

	svc, err := core.Open(*vaultDir)
	if err != nil {
		return err
	}
	for _, w := range svc.Warnings {
		warnLine("%s", w)
	}
	// Validate ids before creating the snapshot directory.
	if len(only) > 0 {
		for _, id := range core.NormalizeIDs(only) {
			if _, ok := svc.Find(id); !ok {
				return fmt.Errorf("unknown profile %q — run `appvault list`", id)
			}
		}
	}

	fmt.Printf("\n%s %s · %s\n", bold("AppVault"), Version, dim(svc.V.Root))
	fmt.Printf("\n%s\n", bold("packing → snapshots/…"))

	result, err := svc.Pack(core.PackOptions{
		IDs: only, Note: *noteFlag, All: *all, NoRedact: *noRedact, MaxSize: *maxSize,
	}, func(ev core.PackEvent) {
		switch ev.Status {
		case "ok":
			printPackEvent(ev)
		case "error":
			failLine("%s  %s", pad(ev.ID, 16), ev.Message)
		case "skipped":
			if ev.Message != "" && ev.Message != "未安装" {
				warnLine("%s  %s", pad(ev.ID, 16), ev.Message)
			}
		}
	})
	if err != nil {
		return err
	}
	if len(result.Failed) > 0 {
		warnLine("%d profile(s) failed to pack", len(result.Failed))
	}

	snap := result.Snapshot
	fmt.Printf("\n  %s %s · %s · %s\n",
		green("done"), plural(len(snap.Apps), "app", "apps"), plural(snap.TotalFiles(), "file", "files"),
		vault.HumanSize(snap.TotalSize()))
	if result.Skipped > 0 {
		note("skipped %d profile(s) not installed here (use --all to force)", result.Skipped)
	}
	note("inspect: appvault diff %s", snap.ID)
	note("version it: cd %s && git add -A && git commit -m \"pack %s\"", svc.V.Root, snap.ID)
	return nil
}

func printPackEvent(ev core.PackEvent) {
	var parts []string
	if ev.Files > 0 {
		parts = append(parts, plural(ev.Files, "file", "files"))
	}
	if ev.Registry > 0 {
		parts = append(parts, fmt.Sprintf("%d reg", ev.Registry))
	}
	if ev.Commands > 0 {
		parts = append(parts, fmt.Sprintf("%d cmd", ev.Commands))
	}
	line := fmt.Sprintf("  %s %s %s", green("ok"), pad(ev.ID, 16), pad(strings.Join(parts, " · "), 24))
	line += dim(pad(vault.HumanSize(ev.Size), 10))
	if ev.Redacted > 0 {
		line += yellow(fmt.Sprintf("%d redacted", ev.Redacted))
	}
	fmt.Println(strings.TrimRight(line, " "))
}
