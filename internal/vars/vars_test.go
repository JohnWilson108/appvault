package vars

import (
	"os"
	"strings"
	"testing"
)

func TestExpandPercent(t *testing.T) {
	t.Setenv("APPVAULT_TEST", "C:\\demo")
	got := Expand(`%APPVAULT_TEST%\settings.json`)
	want := `C:\demo\settings.json`
	if got != want {
		t.Errorf("Expand = %q, want %q", got, want)
	}
}

func TestExpandKeepsUnknown(t *testing.T) {
	os.Unsetenv("APPVAULT_MISSING")
	got := Expand(`%APPVAULT_MISSING%\x`)
	if got != `%APPVAULT_MISSING%\x` {
		t.Errorf("unknown variable was changed: %q", got)
	}
	if u := Unresolved(got); len(u) != 1 || u[0] != "APPVAULT_MISSING" {
		t.Errorf("Unresolved = %v", u)
	}
}

func TestExpandExtra(t *testing.T) {
	got := ExpandWith(`{exe_dir}\config.ini`, map[string]string{"exe_dir": `C:\Apps\Foo`})
	if got != `C:\Apps\Foo\config.ini` {
		t.Errorf("ExpandWith = %q", got)
	}
}

func TestExpandHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	if got := Expand("~/.ssh/config"); !strings.HasPrefix(got, home) {
		t.Errorf("Expand(~) = %q, want prefix %q", got, home)
	}
}
