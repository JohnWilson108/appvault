//go:build !windows

package sources

// storeApps is Windows-only: MSIX is a Windows package format. Other platforms
// report themselves unavailable so the caller shows a note instead of an empty
// source that looks broken.
func storeApps(Roots) ([]App, string, bool) {
	return nil, "MSIX 只在 Windows 上有", false
}
