package sources

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// discovery is what one detector returns: nothing is an error, everything is a
// note. A machine without Chocolatey is normal, not a failure.
type discovery struct {
	apps  []App
	note  string
	found bool
}

func missing(where string) discovery {
	return discovery{note: "没有找到 " + where}
}

// ── Scoop ────────────────────────────────────────────────────────────────

// scoopApps lists %USERPROFILE%\scoop\apps\<name>\current. Scoop keeps the
// version in the manifest next to the current shim, so no command is needed.
func scoopApps(r Roots) discovery {
	dir := joinIf(r.UserProfile, "scoop", "apps")
	if !Exists(dir) {
		return missing(shortPath(dir))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return discovery{note: "读取失败：" + err.Error()}
	}
	var out []App
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		app := App{Name: e.Name(), Location: filepath.Join(dir, e.Name(), "current")}
		app.Version = scoopVersion(filepath.Join(dir, e.Name()))
		out = append(out, app)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return discovery{apps: out, note: shortPath(dir), found: true}
}

func scoopVersion(appDir string) string {
	raw, err := os.ReadFile(filepath.Join(appDir, "current", "manifest.json"))
	if err == nil {
		var m struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(raw, &m) == nil && m.Version != "" {
			return m.Version
		}
	}
	// Fall back to the newest versioned directory; scoop keeps old versions for
	// rollback, so the newest name is the one in use.
	entries, err := os.ReadDir(appDir)
	if err != nil {
		return ""
	}
	var versions []string
	for _, e := range entries {
		if e.IsDir() && e.Name() != "current" && !strings.HasPrefix(e.Name(), ".") {
			versions = append(versions, e.Name())
		}
	}
	sort.Strings(versions)
	if len(versions) == 0 {
		return ""
	}
	return versions[len(versions)-1]
}

// ── Chocolatey ───────────────────────────────────────────────────────────

// chocoApps reads the .nuspec metadata under %ProgramData%\chocolatey\lib. The
// package list command needs an elevated shell in some setups, the files do not.
func chocoApps(r Roots) discovery {
	dir := joinIf(r.ProgramData, "chocolatey", "lib")
	if !Exists(dir) {
		return missing(shortPath(dir))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return discovery{note: "读取失败：" + err.Error()}
	}
	var out []App
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		pkgDir := filepath.Join(dir, e.Name())
		app := App{Name: e.Name(), Location: pkgDir}
		if n := readNuspec(pkgDir); n != nil {
			if n.Metadata.Title != "" {
				app.Name = n.Metadata.Title
			} else if n.Metadata.ID != "" {
				app.Name = n.Metadata.ID
			}
			app.Version = n.Metadata.Version
			app.Publisher = firstAuthor(n.Metadata.Authors)
			app.ID = n.Metadata.ID
		}
		out = append(out, app)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return discovery{apps: out, note: shortPath(dir), found: true}
}

type nuspecFile struct {
	Metadata struct {
		ID      string `xml:"id"`
		Version string `xml:"version"`
		Title   string `xml:"title"`
		Authors string `xml:"authors"`
	} `xml:"metadata"`
}

func readNuspec(dir string) *nuspecFile {
	matches, _ := filepath.Glob(filepath.Join(dir, "*.nuspec"))
	if len(matches) == 0 {
		return nil
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		return nil
	}
	var n nuspecFile
	if xml.Unmarshal(raw, &n) != nil {
		return nil
	}
	return &n
}

func firstAuthor(s string) string {
	if i := strings.IndexAny(s, ",;"); i > 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

// ── npm ──────────────────────────────────────────────────────────────────

// npmApps lists globally installed packages. The default prefix is
// %APPDATA%\npm, the system Node installer uses Program Files\nodejs.
func npmApps(r Roots) discovery {
	roots := []string{
		joinIf(r.AppData, "npm", "node_modules"),
		joinIf(r.ProgramFiles, "nodejs", "node_modules"),
		joinIf(r.LocalAppData, "npm", "node_modules"),
	}
	var out []App
	found := false
	for _, dir := range roots {
		if !Exists(dir) {
			continue
		}
		found = true
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() || strings.HasPrefix(name, ".") {
				continue
			}
			if strings.HasPrefix(name, "@") { // scoped packages
				inner, err := os.ReadDir(filepath.Join(dir, name))
				if err != nil {
					continue
				}
				for _, s := range inner {
					if s.IsDir() {
						out = append(out, npmPackage(filepath.Join(dir, name, s.Name()), name+"/"+s.Name()))
					}
				}
				continue
			}
			out = append(out, npmPackage(filepath.Join(dir, name), name))
		}
	}
	if !found {
		return missing(shortPath(roots[0]))
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return discovery{apps: out, note: shortPath(roots[0]), found: true}
}

func npmPackage(dir, fallback string) App {
	app := App{Name: fallback, Location: dir}
	raw, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return app
	}
	var p struct {
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
	}
	if json.Unmarshal(raw, &p) == nil {
		if p.Name != "" {
			app.Name = p.Name
		}
		app.Version = p.Version
		app.ID = p.Name
		if npmSystem[app.Name] {
			app.System = true
		}
	}
	return app
}

