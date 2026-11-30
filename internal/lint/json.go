package lint

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// checkJSON parses like a strict JSON reader, then explains the failure in
// terms of what a person probably typed.
func checkJSON(rep *Report, content string) {
	if strings.TrimSpace(content) == "" {
		addIssue(rep, SeverityInfo, "json/empty", 0, "文件是空的，应用会用默认设置。", "")
		return
	}

	err := strictJSON(content)
	if err == nil {
		rep.Stats.Keys, rep.Stats.Unique = countJSONKeys(content)
		checkJSONDuplicates(rep, content)
		checkJSONComments(rep, content)
		return
	}

	// Windows paths pasted with single backslashes explain most failures, and
	// the raw decoder message for them is useless.
	before := len(rep.Issues)
	checkJSONEscapes(rep, content)
	if len(rep.Issues) > before {
		rep.Stats.Keys, rep.Stats.Unique = countJSONKeys(content)
		return
	}

	line := 0
	var syn *json.SyntaxError
	if errors.As(err, &syn) {
		line = lineOf(content, int(syn.Offset))
	} else if errors.Is(err, io.ErrUnexpectedEOF) {
		line = countLines(content)
	}

	// A trailing comma or a // comment is the cause more often than anything
	// else, so prove it before guessing: fix it and re-parse.
	if cleaned, ok := stripJSONNoise(content); ok {
		if strictJSON(cleaned) == nil {
			if hasTrailingComma(content) {
				addIssue(rep, SeverityError, "json/trailing-comma", line,
					"多了一个逗号：JSON 不允许最后一个元素后面还有逗号。",
					"删掉最后一个逗号。很多编辑器允许尾逗号，但 .json 不允许。")
				return
			}
			checkJSONComments(rep, content)
			return
		}
	}

	msg := explainJSONError(err, content, line)
	addIssue(rep, SeverityError, "json/syntax", line, msg, suggestJSONFix(err, content, line))
	if t := lineText(content, line); t != "" {
		rep.Issues[len(rep.Issues)-1].Message += "（第 " + fmt.Sprint(line) + " 行：" + truncate(t, 60) + "）"
	}
}

// strictJSON decodes exactly one value and rejects anything after it.
func strictJSON(s string) error {
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("trailing data after the top-level value")
	}
	return nil
}

func explainJSONError(err error, content string, line int) string {
	text := err.Error()
	var syn *json.SyntaxError
	if errors.As(err, &syn) {
		bad := byte(0)
		if off := int(syn.Offset) - 1; off >= 0 && off < len(content) {
			bad = content[off]
		}
		switch {
		case strings.Contains(text, "looking for beginning of object key string"):
			if bad == '}' {
				return "对象结尾前多了逗号，或者这个对象是空的却写了逗号。"
			}
			return "这里应该是一个带引号的键名（\"key\": value）。"
		case strings.Contains(text, "after object key"):
			return "键名后面缺少冒号，或者值的引号没配对。"
		case strings.Contains(text, "after top-level value"):
			return "顶层值结束后还有多余内容，可能多了一个 } 或 ,。"
		case strings.Contains(text, "in string literal"):
			return "字符串里出现了没有转义的换行或引号。"
		case strings.Contains(text, "in string escape code"):
			return "字符串里的反斜杠转义不合法，Windows 路径要写成 \\\\。"
		case strings.Contains(text, "unexpected end"):
			return "文件被截断了：括号或引号没有闭合。"
		}
		if bad == '\'' {
			return "JSON 只认双引号，这里用了单引号。"
		}
		if bad == 0 {
			return "解析失败：" + text
		}
		return "第 " + fmt.Sprint(line) + " 行附近有个字符让解析器停住了（" + text + "）。"
	}
	if strings.Contains(text, "unexpected end") || errors.Is(err, io.ErrUnexpectedEOF) {
		return "文件在中间就结束了：有 { 或 [ 没有闭合，或者引号没关上。"
	}
	if strings.Contains(text, "trailing data") {
		return "第一个 JSON 值后面还有内容，应用会把它当成格式错误。"
	}
	return "解析失败：" + text
}

func suggestJSONFix(err error, content string, line int) string {
	text := err.Error()
	switch {
	case strings.Contains(text, "unexpected end"), errors.Is(err, io.ErrUnexpectedEOF):
		return "用编辑器的「括号匹配」检查到文件末尾，补上缺的 } 或 ]。"
	case strings.Contains(text, "in string escape code"):
		return "把单个反斜杠改成双反斜杠，例如 \"C:\\\\Users\\\\me\"。"
	case strings.Contains(text, "after object key"):
		return "补上冒号，或者检查值的引号是否成对。"
	}
	if strings.Count(content, "{") != strings.Count(content, "}") {
		return "花括号数量不匹配，先补全括号再看。"
	}
	if strings.Count(content, "[") != strings.Count(content, "]") {
		return "方括号数量不匹配，先补全括号再看。"
	}
	return "从第 " + fmt.Sprint(line) + " 行往上找，通常是上一行少了逗号或引号。"
}

