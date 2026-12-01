// Package sources answers "what is installed on this machine, and who put it
// there". Bulk uninstallers and package-manager front ends (BCUninstaller,
// UniGetUI) show that list with one filter per source; AppVault needs it for a
// different reason: a program installed by scoop, winget, npm or pip keeps its
// settings somewhere very different from an MSI package, so knowing the source
// tells the scan where to look next.
//
// Detection prefers evidence on disk — a directory, a manifest, a package
// metadata file — over spawning a package manager. Commands are slow, need a
// PATH the user may not have in a GUI process, and fail silently when the
// manager is half-installed. Only winget is queried, because its list lives in
// SQLite databases with no stable on-disk shape.
package sources

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Manager is one place programs can come from.
type Manager struct {
	ID        string `json:"id"`   // registry, store, winget, scoop, choco, npm, pip, cargo, dotnet
	Name      string `json:"name"` // 显示名
	Kind      string `json:"kind"` // system | package
	Available bool   `json:"available"`
	Note      string `json:"note,omitempty"` // why it is unavailable, or where it looked
	Count     int    `json:"count"`
}

// App is one installed program as some manager reports it.
type App struct {
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	ID        string `json:"id,omitempty"` // package id or registry key
	Manager   string `json:"manager"`      // matches Manager.ID
	Publisher string `json:"publisher,omitempty"`
	Location  string `json:"location,omitempty"` // install dir, when known
	System    bool   `json:"system,omitempty"`   // system component / runtime
	// DataDir is where the program keeps per-user state when that is not
	// simply %APPDATA%\Name — MSIX packages use
	// %LOCALAPPDATA%\Packages\<family>. The scan reads it to find settings
	// that no directory name would suggest.
	DataDir string `json:"data_dir,omitempty"`
}

// Snapshot is one pass over every source.
type Snapshot struct {
	At       time.Time `json:"at"`
	Managers []Manager `json:"managers"`
	Apps     []App     `json:"apps"`
}

// Roots are the directories the detectors look at. Exposed so tests can point
// them at a temporary tree instead of the real machine.
type Roots struct {
	AppData      string
	LocalAppData string
	UserProfile  string
	ProgramData  string
	ProgramFiles string
}

// DefaultRoots reads the current environment.
func DefaultRoots() Roots {
	return Roots{
		AppData:      os.Getenv("APPDATA"),
		LocalAppData: os.Getenv("LOCALAPPDATA"),
		UserProfile:  os.Getenv("USERPROFILE"),
		ProgramData:  os.Getenv("ProgramData"),
		ProgramFiles: os.Getenv("ProgramFiles"),
	}
}

// Options tunes a collection pass.
type Options struct {
	Roots Roots
	// Timeout bounds every external command. Zero means 20s.
	Timeout time.Duration
	// NoCommands skips winget; used by tests and by `--no-sources`.
	NoCommands bool
}

// Count returns how many apps one manager contributed.
func (s *Snapshot) Count(id string) int {
	n := 0
	for _, a := range s.Apps {
		if a.Manager == id {
			n++
		}
	}
	return n
}

// Manager returns the manager with the given id.
func (s *Snapshot) Manager(id string) (Manager, bool) {
	for _, m := range s.Managers {
		if m.ID == id {
			return m, true
		}
	}
	return Manager{}, false
}

// StorePackages returns just the MSIX packages, with their data directories.
// The directory scan needs them before it starts walking folders — that is
// where a packaged application keeps its settings — while the full Collect
// pass, which may call winget, can finish at its own pace in parallel.
func StorePackages() []App {
	apps, _, ok := storeApps(DefaultRoots())
	if !ok {
		return nil
	}
	return apps
}

