//go:build !windows

package shortcut

import "errors"

// Create is only implemented for Windows; elsewhere the user makes their own
// launcher.
func Create(string) (string, error) {
	return "", errors.New("快捷方式只在 Windows 上创建；macOS / Linux 请自己做一个 .desktop 或 .app")
}
