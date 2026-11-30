package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JohnWilson108/appvault/internal/app"
	"github.com/JohnWilson108/appvault/internal/core"
	"github.com/JohnWilson108/appvault/internal/lint"
	"github.com/JohnWilson108/appvault/internal/mcp"
	"github.com/JohnWilson108/appvault/internal/search"
	"github.com/JohnWilson108/appvault/internal/shortcut"
)

// ── desktop app ──────────────────────────────────────────────────────────

func runApp(args []string) error {
	fs := newFlagSet("app", "Open the AppVault window (desktop app, no browser chrome).")
	vaultDir := fs.String("vault", "", "vault directory")
	port := fs.Int("port", 0, "listen port (0 picks a free one)")
	size := fs.String("size", "", "window size, e.g. 1280,900")
	browser := fs.Bool("browser", false, "use the default browser instead of an app window")
	if _, err := parse(fs, args, "browser"); err != nil {
		return err
	}
	return app.Run(app.Options{VaultDir: *vaultDir, Port: *port, WindowSize: *size, Browser: *browser})
}

func cmdShortcut(args []string) error {
	fs := newFlagSet("shortcut", "Create a desktop shortcut with the AppVault icon.")
	target := fs.String("out", "", "write the .lnk here instead of the desktop")
	positional, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(positional) > 0 && *target == "" {
		*target = positional[0]
	}
	path, err := shortcut.Create(*target)
	if err != nil {
		return err
	}
	okLine("快捷方式已创建：%s", path)
	return nil
}

// ── MCP ──────────────────────────────────────────────────────────────────

func cmdMCP(args []string) error {
	fs := newFlagSet("mcp", "Serve the vault as an MCP server on stdio (for other agents).")
	vaultDir := fs.String("vault", "", "vault directory")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	// stdout is the protocol channel: nothing else may be printed there.
	return mcp.Main(*vaultDir, Version)
}

// ── search ───────────────────────────────────────────────────────────────

func cmdSearch(args []string) error {
	fs := newFlagSet("search", "Search snapshot files and contents (built-in fd + grep).")
	vaultDir := fs.String("vault", "", "vault directory")
	snapshot := fs.String("snapshot", "", "snapshot id or latest (default latest)")
	content := fs.Bool("content", true, "also search inside files")
	regex := fs.Bool("regex", false, "treat the query as a regular expression")
	sensitive := fs.Bool("case", false, "case sensitive")
	profiles := fs.Bool("profiles", false, "also search the profile library")
	exts := fs.String("ext", "", "only these extensions, e.g. json,ini")
	limit := fs.Int("limit", 200, "max matches")
	dir := fs.String("dir", "", "search this directory instead of the vault")
	asJSON := fs.Bool("json", false, "print JSON")
	positional, err := parse(fs, args, "content", "regex", "case", "profiles", "json")
	if err != nil {
		return err
	}
	query := strings.Join(positional, " ")
	if strings.TrimSpace(query) == "" {
		return fmt.Errorf("用法：appvault search <关键词> [--snapshot latest] [--content]")
	}
	opts := search.Options{
		Query:         query,
		Content:       *content,
		Regex:         *regex,
		CaseSensitive: *sensitive,
		Profiles:      *profiles,
		Exts:          splitCSV(*exts),
		Limit:         *limit,
	}

	var res *search.Result
	if *dir != "" {
		res, err = core.SearchDir(*dir, opts)
	} else {
		svc, oerr := core.Open(*vaultDir)
		if oerr != nil {
			return oerr
		}
		res, err = svc.Search(*snapshot, opts)
	}
	if err != nil {
		return err
	}
	if *asJSON {
		raw, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(raw))
		return nil
	}

	if res.Matches == 0 {
		note("没有匹配。搜了 %d 个文件、%s，用时 %d ms。", res.Files, humanBytes(res.Bytes), res.TookMS)
		return nil
	}
	lastApp := "\x00"
	for _, m := range res.Results {
		if m.App != lastApp {
			heading(firstNonEmpty(m.App, "profiles"))
			lastApp = m.App
		}
		if m.Line > 0 {
			fmt.Printf("  %s  %s\n", dim(fmt.Sprintf("%s:%d", m.Rel, m.Line)), m.Text)
		} else {
			fmt.Printf("  %s %s\n", m.Rel, dim(humanBytes(m.Size)))
		}
	}
	fmt.Println()
	note("%d 条匹配 / %d 个文件 / 用时 %d ms%s", res.Matches, res.Files, res.TookMS,
		map[bool]string{true: "（已截断，用 --limit 放宽）", false: ""}[res.Truncated])
	return nil
}

// ── lint / audit ─────────────────────────────────────────────────────────

func cmdLint(args []string) error  { return runCheck(args, false) }
func cmdAudit(args []string) error { return runCheck(args, true) }

