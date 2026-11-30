package search

import (
	"strings"
	"testing"
	"time"
)

func TestScanTextFindsLines(t *testing.T) {
	s, err := New(Options{Query: "font", Content: true})
	if err != nil {
		t.Fatal(err)
	}
	s.ScanText("file", "app", "settings.json", "{\n  \"editor.fontSize\": 14,\n  \"editor.fontFamily\": \"Mono\"\n}\n")
	res := s.Result(time.Now())

	if res.Matches != 2 {
		t.Fatalf("matches = %d, want 2 (%+v)", res.Matches, res.Results)
	}
	if res.Results[0].Line != 2 || res.Results[1].Line != 3 {
		t.Errorf("line numbers = %d,%d, want 2,3", res.Results[0].Line, res.Results[1].Line)
	}
	if !strings.Contains(res.Results[0].Text, "fontSize") {
		t.Errorf("text = %q", res.Results[0].Text)
	}
}

func TestScanNameOnly(t *testing.T) {
	s, _ := New(Options{Query: "settings"})
	s.ScanText("file", "app", "settings.json", "no match here")
	res := s.Result(time.Now())
	if res.Matches != 1 || res.Results[0].Kind != "file" || res.Results[0].Line != 0 {
		t.Fatalf("want one name hit, got %+v", res.Results)
	}
}

func TestRegexAndExtensions(t *testing.T) {
	s, err := New(Options{Query: `font(Size|Family)`, Regex: true, Content: true, Exts: []string{"json"}})
	if err != nil {
		t.Fatal(err)
	}
	s.ScanText("file", "a", "notes.ini", "fontSize=14\n") // wrong extension
	s.ScanText("file", "a", "settings.json", "fontFamily: x\n")
	res := s.Result(time.Now())
	if res.Matches != 1 {
		t.Fatalf("matches = %d, want 1 (%+v)", res.Matches, res.Results)
	}
	if res.Results[0].Rel != "settings.json" {
		t.Errorf("rel = %s", res.Results[0].Rel)
	}
}

func TestBadRegexIsAnError(t *testing.T) {
	if _, err := New(Options{Query: "a(", Regex: true}); err == nil {
		t.Fatal("expected an error for an unbalanced group")
	}
}

func TestLimitTruncates(t *testing.T) {
	s, _ := New(Options{Query: "x", Content: true, Limit: 2})
	s.ScanText("file", "a", "f.txt", "x\nx\nx\nx\n")
	res := s.Result(time.Now())
	if res.Matches != 2 || !res.Truncated {
		t.Fatalf("matches=%d truncated=%v", res.Matches, res.Truncated)
	}
}
