package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/JohnWilson108/appvault/internal/core"
	"github.com/JohnWilson108/appvault/internal/reg"
	"github.com/JohnWilson108/appvault/internal/scan"
	"github.com/JohnWilson108/appvault/internal/vault"
)

func cmdInit(args []string) error {
	fs := newFlagSet("init", "Create a vault directory.")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	root := ""
	if len(pos) > 0 {
		root = pos[0]
	} else {
		if root, err = vault.DefaultRoot(); err != nil {
			return err
		}
	}
	existed := fileExists(filepath.Join(root, vault.MetaFile))
	svc, err := core.Init(root)
	if err != nil {
		return err
	}
	if existed {
		okLine("vault already initialized at %s", svc.V.Root)
		return nil
	}
	okLine("created vault at %s", svc.V.Root)
	note("user profiles: %s", svc.V.UserProfilesDir())
	note("next: appvault doctor  →  appvault pack --note \"baseline\"")
	note("tip: `cd %s && git init` to version every snapshot", svc.V.Root)
	return nil
}

func cmdList(args []string) error {
	fs := newFlagSet("list", "List profiles and whether they are installed.")
	vaultDir := fs.String("vault", "", "vault directory")
	if _, err := parse(fs, args, "all"); err != nil {
		return err
	}
	svc, err := core.Open(*vaultDir)
	if err != nil {
		return err
	}
	for _, w := range svc.Warnings {
		warnLine("%s", w)
	}
	apps := svc.Status(false)

	fmt.Printf("\n%s %s · %s · %d profiles\n\n",
		bold("AppVault"), Version, dim(svc.V.Root), len(apps))
	fmt.Printf("  %s %s %s %s\n",
		dim(pad("ID", 16)), dim(pad("NAME", 26)), dim(pad("SOURCE", 9)), dim("STATE"))
	detected, missing := 0, 0
	for _, a := range apps {
		state := dim("not found")
		if a.Disabled {
			state = dim("disabled")
		} else if a.Detected {
			state = green("detected")
			if a.Where != "" {
				state += dim("  " + shorten(a.Where, 44))
			}
			detected++
		} else {
			missing++
		}
		fmt.Printf("  %s %s %s %s\n",
			pad(a.ID, 16), pad(shorten(a.Name, 26), 26), pad(dim(a.Origin), 9), state)
	}
	fmt.Printf("\n  %s detected · %s not found\n", green(fmt.Sprint(detected)), dim(fmt.Sprint(missing)))
	note("pack captures every detected profile by default")
	return nil
}

func cmdDoctor(args []string) error {
	fs := newFlagSet("doctor", "Inspect paths, filters and sizes for each profile.")
	vaultDir := fs.String("vault", "", "vault directory")
	var only multiFlag
	fs.Var(&only, "p", "only these profile ids")
	fs.Var(&only, "profile", "alias for -p")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	svc, err := core.Open(*vaultDir)
	if err != nil {
		return err
	}
	for _, w := range svc.Warnings {
		warnLine("%s", w)
	}

	fmt.Printf("\n%s %s · %s\n", bold("AppVault"), Version, dim(svc.V.Root))
	for _, m := range svc.Manifests {
		if len(only) > 0 && !containsFold(only, m.ID) {
			continue
		}
		ok, where := core.Detect(m)
		heading(m.ID + "  " + dim(m.Name))
		if ok {
			infoLine("detected at %s", shorten(where, 66))
		} else {
			warnLine("not detected on this machine")
		}
		for _, f := range m.Sources.Files {
			entries, notes, err := scan.Evaluate(f)
			label := "files"
			if err != nil {
				state := red("missing")
				if f.Optional || os.IsNotExist(err) {
					state = dim("absent")
				}
				fmt.Printf("  %s %s %s\n", dim(pad(label, 6)), pad(shorten(f.From, 44), 44), state)
				for _, n := range notes {
					note("  - %s", n)
				}
				continue
			}
			var total int64
			for _, e := range entries {
				total += e.Size
			}
			filters := ""
			if len(f.Include) > 0 {
				filters += dim(" include=" + strings.Join(f.Include, ","))
			}
			if len(f.Exclude) > 0 {
				filters += dim(" exclude=" + strings.Join(f.Exclude, ","))
			}
			fmt.Printf("  %s %s %s%s\n", dim(pad(label, 6)), pad(shorten(f.From, 44), 44),
				plural(len(entries), "file", "files")+"  "+vault.HumanSize(total), filters)
			for _, n := range notes {
				note("  - %s", n)
			}
		}
		for _, r := range m.Sources.Registry {
			state := green("present")
			if !reg.Exists(r.Key) {
				state = dim("absent")
				if !r.Optional {
					state = red("missing")
				}
			}
			fmt.Printf("  %s %s %s\n", dim(pad("reg", 6)), pad(shorten(r.Key, 44), 44), state)
		}
		for _, c := range m.Sources.Commands {
			fmt.Printf("  %s %s %s\n", dim(pad("cmd", 6)), pad(shorten(c.Name, 20), 20), dim(c.Run))
		}
		if m.RedactionEnabled() {
			note("secret redaction enabled")
		}
	}
	return nil
}

