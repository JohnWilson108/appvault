//go:build windows

// Package shortcut creates the desktop shortcut that gives the exe a place in
// the taskbar and the Start menu with the AppVault icon.
package shortcut

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// createShortcut writes a .lnk on the desktop (falling back to the Start menu)
// through WScript.Shell, which every Windows install has.
// Create writes the .lnk and returns the path it used.
func Create(target string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, _ = filepath.Abs(exe)

	var candidates []string
	if strings.TrimSpace(target) != "" {
		candidates = []string{target}
	} else {
		if home, herr := os.UserHomeDir(); herr == nil {
			candidates = append(candidates, filepath.Join(home, "Desktop", "AppVault.lnk"))
		}
		if appdata := os.Getenv("APPDATA"); appdata != "" {
			candidates = append(candidates,
				filepath.Join(appdata, "Microsoft", "Windows", "Start Menu", "Programs", "AppVault.lnk"))
		}
	}

	for _, p := range candidates {
		if fi, serr := os.Stat(filepath.Dir(p)); serr != nil || !fi.IsDir() {
			continue
		}
		script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$w = New-Object -ComObject WScript.Shell
$s = $w.CreateShortcut('%s')
$s.TargetPath = '%s'
$s.WorkingDirectory = '%s'
$s.IconLocation = '%s,0'
$s.Description = 'AppVault - 软件配置备份'
$s.Save()
Write-Output '%s'`,
			psQuote(p), psQuote(exe), psQuote(filepath.Dir(exe)), psQuote(exe), psQuote(p))
		out, cerr := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive",
			"-ExecutionPolicy", "Bypass", "-Command", script).Output()
		if cerr != nil {
			continue
		}
		return trimOut(string(out)), nil
	}
	return "", errors.New("没有找到可以写快捷方式的位置（桌面或开始菜单）")
}

// psQuote escapes a value for a single-quoted PowerShell string.
func psQuote(s string) string { return strings.ReplaceAll(s, "'", "''") }

func trimOut(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "\ufeff")
	return s
}
