package manifest

import (
	"regexp"
	"strings"
	"sync"
)

var globCache sync.Map

// MatchGlob reports whether the slash-separated relative name matches pattern.
// Supported syntax: `*` (within a segment), `?` (one character), `**`
// (any number of segments). Matching is case-insensitive, matching Windows
// filesystem semantics. A pattern without a slash matches a basename at any
// depth, so `*.log` covers `logs/app.log`.
func MatchGlob(pattern, name string) bool {
	p := strings.ReplaceAll(pattern, "\\", "/")
	n := strings.ReplaceAll(name, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	if p == "" {
		return false
	}
	return compileGlob(p).MatchString(n)
}

// MatchAny reports whether name matches at least one pattern.
func MatchAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if MatchGlob(p, name) {
			return true
		}
	}
	return false
}

func compileGlob(p string) *regexp.Regexp {
	if v, ok := globCache.Load(p); ok {
		return v.(*regexp.Regexp)
	}
	prefix := "^"
	if !strings.Contains(p, "/") {
		prefix = `^(?:.*/)?`
	}
	re, err := regexp.Compile("(?i)" + prefix + globToRegexp(p) + "$")
	if err != nil { // unreachable for well-formed patterns; fall back to literal
		re = regexp.MustCompile("(?i)^" + regexp.QuoteMeta(p) + "$")
	}
	globCache.Store(p, re)
	return re
}

func globToRegexp(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch c {
		case '*':
			if i+1 < len(p) && p[i+1] == '*' {
				i++
				if i+1 < len(p) && p[i+1] == '/' {
					i++
					b.WriteString(`(?:.*/)?`)
				} else {
					b.WriteString(`.*`)
				}
			} else {
				b.WriteString(`[^/]*`)
			}
		case '?':
			b.WriteString(`[^/]`)
		case '/':
			b.WriteString(`/`)
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	if strings.HasSuffix(p, "/") {
		b.WriteString(`.*`)
	}
	return b.String()
}
