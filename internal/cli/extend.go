package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/JohnWilson108/appvault/internal/core"
	"github.com/JohnWilson108/appvault/internal/discover"
	"github.com/JohnWilson108/appvault/internal/settings"
	"github.com/JohnWilson108/appvault/internal/vault"
)

// cmdScan reports applications found on this machine together with the
// configuration directories they keep.
func cmdScan(args []string) error {
	fs := newFlagSet("scan", "Find installed applications and suggest profiles.")
	vaultDir := fs.String("vault", "", "vault directory")
	asJSON := fs.Bool("json", false, "print raw JSON")
	addAll := fs.Bool("add-all", false, "write a profile for every new suggestion")
	var add multiFlag
	fs.Var(&add, "add", "write profiles for these suggestion ids")
	minScore := fs.Int("min-score", 0, "hide weak candidates (default 12)")
	if _, err := parse(fs, args, "json", "add-all"); err != nil {
		return err
	}
	svc, err := core.Open(*vaultDir)
	if err != nil {
		return err
	}
	roots := settings.Load().ScanRoots
	res, err := svc.Discover(roots)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	suggestions := res.Suggestions
	if *minScore > 0 {
		suggestions = nil
		for _, s := range res.Suggestions {
			if s.Score >= *minScore {
				suggestions = append(suggestions, s)
			}
		}
	}
	res.Suggestions = suggestions

	fmt.Printf("\n%s 扫描了 %d 个目录 · 找到 %d 个程序 · %d 个可备份的新应用\n",
		bold("AppVault"), res.Scanned, res.Installs, countNew(res))
	var live []string
	for _, m := range res.Sources {
		if m.Count > 0 {
			live = append(live, fmt.Sprintf("%s %d", m.Name, m.Count))
		}
	}
	if len(live) > 0 {
		fmt.Printf("  来源：%s\n", dim(strings.Join(live, " · ")))
	}
	fmt.Printf("\n  %s %s %s %s %s\n", dim(pad("ID", 18)), dim(pad("NAME", 24)),
		dim(pad("SOURCE", 14)), dim(pad("CONFIG", 7)), dim("DETAIL"))
	for _, s := range res.Suggestions {
		state := green("new")
		switch {
		case s.CoveredBy != "":
			state = dim("已有 profile:" + s.CoveredBy)
		case len(s.Configs) == 0:
			state = dim("已安装，没找到配置")
		case s.Score < 25:
			state = yellow("weak")
		}
		where := "—"
		detail := "—"
		if len(s.Configs) > 0 {
			where = shorten(s.Configs[0].Template, 62)
			detail = fmt.Sprintf("%s · %s", plural(s.Files, "file", "files"), vault.HumanSize(s.Size))
		}
		if len(s.Notes) > 0 {
			detail += "  " + dim(s.Notes[0])
		}
		src := strings.Join(s.Sources, "+")
		if src == "" {
			src = "—"
		}
		fmt.Printf("  %s %s %s %s %s\n  %s\n",
			pad(s.ID, 18), pad(shorten(s.Name, 24), 24), pad(shorten(src, 14), 14),
			pad(fmt.Sprint(len(s.Configs)), 7), state, dim("  "+where+"  "+detail))
	}

	targets := map[string]bool{}
	for _, id := range add {
		targets[strings.ToLower(id)] = true
	}
	if *addAll {
		for _, s := range res.Suggestions {
			if s.CoveredBy == "" {
				targets[s.ID] = true
			}
		}
	}
	if len(targets) == 0 {
		note("appvault scan --add-all   写入全部建议   |   appvault scan --add obsidian,typora")
		return nil
	}
	added := 0
	for _, s := range res.Suggestions {
		if !targets[s.ID] || s.CoveredBy != "" {
			continue
		}
		if _, err := svc.AddProfile(core.AddProfileOptions{YAML: s.ProfileYAML()}); err != nil {
			warnLine("%s: %v", s.ID, err)
			continue
		}
		okLine("added profile %s", s.ID)
		added++
	}
	note("next: appvault pack --note \"第一次扫描\"")
	_ = added
	return nil
}

func countNew(res *discover.Result) int {
	n := 0
	for _, s := range res.Suggestions {
		if s.CoveredBy == "" {
			n++
		}
	}
	return n
}

// cmdAdd registers a profile for a directory or file the user points at.
func cmdAdd(args []string) error {
	fs := newFlagSet("add", "Add a profile for a folder or file you picked yourself.")
	vaultDir := fs.String("vault", "", "vault directory")
	from := fs.String("from", "", "folder or file that holds the configuration")
	to := fs.String("to", "", "where it should be restored (default: same as --from)")
	name := fs.String("name", "", "display name")
	force := fs.Bool("force", false, "overwrite an existing user profile")
	pos, err := parse(fs, args, "force")
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("usage: appvault add <id> --from <path> [--to <path>]")
	}
	if *from == "" {
		return fmt.Errorf("--from is required")
	}
	svc, err := core.Open(*vaultDir)
	if err != nil {
		return err
	}
	m, err := svc.AddProfile(core.AddProfileOptions{
		ID: strings.ToLower(pos[0]), Name: *name, From: *from, To: *to, Force: *force,
	})
	if err != nil {
		return err
	}
	okLine("profile %s written to %s", m.ID, filepath.Join(svc.V.UserProfilesDir(), m.ID+".yaml"))
	for _, f := range m.Sources.Files {
		if f.To != "" {
			note("captures %s → restores to %s", f.From, f.To)
		} else {
			note("captures %s", f.From)
		}
	}
	note("next: appvault pack -p %s", m.ID)
	return nil
}

