package lint

import (
	"strings"
	"testing"
)

func codes(r Report) string {
	var b []string
	for _, i := range r.Issues {
		b = append(b, i.Code)
	}
	return strings.Join(b, ",")
}

func TestCheckJSON(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
		ok      bool
	}{
		{"good", `{"editor.fontSize": 14, "files.autoSave": "onFocus"}`, "", true},
		{"trailing-comma", "{\n  \"a\": 1,\n  \"b\": 2,\n}", "json/trailing-comma", false},
		{"unclosed", `{"a": {"b": 1}`, "json/syntax", false},
		{"bad-escape", `{"path": "C:\Users\me"}`, "json/bad-escape", false},
		{"dup", `{"a":1,"a":2}`, "json/duplicate-key", true},
		{"jsonc", "{\n  // comment\n  \"a\": 1\n}", "json/comment-line", true},
		{"single-quote", `{'a': 1}`, "json/syntax", false},
	}
	for _, c := range cases {
		r := Check("settings.json", c.content)
		if c.want == "" {
			if len(r.Issues) != 0 {
				t.Errorf("%s: expected clean, got %v", c.name, r.Issues)
			}
			continue
		}
		if !strings.Contains(codes(r), c.want) {
			t.Errorf("%s: expected %s, got %s (%v)", c.name, c.want, codes(r), r.Issues)
		}
		if r.OK != c.ok {
			t.Errorf("%s: OK=%v want %v", c.name, r.OK, c.ok)
		}
	}
}

func TestJSONLineNumbers(t *testing.T) {
	r := Check("x.json", "{\n  \"a\": 1,\n  \"b\": oops\n}")
	if len(r.Issues) == 0 {
		t.Fatal("expected an issue")
	}
	if r.Issues[0].Line != 3 {
		t.Errorf("line = %d, want 3 (%v)", r.Issues[0].Line, r.Issues[0])
	}
}

func TestCheckYAML(t *testing.T) {
	good := "name: demo\nsources:\n  files:\n    - from: '%APPDATA%\\\\Foo'\n      include:\n        - '**/*'\n"
	if r := Check("p.yaml", good); !r.OK {
		t.Fatalf("good yaml flagged: %v", r.Issues)
	}
	tab := "a:\n\tb: 1\n"
	if r := Check("p.yaml", tab); !strings.Contains(codes(r), "yaml/tab-indent") {
		t.Errorf("tab indent missed: %v", r.Issues)
	}
	missingColon := "a: 1\nb\n"
	if r := Check("p.yaml", missingColon); r.OK {
		t.Errorf("missing colon accepted")
	}
	dup := "a: 1\na: 2\n"
	if r := Check("p.yaml", dup); !strings.Contains(codes(r), "yaml/duplicate-key") {
		t.Errorf("duplicate missed: %v", r.Issues)
	}
}

func TestCheckXML(t *testing.T) {
	good := `<?xml version="1.0"?><root><add key="a" value="b"/></root>`
	if r := Check("app.config", good); !r.OK {
		t.Fatalf("good xml flagged: %v", r.Issues)
	}
	bad := `<root><a>x</root>`
	r := Check("app.config", bad)
	if r.OK || len(r.Issues) == 0 {
		t.Fatalf("mismatched tag accepted: %v", r.Issues)
	}
	if r.Issues[0].Line == 0 {
		t.Errorf("expected a line number, got %+v", r.Issues[0])
	}
}

func TestCheckINI(t *testing.T) {
	good := "[General]\nTheme=Dark\nTheme=Light\n"
	r := Check("notepad.ini", good)
	if !strings.Contains(codes(r), "ini/duplicate-key") {
		t.Errorf("duplicate missed: %v", r.Issues)
	}
	junk := "[General]\nthis line is loose\n"
	if r := Check("notepad.ini", junk); !strings.Contains(codes(r), "ini/no-equals") {
		t.Errorf("loose line missed: %v", r.Issues)
	}
	reg := "Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\\\Software\\\\Foo]\r\n\"Bar\"=\"baz\"\r\n"
	if r := Check("export.reg", reg); !r.OK {
		t.Fatalf("good reg flagged: %v", r.Issues)
	}
	if r := Check("export.reg", "[HKEY_X]\n\"a\"=\"b\"\n"); r.OK {
		t.Errorf("reg without header accepted")
	}
}

func TestLanguage(t *testing.T) {
	cases := map[string]string{
		"settings.json": "json",
		"config.yaml":   "yaml",
		"App.config":    "xml",
		"desktop.ini":   "ini",
		"x.reg":         "reg",
		"k.toml":        "toml",
		"unknown.bin":   "text",
	}
	for name, want := range cases {
		if got := Language(name, ""); got != want {
			t.Errorf("Language(%q) = %q, want %q", name, got, want)
		}
	}
}
