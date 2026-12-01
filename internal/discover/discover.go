// Package discover looks at what is actually installed on this machine and
// suggests backup profiles for it. It never writes anything: it reports
// candidates, and the caller decides which ones to turn into profiles.
//
// The signal that matters most is not the program list but the configuration
// directories themselves. An application can be installed anywhere, but its
// settings almost always land in %APPDATA%, %LOCALAPPDATA% or next to the
// executable, so that is where the scan starts. MSIX packages are the
// exception: they own %LOCALAPPDATA%\Packages\<family>, a folder named after
// the publisher id, so the scan is told which folder belongs to which program
// instead of guessing.
package discover

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/JohnWilson108/appvault/internal/sources"
)

// Options tunes a scan.
type Options struct {
	// ExtraRoots are additional directories to inspect (the user can add
	// their own under Settings, e.g. D:\PortableApps).
	ExtraRoots []string
	// Covered maps an absolute directory to the id of a profile that already
	// collects it, so the scan does not suggest what is already handled.
	Covered map[string]string
	// MinScore filters weak candidates. Zero uses DefaultMinScore.
	MinScore int
	// Packages are installed MSIX packages. They need a hint: their settings
	// live in %LOCALAPPDATA%\Packages\<family>, a folder whose name says
	// nothing about the application, so the scan is told which folder belongs
	// to which program instead of guessing from directory names.
	Packages []sources.App
}

// DefaultMinScore keeps obviously useless directories out of the list.
const DefaultMinScore = 16

// Candidate is one configuration directory found on disk.
type Candidate struct {
	Path        string   `json:"path"`     // absolute path
	Template    string   `json:"template"` // %APPDATA%\Foo form
	Root        string   `json:"root"`     // %APPDATA% / %LOCALAPPDATA% / install dir
	Name        string   `json:"name"`
	Files       int      `json:"files"`
	Size        int64    `json:"size"`
	ConfigFiles int      `json:"config_files"`
	Shallow     int      `json:"shallow"` // config files within two levels of the root
	Exts        []string `json:"exts,omitempty"`
	Truncated   bool     `json:"truncated,omitempty"`
}

// Suggestion is a group of candidates that belong to one application.
type Suggestion struct {
	Key         string      `json:"key"`
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Publisher   string      `json:"publisher,omitempty"`
	Configs     []Candidate `json:"configs"`
	InstallDirs []string    `json:"install_dirs,omitempty"`
	Exes        []string    `json:"exes,omitempty"`
	Files       int         `json:"files"`
	Size        int64       `json:"size"`
	ConfigFiles int         `json:"config_files"`
	Score       int         `json:"score"`
	Portable    bool        `json:"portable,omitempty"`
	CoveredBy   string      `json:"covered_by,omitempty"`
	YAML        string      `json:"yaml,omitempty"` // ready-to-save profile text
	Notes       []string    `json:"notes,omitempty"`

	// Filled from the source scan: which package managers or the registry
	// report this program, and at what version. An entry with no configs but
	// with sources is "installed, but nothing found to back up".
	Sources   []string `json:"sources,omitempty"`
	Version   string   `json:"version,omitempty"`
	PackageID string   `json:"package_id,omitempty"`
	Installed bool     `json:"installed,omitempty"`
	System    bool     `json:"system,omitempty"` // 包管理器自带的工具，不是用户装的
}

// Result is the full outcome of a scan.
type Result struct {
	Suggestions []Suggestion `json:"suggestions"`
	Scanned     int          `json:"scanned"`  // directories inspected
	Installs    int          `json:"installs"` // programs found
	Roots       []string     `json:"roots"`    // where the scan looked
	Skipped     int          `json:"skipped"`  // candidates dropped as noise

	// Sources is the per-manager summary (registry, winget, scoop, npm, ...),
	// the same breakdown a package-manager front end shows as filters.
	Sources []sources.Manager `json:"sources"`
	// Backups counts entries that have something to collect.
	Backups int `json:"backups"`
}

