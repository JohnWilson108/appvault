// Package ai turns a configuration file into a written review: what it does,
// what is wrong, and what to change. It speaks the OpenAI chat-completions
// dialect, so DeepSeek, Kimi, GLM, Qwen, OpenRouter, OpenAI, and a local Ollama
// all work; the endpoint, key and model are whatever the user configured.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/JohnWilson108/appvault/internal/lint"
)

// Preset is a provider the settings screen offers as a shortcut.
type Preset struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	Model   string `json:"model"`
	KeyHint string `json:"key_hint,omitempty"`
}

// Providers lists the built-in shortcuts. "custom" accepts any compatible
// endpoint, which is how new providers get supported without a code change.
var Providers = []Preset{
	{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat", KeyHint: "sk-…"},
	{ID: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini", KeyHint: "sk-…"},
	{ID: "moonshot", Name: "Kimi / Moonshot", BaseURL: "https://api.moonshot.cn/v1", Model: "moonshot-v1-8k", KeyHint: "sk-…"},
	{ID: "zhipu", Name: "智谱 GLM", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "glm-4-flash"},
	{ID: "qwen", Name: "通义千问", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", Model: "qwen-plus", KeyHint: "sk-…"},
	{ID: "openrouter", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1", Model: "deepseek/deepseek-chat", KeyHint: "sk-or-…"},
	{ID: "ollama", Name: "Ollama（本地）", BaseURL: "http://127.0.0.1:11434/v1", Model: "qwen2.5:7b"},
	{ID: "custom", Name: "自定义", BaseURL: "", Model: ""},
}

// Config is one endpoint plus credentials.
type Config struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	APIKey   string `json:"api_key"`
	Model    string `json:"model"`
	Timeout  int    `json:"timeout_seconds,omitempty"`
}

// Ready reports whether the config can be used at all.
func (c Config) Ready() bool {
	return strings.TrimSpace(c.BaseURL) != "" && strings.TrimSpace(c.Model) != ""
}

// Endpoint normalises whatever the user pasted into a chat-completions URL.
func (c Config) Endpoint() string {
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	switch {
	case strings.HasSuffix(base, "/chat/completions"):
		return base
	case strings.HasSuffix(base, "/v1"), strings.HasSuffix(base, "/v4"):
		return base + "/chat/completions"
	case strings.HasSuffix(base, "/compatible-mode/v1"):
		return base + "/chat/completions"
	}
	return base + "/v1/chat/completions"
}

// Issue is one problem the model found.
type Issue struct {
	Severity string `json:"severity"`
	Line     int    `json:"line"`
	Message  string `json:"message"`
	Fix      string `json:"fix,omitempty"`
}

// Section explains one part of the file.
type Section struct {
	Part    string `json:"part"`
	Meaning string `json:"meaning"`
	Advice  string `json:"advice,omitempty"`
}

// Usage is what the provider billed for.
type Usage struct {
	Prompt     int `json:"prompt_tokens"`
	Completion int `json:"completion_tokens"`
	Total      int `json:"total_tokens"`
}

// Result is a finished review.
type Result struct {
	Provider string    `json:"provider,omitempty"`
	Model    string    `json:"model,omitempty"`
	Summary  string    `json:"summary"`
	Issues   []Issue   `json:"issues"`
	Sections []Section `json:"sections"`
	Notes    string    `json:"notes,omitempty"` // prose answer when JSON parsing failed
	Usage    Usage     `json:"usage"`
	Elapsed  int64     `json:"elapsed_ms"`
}

// Request is one file to review.
type Request struct {
	App     string      `json:"app"`
	AppName string      `json:"app_name"`
	Rel     string      `json:"rel"`
	Content string      `json:"content"`
	Lint    lint.Report `json:"lint"`
}

const systemPrompt = `你是 Windows 桌面软件配置文件（JSON / JSONC / YAML / XML / INI / .reg / TOML）的审计专家。
用户会给你一份从配置备份里取出的文件，以及一份已经跑过的静态语法检查结果。

请完成三件事：
1. 找出会导致软件读不进去、行为异常或明显有害的设置（语法问题、已废弃的键、"键名写错"、互相冲突的设置、危险的值、引用不存在的路径）；
2. 用中文说明文件里每个主要部分（顶层键或 [节]）到底控制什么；
3. 给出可以直接照做的修改建议。

规则：
- 静态检查已经报过的语法错误不要重复罗列，除非你能补充它没看出来的后果；
- 不确定的推断要标注"可能"，不要编造该软件不存在的配置项；
- 文件里的 ***REDACTED*** 表示备份时被脱敏的密钥，属于正常现象，不要当成错误；
- 只输出 JSON，不要 Markdown 代码块，不要任何解释性文字。

输出结构：
{"summary":"一到两句话的总体结论","issues":[{"severity":"error|warning|info","line":12,"message":"问题","fix":"怎么改"}],"sections":[{"part":"顶层键或节名","meaning":"它控制什么","advice":"建议，可为空"}]}
没有问题时 issues 为空数组；行号不确定就写 0。`

// Audit asks the model to review one file.
func Audit(ctx context.Context, cfg Config, req Request) (*Result, error) {
	if !cfg.Ready() {
		return nil, errors.New("还没有配置 AI：在「设置 → AI 审计」里填好接口地址和模型")
	}
	started := time.Now()
	content := req.Content
	truncated := false
	const maxChars = 24000
	if len(content) > maxChars {
		content = content[:maxChars]
		truncated = true
	}

	var b strings.Builder
	fmt.Fprintf(&b, "应用：%s（%s）\n文件：%s\n格式：%s\n", req.AppName, req.App, req.Rel, req.Lint.Lang)
	if truncated {
		b.WriteString("注意：文件过长，只提供了前 24000 个字符。\n")
	}
	b.WriteString("\n静态检查结论：")
	b.WriteString(req.Lint.Summary)
	b.WriteString("\n")
	if len(req.Lint.Issues) > 0 {
		raw, _ := json.Marshal(req.Lint.Issues)
		b.WriteString("静态检查明细（JSON）：")
		b.Write(raw)
		b.WriteString("\n")
	}
	b.WriteString("\n文件内容：\n```\n")
	b.WriteString(content)
	b.WriteString("\n```\n")

	body := map[string]any{
		"model":       cfg.Model,
		"temperature": 0.2,
		"max_tokens":  2400,
		"stream":      false,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": b.String()},
		},
	}
	raw, usage, err := post(ctx, cfg, body)
	if err != nil {
		return nil, err
	}

	res := &Result{
		Provider: cfg.Provider,
		Model:    cfg.Model,
		Usage:    usage,
		Elapsed:  time.Since(started).Milliseconds(),
		Issues:   []Issue{},
		Sections: []Section{},
	}
	if err := decodeModelJSON(raw, res); err != nil {
		res.Notes = strings.TrimSpace(raw)
		if res.Notes == "" {
			res.Notes = "模型没有返回内容。"
		}
		res.Summary = "模型返回的不是结构化 JSON，下面是它的原始回答。"
	}
	if res.Summary == "" && res.Notes == "" {
		res.Summary = "模型没有给出结论。"
	}
	return res, nil
}

// Ping verifies credentials with the smallest possible request.
func Ping(ctx context.Context, cfg Config) (string, error) {
	if !cfg.Ready() {
		return "", errors.New("接口地址和模型都要填")
	}
	body := map[string]any{
		"model":      cfg.Model,
		"max_tokens": 16,
		"stream":     false,
		"messages":   []map[string]string{{"role": "user", "content": "只回复两个字：可用"}},
	}
	raw, _, err := post(ctx, cfg, body)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(raw), nil
}

func post(ctx context.Context, cfg Config, body any) (string, Usage, error) {
	buf, err := json.Marshal(body)
	if err != nil {
		return "", Usage{}, err
	}
	timeout := time.Duration(cfg.Timeout) * time.Second
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.Endpoint(), bytes.NewReader(buf))
	if err != nil {
		return "", Usage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key := strings.TrimSpace(cfg.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	// OpenRouter asks for these; other providers ignore them.
	req.Header.Set("HTTP-Referer", "https://github.com/JohnWilson108/appvault")
	req.Header.Set("X-Title", "AppVault")

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", Usage{}, fmt.Errorf("请求超时（%s），模型可能太慢或者地址不对", timeout)
		}
		return "", Usage{}, fmt.Errorf("连不上 %s：%v", cfg.Endpoint(), err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	if resp.StatusCode != http.StatusOK {
		return "", Usage{}, fmt.Errorf("%s", httpError(resp.StatusCode, raw))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage Usage `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", Usage{}, fmt.Errorf("接口返回的不是 OpenAI 兼容格式：%s", snippet(string(raw)))
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", Usage{}, errors.New(parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return "", Usage{}, fmt.Errorf("接口没有返回内容：%s", snippet(string(raw)))
	}
	return parsed.Choices[0].Message.Content, parsed.Usage, nil
}

func httpError(code int, raw []byte) string {
	msg := ""
	var e struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &e) == nil {
		if e.Error.Message != "" {
			msg = e.Error.Message
		} else if e.Message != "" {
			msg = e.Message
		}
	}
	if msg == "" {
		msg = snippet(string(raw))
	}
	switch code {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Sprintf("鉴权失败（%d）：%s。检查 API Key 是否正确、是否有这个模型的权限。", code, msg)
	case http.StatusNotFound:
		return fmt.Sprintf("接口地址不对（404）：%s。多数情况是 base_url 少了 /v1 或者多了路径。", msg)
	case http.StatusTooManyRequests:
		return fmt.Sprintf("被限流了（429）：%s", msg)
	}
	if code >= 500 {
		return fmt.Sprintf("服务端出错（%d）：%s", code, msg)
	}
	return fmt.Sprintf("请求失败（%d）：%s", code, msg)
}

// decodeModelJSON accepts a bare JSON object, a fenced block, or JSON with
// chatter around it.
func decodeModelJSON(raw string, out *Result) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return errors.New("empty")
	}
	if i := strings.Index(s, "```"); i >= 0 {
		rest := s[i+3:]
		if j := strings.IndexByte(rest, '\n'); j >= 0 && !strings.HasPrefix(strings.ToLower(rest[:j]), "{") {
			rest = rest[j+1:]
		}
		if k := strings.Index(rest, "```"); k >= 0 {
			rest = rest[:k]
		}
		s = strings.TrimSpace(rest)
	}
	start, end := strings.IndexByte(s, '{'), strings.LastIndexByte(s, '}')
	if start >= 0 && end > start {
		s = s[start : end+1]
	}
	if err := json.Unmarshal([]byte(s), out); err != nil {
		return err
	}
	if out.Issues == nil {
		out.Issues = []Issue{}
	}
	if out.Sections == nil {
		out.Sections = []Section{}
	}
	for i := range out.Issues {
		if out.Issues[i].Severity == "" {
			out.Issues[i].Severity = "warning"
		}
	}
	return nil
}

func snippet(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if len(s) > 240 {
		s = s[:240] + "…"
	}
	if s == "" {
		return "（空响应）"
	}
	return s
}
