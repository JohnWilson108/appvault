package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/JohnWilson108/appvault/internal/core"
	"github.com/JohnWilson108/appvault/internal/search"
)

// tool is one MCP tool: a description, a JSON schema and a handler.
type tool struct {
	name        string
	title       string
	description string
	schema      map[string]any
	run         func(ctx context.Context, s *Server, args map[string]any) (any, error)
}

func (s *Server) tools() map[string]tool {
	list := []tool{
		{
			name:  "vault_status",
			title: "仓库概览",
			description: "列出这台机器上已配置的应用、安装状态、文件数量，以及所有快照。" +
				"第一次调用先看这个，确定后面要用的 app id 和 snapshot id。",
			schema: obj(nil),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				snaps, _ := svc.Snapshots()
				apps := svc.Status(false)
				detected := 0
				for _, a := range apps {
					if a.Detected {
						detected++
					}
				}
				return map[string]any{
					"vault":        svc.V.Root,
					"machine":      svc.V.Meta.Machine,
					"apps":         apps,
					"snapshots":    snaps,
					"app_count":    len(apps),
					"detected":     detected,
					"warnings":     svc.Warnings,
					"search_tools": "内置 fd/grep：用 search 工具按文件名或内容检索快照",
				}, nil
			},
		},
		{
			name:        "list_apps",
			title:       "列出应用",
			description: "列出所有 profile 及其在本机的安装检测结果。detected_only=true 只看已安装的。",
			schema: obj(map[string]any{
				"detected_only": prop("boolean", "只看本机已安装的应用"),
			}),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				all := svc.Status(false)
				if boolean(args, "detected_only") {
					out := all[:0]
					for _, a := range all {
						if a.Detected {
							out = append(out, a)
						}
					}
					all = out
				}
				return all, nil
			},
		},
		{
			name:        "list_snapshots",
			title:       "快照列表",
			description: "按时间倒序列出快照，含每个快照的应用数、文件数、大小和备注。",
			schema:      obj(nil),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				return svc.Snapshots()
			},
		},
		{
			name:        "list_files",
			title:       "快照内容",
			description: "列出某个快照里每个应用存了哪些文件（相对路径、来源、大小、是否脱敏）。snapshot 省略时用最新一份。",
			schema: obj(map[string]any{
				"snapshot": prop("string", "快照 id、唯一前缀或 latest"),
			}),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				return svc.Tree(str(args, "snapshot"))
			},
		},
		{
			name:        "read_config",
			title:       "读取配置",
			description: "读出快照里某个文件的完整内容。返回 lang（json/yaml/xml/ini/reg）和 dest（还原时会写到哪里）。",
			schema: obj(map[string]any{
				"snapshot": prop("string", "快照 id 或 latest"),
				"app":      strProp("应用 id，例如 vscode"),
				"rel":      strProp("文件相对路径，例如 settings.json"),
			}, "app", "rel"),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				v, err := svc.ReadFile(str(args, "snapshot"), str(args, "app"), str(args, "rel"))
				if err != nil {
					return nil, err
				}
				if v.Binary || v.TooBig {
					return map[string]any{
						"app": v.App, "rel": v.Rel, "size": v.Size, "binary": v.Binary, "too_big": v.TooBig,
						"note": "这个文件不能按文本读取，所以没有返回内容。",
					}, nil
				}
				return map[string]any{
					"snapshot": str(args, "snapshot"), "app": v.App, "rel": v.Rel, "lang": v.Lang,
					"size": v.Size, "redacted": v.Redacted, "dest": v.Dest, "sha256": v.SHA256,
					"content": v.Content,
				}, nil
			},
		},
		{
			name:  "write_config",
			title: "改写快照里的配置",
			description: "把新内容写进快照里的这个文件（只改备份，不动本机）。写之前建议先 audit_config。" +
				"需要让改动生效时再调 push_config。",
			schema: obj(map[string]any{
				"snapshot": prop("string", "快照 id 或 latest"),
				"app":      strProp("应用 id"),
				"rel":      strProp("文件相对路径"),
				"content":  strProp("完整的新内容"),
			}, "app", "rel", "content"),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				v, err := svc.SaveFile(str(args, "snapshot"), str(args, "app"), str(args, "rel"), str(args, "content"))
				if err != nil {
					return nil, err
				}
				return map[string]any{"ok": true, "size": v.Size, "sha256": v.SHA256}, nil
			},
		},
		{
			name:  "push_config",
			title: "写回本机",
			description: "把快照里的一个文件写回它在本机的位置，覆盖前会把旧文件备份到仓库的 backups 目录。" +
				"这是会改动本机配置的操作，调用前请向用户确认。",
			schema: obj(map[string]any{
				"snapshot": prop("string", "快照 id 或 latest"),
				"app":      strProp("应用 id"),
				"rel":      strProp("文件相对路径"),
			}, "app", "rel"),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				dest, err := svc.PushFile(str(args, "snapshot"), str(args, "app"), str(args, "rel"))
				if err != nil {
					return nil, err
				}
				return map[string]any{"ok": true, "written_to": dest}, nil
			},
		},
		{
			name:        "pack",
			title:       "备份配置",
			description: "把选中的应用配置抓成一个新快照。apps 省略且 all=false 时只抓本机已安装的应用。",
			schema: obj(map[string]any{
				"apps": propArray("应用 id 列表，例如 [\"vscode\",\"potplayer\"]"),
				"all":  prop("boolean", "连未安装的 profile 也一起抓"),
				"note": prop("string", "给这次快照的备注"),
			}),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				var events []core.PackEvent
				res, err := svc.Pack(core.PackOptions{
					IDs:  strList(args, "apps"),
					Note: str(args, "note"),
					All:  boolean(args, "all"),
				}, func(ev core.PackEvent) {
					if ev.Status != "packing" {
						events = append(events, ev)
					}
				})
				if err != nil {
					return nil, err
				}
				snap := res.Snapshot
				return map[string]any{
					"snapshot": snap.ID,
					"apps":     len(snap.Apps),
					"files":    snap.TotalFiles(),
					"size":     snap.TotalSize(),
					"skipped":  res.Skipped,
					"failed":   res.Failed,
					"detail":   events,
				}, nil
			},
		},
		{
			name:        "plan_restore",
			title:       "预览还原",
			description: "对比某个快照和本机当前状态，列出会被新增、覆盖、跳过（含掩码）的文件。不改动任何东西。",
			schema: obj(map[string]any{
				"snapshot": prop("string", "快照 id 或 latest"),
				"apps":     propArray("只看这些应用，省略表示全部"),
			}),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				return svc.Plan(str(args, "snapshot"), strList(args, "apps"))
			},
		},
		{
			name:  "restore_snapshot",
			title: "还原快照",
			description: "把快照写回本机。apply=false（默认）只返回计划，不会改动任何文件；" +
				"只有用户明确要求时才传 apply=true。被覆盖的文件会先备份到仓库的 backups 目录。",
			schema: obj(map[string]any{
				"snapshot":       prop("string", "快照 id 或 latest"),
				"apps":           propArray("只还原这些应用"),
				"apply":          prop("boolean", "true 才真正写入；默认 false 只预览"),
				"force_redacted": prop("boolean", "连含 ***REDACTED*** 的文件也写入（会把占位符写进真实配置，慎用）"),
			}),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				plan, err := svc.Plan(str(args, "snapshot"), strList(args, "apps"))
				if err != nil {
					return nil, err
				}
				if !boolean(args, "apply") {
					return map[string]any{
						"applied": false,
						"note":    "这是预览。确认无误后再用 apply=true 调用一次。",
						"plan":    plan,
					}, nil
				}
				res, err := svc.Apply(plan, boolean(args, "force_redacted"))
				if err != nil {
					return nil, err
				}
				return map[string]any{"applied": true, "result": res}, nil
			},
		},
		{
			name:        "verify_snapshot",
			title:       "校验快照",
			description: "重新计算快照里每个文件的 sha256，确认备份没有被改动或损坏。",
			schema: obj(map[string]any{
				"snapshot": prop("string", "快照 id 或 latest"),
			}),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				return svc.Verify(str(args, "snapshot"))
			},
		},
		{
			name:  "search",
			title: "搜索配置",
			description: "内嵌的 fd + grep：按文件名或文件内容检索快照，返回应用、路径、行号和匹配行。" +
				"找「哪个配置里写了这个路径」「哪个应用用这个主题」时用它。",
			schema: obj(map[string]any{
				"query":    strProp("要搜索的文本，regex=true 时按正则解释"),
				"snapshot": prop("string", "限定某个快照，省略表示最新"),
				"content":  prop("boolean", "是否搜索文件内容，默认 true"),
				"regex":    prop("boolean", "把 query 当正则"),
				"profiles": prop("boolean", "同时搜 profile 库"),
				"exts":     propArray("只搜这些扩展名，例如 [\".json\",\".ini\"]"),
				"limit":    prop("number", "最多返回多少条，默认 200"),
			}, "query"),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				opts := search.Options{
					Query:    str(args, "query"),
					Content:  boolDefault(args, "content", true),
					Regex:    boolean(args, "regex"),
					Profiles: boolean(args, "profiles"),
					Exts:     strList(args, "exts"),
					Limit:    intArg(args, "limit"),
				}
				return svc.Search(str(args, "snapshot"), opts)
			},
		},
		{
			name:  "lint_config",
			title: "配置语法检查",
			description: "离线语法检查：JSON/JSONC/YAML/XML/INI/.reg/TOML 解析，报出行号、原因和改法。" +
				"可以直接传 content，也可以传 snapshot+app+rel 检查快照里的文件。",
			schema: obj(map[string]any{
				"content":  prop("string", "要检查的文本"),
				"name":     prop("string", "文件名，用来判断格式，例如 settings.json"),
				"snapshot": prop("string", "也可以指定快照"),
				"app":      prop("string", "应用 id"),
				"rel":      prop("string", "文件相对路径"),
			}),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				return runAudit(ctx, s, args, false)
			},
		},
		{
			name:  "audit_config",
			title: "AI 审计配置",
			description: "先做离线语法检查，再让配置好的大模型解释每个部分的作用、指出有问题的设置并给出改法。" +
				"没配 AI 时只返回语法检查结果。",
			schema: obj(map[string]any{
				"content":  prop("string", "要审计的文本"),
				"name":     prop("string", "文件名，用来判断格式"),
				"snapshot": prop("string", "也可以审计快照里的文件"),
				"app":      prop("string", "应用 id"),
				"rel":      prop("string", "文件相对路径"),
				"with_ai":  prop("boolean", "默认 true；false 时只做语法检查"),
			}),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				return runAudit(ctx, s, args, boolDefault(args, "with_ai", true))
			},
		},
		{
			name:        "add_profile",
			title:       "新增应用规则",
			description: "新增一个 profile：要么给 id+name+from（目录或文件路径，支持 %APPDATA% 变量），要么直接给完整的 YAML。",
			schema: obj(map[string]any{
				"id":   prop("string", "小写 id，用作文件名"),
				"name": prop("string", "显示名"),
				"from": prop("string", "要备份的目录或文件"),
				"to":   prop("string", "还原目标，省略表示还原到 from"),
				"yaml": prop("string", "完整 profile YAML，给了就忽略上面的字段"),
			}),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				m, err := svc.AddProfile(core.AddProfileOptions{
					ID:   str(args, "id"),
					Name: str(args, "name"),
					From: str(args, "from"),
					To:   str(args, "to"),
					YAML: str(args, "yaml"),
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"ok": true, "id": m.ID, "name": m.Name, "sources": len(m.Sources.Files)}, nil
			},
		},
		{
			name:        "read_profile",
			title:       "读取应用规则",
			description: "读出某个 profile 的 YAML 原文，以及它是内置的还是用户自己的。",
			schema: obj(map[string]any{
				"id": strProp("应用 id"),
			}, "id"),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				origin, path, text, err := svc.ProfileSource(str(args, "id"))
				if err != nil {
					return nil, err
				}
				return map[string]any{"id": str(args, "id"), "origin": origin, "path": path, "yaml": text}, nil
			},
		},
		{
			name:        "export_snapshot",
			title:       "导出快照",
			description: "把快照导出成 zip（folder=true 时导出成普通文件夹），target 是目标目录或完整文件名。",
			schema: obj(map[string]any{
				"snapshot": prop("string", "快照 id 或 latest"),
				"target":   strProp("目标目录或 .zip 文件路径"),
				"folder":   prop("boolean", "true 导出成文件夹"),
			}, "target"),
			run: func(ctx context.Context, s *Server, args map[string]any) (any, error) {
				svc, err := s.service()
				if err != nil {
					return nil, err
				}
				var out string
				if boolean(args, "folder") {
					out, err = svc.ExportDir(str(args, "snapshot"), str(args, "target"))
				} else {
					out, err = svc.ExportZip(str(args, "snapshot"), str(args, "target"))
				}
				if err != nil {
					return nil, err
				}
				return map[string]any{"path": out}, nil
			},
		},
	}

	out := make(map[string]tool, len(list))
	for _, t := range list {
		out[t.name] = t
	}
	return out
}