// noiseDirs are system or cache directories that never hold user settings.
var noiseDirs = map[string]bool{
	"microsoft": true, "packages": true, "temp": true, "programs": true,
	"d3dscache": true, "placeholdertilelogofolder": true,
	"connecteddevicesplatform": true, "comms": true, "elevateddiagnostics": true,
	"grouppolicy": true, "iconcache": true, "virtualstore": true, "adobe": true,
	"crashdumps": true, "nvidia": true, "intel": true, "amd": true,
	"microsoftedge": true, "microsoft teams": true, "windowsapps": true,
	"application data": true, "history": true, "templates": true,
	"desktop": true, "documents": true, "downloads": true, "pictures": true,
	"music": true, "videos": true, "favorites": true, "links": true,
	"saved games": true, "searches": true, "contacts": true, "3d objects": true,
	"onedrive": true, "ntuser.dat": true, "sendto": true, "start menu": true,
	"cookies": true, "recent": true, "netcache": true,
}

// configExts are the extensions that count as "a settings file". A directory
// with none of these is almost always cache, logs or media.
var configExts = map[string]bool{
	".json": true, ".jsonc": true, ".json5": true, ".xml": true, ".yaml": true,
	".yml": true, ".ini": true, ".cfg": true, ".conf": true, ".config": true,
	".toml": true, ".properties": true, ".reg": true, ".txt": true, ".db": true,
	".sqlite": true, ".vscdb": true, ".plist": true, ".settings": true,
	".prefs": true, ".dat": true, ".sublime-settings": true, ".code-workspace": true,
}

// installRoots lists where packaged programs live.
func installRoots() []string {
	var out []string
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
		if v := os.Getenv(env); v != "" {
			out = appendUnique(out, v)
		}
	}
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		out = appendUnique(out, filepath.Join(v, "Programs"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		out = appendUnique(out, filepath.Join(home, "scoop", "apps"))
	}
	return out
}

// configRoots lists where per-user settings live.
func configRoots() []string {
	var out []string
	for _, env := range []string{"APPDATA", "LOCALAPPDATA"} {
		if v := os.Getenv(env); v != "" {
			out = appendUnique(out, v)
		}
	}
	return out
}