// Collect queries every source. It never returns an error: a source that cannot
// be read reports itself unavailable with a note, because a scan that fails on
// one missing package manager is useless on a machine that has none of them.
func Collect(opts Options) *Snapshot {
	roots := opts.Roots
	if roots.AppData == "" && roots.LocalAppData == "" && roots.UserProfile == "" {
		roots = DefaultRoots()
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}

	type outcome = discovery

	// registry is the only source that is always "on": every Windows machine
	// has it, and the classic Programs and Features list comes from there.
	detectors := []struct {
		id, name, kind string
		run            func() outcome
	}{
		{"registry", "注册表", "system", func() outcome {
			apps, note, found := registryApps()
			return outcome{apps, note, found}
		}},
		{"store", "应用商店", "package", func() outcome {
			apps, note, found := storeApps(roots)
			return outcome{apps, note, found}
		}},
		{"winget", "winget", "package", func() outcome {
			if opts.NoCommands {
				return outcome{note: "已跳过命令探测", found: false}
			}
			apps, note, found := wingetApps(timeout)
			return outcome{apps, note, found}
		}},
		{"scoop", "Scoop", "package", func() outcome { return scoopApps(roots) }},
		{"choco", "Chocolatey", "package", func() outcome { return chocoApps(roots) }},
		{"npm", "npm", "package", func() outcome { return npmApps(roots) }},
		{"pip", "pip", "package", func() outcome { return pipApps(roots) }},
		{"cargo", "Cargo", "package", func() outcome { return cargoApps(roots) }},
		{"dotnet", ".NET Tool", "package", func() outcome { return dotnetApps(roots) }},
	}

	snap := &Snapshot{At: time.Now()}
	seen := map[string]int{} // manager\x00name -> index in snap.Apps
	for _, d := range detectors {
		o := d.run()
		apps, note, found := o.apps, o.note, o.found

		m := Manager{ID: d.id, Name: d.name, Kind: d.kind, Available: found, Note: note}
		for _, a := range apps {
			if strings.TrimSpace(a.Name) == "" {
				continue
			}
			a.Manager = d.id
			key := d.id + "\x00" + strings.ToLower(a.Name)
			if i, ok := seen[key]; ok {
				// Prefer the entry that knows a version.
				if snap.Apps[i].Version == "" && a.Version != "" {
					snap.Apps[i] = a
				}
				continue
			}
			seen[key] = len(snap.Apps)
			snap.Apps = append(snap.Apps, a)
			m.Count++
		}
		snap.Managers = append(snap.Managers, m)
	}

	sort.SliceStable(snap.Apps, func(i, j int) bool {
		a, b := snap.Apps[i], snap.Apps[j]
		if a.Manager != b.Manager {
			return a.Manager < b.Manager
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return snap
}

// ── name matching ────────────────────────────────────────────────────────

// Key normalises an application name so that "Microsoft VS Code", "VSCode" and
// "microsoft-visual-studio-code" collapse onto something comparable. Package
// managers, the Start Menu and the registry rarely agree on spelling, and the
// scan uses this to attach a source to the config directory it already found.
func Key(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 0x4e00 && r <= 0x9fff: // 中文名保留
			b.WriteRune(r)
		}
	}
	k := b.String()
	// Longest suffixes first: "everythingx64" must lose "x64", not "64".
	for _, suffix := range []string{"forwindows", "portable", "desktop", "win64", "x64", "64bit", "x86", "64", "32", "app"} {
		if len(k) > len(suffix)+2 && strings.HasSuffix(k, suffix) {
			k = strings.TrimSuffix(k, suffix)
			break
		}
	}
	// Vendors prefix their own programs far more often than they name them
	// differently: "Microsoft Visual Studio Code" is the same thing as
	// "Visual Studio Code" once the prefix is gone.
	for _, prefix := range []string{"microsoft", "google", "mozilla", "tencent", "adobe", "oracle"} {
		if strings.HasPrefix(k, prefix) && len(k) > len(prefix)+2 {
			k = strings.TrimPrefix(k, prefix)
			break
		}
	}
	if alias, ok := aliases[k]; ok {
		return alias
	}
	return k
}

// aliases map the spellings that differ between a vendor, a package id and a
// Start Menu shortcut. Kept deliberately short: a wrong merge hides a real
// application, a missing one only costs a second row.
var aliases = map[string]string{
	"visualstudiocode":         "vscode",
	"microsoftvscode":          "vscode",
	"code":                     "vscode",
	"microsoftedge":            "edge",
	"googlechrome":             "chrome",
	"nodejs":                   "node",
	"wechat":                   "weixin",
	"腾讯wechat":                 "weixin",
	"visualstudiocommunity":    "visualstudio",
	"visualstudioprofessional": "visualstudio",
}

// Match returns the index of the app that best corresponds to name, or -1.
// Exact keys win; otherwise a containment match is accepted when the shorter
// side is at least four characters, which catches "Code" vs "Visual Studio Code"
// without pairing "Go" with "Google".
func Match(apps []App, name string) int {
	k := Key(name)
	if k == "" {
		return -1
	}
	for i, a := range apps {
		if Key(a.Name) == k {
			return i
		}
	}
	best, bestLen := -1, 0
	for i, a := range apps {
		ak := Key(a.Name)
		if ak == "" {
			continue
		}
		short, long := k, ak
		if len(short) > len(long) {
			short, long = long, short
		}
		if len(short) >= 4 && strings.Contains(long, short) && len(short) > bestLen {
			best, bestLen = i, len(short)
		}
	}
	return best
}

// Exists reports whether path is a directory.
func Exists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func joinIf(base string, parts ...string) string {
	if base == "" {
		return ""
	}
	return filepath.Join(append([]string{base}, parts...)...)
}
