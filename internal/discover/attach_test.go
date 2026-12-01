package discover

import (
	"testing"

	"github.com/JohnWilson108/appvault/internal/sources"
)

func TestAttachMergesSources(t *testing.T) {
	res := &Result{Suggestions: []Suggestion{
		{ID: "vscode", Name: "Visual Studio Code", Configs: []Candidate{{Path: `C:\Users\x\AppData\Roaming\Code`, Name: "Code"}}},
		{ID: "git", Name: "Git", Configs: []Candidate{{Path: `C:\cfg\git`, Name: "Git"}}},
	}}
	snap := &sources.Snapshot{
		Managers: []sources.Manager{
			{ID: "registry", Name: "注册表", Available: true},
			{ID: "winget", Name: "winget", Available: true},
			{ID: "scoop", Name: "Scoop", Available: true},
		},
		Apps: []sources.App{
			{Name: "Microsoft Visual Studio Code", Manager: "winget", Version: "1.85.0"},
			{Name: "Git", Manager: "scoop", Version: "2.43.0"},
			{Name: "Notepad++", Manager: "registry", Version: "8.6"},
			{Name: "notepad++", Manager: "winget", Version: "8.6.1"},
		},
	}

	Attach(res, snap)

	vs := res.Suggestions[0]
	if len(vs.Sources) != 1 || vs.Sources[0] != "winget" {
		t.Errorf("vscode sources = %v, want [winget]", vs.Sources)
	}
	if vs.Version != "1.85.0" {
		t.Errorf("vscode version = %q", vs.Version)
	}
	if !vs.Installed {
		t.Error("vscode should be marked installed")
	}

	if got := res.Suggestions[1].Sources; len(got) != 1 || got[0] != "scoop" {
		t.Errorf("git sources = %v, want [scoop]", got)
	}

	// Notepad++ has no config directory, but it is installed under two managers
	// and must still show up, once, with both.
	var found *Suggestion
	for i := range res.Suggestions {
		if res.Suggestions[i].Name == "Notepad++" {
			found = &res.Suggestions[i]
		}
	}
	if found == nil {
		t.Fatal("installed-only app was dropped")
	}
	if len(found.Sources) != 2 || found.Sources[0] != "registry" || found.Sources[1] != "winget" {
		t.Errorf("notepad sources = %v", found.Sources)
	}
	if len(found.Configs) != 0 || found.CoveredBy != "" {
		t.Errorf("installed-only entry should have no configs: %+v", found)
	}

	if res.Backups != 2 {
		t.Errorf("backups = %d, want 2", res.Backups)
	}
}

func TestAttachPrefersInstallDir(t *testing.T) {
	res := &Result{Suggestions: []Suggestion{
		{ID: "tool", Name: "SomeTool", InstallDirs: []string{`C:\Tools\SomeTool`}},
	}}
	snap := &sources.Snapshot{
		Managers: []sources.Manager{{ID: "choco"}},
		Apps: []sources.App{
			{Name: "some-tool", Manager: "choco", Version: "1.2.3", Location: `C:\Tools\SomeTool\`},
		},
	}
	Attach(res, snap)
	if len(res.Suggestions[0].Sources) != 1 {
		t.Errorf("install-dir match failed: %+v", res.Suggestions[0])
	}
}