// Scan inspects the machine and returns scored suggestions, best first.
func Scan(opts Options) (*Result, error) {
	minScore := opts.MinScore
	if minScore <= 0 {
		minScore = DefaultMinScore
	}
	res := &Result{Roots: append(configRoots(), installRoots()...)}

	// 1. Programs: a name, an install directory, maybe an executable.
	packages := make([]sources.App, 0, len(opts.Packages))
	for _, p := range opts.Packages {
		if p.DataDir != "" {
			packages = append(packages, p)
		}
	}
	installs := mergePackages(scanInstalls(), packages)
	res.Installs = len(installs)

	cands := append(scanConfigDirs(), storeCandidates(packages)...)
	res.Scanned = len(cands)

	// 2. Attach each config directory to the best matching program, or stand
	//    alone when nothing matches.
	var groups []*Suggestion
	byKey := map[string]*Suggestion{}
	for _, c := range cands {
		match := bestMatch(c, installs)
		var key string
		if match != nil {
			key = match.Key
		} else {
			key = "dir:" + normKey(c.Name)
			if key == "dir:" {
				continue
			}
		}
		g, ok := byKey[key]
		if !ok {
			g = &Suggestion{Key: key, Name: displayName(c.Name)}
			if match != nil {
				g.Name = match.Name
				g.Publisher = match.Publisher
				g.InstallDirs = match.Dirs
				g.Exes = match.Exes
			}
			if g.Name == "" {
				g.Name = c.Name
			}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.Configs = append(g.Configs, c)
	}

	// 3. Portable programs: an executable with settings files next to it and no
	//    config directory anywhere else.
	for _, in := range installs {
		if in.used {
			continue
		}
		portable, ok := portableConfigs(in)
		if !ok {
			continue
		}
		g := &Suggestion{
			Key: "portable:" + in.Key, ID: "", Name: in.Name, Publisher: in.Publisher,
			InstallDirs: in.Dirs, Exes: in.Exes, Portable: true,
		}
		g.Configs = portable
		byKey[g.Key] = g
		groups = append(groups, g)
	}

	// 4. Score, de-duplicate by config directory, and drop weak entries.
	seenDir := map[string]bool{}
	out := make([]Suggestion, 0, len(groups))
	for _, g := range groups {
		unique := g.Configs[:0]
		for _, c := range g.Configs {
			if seenDir[c.Path] {
				continue
			}
			seenDir[c.Path] = true
			unique = append(unique, c)
		}
		g.Configs = unique
		if len(g.Configs) == 0 {
			res.Skipped++
			continue
		}
		g.ID = slug(g.Name)
		if g.ID == "" {
			g.ID = slug(g.Configs[0].Name)
		}
		if g.ID == "" {
			res.Skipped++
			continue
		}
		best := 0
		for _, c := range g.Configs {
			g.Files += c.Files
			g.Size += c.Size
			g.ConfigFiles += c.ConfigFiles
			if s := scoreCandidate(c); s > best {
				best = s
			}
		}
		g.Score = best + min(len(g.Configs)-1, 4)*3
		if g.Portable {
			g.Score = best
		}
		if covered, ok := opts.Covered[strings.ToLower(filepath.Clean(g.Configs[0].Path))]; ok {
			g.CoveredBy = covered
			g.Score -= 40
		}
		if g.Score < minScore {
			res.Skipped++
			continue
		}
		if g.ConfigFiles == 0 {
			g.Notes = append(g.Notes, "没有找到常见的配置文件类型，可能只是缓存或日志")
		}
		if g.Size > 64<<20 {
			g.Notes = append(g.Notes, "体积较大，备份前建议排除缓存目录")
		}
		out = append(out, *g)
	}

	sort.SliceStable(out, func(i, j int) bool {
		ci, cj := out[i].CoveredBy != "", out[j].CoveredBy != ""
		if ci != cj {
			return !ci
		}
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	res.Suggestions = out
	return res, nil
}

// ── programs ─────────────────────────────────────────────────────────────

type install struct {
	Key       string
	Name      string
	Publisher string
	Dirs      []string
	Exes      []string
	used      bool
}

func scanInstalls() []*install {
	var out []*install
	seen := map[string]*install{}

	add := func(name, dir string) {
		name = cleanName(name)
		if name == "" || len(name) < 2 {
			return
		}
		key := normKey(name)
		if key == "" {
			return
		}
		in, ok := seen[key]
		if !ok {
			in = &install{Key: key, Name: name}
			seen[key] = in
			out = append(out, in)
		}
		if dir != "" {
			in.Dirs = appendUnique(in.Dirs, dir)
			for _, exe := range findExes(dir) {
				in.Exes = appendUnique(in.Exes, exe)
			}
		}
	}

	for _, root := range installRoots() {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || noiseName(e.Name()) {
				continue
			}
			add(e.Name(), filepath.Join(root, e.Name()))
		}
	}
	for _, dir := range startMenuDirs() {
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if strings.EqualFold(filepath.Ext(path), ".lnk") {
				add(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), "")
			}
			return nil
		})
	}
	return out
}

