//go:build windows

package sources

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// wingetPath finds winget even when the GUI process was started before the
// App Execution Alias ever resolved.
func wingetPath() (string, error) {
	if p, err := exec.LookPath("winget.exe"); err == nil {
		return p, nil
	}
	p := filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WindowsApps", "winget.exe")
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("winget not found")
}

// wingetApps runs `winget list` once. It is the only detector that shells out:
// winget keeps its inventory in SQLite databases and exposes no documented file
// format, so the table is the interface.
func wingetApps(timeout time.Duration) ([]App, string, bool) {
	exe, err := wingetPath()
	if err != nil {
		return nil, "没有安装 winget", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, exe, "list", "--accept-source-agreements", "--disable-interactivity")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = nil
	if err := cmd.Run(); err != nil && stdout.Len() == 0 {
		if ctx.Err() != nil {
			return nil, fmt.Sprintf("winget 超时（%s）", timeout), false
		}
		return nil, "winget 调用失败：" + err.Error(), false
	}

	apps := parseWinget(stdout.String())
	if len(apps) == 0 {
		return nil, "winget 没有返回可解析的列表", false
	}
	return apps, fmt.Sprintf("winget list · %d 个包", len(apps)), true
}
