//go:build !windows

package app

import "errors"

// runWindow is Windows-only: the embedded engine is WebView2. Elsewhere the
// browser path is the honest answer.
func runWindow(url, size string) error {
	return errors.New("窗口模式只在 Windows 上提供；这里请用 appvault gui 走浏览器")
}
