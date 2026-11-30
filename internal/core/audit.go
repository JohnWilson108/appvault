package core

import (
	"context"

	"github.com/JohnWilson108/appvault/internal/ai"
	"github.com/JohnWilson108/appvault/internal/lint"
)

// AuditRequest is one file to check.
type AuditRequest struct {
	App     string `json:"app"`
	AppName string `json:"app_name"`
	Name    string `json:"name"` // used for format detection: settings.json, App.config, x.ini
	Content string `json:"content"`
	WithAI  bool   `json:"with_ai"`
}

// AuditResult is the static report plus, when asked and configured, the
// written review.
type AuditResult struct {
	Lint    lint.Report `json:"lint"`
	AI      *ai.Result  `json:"ai,omitempty"`
	AIError string      `json:"ai_error,omitempty"`
	AIReady bool        `json:"ai_ready"`
}

// Audit checks a file: always offline, with the model when requested. It needs
// no vault, so the CLI can audit any file on disk.
func Audit(ctx context.Context, req AuditRequest) (*AuditResult, error) {
	rep := lint.Check(req.Name, req.Content)
	out := &AuditResult{Lint: rep}

	cfg := ai.ConfigFromSettings()
	out.AIReady = cfg.Ready()
	if !req.WithAI {
		return out, nil
	}
	if !cfg.Ready() {
		out.AIError = "还没有配置 AI 接口。在「设置 → AI 审计」里选一个服务商，填入 API Key 和模型即可。"
		return out, nil
	}
	res, err := ai.Audit(ctx, cfg, ai.Request{
		App:     req.App,
		AppName: firstNonEmpty(req.AppName, req.App),
		Rel:     req.Name,
		Content: req.Content,
		Lint:    rep,
	})
	if err != nil {
		out.AIError = err.Error()
		return out, nil
	}
	out.AI = res
	return out, nil
}

// AuditSnapshotFile is the common case: check a stored file by reference.
func (s *Service) AuditSnapshotFile(ctx context.Context, ref, app, rel string, withAI bool) (*AuditResult, error) {
	v, err := s.ReadFile(ref, app, rel)
	if err != nil {
		return nil, err
	}
	name := v.Rel
	if i := lastSlash(name); i >= 0 {
		name = name[i+1:]
	}
	return Audit(ctx, AuditRequest{
		App: app, AppName: app, Name: name, Content: v.Content, WithAI: withAI,
	})
}

// Lint profile YAML before it is saved, so a typo never reaches the disk.
func CheckProfile(name, content string) lint.Report { return lint.Check(name, content) }

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func lastSlash(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '/' || s[i] == '\\' {
			return i
		}
	}
	return -1
}