func (s *Server) toolList() []map[string]any {
	tools := s.tools()
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		out = append(out, map[string]any{
			"name":        t.name,
			"title":       t.title,
			"description": t.description,
			"inputSchema": t.schema,
		})
	}
	// Stable order keeps client-side diffs quiet.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j]["name"].(string) < out[j-1]["name"].(string); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func runAudit(ctx context.Context, s *Server, args map[string]any, withAI bool) (any, error) {
	svc, err := s.service()
	if err != nil {
		return nil, err
	}
	content := str(args, "content")
	name := str(args, "name")
	app := str(args, "app")

	if content == "" {
		if app == "" || str(args, "rel") == "" {
			return nil, fmt.Errorf("要么给 content，要么给 app + rel")
		}
		v, err := svc.ReadFile(str(args, "snapshot"), app, str(args, "rel"))
		if err != nil {
			return nil, err
		}
		content = v.Content
		name = v.Rel
		if i := strings.LastIndexAny(name, `/\`); i >= 0 {
			name = name[i+1:]
		}
	}
	if name == "" {
		name = "config"
	}
	return core.Audit(ctx, core.AuditRequest{
		App: app, AppName: app, Name: name, Content: content, WithAI: withAI,
	})
}

// ── schema helpers ──────────────────────────────────────────────────────

func obj(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	schema := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func prop(kind, desc string) map[string]any {
	return map[string]any{"type": kind, "description": desc}
}

func strProp(desc string) map[string]any { return prop("string", desc) }

func propArray(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}

// ── argument helpers ────────────────────────────────────────────────────

func str(args map[string]any, key string) string {
	if v, ok := args[key]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func boolean(args map[string]any, key string) bool { return boolDefault(args, key, false) }

func boolDefault(args map[string]any, key string, def bool) bool {
	if v, ok := args[key]; ok {
		switch t := v.(type) {
		case bool:
			return t
		case string:
			return t == "true" || t == "1" || t == "yes"
		}
	}
	return def
}

func intArg(args map[string]any, key string) int {
	switch t := args[key].(type) {
	case float64:
		return int(t)
	case int:
		return t
	}
	return 0
}

func strList(args map[string]any, key string) []string {
	v, ok := args[key]
	if !ok {
		return nil
	}
	switch t := v.(type) {
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			if s, ok := e.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case string:
		if strings.TrimSpace(t) == "" {
			return nil
		}
		parts := strings.Split(t, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