// npmSystem is npm's own toolchain, present on every machine that has npm.
var npmSystem = map[string]bool{"npm": true, "corepack": true}

// ── pip ──────────────────────────────────────────────────────────────────

// pipApps walks site-packages for *.dist-info directories, which carry the name
// and version in the folder name. Works for CPython and the common conda
// layouts without running pip (which may be a different interpreter than the
// one on PATH).
func pipApps(r Roots) discovery {
	patterns := []string{
		joinIf(r.LocalAppData, "Programs", "Python", "*", "Lib", "site-packages"),
		joinIf(r.AppData, "Python", "*", "site-packages"),
		joinIf(r.LocalAppData, "Programs", "Python", "*", "Lib", "site-packages"),
		joinIf(r.UserProfile, "miniconda3", "Lib", "site-packages"),
		joinIf(r.UserProfile, "anaconda3", "Lib", "site-packages"),
		joinIf(r.LocalAppData, "miniconda3", "Lib", "site-packages"),
	}
	var dirs []string
	for _, p := range patterns {
		m, _ := filepath.Glob(p)
		for _, d := range m {
			if Exists(d) {
				dirs = appendUnique(dirs, d)
			}
		}
	}
	if len(dirs) == 0 {
		return missing("site-packages")
	}
	seen := map[string]bool{}
	var out []App
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".dist-info") {
				continue
			}
			name, version := splitDistInfo(e.Name())
			if name == "" || seen[strings.ToLower(name)] {
				continue
			}
			seen[strings.ToLower(name)] = true
			out = append(out, App{Name: name, Version: version, ID: name, Location: dir, System: pipSystem[name]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return discovery{apps: out, note: shortPath(dirs[0]), found: true}
}

// pipSystem marks the packages every interpreter ships with. They are noise in
// a backup list; the UI filters them out by default, like an uninstaller hides
// system components.
var pipSystem = map[string]bool{
	"pip": true, "setuptools": true, "wheel": true, "pkg-resources": true,
	"distribute": true, "easy-install": true,
}

// splitDistInfo turns "requests-2.31.0.dist-info" into ("requests", "2.31.0").
func splitDistInfo(dirName string) (string, string) {
	base := strings.TrimSuffix(dirName, filepath.Ext(dirName)) // drop .dist-info
	// A version starts with a digit; names may contain dashes and dots.
	for i := len(base) - 1; i > 0; i-- {
		if base[i] == '-' && i+1 < len(base) && base[i+1] >= '0' && base[i+1] <= '9' {
			return base[:i], base[i+1:]
		}
	}
	return base, ""
}

// ── Cargo ────────────────────────────────────────────────────────────────

var crateLine = regexp.MustCompile(`^\s*"([A-Za-z0-9_.\-]+)\s+([^\s(]+)\s+\(`)

// cargoApps reads %USERPROFILE%\.cargo\.crates.toml, the registry cargo keeps
// next to the binaries it installed.
func cargoApps(r Roots) discovery {
	path := joinIf(r.UserProfile, ".cargo", ".crates.toml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return missing(shortPath(path))
	}
	var out []App
	for _, line := range strings.Split(string(raw), "\n") {
		m := crateLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		out = append(out, App{Name: m[1], Version: m[2], ID: m[1], Location: joinIf(r.UserProfile, ".cargo", "bin")})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return discovery{apps: out, note: shortPath(path), found: true}
}

// ── .NET tools ───────────────────────────────────────────────────────────

// dotnetApps reads the global tool store: ~/.dotnet/tools/.store/<id>/<ver>.
func dotnetApps(r Roots) discovery {
	dir := joinIf(r.UserProfile, ".dotnet", "tools", ".store")
	if !Exists(dir) {
		return missing(shortPath(dir))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return discovery{note: "读取失败：" + err.Error()}
	}
	var out []App
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		app := App{Name: e.Name(), ID: e.Name(), Location: filepath.Join(dir, e.Name())}
		if versions, err := os.ReadDir(filepath.Join(dir, e.Name())); err == nil {
			var names []string
			for _, v := range versions {
				if v.IsDir() {
					names = append(names, v.Name())
				}
			}
			sort.Strings(names)
			if len(names) > 0 {
				app.Version = names[len(names)-1]
			}
		}
		out = append(out, app)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return discovery{apps: out, note: shortPath(dir), found: true}
}

// ── helpers ──────────────────────────────────────────────────────────────

// shortPath trims the noisy part of a path for display in a tooltip.
func shortPath(p string) string {
	if p == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		os.Getenv("APPDATA"), "%APPDATA%",
		os.Getenv("LOCALAPPDATA"), "%LOCALAPPDATA%",
		os.Getenv("USERPROFILE"), "%USERPROFILE%",
		os.Getenv("ProgramData"), "%ProgramData%",
		os.Getenv("ProgramFiles"), "%PROGRAMFILES%",
	)
	return replacer.Replace(p)
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return list
		}
	}
	return append(list, v)
}
