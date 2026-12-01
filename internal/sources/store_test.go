//go:build windows

package sources

import (
	"os"
	"path/filepath"
	"testing"
)

const sampleManifest = `<?xml version="1.0"?>
<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10"
         xmlns:uap="http://schemas.microsoft.com/appx/manifest/uap/windows10">
  <Identity Name="Microsoft.WindowsTerminal" Version="1.21.2911.0"
            Publisher="CN=Microsoft Corporation, O=Microsoft Corporation, L=Redmond, S=Washington, C=US"/>
  <Properties>
    <DisplayName>Windows Terminal</DisplayName>
    <PublisherDisplayName>Microsoft Corporation</PublisherDisplayName>
  </Properties>
  <Applications>
    <Application Id="App">
      <uap:VisualElements DisplayName="Terminal" Description="Terminal"/>
    </Application>
  </Applications>
</Package>`

const frameworkManifest = `<?xml version="1.0"?>
<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10">
  <Identity Name="Microsoft.VCLibs.140.00" Version="14.0.30704.0" Publisher="CN=Microsoft Corporation"/>
  <Properties>
    <DisplayName>Microsoft Visual C++ 2015 UWP Runtime</DisplayName>
    <Framework>true</Framework>
  </Properties>
</Package>`

func writeTemp(t *testing.T, name, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const comOnlyManifest = `<?xml version="1.0"?>
<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10">
  <Identity Name="Contoso.Agent" Version="1.0.0.0" Publisher="CN=Contoso"/>
  <Properties>
    <DisplayName>Contoso Agent</DisplayName>
  </Properties>
  <Applications>
    <Application Id="App" Executable="agent.exe" EntryPoint="Windows.FullTrustApplication"/>
  </Applications>
</Package>`

func TestReadAppxManifest(t *testing.T) {
	m := readAppxManifest(writeTemp(t, "AppxManifest.xml", sampleManifest))
	if m == nil {
		t.Fatal("manifest not parsed")
	}
	if m.displayName != "Windows Terminal" {
		t.Errorf("display name = %q", m.displayName)
	}
	if m.version != "1.21.2911.0" {
		t.Errorf("version = %q", m.version)
	}
	if m.framework || !m.visual {
		t.Errorf("framework=%v visual=%v", m.framework, m.visual)
	}
	if got := publisherCN(m.publisher); got != "Microsoft Corporation" {
		t.Errorf("publisher = %q", got)
	}
}

func TestReadAppxManifestComOnly(t *testing.T) {
	m := readAppxManifest(writeTemp(t, "AppxManifest.xml", comOnlyManifest))
	if m == nil {
		t.Fatal("manifest not parsed")
	}
	if m.visual {
		t.Error("a package without VisualElements is not a launchable app")
	}
}

func TestReadAppxManifestFramework(t *testing.T) {
	m := readAppxManifest(writeTemp(t, "AppxManifest.xml", frameworkManifest))
	if m == nil {
		t.Fatal("manifest not parsed")
	}
	if !m.framework {
		t.Error("framework package not detected")
	}
	if m.visual {
		t.Error("framework package has no entry point")
	}
}

func TestReadAppxManifestMissing(t *testing.T) {
	if m := readAppxManifest(filepath.Join(t.TempDir(), "nope.xml")); m != nil {
		t.Error("expected nil for a missing manifest")
	}
}

func TestPackageFamily(t *testing.T) {
	cases := map[string]string{
		"Microsoft.WindowsTerminal_1.21.2911.0_x64__8wekyb3d8bbwe":            "Microsoft.WindowsTerminal_8wekyb3d8bbwe",
		"Microsoft.MicrosoftEdge.Stable_152.0.4191.66_neutral__8wekyb3d8bbwe": "Microsoft.MicrosoftEdge.Stable_8wekyb3d8bbwe",
		"broken": "broken",
	}
	for in, want := range cases {
		if got := packageFamily(in); got != want {
			t.Errorf("packageFamily(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFriendlyStoreName(t *testing.T) {
	cases := map[string]string{
		"Microsoft.WindowsTerminal_8wekyb3d8bbwe": "Windows Terminal",
		"SpotifyAB.SpotifyMusic_zpdnekdrzrea0":    "Spotify Music",
		"Windows.CBSPreview_cw5n1h2txyewy":        "CBSPreview",
	}
	for in, want := range cases {
		if got := friendlyStoreName(in); got != want {
			t.Errorf("friendlyStoreName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanStoreName(t *testing.T) {
	if cleanStoreName("ms-resource://FilePicker/Resources/AppxManifest_DisplayName") != "" {
		t.Error("ms-resource names must be rejected")
	}
	if cleanStoreName("@{Package?ms-resource://x}") != "" {
		t.Error("indirect names must be rejected")
	}
	if cleanStoreName(" Notepad ") != "Notepad" {
		t.Error("literal names must survive")
	}
}

func TestLooksLikeGUID(t *testing.T) {
	if !looksLikeGUID("1527c705-839a-4832-9118-54d4Bd6a0c89_cw5n1h2txyewy") {
		t.Error("GUID package not recognised")
	}
	if looksLikeGUID("Microsoft.WindowsTerminal_8wekyb3d8bbwe") {
		t.Error("ordinary package misread as GUID")
	}
}