func runCheck(args []string, withAI bool) error {
	name := "audit"
	desc := "Explain a configuration file with the configured AI model."
	if !withAI {
		name = "lint"
		desc = "Check a configuration file for syntax errors, offline."
	}
	fs := newFlagSet(name, desc)
	vaultDir := fs.String("vault", "", "vault directory")
	snapshot := fs.String("snapshot", "latest", "snapshot id when using --app/--rel")
	appID := fs.String("app", "", "application id inside the snapshot")
	rel := fs.String("rel", "", "file path inside the snapshot")
	asJSON := fs.Bool("json", false, "print JSON")
	noAI := fs.Bool("no-ai", false, "audit: skip the model, keep the offline check")
	positional, err := parse(fs, args, "json", "no-ai")
	if err != nil {
		return err
	}

	var (
		content  string
		fileName string
		fullPath string
	)
	switch {
	case *appID != "" && *rel != "":
		svc, oerr := core.Open(*vaultDir)
		if oerr != nil {
			return oerr
		}
		v, rerr := svc.ReadFile(*snapshot, *appID, *rel)
		if rerr != nil {
			return rerr
		}
		content, fileName = v.Content, filepath.Base(v.Rel)
	case len(positional) > 0 && positional[0] != "-":
		fullPath = positional[0]
		raw, rerr := os.ReadFile(fullPath)
		if rerr != nil {
			return rerr
		}
		content, fileName = string(raw), filepath.Base(fullPath)
	default:
		raw, rerr := readAll(os.Stdin)
		if rerr != nil {
			return rerr
		}
		content, fileName = raw, "stdin"
		if len(positional) > 0 {
			fileName = filepath.Base(positional[0])
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	res, err := core.Audit(ctx, core.AuditRequest{
		App:     *appID,
		AppName: firstNonEmpty(*appID, fileName),
		Name:    fileName,
		Content: content,
		WithAI:  withAI && !*noAI,
	})
	if err != nil {
		return err
	}

	if *asJSON {
		raw, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	printReport(res, fullPath)
	return nil
}

func printReport(res *core.AuditResult, path string) {
	label := res.Lint.File
	if path != "" {
		label = path
	}
	heading(label + "  " + dim(strings.ToUpper(res.Lint.Lang)))
	note("%s · %d 行 · %s", res.Lint.Summary, res.Lint.Stats.Lines, humanBytes(int64(res.Lint.Stats.Bytes)))

	if len(res.Lint.Issues) > 0 {
		heading("语法检查")
		for _, i := range res.Lint.Issues {
			line := ""
			if i.Line > 0 {
				line = fmt.Sprintf("第 %d 行 ", i.Line)
			}
			switch i.Severity {
			case lint.SeverityError:
				failLine("%s%s", line, i.Message)
			case lint.SeverityWarning:
				warnLine("%s%s", line, i.Message)
			default:
				infoLine("%s%s", line, i.Message)
			}
			if i.Fix != "" {
				note("      → %s", i.Fix)
			}
		}
	}

	if res.AIError != "" {
		warnLine("AI：%s", res.AIError)
	}
	if res.AI == nil {
		return
	}
	heading("AI 审计 · " + res.AI.Model)
	fmt.Printf("  %s\n", res.AI.Summary)
	if len(res.AI.Issues) > 0 {
		heading("值得改的地方")
		for _, i := range res.AI.Issues {
			line := ""
			if i.Line > 0 {
				line = fmt.Sprintf("第 %d 行 ", i.Line)
			}
			switch i.Severity {
			case "error":
				failLine("%s%s", line, i.Message)
			case "warning":
				warnLine("%s%s", line, i.Message)
			default:
				infoLine("%s%s", line, i.Message)
			}
			if i.Fix != "" {
				note("      → %s", i.Fix)
			}
		}
	}
	if len(res.AI.Sections) > 0 {
		heading("各部分是什么")
		for _, s := range res.AI.Sections {
			fmt.Printf("  %s\n", bold(s.Part))
			note("      %s", s.Meaning)
			if s.Advice != "" {
				note("      建议：%s", s.Advice)
			}
		}
	}
	if res.AI.Notes != "" {
		heading("模型原文")
		fmt.Println(indent(res.AI.Notes, "  "))
	}
	if res.AI.Usage.Total > 0 {
		fmt.Println()
		note("tokens：%d（提示 %d / 回复 %d）· 用时 %d ms",
			res.AI.Usage.Total, res.AI.Usage.Prompt, res.AI.Usage.Completion, res.AI.Elapsed)
	}
}

// ── small helpers ────────────────────────────────────────────────────────

func readAll(f *os.File) (string, error) {
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	if fi.Mode()&os.ModeCharDevice != 0 {
		// Nothing piped in: telling the user beats blocking on the terminal.
		return "", fmt.Errorf("把文件路径传给命令，或者用管道：type settings.json | appvault lint -")
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func humanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB"}
	v := float64(n)
	i := -1
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if v >= 10 {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func indent(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n")
}
