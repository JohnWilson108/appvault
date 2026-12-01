//go:build windows

package sources

import (
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// storeApps lists MSIX packages — the format behind Microsoft Store apps and
// anything installed from an .msix/.appx bundle.
//
// They cannot be found the way classic programs are: there is no Uninstall
// key, no entry in Program Files, and the Start Menu only shows a shell link.
// What exists is a package family folder under %LOCALAPPDATA%\Packages holding
// the per-user data, and a repository key that maps it to the install root and
// the manifest. Both are readable without elevation, which is why this pack
// reads them instead of calling Get-AppxPackage: that cmdlet lives in a module
// that fails to load in a plain Win32 process.
func storeApps(roots Roots) ([]App, string, bool) {
	base := joinIf(roots.LocalAppData, "Packages")
	if base == "" || !Exists(base) {
		return nil, `没有 %LOCALAPPDATA%\Packages`, false
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, "Packages 目录读不出来", false
	}
	repo := storeRepository()
	if len(repo) == 0 {
		return nil, "读不到 AppModel 仓库（注册表里没有 MSIX 记录）", false
	}

	var out []App
	skipped := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		family := e.Name()
		if looksLikeGUID(family) {
			// Hosts such as the file picker are registered under a bare GUID
			// and never keep user settings.
			skipped++
			continue
		}
		pkg, ok := repo[strings.ToLower(family)]
		if !ok || !Exists(pkg.root) {
			skipped++ // 卸载后的残留目录
			continue
		}
		if isSystemRoot(pkg.root) || isRuntimeFamily(family) {
			// Windows' own UI hosts and the runtimes other packages load are
			// not applications: nobody wants their "settings" in a backup.
			skipped++
			continue
		}
		m, ok := loadManifest(pkg)
		if !ok {
			// Without a manifest the package cannot be named or classified,
			// and a list of "Package_8wekyb3d8bbwe" rows helps nobody.
			skipped++
			continue
		}
		// A framework, runtime or resource package has no visual entry
		// point: it is a dependency of real applications, not one itself.
		if m.framework || !m.visual {
			skipped++
			continue
		}

		app := App{
			Name:     friendlyStoreName(family),
			ID:       family,
			Location: pkg.root,
			DataDir:  filepath.Join(base, family),
			Version:  m.version,
		}
		if n := cleanStoreName(m.displayName); n != "" {
			app.Name = n
		}
		app.Publisher = cleanStoreName(m.publisherDisplay)
		if app.Publisher == "" {
			app.Publisher = publisherCN(m.publisher)
		}
		out = append(out, app)
	}

	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	note := fmt.Sprintf("Packages · %d 个应用", len(out))
	if skipped > 0 {
		note += fmt.Sprintf("，跳过 %d 个系统组件、框架包或残留", skipped)
	}
	return out, note, true
}

// storePackage is one record from the AppModel repository.
type storePackage struct {
	full string // PackageFullName
	root string // PackageRootFolder
}

