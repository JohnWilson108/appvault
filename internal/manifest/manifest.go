// Package manifest defines the declarative "app profile" format: a single
// YAML file that tells AppVault where an application keeps its settings.
package manifest

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Manifest is one application profile.
type Manifest struct {
	ID          string  `yaml:"id"`
	Name        string  `yaml:"name"`
	NameEN      string  `yaml:"name_en,omitempty"` // 英文界面下显示的名字
	Description string  `yaml:"description"`
	Homepage    string  `yaml:"homepage"`
	Disabled    bool    `yaml:"disabled"`
	Detect      Detect  `yaml:"detect"`
	Sources     Sources `yaml:"sources"`
	Restore     Restore `yaml:"restore"`
	Secrets     Secrets `yaml:"secrets"`
	Origin      string  `yaml:"-"` // "builtin" or file path, filled by the loader
	Raw         []byte  `yaml:"-"`
}

// Detect describes how to tell whether the application is installed.
type Detect struct {
	Exe      []string `yaml:"exe"`
	Paths    []string `yaml:"paths"`
	Registry []string `yaml:"registry"`
}

// Sources lists what to collect.
type Sources struct {
	Files    []FileSource `yaml:"files"`
	Registry []RegSource  `yaml:"registry"`
	Commands []Command    `yaml:"commands"`
}

// FileSource is a file or directory tree to collect.
type FileSource struct {
	From string `yaml:"from"`
	// To overrides where this tree is restored. It matters when From points at
	// a hand-made export folder (a zip the user unpacked, a "导出配置" dump)
	// rather than at the application's live config directory.
	To       string   `yaml:"to"`
	Include  []string `yaml:"include"`
	Exclude  []string `yaml:"exclude"`
	Optional bool     `yaml:"optional"`
	MaxSize  int64    `yaml:"max_file_size"`
	// Label is shown in the interface instead of the raw path.
	Label string `yaml:"label"`
}

// RegSource is a registry key to export with reg.exe.
type RegSource struct {
	Key      string `yaml:"key"`
	Optional bool   `yaml:"optional"`
}

// Command captures the output of a shell command (extension lists, plugin
// lists, anything a file tree cannot express).
type Command struct {
	Name string `yaml:"name"`
	Run  string `yaml:"run"`
}

// Restore controls how a snapshot is written back.
type Restore struct {
	Strategy string   `yaml:"strategy"` // overwrite | merge | missing-only
	Pre      []string `yaml:"pre"`      // run before writing files
	Post     []string `yaml:"post"`     // run after writing files
}

// Secrets controls redaction of credentials before they enter the vault.
type Secrets struct {
	Enabled  *bool    `yaml:"enabled"`
	Patterns []string `yaml:"patterns"`
}

// DefaultSecretPatterns is used when a profile does not declare its own.
var DefaultSecretPatterns = []string{
	`(?i)^(api[_-]?key|token|access[_-]?token|auth[_-]?token|secret|client[_-]?secret|password|passwd|pwd|credential)$`,
}

// RedactionEnabled reports whether secrets should be masked for this app.
func (m *Manifest) RedactionEnabled() bool {
	return m.Secrets.Enabled == nil || *m.Secrets.Enabled
}

// SecretPatterns returns the compiled key-name patterns to redact.
func (m *Manifest) SecretPatterns() []*regexp.Regexp {
	raw := m.Secrets.Patterns
	if len(raw) == 0 {
		raw = DefaultSecretPatterns
	}
	out := make([]*regexp.Regexp, 0, len(raw))
	for _, p := range raw {
		if re, err := regexp.Compile(p); err == nil {
			out = append(out, re)
		}
	}
	return out
}

// Strategy returns the effective restore strategy.
func (m *Manifest) Strategy() string {
	switch strings.ToLower(strings.TrimSpace(m.Restore.Strategy)) {
	case "merge":
		return "merge"
	case "missing-only", "missing", "skip-existing":
		return "missing-only"
	default:
		return "overwrite"
	}
}

// Load reads and validates a profile from disk.
func Load(path string) (*Manifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m, err := Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	m.Origin = path
	m.Raw = raw
	return m, nil
}

// Parse decodes and validates a profile from bytes.
func Parse(raw []byte) (*Manifest, error) {
	var m Manifest
	// YAML is a superset of JSON, so one decoder covers both syntaxes and the
	// JSON form stays a first-class option for people who generate profiles
	// from code.
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("invalid profile (YAML or JSON): %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// Validate reports schema problems that would make the profile unusable.
func (m *Manifest) Validate() error {
	if m.ID == "" {
		return fmt.Errorf("field `id` is required")
	}
	if !idPattern.MatchString(m.ID) {
		return fmt.Errorf("field `id` must be lowercase alphanumeric with . _ - (got %q)", m.ID)
	}
	if m.Name == "" {
		m.Name = m.ID
	}
	for i, f := range m.Sources.Files {
		if strings.TrimSpace(f.From) == "" {
			return fmt.Errorf("sources.files[%d]: field `from` is required", i)
		}
	}
	for i, r := range m.Sources.Registry {
		if strings.TrimSpace(r.Key) == "" {
			return fmt.Errorf("sources.registry[%d]: field `key` is required", i)
		}
	}
	for i, c := range m.Sources.Commands {
		if strings.TrimSpace(c.Run) == "" {
			return fmt.Errorf("sources.commands[%d]: field `run` is required", i)
		}
		if c.Name == "" {
			m.Sources.Commands[i].Name = fmt.Sprintf("command-%d", i+1)
		}
	}
	for _, p := range m.Secrets.Patterns {
		if _, err := regexp.Compile(p); err != nil {
			return fmt.Errorf("secrets.patterns: invalid regexp %q: %w", p, err)
		}
	}
	for _, p := range append(append([]string{}, m.Restore.Pre...), m.Restore.Post...) {
		if strings.TrimSpace(p) == "" {
			return fmt.Errorf("restore.pre/post: empty command")
		}
	}
	if len(m.Sources.Files) == 0 && len(m.Sources.Registry) == 0 && len(m.Sources.Commands) == 0 {
		return fmt.Errorf("profile declares no sources; add at least one of files / registry / commands")
	}
	return nil
}

// Unmarshal decodes arbitrary YAML into v. Front ends that need to edit a
// profile as a document rather than as this struct use it.
func Unmarshal(raw []byte, v any) error { return yaml.Unmarshal(raw, v) }

// Marshal encodes v as YAML.
func Marshal(v any) ([]byte, error) { return yaml.Marshal(v) }

// HasDetect reports whether the profile can self-detect installation.
func (m *Manifest) HasDetect() bool {
	return len(m.Detect.Exe) > 0 || len(m.Detect.Paths) > 0 || len(m.Detect.Registry) > 0
}
