package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/appvault/appvault/internal/library"
	"github.com/appvault/appvault/internal/reg"
	"github.com/appvault/appvault/internal/scan"
	"github.com/appvault/appvault/internal/vault"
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
	v, err := vault.Init(root)
	if err != nil {
		return err
	}
	if existed {
		okLine("vault already initialized at %s", v.Root)
		return nil
	}
	okLine("created vault at %s", v.Root)
	note("user profiles: %s", v.UserProfilesDir())
	note("next: appvault doctor  →  appvault pack --note \"baseline\"")
	note("tip: `cd %s && git init` to version every snapshot", v.Root)
	return nil
}

func cmdList(args []string) error {
	fs := newFlagSet("list", "List profiles and whether they are installed.")
	vaultDir := fs.String("vault", "", "vault directory")
	if _, err := parse(fs, args, "all"); err != nil {
		return err
	}
	v, err := vault.Discover(*vaultDir)
	if err != nil {
		return err
	}
	manifests, warnings := library.Load(v)
	for _, w := range warnings {
		warnLine("%s", w)
	}

	fmt.Printf("\n%s %s · %s · %d profiles\n\n",
		bold("AppVault"), Version, dim(v.Root), len(manifests))
	fmt.Printf("  %s %s %s %s\n",
		dim(pad("ID", 16)), dim(pad("NAME", 26)), dim(pad("SOURCE", 9)), dim("STATE"))
	detected, missing := 0, 0
	for _, m := range manifests {
		state := dim("not found")
		if m.Disabled {
			state = dim("disabled")
		} else if ok, where := detect(m); ok {
			state = green("detected")
			if where != "" {
				state += dim("  " + shorten(where, 44))
			}
			detected++
		} else {
			missing++
		}
		origin := m.Origin
		if origin != "builtin" {
			origin = "user"
		}
		fmt.Printf("  %s %s %s %s\n",
			pad(m.ID, 16), pad(shorten(m.Name, 26), 26), pad(dim(origin), 9), state)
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
	v, err := vault.Discover(*vaultDir)
	if err != nil {
		return err
	}
	manifests, warnings := library.Load(v)
	for _, w := range warnings {
		warnLine("%s", w)
	}

	fmt.Printf("\n%s %s · %s\n", bold("AppVault"), Version, dim(v.Root))
	for _, m := range manifests {
		if len(only) > 0 && !containsFold(only, m.ID) {
			continue
		}
		ok, where := detect(m)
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
	dir := v.Path(vault.SnapshotsDir, id)
	bad, total := 0, 0
	for _, app := range snap.Apps {
		for _, rec := range app.Files {
			total++
			full := filepath.Join(dir, filepath.FromSlash(rec.Path))
			raw, err := os.ReadFile(full)
			if err != nil {
				failLine("%s/%s unreadable: %v", app.ID, rec.Rel, err)
				bad++
				continue
			}
			sum := sha256.Sum256(raw)
			if got := hex.EncodeToString(sum[:]); got != rec.SHA256 {
				failLine("%s/%s hash mismatch", app.ID, rec.Rel)
				bad++
			}
		}
		for _, rec := range app.Registry {
			total++
			full := filepath.Join(dir, filepath.FromSlash(rec.Path))
			raw, err := os.ReadFile(full)
			if err != nil {
				failLine("%s %s unreadable: %v", app.ID, rec.Key, err)
				bad++
				continue
			}
			sum := sha256.Sum256(raw)
			if got := hex.EncodeToString(sum[:]); got != rec.SHA256 {
				failLine("%s %s hash mismatch", app.ID, rec.Key)
				bad++
			}
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d of %d records failed verification", bad, total)
	}
	okLine("snapshot %s verified · %d records", id, total)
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
	v, err := vault.Discover(*vaultDir)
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

	dest := filepath.Join(v.UserProfilesDir(), id+".yaml")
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
	b.WriteString("# AppVault profile — see https://github.com/appvault/appvault#profile-reference\n")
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

// candidates looks for directories whose name contains the profile id.
func candidates(id string) []string {
	roots := []string{
		os.Getenv("APPDATA"),
		os.Getenv("LOCALAPPDATA"),
		os.Getenv("PROGRAMDATA"),
		os.Getenv("USERPROFILE"),
	}
	needle := strings.ToLower(id)
	seen := map[string]bool{}
	var out []string
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || !strings.Contains(strings.ToLower(e.Name()), needle) {
				continue
			}
			full := filepath.Join(root, e.Name())
			key := strings.ToLower(full)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, full)
		}
	}
	sort.Strings(out)
	return out
}

func validID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

func shorten(s string, n int) string {
	if displayWidth(s) <= n {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 && displayWidth(string(runes))+1 > n {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}
