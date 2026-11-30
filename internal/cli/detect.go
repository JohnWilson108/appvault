package cli

import (
	"os"
	"os/exec"
	"path/filepath"

	"github.com/appvault/appvault/internal/manifest"
	"github.com/appvault/appvault/internal/reg"
	"github.com/appvault/appvault/internal/vars"
)

// detect reports whether an application looks installed on this machine and
// where it was found. Profiles without a detect block fall back to checking
// their sources.
func detect(m *manifest.Manifest) (bool, string) {
	for _, exe := range m.Detect.Exe {
		if p, err := exec.LookPath(exe); err == nil {
			return true, p
		}
	}
	for _, p := range m.Detect.Paths {
		full := vars.Expand(p)
		if _, err := os.Stat(full); err == nil {
			return true, full
		}
	}
	for _, k := range m.Detect.Registry {
		if reg.Exists(k) {
			return true, "registry " + k
		}
	}
	if m.HasDetect() {
		return false, ""
	}
	for _, f := range m.Sources.Files {
		full := vars.Expand(f.From)
		if _, err := os.Stat(full); err == nil {
			return true, full
		}
	}
	for _, r := range m.Sources.Registry {
		if reg.Exists(r.Key) {
			return true, "registry " + r.Key
		}
	}
	return false, ""
}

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