func startMenuDirs() []string {
	var out []string
	if v := os.Getenv("APPDATA"); v != "" {
		out = append(out, filepath.Join(v, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	if v := os.Getenv("ProgramData"); v != "" {
		out = append(out, filepath.Join(v, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	return out
}

// findExes returns up to two executable paths directly under dir or one level
// below it, preferring a name that matches the directory.
func findExes(dir string) []string {
	var exes []string
	var collect func(d string, depth int)
	collect = func(d string, depth int) {
		entries, err := os.ReadDir(d)
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() && depth < 1 {
				collect(filepath.Join(d, e.Name()), depth+1)
				continue
			}
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
				continue
			}
			base := strings.ToLower(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
			if strings.Contains(base, "unins") || strings.Contains(base, "update") ||
				strings.Contains(base, "crash") || strings.Contains(base, "setup") {
				continue
			}
			exes = append(exes, filepath.Join(d, e.Name()))
			if len(exes) >= 2 {
				return
			}
		}
	}
	collect(dir, 0)
	return exes
}

// mergePackages folds installed MSIX packages into the program list. Without
// the package's own name, a folder such as
// "LocalState" under "…\Packages\SpotifyAB.SpotifyMusic_zpdnekdrzrea0" would
// look like an unknown application; with it, the settings belong to Spotify.
func mergePackages(installs []*install, packages []sources.App) []*install {
	if len(packages) == 0 {
		return installs
	}
	byKey := make(map[string]*install, len(installs))
	for _, in := range installs {
		byKey[in.Key] = in
	}
	for _, p := range packages {
		key := normKey(p.Name)
		if key == "" {
			continue
		}
		in, ok := byKey[key]
		if !ok {
			in = &install{Key: key, Name: cleanName(p.Name), Publisher: p.Publisher}
			byKey[key] = in
			installs = append(installs, in)
			continue
		}
		if in.Publisher == "" {
			in.Publisher = p.Publisher
		}
	}
	return installs
}

// storeCandidates reads the state folders of MSIX packages. Only LocalState
// and RoamingState are considered: the sibling folders are caches, the install
// root is read-only, and a package that keeps nothing of its own gets no
// candidate at all.
func storeCandidates(packages []sources.App) []Candidate {
	var out []Candidate
	for _, p := range packages {
		for _, sub := range []string{"LocalState", "RoamingState"} {
			path := filepath.Join(p.DataDir, sub)
			if !sources.Exists(path) {
				continue
			}
			c, ok := statDir(path, p.Name, p.DataDir)
			if !ok {
				continue
			}
			c.Name = p.Name
			out = append(out, c)
		}
	}
	return out
}

// ── configuration directories ────────────────────────────────────────────

func scanConfigDirs() []Candidate {
	var out []Candidate
	for _, root := range configRoots() {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || noiseName(e.Name()) {
				continue
			}
			if c, ok := statDir(filepath.Join(root, e.Name()), e.Name(), root); ok {
				out = append(out, c)
			}
		}
	}
	// A few applications keep settings as dot-files in the home directory.
	if home, err := os.UserHomeDir(); err == nil {
		for _, name := range []string{".gitconfig", ".npmrc", ".condarc", ".wslconfig", ".vimrc", ".bashrc", ".zshrc"} {
			path := filepath.Join(home, name)
			if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
				out = append(out, Candidate{
					Path: path, Template: "%USERPROFILE%\\" + name, Root: home, Name: name,
					Files: 1, Size: fi.Size(), ConfigFiles: 1, Exts: []string{filepath.Ext(name)},
				})
			}
		}
	}
	return out
}

// statDir measures one directory, stopping early when it is clearly not a
// configuration folder.
func statDir(path, name, root string) (Candidate, bool) {
	c := Candidate{Path: path, Template: templatize(path), Root: templatize(root), Name: name}
	const maxFiles = 4000
	const maxDepth = 7
	exts := map[string]int{}
	depthOf := func(p string) int {
		rel, err := filepath.Rel(path, p)
		if err != nil {
			return 0
		}
		return strings.Count(rel, string(os.PathSeparator))
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != path && noiseName(d.Name()) {
				return filepath.SkipDir
			}
			if depthOf(p) > maxDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if c.Files >= maxFiles {
			c.Truncated = true
			return fs.SkipAll
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		c.Files++
		c.Size += fi.Size()
		ext := strings.ToLower(filepath.Ext(p))
		if configExts[ext] {
			c.ConfigFiles++
			exts[ext]++
			if depthOf(p) <= 1 {
				c.Shallow++
			}
		}
		return nil
	})
	if c.Files == 0 || c.ConfigFiles == 0 {
		return c, false
	}
	type kv struct {
		k string
		n int
	}
	var list []kv
	for k, n := range exts {
		list = append(list, kv{k, n})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].n > list[j].n })
	for i, e := range list {
		if i >= 4 {
			break
		}
		c.Exts = append(c.Exts, e.k)
	}
	return c, true
}

// portableConfigs reports whether an installed program keeps its settings
// next to the executable, which is how most portable and Scoop installs work.
// Only classic a .ini/.cfg style file counts: Electron apps ship default .json
// resources next to the binary that are not user settings.
func portableConfigs(in *install) ([]Candidate, bool) {
	classic := map[string]bool{".ini": true, ".cfg": true, ".conf": true, ".config": true, ".properties": true}
	for _, dir := range in.Dirs {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 200 {
			continue
		}
		var hits []string
		var total int64
		var exts []string
		classicHit := false
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if !configExts[ext] || ext == ".txt" || ext == ".db" {
				continue
			}
			if fi, err := e.Info(); err == nil && fi.Size() < 2<<20 {
				hits = append(hits, e.Name())
				total += fi.Size()
				exts = appendUnique(exts, ext)
				if classic[ext] {
					classicHit = true
				}
			}
		}
		if len(hits) == 0 || !classicHit {
			continue
		}
		return []Candidate{{
			Path: dir, Template: templatize(dir), Root: templatize(dir), Name: filepath.Base(dir),
			Files: len(hits), Size: total, ConfigFiles: len(hits), Exts: exts,
		}}, true
	}
	return nil, false
}