// storeRepository maps package family name -> install root. The key is
// per-user, so it lists exactly the packages registered for this account.
func storeRepository() map[string]storePackage {
	const key = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
	subs, err := enumSubkeys(syscall.HKEY_CURRENT_USER, key, 0)
	if err != nil {
		return nil
	}
	out := make(map[string]storePackage, len(subs))
	for _, full := range subs {
		h, err := openKey(syscall.HKEY_CURRENT_USER, key+`\`+full, 0)
		if err != nil {
			continue
		}
		root := readString(h, "PackageRootFolder")
		syscall.RegCloseKey(h)
		if root == "" {
			continue
		}
		out[strings.ToLower(packageFamily(full))] = storePackage{full: full, root: root}
	}
	return out
}

// packageFamily drops version, architecture and resource id from a full
// package name, leaving the folder name used under %LOCALAPPDATA%\Packages.
func packageFamily(full string) string {
	parts := strings.Split(full, "_")
	if len(parts) < 3 {
		return full
	}
	return parts[0] + "_" + parts[len(parts)-1]
}

// appxManifest is the part of AppxManifest.xml worth reading. Everything else
// in the file describes capabilities and extensions.
type appxManifest struct {
	displayName      string
	publisherDisplay string
	publisher        string
	version          string
	framework        bool
	visual           bool // has an entry point the Start menu can show
}

// loadManifest reads the manifest from the package root. A sparse package such
// as the packaged Edge and some vendor stubs registers a root outside
// WindowsApps and keeps no manifest there, so the registered location under
// %ProgramFiles%\WindowsApps\<PackageFullName> is tried as well.
func loadManifest(pkg storePackage) (*appxManifest, bool) {
	if m := readAppxManifest(filepath.Join(pkg.root, "AppxManifest.xml")); m != nil {
		return m, true
	}
	for _, env := range []string{"ProgramFiles", "ProgramW6432"} {
		base := os.Getenv(env)
		if base == "" {
			continue
		}
		path := filepath.Join(base, "WindowsApps", pkg.full, "AppxManifest.xml")
		if m := readAppxManifest(path); m != nil {
			return m, true
		}
	}
	return nil, false
}

// readAppxManifest parses a manifest, tolerating the namespace variants
// between Windows 10 and 11 by matching on local element names.
func readAppxManifest(path string) *appxManifest {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var doc struct {
		Identity struct {
			Version   string `xml:"Version,attr"`
			Publisher string `xml:"Publisher,attr"`
		} `xml:"Identity"`
		Properties struct {
			DisplayName          string `xml:"DisplayName"`
			PublisherDisplayName string `xml:"PublisherDisplayName"`
			Framework            string `xml:"Framework"`
		} `xml:"Properties"`
		Applications struct {
			Application []struct {
				VisualElements *struct {
					DisplayName string `xml:"DisplayName,attr"`
				} `xml:"VisualElements"`
			} `xml:"Application"`
		} `xml:"Applications"`
	}
	// A manifest is a few kilobytes; anything larger is not one.
	if err := xml.NewDecoder(io.LimitReader(f, 2<<20)).Decode(&doc); err != nil {
		return nil
	}
	m := &appxManifest{
		displayName:      doc.Properties.DisplayName,
		publisherDisplay: doc.Properties.PublisherDisplayName,
		publisher:        doc.Identity.Publisher,
		version:          doc.Identity.Version,
		framework:        strings.EqualFold(strings.TrimSpace(doc.Properties.Framework), "true"),
	}
	for _, a := range doc.Applications.Application {
		if a.VisualElements == nil {
			// A pure COM or service host: it has an <Application> element
			// but nothing a user could launch.
			continue
		}
		m.visual = true
		if m.displayName == "" {
			m.displayName = a.VisualElements.DisplayName
		}
	}
	return m
}

// cleanStoreName rejects the indirections a manifest may use instead of a
// literal name: "ms-resource://…" resolves through the package's resource
// index, which would mean unpacking resources.pri for a label.
func cleanStoreName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "ms-resource:") || strings.HasPrefix(s, "@{") {
		return ""
	}
	return s
}

// publisherCN pulls "Microsoft Corporation" out of
// "CN=Microsoft Corporation, O=Microsoft Corporation, …".
func publisherCN(publisher string) string {
	for _, part := range strings.Split(publisher, ",") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(strings.ToUpper(part), "CN=") {
			return strings.TrimSpace(part[3:])
		}
	}
	return ""
}

// isSystemRoot reports whether a package is part of Windows itself rather than
// something the user installed.
func isSystemRoot(root string) bool {
	windir := strings.ToLower(os.Getenv("WINDIR"))
	if windir == "" {
		windir = `c:\windows`
	}
	return strings.HasPrefix(strings.ToLower(root), windir+`\systemapps\`)
}

// runtimeFamilies are packages Microsoft ships as infrastructure. They declare
// a visual element and an application id, so nothing in the manifest separates
// them from a real app; only the family name does.
var runtimeFamilies = []string{
	"microsoftcorporationii.winappruntime",
	"microsoft.winappruntime",
	"microsoft.windowsappruntime",
	"microsoft.vclibs",
	"microsoft.net.native",
	"microsoft.ui.xaml",
	"microsoft.services.store",
	"microsoft.desktopappinstaller",
}

// isRuntimeFamily matches those infrastructure packages by family prefix.
func isRuntimeFamily(family string) bool {
	f := strings.ToLower(family)
	for _, prefix := range runtimeFamilies {
		if strings.HasPrefix(f, prefix) {
			return true
		}
	}
	return false
}

// friendlyStoreName turns "Microsoft.WindowsTerminal_8wekyb3d8bbwe" into
// "Windows Terminal" for the rare package whose manifest cannot be read. The
// family name is a reverse-domain id, so the last segment is the product.
func friendlyStoreName(family string) string {
	name := family
	if i := strings.LastIndex(name, "_"); i > 0 {
		name = name[:i]
	}
	for _, prefix := range []string{"Microsoft.", "MicrosoftCorporationII.", "MicrosoftWindows.", "Windows."} {
		if strings.HasPrefix(name, prefix) && len(name) > len(prefix) {
			name = strings.TrimPrefix(name, prefix)
			break
		}
	}
	if i := strings.LastIndex(name, "."); i > 0 && len(name)-i > 3 {
		name = name[i+1:]
	}
	var b strings.Builder
	for i, r := range name {
		if i > 0 && r >= 'A' && r <= 'Z' {
			prev := rune(name[i-1])
			if prev >= 'a' && prev <= 'z' || prev >= '0' && prev <= '9' {
				b.WriteByte(' ')
			}
		}
		if r == '.' || r == '_' {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// looksLikeGUID matches the {8-4-4-4-12} package names Windows uses for its
// own UI hosts.
func looksLikeGUID(s string) bool {
	if len(s) < 36 {
		return false
	}
	dashes := 0
	for _, r := range s[:36] {
		switch {
		case r == '-':
			dashes++
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return dashes == 4
}
