// Package lint reads a configuration file the same way the application that
// owns it would, and reports what is wrong in a form a person can act on.
//
// Everything here is offline and dependency-free: it is the first pass of the
// audit, and it is the only pass when no AI key is configured.
package lint

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// Severity ranks how much a finding matters.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
	SeverityInfo    = "info"
)

// Issue is one finding.
type Issue struct {
	Line     int    `json:"line,omitempty"`
	Column   int    `json:"column,omitempty"`
	Severity string `json:"severity"`
	Code     string `json:"code,omitempty"` // stable id, e.g. json/trailing-comma
	Message  string `json:"message"`
	Fix      string `json:"fix,omitempty"`
}

// Stats is the shape of the file, shown next to the findings.
type Stats struct {
	Bytes  int `json:"bytes"`
	Lines  int `json:"lines"`
	Keys   int `json:"keys"`   // keys found at the top level
	Unique int `json:"unique"` // distinct top-level keys
}

// Report is the result of one check.
type Report struct {
	File     string  `json:"file"`
	Lang     string  `json:"lang"`
	OK       bool    `json:"ok"`
	Issues   []Issue `json:"issues"`
	Stats    Stats   `json:"stats"`
	Summary  string  `json:"summary"`
	Checked  bool    `json:"checked"` // false when the format has no real parser
	Encoding string  `json:"encoding"`
}

