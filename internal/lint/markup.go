package lint

import (
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

var yamlLine = regexp.MustCompile(`line (\d+)`)

func yamlErrorLine(err error) int {
	if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
		if n, e := strconv.Atoi(m[1]); e == nil {
			return n
		}
	}
	return 0
}

func checkYAML(rep *Report, content string) {
	if strings.TrimSpace(content) == "" {
		addIssue(rep, SeverityInfo, "yaml/empty", 0, "文件是空的，应用会用默认设置。", "")
		return
	}

	// Tabs are never valid for indentation in YAML, and the parser message for
	// them is unhelpful, so point at the exact line ourselves.
	for i, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "\t") {
			addIssue(rep, SeverityError, "yaml/tab-indent", i+1,
				"缩进用了 tab。YAML 只允许空格缩进。",
				"把这一行的 tab 换成 2 或 4 个空格。")
			break
		}
	}

	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		line := yamlErrorLine(err)
		addIssue(rep, SeverityError, "yaml/syntax", line, explainYAMLError(err), suggestYAMLFix(err, line))
		return
	}
	if len(doc.Content) == 0 {
		return
	}
	root := doc.Content[0]
	if root.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		dup := 0
		for i := 0; i+1 < len(root.Content); i += 2 {
			k := root.Content[i]
			rep.Stats.Keys++
			if seen[k.Value] {
				if dup < 5 {
					dup++
					addIssue(rep, SeverityWarning, "yaml/duplicate-key", k.Line,
						"键 \""+k.Value+"\" 在本层出现了两次。",
						"后面的会覆盖前面的，删掉多余的那一个。")
				}
			}
			seen[k.Value] = true
		}
		rep.Stats.Unique = len(seen)
	}
	checkYAMLNested(rep, root, 0)
}

// checkYAMLNested looks for duplicates inside nested mappings, up to a sane
// depth so a pathological file cannot blow the stack.
func checkYAMLNested(rep *Report, n *yaml.Node, depth int) {
	if n == nil || depth > 12 {
		return
	}
	switch n.Kind {
	case yaml.MappingNode:
		seen := map[string]bool{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if seen[k.Value] && depth > 0 {
				addIssue(rep, SeverityWarning, "yaml/duplicate-key", k.Line,
					"键 \""+k.Value+"\" 在同一层出现了两次。", "删掉重复的那一项。")
			}
			seen[k.Value] = true
			checkYAMLNested(rep, v, depth+1)
		}
	case yaml.SequenceNode:
		for _, c := range n.Content {
			checkYAMLNested(rep, c, depth+1)
		}
	}
}

func explainYAMLError(err error) string {
	text := err.Error()
	switch {
	case strings.Contains(text, "cannot unmarshal"):
		return "值的类型不对，解析器没法把它读成预期的结构。"
	case strings.Contains(text, "could not find expected ':'"):
		return "这一行应该是 \"键: 值\"，但没找到冒号。常见原因是缩进对不齐，或者键里带了特殊字符。"
	case strings.Contains(text, "found character that cannot start any token"):
		return "这一行开头有 YAML 不允许的字符，通常是 tab 缩进。"
	case strings.Contains(text, "did not find expected key"):
		return "缩进层级错位：这一项比它的兄弟项多缩进或少缩进了。"
	case strings.Contains(text, "mapping values are not allowed in this context"):
		return "值里出现了没有加引号的冒号，被当成了新的键值对。"
	case strings.Contains(text, "did not find expected '-' indicator"):
		return "列表项少了 \"- \" 前缀，或者缩进不对。"
	case strings.Contains(text, "found unexpected end of stream"):
		return "文件在中间结束了，可能有引号或多行文本没有收尾。"
	case strings.Contains(text, "unknown anchor"):
		return "引用了不存在的锚点（&name / *name）。"
	}
	return "YAML 解析失败：" + text
}

func suggestYAMLFix(err error, line int) string {
	text := err.Error()
	switch {
	case strings.Contains(text, "could not find expected ':'"):
		return "检查第 " + fmt.Sprint(line) + " 行是否写成 \"键: 值\"，冒号后面要有一个空格。"
	case strings.Contains(text, "cannot start any token"):
		return "把这一行的缩进换成空格。"
	case strings.Contains(text, "did not find expected key"):
		return "对照上下两行，把缩进改成一致（同一层用同样多的空格）。"
	case strings.Contains(text, "mapping values are not allowed"):
		return "把值里的冒号用引号包起来，例如 \"" + "a: b" + "\"。"
	}
	return "用 2 空格缩进重排这一段，注意列表项的 \"- \" 后面也要留空格。"
}

// ── XML ─────────────────────────────────────────────────────────────────

func checkXML(rep *Report, content string) {
	if strings.TrimSpace(content) == "" {
		addIssue(rep, SeverityInfo, "xml/empty", 0, "文件是空的。", "")
		return
	}
	dec := xml.NewDecoder(strings.NewReader(content))
	dec.Strict = true
	dec.Entity = xml.HTMLEntity
	depth := 0
	rootSeen := false
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, fmt.Errorf("EOF")) || err.Error() == "EOF" {
				break
			}
			line := yamlErrorLine(err) // SyntaxError reports "line N: msg" too
			addIssue(rep, SeverityError, "xml/syntax", line, explainXMLError(err), suggestXMLFix(err))
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				if rootSeen {
					addIssue(rep, SeverityError, "xml/multiple-roots", 0,
						"文件里有多个根元素，XML 只允许一个。", "把其余内容挪进根元素里面。")
				}
				rootSeen = true
			}
			depth++
		case xml.EndElement:
			depth--
			if depth < 0 {
				addIssue(rep, SeverityError, "xml/unbalanced", 0,
					"多了一个结束标签 </"+t.Name.Local+">。", "删掉多余的结束标签。")
				return
			}
		}
	}
	if depth != 0 {
		addIssue(rep, SeverityError, "xml/unclosed", countLines(content),
			fmt.Sprintf("还有 %d 个标签没有闭合。", depth), "逐个补上对应的 </标签>。")
	}
}

func explainXMLError(err error) string {
	text := err.Error()
	switch {
	case strings.Contains(text, "unexpected EOF"):
		return "文件在中间结束了：有标签没有闭合。"
	case strings.Contains(text, "invalid character entity"):
		return "内容里有没转义的 & 号，或者用了未定义的实体（要写成 &amp;）。"
	case strings.Contains(text, "mismatched end tag"):
		return "结束标签和开始标签不匹配。"
	case strings.Contains(text, "unexpected end element"):
		return "出现了没有对应开始标签的结束标签。"
	case strings.Contains(text, "syntax error"):
		return "标签语法有问题，最常见的是属性值没加引号。"
	}
	return "XML 解析失败：" + text
}

func suggestXMLFix(err error) string {
	text := err.Error()
	switch {
	case strings.Contains(text, "invalid character entity"):
		return "把 & 写成 &amp;，< 写成 &lt;。"
	case strings.Contains(text, "unexpected EOF"):
		return "从文件末尾往前找，补上没闭合的标签。"
	}
	return "检查报错行附近的标签是否成对、属性是否都用了引号。"
}
