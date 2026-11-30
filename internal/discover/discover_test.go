package discover

import (
	"strings"
	"testing"

	"github.com/JohnWilson108/appvault/internal/manifest"
)

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"Notepad++":             "notepad",
		"Visual Studio Code":    "visual-studio-code",
		"com.ayangweb.EcoPaste": "com-ayangweb-ecopaste",
		"7-Zip":                 "7-zip",
		"  spaced  out  ":       "spaced-out",
	}
	for in, want := range cases {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDisplayName(t *testing.T) {
	cases := map[string]string{
		"com.ayangweb.EcoPaste": "EcoPaste",
		"com.ccswitch.desktop":  "ccswitch",
		"pooi.moe":              "pooi",
		"Notepad++ v8.6":        "Notepad++",
		"Motrix":                "Motrix",
		"Slack - Shortcut":      "Slack",
	}
	for in, want := range cases {
		if got := displayName(in); got != want {
			t.Errorf("displayName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSimilarityMatchesVendoredNames(t *testing.T) {
	// The folder is "Code", the program is "Microsoft VS Code": the shared
	// token has to be enough, otherwise the profile gets no executable.
	if got := similarity("Code", "Microsoft VS Code"); got < 60 {
		t.Errorf("similarity = %d, want >= 60", got)
	}
	if got := similarity("Motrix", "Motrix"); got < 95 {
		t.Errorf("identical names should score high, got %d", got)
	}
	if got := similarity("Everything", "Notepad++"); got != 0 {
		t.Errorf("unrelated names scored %d", got)
	}
}

func TestProfileYAMLParses(t *testing.T) {
	s := Suggestion{
		ID: "motrix", Name: "Motrix",
		Exes: []string{`C:\Program Files\Motrix\Motrix.exe`},
		Configs: []Candidate{{
			Path: `C:\Users\x\AppData\Roaming\Motrix`, Template: `%APPDATA%\Motrix`,
			Name: "Motrix", Files: 91, Size: 14 << 20, ConfigFiles: 12,
			Exts: []string{".json"},
		}},
	}
	text := s.ProfileYAML()
	m, err := manifest.Parse([]byte(text))
	if err != nil {
		t.Fatalf("generated profile does not parse: %v\n%s", err, text)
	}
	if m.ID != "motrix" || m.Name != "Motrix" {
		t.Errorf("bad identity: %s / %s", m.ID, m.Name)
	}
	if len(m.Sources.Files) != 1 || m.Sources.Files[0].From != `%APPDATA%\Motrix` {
		t.Errorf("unexpected sources: %+v", m.Sources.Files)
	}
	if len(m.Sources.Files[0].Exclude) == 0 {
		t.Error("generated profile should exclude caches by default")
	}
	if !strings.Contains(text, "detect:") {
		t.Error("expected a detect block when an executable is known")
	}
}

func TestManualYAMLRestoresElsewhere(t *testing.T) {
	text := ManualYAML("exported", "导出的配置", `D:\export\foo`, `%APPDATA%\Foo`, true)
	m, err := manifest.Parse([]byte(text))
	if err != nil {
		t.Fatalf("manual profile does not parse: %v\n%s", err, text)
	}
	if len(m.Sources.Files) != 1 {
		t.Fatalf("expected one source, got %d", len(m.Sources.Files))
	}
	if m.Sources.Files[0].To != `%APPDATA%\Foo` {
		t.Errorf("restore target lost: %q", m.Sources.Files[0].To)
	}
}

func TestScoreRejectsIndexFiles(t *testing.T) {
	// A 60 MB directory holding three blobs is an index (Everything, uv), not
	// a settings folder.
	index := Candidate{Files: 3, Size: 60 << 20, ConfigFiles: 3, Shallow: 3}
	settings := Candidate{Files: 20, Size: 200 << 10, ConfigFiles: 18, Shallow: 18}
	if scoreCandidate(index) >= scoreCandidate(settings) {
		t.Errorf("index scored %d, settings scored %d", scoreCandidate(index), scoreCandidate(settings))
	}
	if scoreCandidate(index) >= DefaultMinScore {
		t.Errorf("index should fall below the default threshold, got %d", scoreCandidate(index))
	}
}
