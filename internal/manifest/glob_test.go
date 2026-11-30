package manifest

import "testing"

func TestMatchGlob(t *testing.T) {
	cases := []struct {
		pattern string
		name    string
		want    bool
	}{
		{"*.log", "app.log", true},
		{"*.log", "sub/dir/app.log", true},
		{"*.log", "app.txt", false},
		{"*.LOG", "app.log", true},
		{"snippets/**", "snippets/a.json", true},
		{"snippets/**", "snippets/x/y.json", true},
		{"snippets/**", "snippets", false},
		{"**/globalStorage/**", "profiles/builtin/agents/globalStorage/state.vscdb", true},
		{"**/globalStorage/**", "globalStorage/x.db", true},
		{"**/globalStorage/**", "x/globalStorage", false},
		{"Cache/**", "Cache/a/b.png", true},
		{"Cache/**", "x/Cache/a.png", false},
		{"**/*.vscdb", "a/b/x.vscdb", true},
		{"config.xml", "config.xml", true},
		{"config.xml", "sub/config.xml", true},
		{"config.xml", "config.xml.bak", false},
		{"themes/*.xml", "themes/a.xml", true},
		{"themes/*.xml", "themes/x/a.xml", false},
		{"plugins/Config/**", "plugins/Config/Plugin.ini", true},
		{"id_*", "id_ed25519", true},
		{"*.pub", "id_ed25519.pub", true},
	}
	for _, c := range cases {
		if got := MatchGlob(c.pattern, c.name); got != c.want {
			t.Errorf("MatchGlob(%q, %q) = %v, want %v", c.pattern, c.name, got, c.want)
		}
	}
}

func TestMatchAny(t *testing.T) {
	patterns := []string{"**/History/**", "**/*.log"}
	if !MatchAny(patterns, "History/entries.json") {
		t.Error("expected History match")
	}
	if MatchAny(patterns, "settings.json") {
		t.Error("did not expect a match")
	}
}
