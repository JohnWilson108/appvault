//go:build windows

package sources

import (
	"encoding/binary"
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

// registryApps reads the Programs and Features inventory straight from the
// Uninstall keys — the same source BCUninstaller and UniGetUI call "registry".
// It is done in-process instead of by shelling out to reg.exe: the scan runs
// inside a GUI window, and a command that pops a console or needs a specific
// PATH is a support ticket waiting to happen.
func registryApps() ([]App, string, bool) {
	type root struct {
		hive syscall.Handle
		path string
		view uint32
	}
	roots := []root{
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, syscall.KEY_WOW64_64KEY},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, syscall.KEY_WOW64_32KEY},
		{syscall.HKEY_CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, 0},
	}

	seen := map[string]bool{}
	var out []App
	readable := 0
	for _, r := range roots {
		keys, err := enumSubkeys(r.hive, r.path, r.view)
		if err != nil {
			continue
		}
		readable++
		for _, key := range keys {
			app, ok := readUninstallEntry(r.hive, r.path+`\`+key, key, r.view)
			if !ok {
				continue
			}
			norm := strings.ToLower(app.Name)
			if seen[norm] {
				continue
			}
			seen[norm] = true
			out = append(out, app)
		}
	}
	if readable == 0 {
		return nil, "注册表不可读（权限不足）", false
	}
	return out, fmt.Sprintf("Uninstall 键 · %d 个程序", len(out)), true
}

func openKey(hive syscall.Handle, path string, view uint32) (syscall.Handle, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(hive, p, 0, syscall.KEY_READ|view, &h); err != nil {
		return 0, err
	}
	return h, nil
}

func enumSubkeys(hive syscall.Handle, path string, view uint32) ([]string, error) {
	h, err := openKey(hive, path, view)
	if err != nil {
		return nil, err
	}
	defer syscall.RegCloseKey(h)

	var subkeys, maxLen uint32
	if err := syscall.RegQueryInfoKey(h, nil, nil, nil, &subkeys, &maxLen, nil, nil, nil, nil, nil, nil); err != nil {
		return nil, err
	}
	if subkeys == 0 {
		return nil, nil
	}
	buf := make([]uint16, maxLen+1)
	out := make([]string, 0, subkeys)
	for i := uint32(0); i < subkeys; i++ {
		n := uint32(len(buf))
		if err := syscall.RegEnumKeyEx(h, i, &buf[0], &n, nil, nil, nil, nil); err != nil {
			continue
		}
		if n == 0 {
			continue
		}
		out = append(out, syscall.UTF16ToString(buf[:n]))
	}
	return out, nil
}

func readUninstallEntry(hive syscall.Handle, path, keyName string, view uint32) (App, bool) {
	h, err := openKey(hive, path, view)
	if err != nil {
		return App{}, false
	}
	defer syscall.RegCloseKey(h)

	name := readString(h, "DisplayName")
	if name == "" {
		return App{}, false
	}
	// Same exclusions a bulk uninstaller applies: updates, patches, Microsoft
	// Visual C++ style parent-key children and system components are not
	// applications anyone wants to back up.
	if dword(h, "SystemComponent") == 1 {
		return App{}, false
	}
	if readString(h, "ParentKeyName") != "" {
		return App{}, false
	}
	switch strings.ToLower(readString(h, "ReleaseType")) {
	case "update", "hotfix", "security update", "servicepack":
		return App{}, false
	}
	if isKBEntry(name, keyName) {
		return App{}, false
	}

	return App{
		Name:      name,
		Version:   readString(h, "DisplayVersion"),
		ID:        keyName,
		Publisher: readString(h, "Publisher"),
		Location:  readString(h, "InstallLocation"),
	}, true
}

// isKBEntry filters Windows patches: "Security Update for Windows (KB5031234)".
func isKBEntry(name, keyName string) bool {
	up := strings.ToUpper(name + " " + keyName)
	i := strings.Index(up, "KB")
	if i < 0 {
		return false
	}
	digits := 0
	for _, r := range up[i+2:] {
		if r >= '0' && r <= '9' {
			digits++
			continue
		}
		break
	}
	return digits >= 6
}

// readString returns a REG_SZ / REG_EXPAND_SZ value, or "" when absent.
func readString(h syscall.Handle, name string) string {
	raw, typ, ok := readValue(h, name)
	if !ok || len(raw) < 2 {
		return ""
	}
	if typ != syscall.REG_SZ && typ != syscall.REG_EXPAND_SZ {
		return ""
	}
	u16 := unsafe.Slice((*uint16)(unsafe.Pointer(&raw[0])), len(raw)/2)
	return syscall.UTF16ToString(u16)
}

func dword(h syscall.Handle, name string) uint32 {
	raw, typ, ok := readValue(h, name)
	if !ok || typ != syscall.REG_DWORD || len(raw) < 4 {
		return 0
	}
	return binary.LittleEndian.Uint32(raw)
}

func readValue(h syscall.Handle, name string) ([]byte, uint32, bool) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, 0, false
	}
	var typ, size uint32
	if err := syscall.RegQueryValueEx(h, p, nil, &typ, nil, &size); err != nil {
		return nil, 0, false
	}
	if size == 0 {
		return nil, 0, false
	}
	buf := make([]byte, size)
	if err := syscall.RegQueryValueEx(h, p, nil, &typ, &buf[0], &size); err != nil {
		return nil, 0, false
	}
	return buf[:size], typ, true
}
