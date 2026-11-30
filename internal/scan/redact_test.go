package scan

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

func patterns() []*regexp.Regexp {
	return []*regexp.Regexp{
		regexp.MustCompile(`(?i)^(api[_-]?key|token|password|secret)$`),
	}
}

func TestRedactJSON(t *testing.T) {
	in := `{
  "theme": "dark",
  "apiKey": "sk-live-123",
  "nested": {"token": "abc"}
}`
	out, changed := Redact("settings.json", []byte(in), patterns())
	if !changed {
		t.Fatal("expected redaction")
	}
	if strings.Contains(string(out), "sk-live-123") || strings.Contains(string(out), "abc") {
		t.Fatalf("secret leaked: %s", out)
	}
	if !strings.Contains(string(out), `"theme": "dark"`) {
		t.Errorf("unrelated value was touched: %s", out)
	}
	var decoded map[string]any
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatalf("redacted JSON is no longer valid: %v\n%s", err, out)
	}
	if decoded["apiKey"] != MaskedValue {
		t.Errorf("apiKey = %v", decoded["apiKey"])
	}
}

func TestRedactINI(t *testing.T) {
	in := "setting=1\npassword=hunter2\n"
	out, changed := Redact("app.ini", []byte(in), patterns())
	if !changed {
		t.Fatal("expected redaction")
	}
	if strings.Contains(string(out), "hunter2") {
		t.Fatalf("secret leaked: %s", out)
	}
	if !strings.Contains(string(out), "setting=1") {
		t.Errorf("unrelated line was touched: %s", out)
	}
}

func TestRedactXML(t *testing.T) {
	in := `<?xml version="1.0" encoding="utf-8"?>
<configuration>
  <appSettings>
    <add key="Startup" value="true" />
    <add key="Password" value="hunter2" />
    <add name="apiToken" value="ghp_secret" />
  </appSettings>
</configuration>`
	out, changed := Redact("app.config", []byte(in), patterns())
	if !changed {
		t.Fatal("expected redaction")
	}
	s := string(out)
	if strings.Contains(s, "hunter2") || strings.Contains(s, "ghp_secret") {
		t.Fatalf("secret leaked: %s", s)
	}
	if !strings.Contains(s, `value="true"`) {
		t.Errorf("unrelated attribute was touched: %s", s)
	}
	if strings.Count(s, MaskedValue) != 2 {
		t.Errorf("expected two masks, got: %s", s)
	}
}

func TestRedactSkips(t *testing.T) {
	if _, changed := Redact("app.exe", []byte("password=hunter2"), patterns()); changed {
		t.Error("binary extension must not be rewritten")
	}
	if _, changed := Redact("data.bin", []byte{0x00, 0x01, 0x02}, patterns()); changed {
		t.Error("binary content must not be rewritten")
	}
	already := `{"apiKey":"` + MaskedValue + `"}`
	if _, changed := Redact("a.json", []byte(already), patterns()); changed {
		t.Error("already masked content should be reported unchanged")
	}
	if _, changed := Redact("a.json", []byte(`{"apiKey":"x"}`), nil); changed {
		t.Error("no patterns means no redaction")
	}
}

func TestIsText(t *testing.T) {
	for _, name := range []string{"a.json", "a.INI", "a.yaml", "a.conf", "a.txt"} {
		if !IsText(name) {
			t.Errorf("%s should be text", name)
		}
	}
	for _, name := range []string{"a.exe", "a.dll", "a.vscdb", "noext"} {
		if IsText(name) {
			t.Errorf("%s should not be text", name)
		}
	}
}
