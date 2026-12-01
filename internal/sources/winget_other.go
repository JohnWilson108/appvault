//go:build !windows

package sources

import "time"

func wingetApps(timeout time.Duration) ([]App, string, bool) {
	return nil, "winget 仅在 Windows 上可用", false
}
