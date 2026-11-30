// Package reg wraps reg.exe for exporting and importing registry keys.
package reg

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Exe returns the path to reg.exe.
func Exe() (string, error) {
	if p, err := exec.LookPath("reg.exe"); err == nil {
		return p, nil
	}
	if root := os.Getenv("SystemRoot"); root != "" {
		p := filepath.Join(root, "System32", "reg.exe")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("reg.exe not found")
}

// NormalizeKey expands the common short hives to full names.
func NormalizeKey(key string) string {
	k := strings.TrimSpace(key)
	up := strings.ToUpper(k)
	for _, pair := range [][2]string{
		{`HKCU\`, `HKEY_CURRENT_USER\`},
		{`HKLM\`, `HKEY_LOCAL_MACHINE\`},
		{`HKCR\`, `HKEY_CLASSES_ROOT\`},
		{`HKU\`, `HKEY_USERS\`},
		{`HKCC\`, `HKEY_CURRENT_CONFIG\`},
	} {
		if strings.HasPrefix(up, pair[0]) {
			return pair[1] + k[len(pair[0]):]
		}
	}
	return k
}

// Exists reports whether a key can be opened.
func Exists(key string) bool {
	exe, err := Exe()
	if err != nil {
		return false
	}
	cmd := exec.Command(exe, "query", NormalizeKey(key))
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Run() == nil
}

// Export writes key to outPath (.reg, UTF-16LE as produced by reg.exe).
func Export(key, outPath string) error {
	exe, err := Exe()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd := exec.Command(exe, "export", NormalizeKey(key), outPath, "/y")
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("reg export %s: %s", key, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// Import loads a .reg file.
func Import(path string) error {
	exe, err := Exe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd := exec.Command(exe, "import", path)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("reg import %s: %s", filepath.Base(path), strings.TrimSpace(stderr.String()))
	}
	return nil
}

// SanitizeName turns a registry key into a portable file name.
func SanitizeName(key string) string {
	k := strings.TrimPrefix(NormalizeKey(key), `HKEY_`)
	repl := strings.NewReplacer(`\`, "_", "/", "_", ":", "_", "*", "_", "?", "_", `"`, "_", "<", "_", ">", "_", "|", "_", " ", "")
	return repl.Replace(k)
}

// ToUTF8 converts a reg.exe export (UTF-16LE with BOM) to UTF-8 text so the
// vault stays diffable. Returns the input unchanged when it is not UTF-16.
func ToUTF8(raw []byte) []byte {
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		raw = raw[2:]
		out := make([]byte, 0, len(raw)/2)
		for i := 0; i+1 < len(raw); i += 2 {
			r := rune(raw[i]) | rune(raw[i+1])<<8
			out = append(out, []byte(string(r))...)
		}
		return out
	}
	return raw
}
