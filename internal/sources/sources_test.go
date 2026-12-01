package sources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// machine builds a fake home with one package from each manager, so every
// detector is exercised without touching the real system.
func machine(t *testing.T) Roots {
	t.Helper()
	base := t.TempDir()
	r := Roots{
		AppData:      filepath.Join(base, "AppData", "Roaming"),
		LocalAppData: filepath.Join(base, "AppData", "Local"),
		UserProfile:  filepath.Join(base, "home"),
		ProgramData:  filepath.Join(base, "ProgramData"),
		ProgramFiles: filepath.Join(base, "Program Files"),
	}
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mkdir := func(rel string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(base, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// scoop: the manifest next to `current` carries the version
	write("home/scoop/apps/ripgrep/current/manifest.json", `{"version":"14.1.0"}`)
	mkdir("home/scoop/apps/fzf/current")
	write("home/scoop/apps/fzf/13.0.0/fzf.exe", "")

	// chocolatey: nuspec metadata
	write("ProgramData/chocolatey/lib/git/git.nuspec", `<?xml version="1.0"?>
<package><metadata><id>git</id><version>2.43.0</version><title>Git</title><authors>Johannes Schindelin</authors></metadata></package>`)

	// npm: package.json, including a scoped package
	write("AppData/Roaming/npm/node_modules/typescript/package.json", `{"name":"typescript","version":"5.4.2"}`)
	write("AppData/Roaming/npm/node_modules/@angular/cli/package.json", `{"name":"@angular/cli","version":"17.3.0"}`)

	// pip: dist-info directory names carry name and version
	mkdir("AppData/Local/Programs/Python/Python312/Lib/site-packages/requests-2.31.0.dist-info")
	mkdir("AppData/Local/Programs/Python/Python312/Lib/site-packages/pip-24.0.dist-info")

	// cargo: .crates.toml
	write("home/.cargo/.crates.toml", `[v1]
"ripgrep 14.1.0 (registry+https://github.com/rust-lang/crates.io-index)" = ["rg.exe"]
`)

	// .NET global tool store
	mkdir("home/.dotnet/tools/.store/dotnet-ef/8.0.2")

	return r
}

func TestCollectFromDisk(t *testing.T) {
	r := machine(t)
	snap := Collect(Options{Roots: r, NoCommands: true})

	want := map[string]int{"scoop": 2, "choco": 1, "npm": 2, "pip": 2, "cargo": 1, "dotnet": 1}
	for id, n := range want {
		if got := snap.Count(id); got != n {
			t.Errorf("%s: %d apps, want %d", id, got, n)
		}
		if m, ok := snap.Manager(id); !ok || !m.Available {
			t.Errorf("%s should be available: %+v", id, m)
		}
	}

	byName := map[string]App{}
	for _, a := range snap.Apps {
		byName[a.Manager+"/"+a.Name] = a
	}
	cases := []struct{ key, version string }{
		{"scoop/ripgrep", "14.1.0"}, // from manifest.json
		{"scoop/fzf", "13.0.0"},     // from the versioned directory
		{"choco/Git", "2.43.0"},     // title preferred over id
		{"npm/typescript", "5.4.2"},
		{"npm/@angular/cli", "17.3.0"},
		{"pip/requests", "2.31.0"},
		{"cargo/ripgrep", "14.1.0"},
		{"dotnet/dotnet-ef", "8.0.2"},
	}
	for _, c := range cases {
		a, ok := byName[c.key]
		if !ok {
			t.Errorf("%s missing", c.key)
			continue
		}
		if a.Version != c.version {
			t.Errorf("%s version = %q, want %q", c.key, a.Version, c.version)
		}
	}

	// pip ships its own tooling; the UI hides those by default.
	if a := byName["pip/pip"]; !a.System {
		t.Error("pip should be marked as a system package")
	}
	if a := byName["choco/Git"]; a.Publisher != "Johannes Schindelin" {
		t.Errorf("publisher = %q", a.Publisher)
	}
}

func TestMissingManagersAreQuiet(t *testing.T) {
	snap := Collect(Options{Roots: Roots{UserProfile: t.TempDir()}, NoCommands: true})
	for _, m := range snap.Managers {
		if m.ID == "registry" {
			continue // the host's real registry is not affected by fake roots
		}
		if m.Available {
			t.Errorf("%s should be unavailable on an empty machine", m.ID)
		}
		if m.Note == "" {
			t.Errorf("%s should explain why it is unavailable", m.ID)
		}
	}
	for _, a := range snap.Apps {
		if a.Manager != "registry" {
			t.Errorf("unexpected app from %s: %+v", a.Manager, a)
		}
	}
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}
	return w
}

// wingetTable renders rows the way winget does: each column padded to the
// widest cell, Chinese counted as two columns, one long dashed rule.
func wingetTable(rows [][]string) string {
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			if w := displayWidth(cell); w > widths[i] {
				widths[i] = w
			}
		}
	}
	var b strings.Builder
	for r, row := range rows {
		for i, cell := range row {
			b.WriteString(cell)
			if i < len(row)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-displayWidth(cell)+3))
			}
		}
		b.WriteString("\n")
		if r == 0 {
			b.WriteString(strings.Repeat("-", 90) + "\n")
		}
	}
	return b.String()
}

func TestParseWingetChineseTable(t *testing.T) {
	out := wingetTable([][]string{
		{"名称", "ID", "版本", "源"},
		{"Microsoft Edge", "Microsoft.Edge", "120.0.1", "winget"},
		{"微信", "Tencent.WeChat", "3.9.5", "winget"},
		{"7-Zip", "7zip.7zip", "23.01", "winget"},
	})
	apps := parseWinget(out)
	if len(apps) != 3 {
		t.Fatalf("%d rows parsed, want 3: %+v\n%s", len(apps), apps, out)
	}
	if apps[1].Name != "微信" || apps[1].Version != "3.9.5" {
		t.Errorf("CJK row misaligned: %+v", apps[1])
	}
	if apps[0].ID != "Microsoft.Edge" || apps[0].Version != "120.0.1" {
		t.Errorf("first row = %+v", apps[0])
	}
	if apps[2].Name != "7-Zip" || apps[2].Version != "23.01" {
		t.Errorf("last row = %+v", apps[2])
	}
}

func TestParseWingetSkipsNoise(t *testing.T) {
	out := wingetTable([][]string{
		{"Name", "Id", "Version"},
		{"Foo", "Foo.Bar", "1.0"},
	}) + "\r\n   - \r\n   \\ \r\n"
	apps := parseWinget(out)
	if len(apps) != 1 || apps[0].Name != "Foo" {
		t.Fatalf("noise was not skipped: %+v", apps)
	}
}

func TestKeyAndMatch(t *testing.T) {
	cases := map[string]string{
		"Microsoft VS Code":     "vscode",
		"Visual Studio Code 64": "vscode",
		"微信":                    "微信",
		"Everything (x64)":      "everything",
		"draw.io":               "drawio",
		"Node.js":               "node",
		"Google Chrome":         "chrome",
	}
	for in, want := range cases {
		if got := Key(in); got != want {
			t.Errorf("Key(%q) = %q, want %q", in, got, want)
		}
	}

	apps := []App{{Name: "Visual Studio Code"}, {Name: "Node.js"}, {Name: "微信"}}
	cases2 := map[string]int{
		"Microsoft VS Code": 0,
		"Code":              0,
		"node":              1,
		"微信":                2,
		"Slack":             -1,
	}
	for in, want := range cases2 {
		if got := Match(apps, in); got != want {
			t.Errorf("Match(%q) = %d, want %d", in, got, want)
		}
	}
}
