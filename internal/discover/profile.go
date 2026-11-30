package discover

import (
	"fmt"
	"sort"
	"strings"
)

// DefaultExcludes keeps cache, logs and crash dumps out of a generated
// profile. They are the reason a naive "copy %APPDATA%" backup balloons to
// hundreds of megabytes of useless data.
var DefaultExcludes = []string{
	"**/Cache/**", "**/cache/**", "**/GPUCache/**", "**/Code Cache/**",
	"**/CacheStorage/**", "**/Crashpad/**", "**/Crash Reports/**",
	"**/logs/**", "**/Logs/**", "**/*.log", "**/*.tmp",
	"**/blob_storage/**", "**/Service Worker/**", "**/Session Storage/**",
	"**/node_modules/**", "**/updater/**", "**/Temp/**", "**/tmp/**",
	"**/ShaderCache/**", "**/DawnCache/**", "**/GrShaderCache/**",
	"**/CacheData/**", "**/cache_data/**", "**/CachedData/**",
	"**/INetCache/**", "**/INDEXEDDB/**", "**/indexeddb/**",
}

// ProfileYAML renders a ready-to-save profile for this suggestion.
func (s Suggestion) ProfileYAML() string {
	var b strings.Builder
	name := strings.TrimSpace(s.Name)
	if name == "" {
		name = s.ID
	}
	fmt.Fprintf(&b, "# 由 AppVault 扫描生成。路径、包含规则都可以按需修改。\n")
	fmt.Fprintf(&b, "id: %s\n", s.ID)
	fmt.Fprintf(&b, "name: %s\n", yamlString(name))
	if s.Publisher != "" {
		fmt.Fprintf(&b, "description: %s\n", yamlString("扫描自动生成 · "+s.Publisher))
	} else {
		fmt.Fprintf(&b, "description: %s\n", yamlString("扫描自动生成"))
	}
	if len(s.Exes) > 0 {
		fmt.Fprintf(&b, "detect:\n  paths:\n")
		for _, e := range s.Exes {
			fmt.Fprintf(&b, "    - %s\n", yamlString(templatize(e)))
		}
	}
	fmt.Fprintf(&b, "sources:\n  files:\n")
	for _, c := range s.Configs {
		fmt.Fprintf(&b, "    - from: %s\n", yamlString(c.Template))
		if s.Portable {
			fmt.Fprintf(&b, "      include:\n")
			for _, ext := range portableIncludes(c) {
				fmt.Fprintf(&b, "        - %s\n", yamlString("*"+ext))
			}
			fmt.Fprintf(&b, "      max_file_size: 2097152\n")
		} else {
			fmt.Fprintf(&b, "      include:\n        - %s\n", yamlString("**/*"))
			fmt.Fprintf(&b, "      exclude:\n")
			for _, ex := range DefaultExcludes {
				fmt.Fprintf(&b, "        - %s\n", yamlString(ex))
			}
			fmt.Fprintf(&b, "      max_file_size: 4194304\n")
		}
	}
	fmt.Fprintf(&b, "restore:\n  strategy: overwrite\n")
	fmt.Fprintf(&b, "secrets:\n  enabled: true\n")
	return b.String()
}

func portableIncludes(c Candidate) []string {
	out := append([]string(nil), c.Exts...)
	sort.Strings(out)
	var filtered []string
	for _, e := range out {
		if e == ".db" || e == ".txt" {
			continue
		}
		filtered = append(filtered, e)
	}
	if len(filtered) == 0 {
		return []string{".ini", ".cfg", ".xml", ".json"}
	}
	return filtered
}

// yamlString quotes a value only when it needs it, keeping generated files
// readable.
func yamlString(s string) string {
	if s == "" {
		return `''`
	}
	safe := true
	for i, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' || r == '/' || r == '\\' || r == ' ' || r > 127
		if !ok || (i == 0 && (r == ' ' || r == '-')) {
			safe = false
			break
		}
	}
	reserved := map[string]bool{"true": true, "false": true, "null": true, "yes": true, "no": true, "on": true, "off": true}
	if safe && !reserved[strings.ToLower(s)] {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// ManualYAML builds a profile for a directory or file the user picked by hand.
// This is the "I exported my settings from the app myself" path: the export
// folder is the source, and target is where it should be written back, which
// may be a completely different place.
func ManualYAML(id, name, from, target string, isDir bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 手动添加的配置。from 是现在存放配置的位置，to 是还原时写回的位置。\n")
	fmt.Fprintf(&b, "id: %s\n", id)
	fmt.Fprintf(&b, "name: %s\n", yamlString(name))
	fmt.Fprintf(&b, "sources:\n  files:\n")
	fmt.Fprintf(&b, "    - from: %s\n", yamlString(templatize(from)))
	if strings.TrimSpace(target) != "" {
		fmt.Fprintf(&b, "      to: %s\n", yamlString(templatize(target)))
	}
	if isDir {
		fmt.Fprintf(&b, "      include:\n        - %s\n", yamlString("**/*"))
		fmt.Fprintf(&b, "      exclude:\n")
		for _, ex := range DefaultExcludes {
			fmt.Fprintf(&b, "        - %s\n", yamlString(ex))
		}
		fmt.Fprintf(&b, "      max_file_size: 4194304\n")
	}
	fmt.Fprintf(&b, "restore:\n  strategy: overwrite\n")
	fmt.Fprintf(&b, "secrets:\n  enabled: true\n")
	return b.String()
}
