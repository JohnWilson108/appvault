// Package vars expands Windows path templates used in profiles.
package vars

import (
	"os"
	"regexp"
	"strings"
)

var percentRe = regexp.MustCompile(`%([^%\\/]+)%`)
var braceRe = regexp.MustCompile(`\{([a-z_]+)\}`)

// Expand resolves %ENVVAR% and a leading ~ against the current machine.
// Unknown variables are left untouched so the caller can report them.
func Expand(s string) string {
	return ExpandWith(s, nil)
}

// ExpandWith resolves %ENVVAR% plus any {placeholder} in extra.
func ExpandWith(s string, extra map[string]string) string {
	s = percentRe.ReplaceAllStringFunc(s, func(m string) string {
		name := m[1 : len(m)-1]
		if v, ok := os.LookupEnv(name); ok && v != "" {
			return v
		}
		if v, ok := extra[name]; ok {
			return v
		}
		return m
	})
	if len(extra) > 0 {
		s = braceRe.ReplaceAllStringFunc(s, func(m string) string {
			key := m[1 : len(m)-1]
			if v, ok := extra[key]; ok {
				return v
			}
			return m
		})
	}
	if strings.HasPrefix(s, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			s = home + s[1:]
		}
	}
	return s
}

// Unresolved returns the %VAR% tokens in s that could not be expanded.
func Unresolved(s string) []string {
	var out []string
	for _, m := range percentRe.FindAllString(s, -1) {
		name := m[1 : len(m)-1]
		if v, ok := os.LookupEnv(name); !ok || v == "" {
			out = append(out, name)
		}
	}
	return out
}
