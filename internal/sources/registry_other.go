//go:build !windows

package sources

func registryApps() ([]App, string, bool) {
	return nil, "注册表仅在 Windows 上可用", false
}
