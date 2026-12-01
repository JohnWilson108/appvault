package manifest

import (
	"testing"
)

const sample = `
id: demo
description: demo app
detect:
  exe: [demo.exe]
sources:
  files:
    - from: '%APPDATA%\Demo'
      include: ['*.json']
      exclude: ['Cache/**']
      optional: true
  registry:
    - key: 'HKCU\Software\Demo'
      optional: true
  commands:
    - run: demo --list
restore:
  strategy: missing
  pre: ['taskkill /IM demo.exe /F']
`

func TestParseValid(t *testing.T) {
	m, err := Parse([]byte(sample))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m.ID != "demo" {
		t.Errorf("id = %q", m.ID)
	}
	if m.Name != "demo" { // defaults to id
		t.Errorf("name = %q, want demo", m.Name)
	}
	if m.Strategy() != "missing-only" {
		t.Errorf("strategy = %q", m.Strategy())
	}
	if len(m.Sources.Commands) != 1 || m.Sources.Commands[0].Name != "command-1" {
		t.Errorf("command name was not defaulted: %+v", m.Sources.Commands)
	}
	if !m.HasDetect() {
		t.Error("expected detect block to be recognized")
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"missing id": "name: x\nsources:\n  files:\n    - from: 'x'\n",
		"bad id":     "id: Demo App\nsources:\n  files:\n    - from: 'x'\n",
		"no sources": "id: x\n",
		"empty from": "id: x\nsources:\n  files:\n    - from: ''\n",
		"bad regexp": "id: x\nsources:\n  files:\n    - from: 'y'\nsecrets:\n  patterns: ['(']\n",
		"bad yaml":   "id: [\n",
		"empty hook": "id: x\nsources:\n  files:\n    - from: 'y'\nrestore:\n  pre: ['']\n",
	}
	for name, src := range cases {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestRedactionDefaults(t *testing.T) {
	m, err := Parse([]byte("id: x\nsources:\n  files:\n    - from: 'y'\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !m.RedactionEnabled() {
		t.Error("redaction should default to on")
	}
	if len(m.SecretPatterns()) == 0 {
		t.Error("expected default secret patterns")
	}
	off := false
	m.Secrets.Enabled = &off
	if m.RedactionEnabled() {
		t.Error("redaction should honour enabled: false")
	}
}

// A profile written as JSON must parse to exactly the same manifest as its
// YAML twin. People generating profiles from scripts prefer JSON, and the
// decoder is shared, so this locks that contract in.
const sampleJSON = `{
  "id": "demo",
  "description": "demo app",
  "detect": { "exe": ["demo.exe"] },
  "sources": {
    "files": [
      { "from": "%APPDATA%\\Demo", "include": ["*.json"], "exclude": ["Cache/**"], "optional": true }
    ],
    "registry": [ { "key": "HKCU\\Software\\Demo", "optional": true } ],
    "commands": [ { "run": "demo --list" } ]
  },
  "restore": { "strategy": "missing", "pre": ["taskkill /IM demo.exe /F"] }
}`

func TestParseJSON(t *testing.T) {
	fromYAML, err := Parse([]byte(sample))
	if err != nil {
		t.Fatalf("yaml: %v", err)
	}
	fromJSON, err := Parse([]byte(sampleJSON))
	if err != nil {
		t.Fatalf("json: %v", err)
	}
	if fromJSON.ID != "demo" || fromJSON.Name != "demo" {
		t.Errorf("id/name = %q/%q", fromJSON.ID, fromJSON.Name)
	}
	if len(fromJSON.Sources.Files) != 1 || fromJSON.Sources.Files[0].From != fromYAML.Sources.Files[0].From {
		t.Errorf("files = %+v", fromJSON.Sources.Files)
	}
	if len(fromJSON.Sources.Registry) != 1 || fromJSON.Sources.Registry[0].Key != fromYAML.Sources.Registry[0].Key {
		t.Errorf("registry = %+v", fromJSON.Sources.Registry)
	}
	if fromJSON.Strategy() != fromYAML.Strategy() {
		t.Errorf("strategy = %q, want %q", fromJSON.Strategy(), fromYAML.Strategy())
	}
}