// cmdExport writes a snapshot into a zip or a plain folder.
func cmdExport(args []string) error {
	fs := newFlagSet("export", "Export a snapshot to a zip or folder.")
	vaultDir := fs.String("vault", "", "vault directory")
	out := fs.String("out", "", "destination folder or .zip file")
	folder := fs.Bool("folder", false, "copy as a plain folder instead of a zip")
	pos, err := parse(fs, args, "folder")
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
	target := *out
	if target == "" {
		target = settings.Load().ExportDir
	}
	if target == "" {
		if home, err := os.UserHomeDir(); err == nil {
			target = filepath.Join(home, "Desktop")
		}
	}
	var path string
	if *folder {
		path, err = svc.ExportDir(ref, target)
	} else {
		path, err = svc.ExportZip(ref, target)
	}
	if err != nil {
		return err
	}
	okLine("exported to %s", path)
	infoLine("copy it to another machine, then `appvault import %s`", path)
	return nil
}

// cmdCat prints one stored file exactly as captured.
func cmdCat(args []string) error {
	fs := newFlagSet("cat", "Print a file stored in a snapshot.")
	vaultDir := fs.String("vault", "", "vault directory")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		return fmt.Errorf("usage: appvault cat <snapshot> <app>/<path>")
	}
	svc, err := core.Open(*vaultDir)
	if err != nil {
		return err
	}
	app, rel := splitRef(pos[1])
	v, err := svc.ReadFile(pos[0], app, rel)
	if err != nil {
		return err
	}
	if v.Binary {
		return fmt.Errorf("%s/%s 是二进制文件（%s）", app, rel, vault.HumanSize(v.Size))
	}
	fmt.Print(v.Content)
	if !strings.HasSuffix(v.Content, "\n") {
		fmt.Println()
	}
	return nil
}

func splitRef(ref string) (string, string) {
	ref = filepath.ToSlash(ref)
	if i := strings.Index(ref, "/"); i > 0 {
		return ref[:i], ref[i+1:]
	}
	return ref, ""
}

// cmdConfig reads and writes the per-user settings file.
func cmdConfig(args []string) error {
	fs := newFlagSet("config", "Show or change saved preferences.")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	cur := settings.Load()
	if len(pos) == 0 {
		path, _ := settings.Path()
		fmt.Printf("\n%s\n\n", bold(path))
		fmt.Printf("  vault      %s\n", orDash(cur.VaultDir))
		fmt.Printf("  export dir %s\n", orDash(cur.ExportDir))
		fmt.Printf("  scan roots %s\n", orDash(strings.Join(cur.ScanRoots, ", ")))
		fmt.Printf("  redact     %v\n", cur.AutoRedact)
		fmt.Printf("  language   %s\n", orDefault(cur.Lang, "auto"))
		fmt.Printf("  appearance %s\n", orDefault(cur.Theme, "auto"))
		fmt.Printf("  accent     %s\n", orDefault(cur.Accent, "violet"))
		return nil
	}
	switch pos[0] {
	case "set":
		if len(pos) < 3 {
			return fmt.Errorf("usage: appvault config set vault|export|scan-root|lang|theme|accent <value>")
		}
		value := strings.Join(pos[2:], " ")
		switch pos[1] {
		case "vault":
			p := settings.ExpandUser(value)
			if _, err := vault.Init(p); err != nil {
				return err
			}
			cur.VaultDir = p
			okLine("default vault is now %s", p)
		case "export", "export-dir", "out":
			cur.ExportDir = settings.ExpandUser(value)
			okLine("export dir is now %s", cur.ExportDir)
		case "scan-root", "scan":
			cur.ScanRoots = append(cur.ScanRoots, settings.ExpandUser(value))
			okLine("added scan root %s", cur.ScanRoots[len(cur.ScanRoots)-1])
		case "lang", "language":
			v, err := oneOf(value, "auto", "zh", "en")
			if err != nil {
				return err
			}
			cur.Lang = v
			okLine("interface language is now %s", v)
		case "theme", "appearance":
			v, err := oneOf(value, "auto", "light", "dark")
			if err != nil {
				return err
			}
			cur.Theme = v
			okLine("appearance is now %s", v)
		case "accent", "color", "colour":
			v, err := oneOf(value, "violet", "blue", "teal", "green", "rose", "amber", "graphite")
			if err != nil {
				return err
			}
			cur.Accent = v
			okLine("accent is now %s", v)
		default:
			return fmt.Errorf("unknown key %q (vault | export | scan-root | lang | theme | accent)", pos[1])
		}
		return settings.Save(cur)
	case "reset":
		cur = settings.Default()
		if err := settings.Save(cur); err != nil {
			return err
		}
		okLine("settings reset")
		return nil
	default:
		return fmt.Errorf("usage: appvault config [set <key> <value> | reset]")
	}
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return dim("(default)")
	}
	return s
}

func orDefault(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

// oneOf 把用户输入收到固定取值上，避免写进 settings.json 的值前端认不出来。
func oneOf(value string, allowed ...string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(value))
	for _, a := range allowed {
		if v == a {
			return v, nil
		}
	}
	return "", fmt.Errorf("%q is not one of %s", value, strings.Join(allowed, " | "))
}