func cmdVerify(args []string) error {
	fs := newFlagSet("verify", "Check stored files against their recorded hashes.")
	vaultDir := fs.String("vault", "", "vault directory")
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
	res, err := svc.Verify(ref)
	if err != nil {
		return err
	}
	if len(res.Failed) > 0 {
		for _, f := range res.Failed {
			failLine("%s", f)
		}
		return fmt.Errorf("%d of %d records failed verification", len(res.Failed), res.Checked)
	}
	okLine("snapshot %s verified · %d records", res.SnapshotID, res.Checked)
	return nil
}

func cmdNew(args []string) error {
	fs := newFlagSet("new", "Scaffold a profile for an application.")
	vaultDir := fs.String("vault", "", "vault directory")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("usage: appvault new <id>   e.g. appvault new obsidian")
	}
	id := strings.ToLower(strings.TrimSpace(pos[0]))
	if !validID(id) {
		return fmt.Errorf("id must be lowercase letters, digits, dot, dash or underscore")
	}
	svc, err := core.Open(*vaultDir)
	if err != nil {
		return err
	}
	cands := candidates(id)
	heading("candidates for " + id)
	if len(cands) == 0 {
		warnLine("nothing found under APPDATA / LOCALAPPDATA / PROGRAMDATA")
		note("write the profile by hand instead")
	} else {
		for _, c := range cands {
			infoLine("%s", templatize(c))
		}
	}

	dest := filepath.Join(svc.V.UserProfilesDir(), id+".yaml")
	if fileExists(dest) {
		return fmt.Errorf("%s already exists", dest)
	}
	if err := os.WriteFile(dest, []byte(scaffold(id, cands)), 0o644); err != nil {
		return err
	}
	okLine("wrote %s", dest)
	note("edit the paths, then `appvault doctor -p %s` and `appvault pack -p %s`", id, id)
	return nil
}

func scaffold(id string, cands []string) string {
	var b strings.Builder
	b.WriteString("# AppVault profile — see https://github.com/JohnWilson108/appvault#profile-reference\n")
	b.WriteString("id: " + id + "\n")
	b.WriteString("name: " + id + "\n")
	b.WriteString("description: \"\"\n")
	if len(cands) > 0 {
		b.WriteString("detect:\n  paths:\n")
		for _, c := range cands {
			b.WriteString("    - '" + templatize(c) + "'\n")
		}
	}
	b.WriteString("sources:\n  files:\n")
	if len(cands) == 0 {
		b.WriteString("    - from: '%APPDATA%\\" + id + "'\n")
		b.WriteString("      include: []\n")
		b.WriteString("      exclude:\n        - 'Cache/**'\n        - '**/*.log'\n")
		b.WriteString("      optional: true\n")
	} else {
		for _, c := range cands {
			b.WriteString("    - from: '" + templatize(c) + "'\n")
			b.WriteString("      include: []\n")
			b.WriteString("      exclude:\n        - 'Cache/**'\n        - '**/*.log'\n")
			b.WriteString("      optional: true\n")
		}
	}
	b.WriteString("restore:\n  strategy: overwrite\n")
	b.WriteString("  # pre:\n  #   - 'taskkill /IM " + id + ".exe /F'\n")
	return b.String()
}
