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
	// <add key="Password" value="hunter2" /> in app.config style XML
	xmlTagRe = regexp.MustCompile(`<[A-Za-z_:][^<>]*>`)
	// "Password"="hunter2" in an exported .reg file
	regSecretRe = regexp.MustCompile(`"([^"]+)"=("?)`)
)

var xmlExts = map[string]bool{
	".xml": true, ".config": true, ".xaml": true, ".plist": true,
	".csproj": true, ".props": true, ".targets": true, ".resx": true,
}

var textExts = map[string]bool{
	".json": true, ".jsonc": true, ".ini": true, ".cfg": true, ".conf": true,
	".yaml": true, ".yml": true, ".toml": true, ".txt": true, ".properties": true,
	".xml": true, ".config": true, ".xaml": true, ".plist": true, ".resx": true,
	".env": true, ".list": true, ".md": true, ".ps1": true,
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
	if xmlExts[extOf(name)] {
		if out, ok := maskXML(content, patterns); ok {
			content = out
			changed = true
		}
	}
	return content, changed || changedINI
}

func extOf(name string) string {
	dot := strings.LastIndex(name, ".")
	if dot < 0 {
		return ""
	}
	return strings.ToLower(name[dot:])
}

var xmlAttrRe = regexp.MustCompile(`(?i)(?:^|\s)(key|name|value)\s*=\s*"([^"]*)"`)

// maskXML handles the .NET style <add key="Password" value="hunter2" /> shape,
// where the secret sits in a sibling attribute rather than after a colon.
func maskXML(content []byte, patterns []*regexp.Regexp) ([]byte, bool) {
	changed := false
	out := xmlTagRe.ReplaceAllFunc(content, func(tag []byte) []byte {
		attrs := map[string]string{}
		for _, m := range xmlAttrRe.FindAllSubmatch(tag, -1) {
			attrs[strings.ToLower(string(m[1]))] = string(m[2])
		}
		name, ok := attrs["key"]
		if !ok {
			name = attrs["name"]
		}
		val, hasVal := attrs["value"]
		if name == "" || !hasVal || val == "" || val == MaskedValue || !matchesAny(patterns, name) {
			return tag
		}
		changed = true
		return replaceAttr(tag, "value", MaskedValue)
	})
	return out, changed
}

func replaceAttr(tag []byte, attr, value string) []byte {
	re := regexp.MustCompile(`(?i)((?:^|\s)` + attr + `\s*=\s*")[^"]*(")`)
	return re.ReplaceAll(tag, []byte("${1}"+value+"${2}"))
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
	if key == "" {
		return false
	}
	for _, re := range patterns {
		if re.MatchString(key) {
			return true
		}
	}
	// Settings rarely spell a secret as a bare word: apiToken, access_token,
	// dbPassword. Test the individual words too.
	parts := splitKey(key)
	if len(parts) > 1 {
		for _, part := range parts {
			for _, re := range patterns {
				if re.MatchString(part) {
					return true
				}
			}
		}
	}
	return false
}

// splitKey breaks identifier-style keys into words: apiToken -> api, Token;
// access_token -> access, token; Db.Password -> Db, Password.
func splitKey(key string) []string {
	var parts []string
	var cur []rune
	runes := []rune(key)
	for i, r := range runes {
		separator := r == '_' || r == '-' || r == '.' || r == ' '
		if separator {
			if len(cur) > 0 {
				parts = append(parts, string(cur))
				cur = nil
			}
			continue
		}
		if i > 0 && r >= 'A' && r <= 'Z' {
			prev := runes[i-1]
			if prev >= 'a' && prev <= 'z' {
				parts = append(parts, string(cur))
				cur = nil
			}
		}
		cur = append(cur, r)
	}
	if len(cur) > 0 {
		parts = append(parts, string(cur))
	}
	return parts
}

func looksBinary(content []byte) bool {
	head := content
	if len(head) > 512 {
		head = head[:512]
	}
	return bytes.IndexByte(head, 0) >= 0
}