// ── matching and scoring ─────────────────────────────────────────────────

func bestMatch(c Candidate, installs []*install) *install {
	var best *install
	bestScore := 0
	for _, in := range installs {
		s := similarity(c.Name, in.Name)
		if s > bestScore {
			bestScore, best = s, in
		}
	}
	if best == nil || bestScore < 60 {
		return nil
	}
	best.used = true
	return best
}

// similarity compares two product names on lowercased tokens, returning 0-100.
func similarity(a, b string) int {
	ta, tb := tokens(a), tokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	set := map[string]bool{}
	for _, t := range tb {
		set[t] = true
	}
	hit := 0
	for _, t := range ta {
		if set[t] {
			hit++
		}
	}
	if hit == 0 {
		return 0
	}
	// Token containment matters more than exact equality: "Code" vs
	// "Microsoft VS Code" shares "code", which is enough.
	score := 100 * hit / max(len(ta), len(tb))
	if score > 95 {
		score = 95
	}
	if normKey(a) == normKey(b) {
		score = 100
	}
	if hit == 1 && len(ta) == 1 && len(ta[0]) >= 4 {
		score = max(score, 70)
	}
	return score
}

func scoreCandidate(c Candidate) int {
	s := 0
	if c.ConfigFiles > 0 {
		s += 30
	}
	switch {
	case c.ConfigFiles >= 10:
		s += 14
	case c.ConfigFiles >= 3:
		s += 9
	case c.ConfigFiles >= 1:
		s += 3
	}
	// Real settings directories are small and dense in config files. A tree
	// holding a handful of megabyte-sized blobs is an index or a cache.
	avg := int64(0)
	if c.Files > 0 {
		avg = c.Size / int64(c.Files)
	}
	switch {
	case c.Size > 256<<20:
		s -= 40
	case c.Size > 64<<20:
		s -= 22
	case c.Size > 16<<20:
		s -= 12
	case c.Size > 4<<20:
		s -= 4
	case c.Size > 0:
		s += 5
	}
	if c.Files > 2500 {
		s -= 18
	} else if c.Files > 800 {
		s -= 6
	}
	if c.Truncated {
		s -= 12
	}
	if c.ConfigFiles <= 5 && avg > 256<<10 {
		s -= 12
	}
	// Settings usually sit at the top of the directory. A tree whose configs
	// are buried three levels down is more likely a data dump by a vendor that
	// groups every product under one folder. The bonus only applies to small
	// trees: a handful of huge files at the top is an index, not settings.
	if c.Size < 4<<20 {
		switch {
		case c.Shallow >= 3:
			s += 10
		case c.Shallow >= 1:
			s += 4
		case c.ConfigFiles > 0:
			s -= 8
		}
	}
	return s
}

// ── helpers ──────────────────────────────────────────────────────────────

