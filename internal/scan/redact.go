package scan

import (
	"bytes"
	"regexp"
	"strings"
)

// MaskedValue replaces a credential before it is written into the vault.
const MaskedValue = "***REDACTED***"

var (
	// "apiKey": "sk-xxx"  and  "token":"abc"
	jsonSecretRe = regexp.MustCompile(`"([^"]+)"(\s*:\s*)"([^"]*)"`)
	// apiKey=sk-xxx  and  password: hunter2
	iniSecretRe = regexp.MustCompile(`(?m)^([ \t]*)([A-Za-z0-9_.\-]+)([ \t]*[=:][ \t]*)([^\r\n]+)$`)
)

var textExts = map[string]bool{
	".json": true, ".jsonc": true, ".ini": true, ".cfg": true, ".conf": true,
	".yaml": true, ".yml": true, ".toml": true, ".txt": true, ".properties": true,
	".xml": true, ".env": true, ".list": true, ".md": true, ".ps1": true,
	".sh": true, ".bat": true, ".cmd": true, ".csv": true, ".log": true,
}

// IsText reports whether a file name has a known text extension.
func IsText(name string) bool {
	dot := strings.LastIndex(name, ".")
	if dot < 0 {
		return false
	}
	return textExts[strings.ToLower(name[dot:])]
}

// Redact masks values whose key matches one of patterns. It reports whether the
// content changed. Binary content and unknown extensions are returned as-is.
func Redact(name string, content []byte, patterns []*regexp.Regexp) ([]byte, bool) {
	if len(patterns) == 0 || !IsText(name) || looksBinary(content) {
		return content, false
	}
	out, changed := maskJSON(content, patterns)
	if changed {
		content = out
	}
	out, changedINI := maskINI(content, patterns)
	if changedINI {
		content = out
	}
	return content, changed || changedINI
}

func maskJSON(content []byte, patterns []*regexp.Regexp) ([]byte, bool) {
	changed := false
	out := jsonSecretRe.ReplaceAllFunc(content, func(m []byte) []byte {
		sm := jsonSecretRe.FindSubmatch(m)
		if len(sm) < 4 {
			return m
		}
		key := string(sm[1])
		val := string(sm[3])
		if val == "" || val == MaskedValue || !matchesAny(patterns, key) {
			return m
		}
		changed = true
		var b bytes.Buffer
		b.WriteString(`"`)
		b.WriteString(key)
		b.WriteString(`"`)
		b.Write(sm[2])
		b.WriteString(`"`)
		b.WriteString(MaskedValue)
		b.WriteString(`"`)
		return b.Bytes()
	})
	return out, changed
}

func maskINI(content []byte, patterns []*regexp.Regexp) ([]byte, bool) {
	changed := false
	out := iniSecretRe.ReplaceAllFunc(content, func(m []byte) []byte {
		sm := iniSecretRe.FindSubmatch(m)
		if len(sm) < 5 {
			return m
		}
		key := string(sm[2])
		val := string(sm[4])
		if val == "" || val == MaskedValue || !matchesAny(patterns, key) {
			return m
		}
		changed = true
		var b bytes.Buffer
		b.Write(sm[1])
		b.WriteString(key)
		b.Write(sm[3])
		b.WriteString(MaskedValue)
		return b.Bytes()
	})
	return out, changed
}

func matchesAny(patterns []*regexp.Regexp, key string) bool {
	key = strings.TrimSpace(key)
	for _, re := range patterns {
		if re.MatchString(key) {
			return true
		}
	}
	return false
}

func looksBinary(content []byte) bool {
	head := content
	if len(head) > 512 {
		head = head[:512]
	}
	return bytes.IndexByte(head, 0) >= 0
}
