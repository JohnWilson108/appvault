package cli

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// fileExists reports whether a path exists.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// templatize rewrites an absolute path back into a %VAR% template so a
// scaffolded profile stays portable across machines.
func templatize(path string) string {
	pairs := [][2]string{
		{"LOCALAPPDATA", os.Getenv("LOCALAPPDATA")},
		{"APPDATA", os.Getenv("APPDATA")},
		{"PROGRAMDATA", os.Getenv("PROGRAMDATA")},
		{"USERPROFILE", os.Getenv("USERPROFILE")},
	}
	clean := filepath.Clean(path)
	for _, p := range pairs {
		if p[1] == "" {
			continue
		}
		root := filepath.Clean(p[1])
		if clean == root {
			return "%" + p[0] + "%"
		}
		if len(clean) > len(root) && filepath.ToSlash(clean[:len(root)+1]) == filepath.ToSlash(root)+"/" {
			rel := clean[len(root)+1:]
			return "%" + p[0] + "%\\" + rel
		}
	}
	return clean
}

// candidates looks for directories whose name contains the profile id.
func candidates(id string) []string {
	roots := []string{
		os.Getenv("APPDATA"),
		os.Getenv("LOCALAPPDATA"),
		os.Getenv("PROGRAMDATA"),
		os.Getenv("USERPROFILE"),
	}
	needle := strings.ToLower(id)
	seen := map[string]bool{}
	var out []string
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || !strings.Contains(strings.ToLower(e.Name()), needle) {
				continue
			}
			full := filepath.Join(root, e.Name())
			key := strings.ToLower(full)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, full)
		}
	}
	sort.Strings(out)
	return out
}

func validID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

func shorten(s string, n int) string {
	if displayWidth(s) <= n {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 && displayWidth(string(runes))+1 > n {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}