// templatize rewrites an absolute path to the %VAR% form so the generated
// profile stays portable between machines and users.
func templatize(path string) string {
	abs := filepath.Clean(path)
	pairs := []struct{ env, token string }{
		{os.Getenv("APPDATA"), "%APPDATA%"},
		{os.Getenv("LOCALAPPDATA"), "%LOCALAPPDATA%"},
		{os.Getenv("ProgramFiles"), "%PROGRAMFILES%"},
		{os.Getenv("ProgramFiles(x86)"), "%PROGRAMFILES(X86)%"},
		{os.Getenv("ProgramData"), "%PROGRAMDATA%"},
		{os.Getenv("USERPROFILE"), "%USERPROFILE%"},
	}
	for _, p := range pairs {
		if p.env == "" {
			continue
		}
		base := filepath.Clean(p.env)
		if strings.EqualFold(abs, base) {
			return p.token
		}
		if strings.HasPrefix(strings.ToLower(abs), strings.ToLower(base)+string(os.PathSeparator)) {
			return p.token + "\\" + abs[len(base)+1:]
		}
	}
	return abs
}

func normKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r > 127:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// tokens splits a product name into meaningful lowercase words.
func tokens(s string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() >= 2 {
			out = append(out, cur.String())
		}
		cur.Reset()
	}
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	// Drop vendor noise so "Microsoft VS Code" matches "Code".
	noise := map[string]bool{"microsoft": true, "google": true, "inc": true, "ltd": true, "the": true, "app": true, "apps": true, "software": true, "corporation": true}
	var kept []string
	for _, t := range out {
		if !noise[t] {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		return out
	}
	return kept
}

func noiseName(name string) bool {
	return noiseDirs[strings.ToLower(strings.TrimSpace(name))]
}

// cleanName strips version suffixes and trailing vendor junk from a folder
// name so "Notepad++ v8.6" becomes "Notepad++".
func cleanName(name string) string {
	name = strings.TrimSpace(name)
	lower := strings.ToLower(name)
	for _, cut := range []string{" - shortcut", " shortcut", " (x64)", " (x86)", " (64-bit)", " (32-bit)"} {
		if i := strings.Index(lower, cut); i > 0 {
			name = name[:i]
			lower = strings.ToLower(name)
		}
	}
	// "Foo v1.2.3" / "Foo 1.2.3"
	fields := strings.Fields(name)
	if len(fields) > 1 {
		last := strings.TrimPrefix(strings.ToLower(fields[len(fields)-1]), "v")
		if isVersion(last) {
			name = strings.TrimSpace(strings.TrimSuffix(name, fields[len(fields)-1]))
		}
	}
	return strings.TrimSpace(name)
}

func isVersion(s string) bool {
	digits, dots := 0, 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '.':
			dots++
		default:
			return false
		}
	}
	return digits > 0 && dots > 0
}

// genericSegments are the parts of a reverse-domain folder name that carry no
// product meaning, so "com.ccswitch.desktop" surfaces as "ccswitch".
var genericSegments = map[string]bool{
	"com": true, "org": true, "io": true, "net": true, "cn": true, "dev": true,
	"app": true, "apps": true, "desktop": true, "client": true, "helper": true,
	"electron": true, "x64": true, "x86": true, "bin": true, "data": true,
	"program": true, "product": true,
}

// displayName picks a readable product name out of a folder such as
// "com.ayangweb.EcoPaste" or "Notepad++ v8.6".
func displayName(raw string) string {
	name := strings.TrimSpace(raw)
	if !strings.Contains(name, ".") || strings.ContainsAny(name, " \\/") {
		return cleanName(name)
	}
	best := ""
	for _, seg := range strings.Split(name, ".") {
		if seg == "" || genericSegments[strings.ToLower(seg)] {
			continue
		}
		if len(seg) >= len(best) {
			best = seg
		}
	}
	if best == "" {
		return cleanName(name)
	}
	return cleanName(best)
}

// slug turns a display name into a stable, filesystem-safe profile id.
func slug(name string) string {
	var b strings.Builder
	lastDash := true
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if ok {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if r > 127 { // keep CJK identifiers readable
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	id := strings.Trim(b.String(), "-")
	for strings.Contains(id, "--") {
		id = strings.ReplaceAll(id, "--", "-")
	}
	return id
}

func appendUnique(list []string, v string) []string {
	if v == "" {
		return list
	}
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return list
		}
	}
	return append(list, v)
}