// Language guesses the config format from the file name, then from the content.
func Language(name, content string) string {
	lower := strings.ToLower(name)
	base := lower
	if i := strings.LastIndexAny(lower, `/\`); i >= 0 {
		base = lower[i+1:]
	}
	switch base {
	case ".gitconfig", ".npmrc", ".editorconfig", ".yarnrc", "config", "settings":
		return "ini"
	}
	ext := ""
	if i := strings.LastIndex(base, "."); i >= 0 {
		ext = base[i:]
	}
	switch ext {
	case ".json", ".jsonc", ".json5", ".code-workspace", ".sublime-settings", ".sublime-keymap":
		return "json"
	case ".yaml", ".yml":
		return "yaml"
	case ".xml", ".xaml", ".config", ".csproj", ".plist", ".resx", ".nuspec", ".svg", ".xsd", ".manifest":
		return "xml"
	case ".toml":
		return "toml"
	case ".reg":
		return "reg"
	case ".ini", ".cfg", ".conf", ".properties", ".editorconfig", ".desktop", ".inf", ".url":
		return "ini"
	}
	trimmed := strings.TrimSpace(content)
	switch {
	case strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "["):
		return "json"
	case strings.HasPrefix(trimmed, "<?xml") || strings.HasPrefix(trimmed, "<"):
		return "xml"
	case strings.HasPrefix(trimmed, "Windows Registry Editor Version"):
		return "reg"
	}
	return "text"
}

// Check inspects one file.
func Check(name, content string) Report {
	lang := Language(name, content)
	rep := Report{
		File:   name,
		Lang:   lang,
		Issues: []Issue{},
		Stats: Stats{
			Bytes: len(content),
			Lines: countLines(content),
		},
		Encoding: "utf-8",
	}

	if enc, problem := checkEncoding(content); problem != nil {
		rep.Encoding = enc
		rep.Issues = append(rep.Issues, *problem)
	} else {
		content = strings.TrimPrefix(content, "\ufeff")
	}

	switch lang {
	case "json":
		rep.Checked = true
		checkJSON(&rep, content)
	case "yaml":
		rep.Checked = true
		checkYAML(&rep, content)
	case "xml":
		rep.Checked = true
		checkXML(&rep, content)
	case "ini":
		rep.Checked = true
		checkINI(&rep, content, false)
	case "reg":
		rep.Checked = true
		checkINI(&rep, content, true)
	case "toml":
		checkTOML(&rep, content)
	default:
		addIssue(&rep, SeverityInfo, "text/unknown-format", 0,
			"这个扩展名没有可用的解析器，只做了编码检查。", "")
	}

	sort.SliceStable(rep.Issues, func(i, j int) bool {
		a, b := rep.Issues[i], rep.Issues[j]
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return rank(a.Severity) < rank(b.Severity)
	})
	rep.OK = !hasSeverity(rep.Issues, SeverityError)
	rep.Summary = summarize(rep)
	return rep
}

// ── helpers ─────────────────────────────────────────────────────────────

func rank(s string) int {
	switch s {
	case SeverityError:
		return 0
	case SeverityWarning:
		return 1
	default:
		return 2
	}
}

func addIssue(rep *Report, sev, code string, line int, msg, fix string) {
	rep.Issues = append(rep.Issues, Issue{Severity: sev, Code: code, Line: line, Message: msg, Fix: fix})
}

func hasSeverity(list []Issue, sev string) bool {
	for _, i := range list {
		if i.Severity == sev {
			return true
		}
	}
	return false
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

// lineOf turns a byte offset into a 1-based line number.
func lineOf(content string, offset int) int {
	if offset < 0 {
		return 0
	}
	if offset > len(content) {
		offset = len(content)
	}
	return strings.Count(content[:offset], "\n") + 1
}

func lineText(content string, line int) string {
	lines := strings.Split(content, "\n")
	if line < 1 || line > len(lines) {
		return ""
	}
	return strings.TrimSpace(lines[line-1])
}

func checkEncoding(content string) (string, *Issue) {
	if strings.HasPrefix(content, "\ufeff") {
		return "utf-8-bom", &Issue{
			Severity: SeverityWarning,
			Code:     "encoding/bom",
			Line:     1,
			Message:  "文件开头有 BOM。多数程序能读，但个别解析器会因此报「意外的字符」。",
			Fix:      "用 UTF-8 无 BOM 保存，或者直接忽略（不影响 Windows 上的大多数软件）。",
		}
	}
	if bytes.HasPrefix([]byte(content), []byte{0xFF, 0xFE}) || bytes.HasPrefix([]byte(content), []byte{0xFE, 0xFF}) {
		return "utf-16", &Issue{
			Severity: SeverityError,
			Code:     "encoding/utf16",
			Message:  "文件是 UTF-16 编码，按 UTF-8 读取会得到乱码。",
			Fix:      "转成 UTF-8 再编辑，或者用应用自己的界面修改。",
		}
	}
	if !utf8.ValidString(content) {
		return "binary", &Issue{
			Severity: SeverityError,
			Code:     "encoding/not-utf8",
			Message:  "内容不是合法的 UTF-8 文本，可能其实是二进制文件。",
			Fix:      "确认这是配置文件；如果是数据库类文件，别用文本编辑器改。",
		}
	}
	return "utf-8", nil
}

func summarize(rep Report) string {
	errs, warns := 0, 0
	for _, i := range rep.Issues {
		switch i.Severity {
		case SeverityError:
			errs++
		case SeverityWarning:
			warns++
		}
	}
	if errs == 0 && warns == 0 {
		if !rep.Checked {
			return fmt.Sprintf("%s 格式，没有解析器，编码正常。", strings.ToUpper(rep.Lang))
		}
		return fmt.Sprintf("%s 语法正确，没有发现明显问题。", strings.ToUpper(rep.Lang))
	}
	parts := []string{}
	if errs > 0 {
		parts = append(parts, fmt.Sprintf("%d 处错误", errs))
	}
	if warns > 0 {
		parts = append(parts, fmt.Sprintf("%d 处可疑", warns))
	}
	head := strings.Join(parts, "、")
	if rep.Checked {
		return fmt.Sprintf("%s 里发现 %s，应用很可能读不进去或者只读到一部分。", strings.ToUpper(rep.Lang), head)
	}
	return fmt.Sprintf("发现 %s，建议人工确认。", head)
}