// stripJSONNoise removes // comments, /* */ comments and trailing commas. It
// only exists to test a hypothesis, never to rewrite the user's file.
func stripJSONNoise(s string) (string, bool) {
	var b strings.Builder
	changed := false
	inStr, esc := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			b.WriteByte(c)
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch {
		case c == '"':
			inStr = true
			b.WriteByte(c)
		case c == '/' && i+1 < len(s) && s[i+1] == '/':
			for i < len(s) && s[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
			changed = true
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			i++
			changed = true
		case c == ',':
			j := i + 1
			for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n' || s[j] == '\r') {
				j++
			}
			if j < len(s) && (s[j] == '}' || s[j] == ']') {
				changed = true
				continue
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), changed
}

func hasTrailingComma(s string) bool {
	cleaned, _ := stripJSONNoise(s)
	return len(cleaned) != len(s) && strings.Count(cleaned, ",") != strings.Count(s, ",")
}

func checkJSONComments(rep *Report, content string) {
	cleaned, _ := stripJSONNoise(content)
	if !strings.Contains(cleaned, "//") && len(cleaned) == len(content) {
		return
	}
	if len(cleaned) == len(content) {
		return
	}
	// Locate the first comment line for the message.
	for i, line := range strings.Split(content, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "//") {
			addIssue(rep, SeverityInfo, "json/comment-line", i+1,
				"这一行是 // 注释。严格 JSON 不允许注释，JSONC（VSCode 等）允许。",
				"如果这个文件由不支持注释的程序读取，删掉注释或改放到 profiles 的 note 里。")
			return
		}
	}
	addIssue(rep, SeverityInfo, "json/comment", 0,
		"文件里有注释。严格 JSON 不允许注释，JSONC（VSCode 等）允许。", "")
}

func checkJSONDuplicates(rep *Report, content string) {
	dec := json.NewDecoder(strings.NewReader(content))
	dec.UseNumber()
	type scope struct {
		keys   map[string]bool
		object bool
	}
	stack := []*scope{{keys: map[string]bool{}}}
	expectKey := false
	reported := 0

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return
		}
		off := int(dec.InputOffset())
		top := stack[len(stack)-1]
		if d, ok := tok.(json.Delim); ok {
			switch d {
			case '{':
				stack = append(stack, &scope{keys: map[string]bool{}, object: true})
				expectKey = true
			case '[':
				stack = append(stack, &scope{keys: map[string]bool{}})
				expectKey = false
			case '}', ']':
				if len(stack) > 1 {
					stack = stack[:len(stack)-1]
				}
				expectKey = false
			}
			continue
		}
		if top.object && expectKey {
			key, _ := tok.(string)
			if top.keys[key] {
				if reported < 5 {
					reported++
					line := lineOf(content, off)
					addIssue(rep, SeverityWarning, "json/duplicate-key", line,
						"键 \""+key+"\" 在同一个对象里出现了两次。",
						"多数解析器只保留最后一个，行为难预测；删掉多余的那一个。")
				}
			}
			top.keys[key] = true
			expectKey = false
		} else if top.object {
			expectKey = true
		}
	}
}

// checkJSONEscapes finds Windows paths pasted with single backslashes, the
// single most common reason a hand-edited settings.json stops loading.
func checkJSONEscapes(rep *Report, content string) {
	lines := strings.Split(content, "\n")
	found := 0
	inStr := false
	for i := 0; i < len(content) && found < 3; i++ {
		c := content[i]
		if c == '"' {
			inStr = !inStr
			continue
		}
		if !inStr || c != '\\' {
			continue
		}
		if i+1 >= len(content) {
			break
		}
		next := content[i+1]
		switch next {
		case '"', '\\', '/', 'b', 'f', 'n', 'r', 't', 'u':
			i++
		default:
			line := 1
			for j := 0; j < i && j < len(content); j++ {
				if content[j] == '\n' {
					line++
				}
			}
			if line <= len(lines) && found == 0 {
				addIssue(rep, SeverityError, "json/bad-escape", line,
					"字符串里的反斜杠没有转义：\\"+string(next)+" 不是合法转义。",
					"Windows 路径要写成 \"C:\\\\Program Files\\\\Foo\"，或者干脆用正斜杠。")
			}
			found++
		}
	}
}

func countJSONKeys(content string) (int, int) {
	dec := json.NewDecoder(strings.NewReader(content))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return 0, 0
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return 0, 0
	}
	seen := map[string]bool{}
	depth := 1
	expectKey := true
	total := 0
	for depth > 0 {
		t, err := dec.Token()
		if err != nil {
			break
		}
		switch v := t.(type) {
		case json.Delim:
			switch v {
			case '{', '[':
				depth++
			case '}', ']':
				depth--
			}
			// Only the outermost object contributes to the count.
			if depth == 1 && v == '{' {
				expectKey = true
			}
		case string:
			if depth == 1 && expectKey {
				total++
				seen[v] = true
				expectKey = false
			}
		default:
			if depth == 1 {
				expectKey = true
			}
		}
	}
	return total, len(seen)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
