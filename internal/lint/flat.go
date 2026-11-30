package lint

import (
	"strings"
)

// checkINI walks an INI-style file. regMode switches the comment character and
// expects the Windows Registry header, which is the same shape with different
// punctuation rules.
func checkINI(rep *Report, content string, regMode bool) {
	lines := strings.Split(content, "\n")
	section := ""
	seen := map[string]map[string]int{} // section -> key -> line
	badLines := 0
	expectRegHeader := regMode

	for i, raw := range lines {
		lineNo := i + 1
		line := strings.TrimRight(raw, "\r")
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if regMode && expectRegHeader && lineNo == 1 {
			expectRegHeader = false
			if strings.HasPrefix(t, "Windows Registry Editor Version") || strings.HasPrefix(t, "REGEDIT4") {
				continue
			}
			addIssue(rep, SeverityError, "reg/header", 1,
				"第一行必须是 \"Windows Registry Editor Version 5.00\"，否则 reg import 会拒绝导入。",
				"补上这一行，或者用 reg export 重新导出。")
			continue
		}
		if isComment(t, regMode) {
			continue
		}
		if strings.HasPrefix(t, "[") {
			if !strings.HasSuffix(t, "]") {
				addIssue(rep, SeverityError, "ini/section", lineNo,
					"节名没有用 ] 收尾。", "补上 ]，或者删掉这一行。")
				continue
			}
			section = strings.TrimSuffix(strings.TrimPrefix(t, "["), "]")
			continue
		}
		if regMode {
			// "value"=dword:00000001   @="default"   "key"=hex:...
			if !strings.Contains(t, "=") {
				badLines++
				if badLines <= 3 {
					addIssue(rep, SeverityError, "reg/value", lineNo,
						"这一行不是 \"名称\"=值 的形式，reg import 会直接失败。",
						"导出文件里的每个值都要有 = 号；删掉这行或者改成合法形式。")
				}
				continue
			}
			if strings.Count(t, "\"")%2 != 0 {
				addIssue(rep, SeverityError, "reg/quote", lineNo,
					"这一行的双引号没有配对。", "检查引号是否成对，路径里的反斜杠要写成 \\\\。")
			}
			rep.Stats.Keys++
			continue
		}

		eq := strings.IndexAny(t, "=:")
		if eq <= 0 {
			badLines++
			if badLines <= 3 {
				addIssue(rep, SeverityWarning, "ini/no-equals", lineNo,
					"这一行既不是 [节名]，也不是 键=值，多数 INI 解析器会忽略它。",
					"如果这是要有意写的自由文本，可以忽略；否则补上 = 号。")
			}
			continue
		}
		key := strings.ToLower(strings.TrimSpace(t[:eq]))
		rep.Stats.Keys++
		if seen[section] == nil {
			seen[section] = map[string]int{}
		}
		if prev, ok := seen[section][key]; ok {
			where := "这一层"
			if section != "" {
				where = "[" + section + "]"
			}
			addIssue(rep, SeverityWarning, "ini/duplicate-key", lineNo,
				"键 \""+key+"\" 在 "+where+" 里已经出现过（第 "+itoa(prev)+" 行）。",
				"后面的会覆盖前面的，确认真实想要哪个值。")
		} else {
			seen[section][key] = lineNo
		}
	}
	rep.Stats.Unique = 0
	for _, m := range seen {
		rep.Stats.Unique += len(m)
	}
	if rep.Stats.Keys == 0 && badLines == 0 {
		addIssue(rep, SeverityInfo, "ini/empty", 0, "文件里没有任何键值对。", "")
	}
}

func isComment(t string, regMode bool) bool {
	if regMode {
		return strings.HasPrefix(t, ";")
	}
	return strings.HasPrefix(t, ";") || strings.HasPrefix(t, "#") ||
		strings.HasPrefix(t, "//") || strings.HasPrefix(t, "REM ") ||
		strings.HasPrefix(t, "rem ")
}

// checkTOML is heuristic: Go has no TOML parser in the standard library, so we
// check the shape and say so in the report.
func checkTOML(rep *Report, content string) {
	rep.Checked = false
	section := ""
	seen := map[string]map[string]int{}
	bad := 0
	for i, raw := range strings.Split(content, "\n") {
		lineNo := i + 1
		t := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if strings.HasPrefix(t, "[[") {
			if !strings.HasSuffix(t, "]]") {
				addIssue(rep, SeverityError, "toml/table", lineNo, "表头少了 ]]。", "补成 [[table]] 的形式。")
			}
			section = strings.TrimSpace(strings.Trim(t, "[]"))
			continue
		}
		if strings.HasPrefix(t, "[") {
			if !strings.HasSuffix(t, "]") {
				addIssue(rep, SeverityError, "toml/table", lineNo, "表头少了 ]。", "补成 [table] 的形式。")
			}
			section = strings.TrimSpace(strings.Trim(t, "[]"))
			continue
		}
		eq := strings.Index(t, "=")
		if eq <= 0 {
			bad++
			if bad <= 3 {
				addIssue(rep, SeverityWarning, "toml/no-equals", lineNo,
					"这一行不是 键 = 值 的形式，TOML 解析器会报错。",
					"补上 = 号；TOML 的键和值之间必须用 = 分隔。")
			}
			continue
		}
		key := strings.ToLower(strings.TrimSpace(t[:eq]))
		rep.Stats.Keys++
		if seen[section] == nil {
			seen[section] = map[string]int{}
		}
		if prev, ok := seen[section][key]; ok {
			addIssue(rep, SeverityWarning, "toml/duplicate-key", lineNo,
				"键 \""+key+"\" 重复（第 "+itoa(prev)+" 行），TOML 会判定为非法。",
				"TOML 不允许重复键，删掉一个。")
		} else {
			seen[section][key] = lineNo
		}
	}
	rep.Stats.Unique = 0
	for _, m := range seen {
		rep.Stats.Unique += len(m)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}
