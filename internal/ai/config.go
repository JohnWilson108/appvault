package ai

import (
	"os"
	"strings"

	"github.com/JohnWilson108/appvault/internal/settings"
)

// ConfigFromSettings builds a Config from the saved preferences, letting
// environment variables win so keys never have to touch the disk:
//
//	APPVAULT_AI_KEY, APPVAULT_AI_BASE, APPVAULT_AI_MODEL
//
// Provider-specific key variables (DEEPSEEK_API_KEY, OPENAI_API_KEY,
// OPENROUTER_API_KEY, MOONSHOT_API_KEY, DASHSCOPE_API_KEY) are also honoured.
func ConfigFromSettings() Config {
	saved := settings.Load().AI
	cfg := Config{
		Provider: saved.Provider,
		BaseURL:  firstNonEmpty(os.Getenv("APPVAULT_AI_BASE"), saved.BaseURL),
		APIKey:   firstNonEmpty(os.Getenv("APPVAULT_AI_KEY"), saved.APIKey),
		Model:    firstNonEmpty(os.Getenv("APPVAULT_AI_MODEL"), saved.Model),
	}
	if cfg.APIKey == "" {
		for _, key := range keyEnvFor(cfg.Provider) {
			if v := strings.TrimSpace(os.Getenv(key)); v != "" {
				cfg.APIKey = v
				break
			}
		}
	}
	if cfg.BaseURL == "" || cfg.Model == "" {
		// Fill the blanks from the preset so a half-configured provider still
		// works once the key is present.
		if p, ok := FindPreset(cfg.Provider); ok {
			if cfg.BaseURL == "" {
				cfg.BaseURL = p.BaseURL
			}
			if cfg.Model == "" {
				cfg.Model = p.Model
			}
		}
	}
	return cfg
}

// FindPreset looks up a provider shortcut by id.
func FindPreset(id string) (Preset, bool) {
	for _, p := range Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

func keyEnvFor(provider string) []string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "deepseek":
		return []string{"DEEPSEEK_API_KEY"}
	case "openai":
		return []string{"OPENAI_API_KEY"}
	case "openrouter":
		return []string{"OPENROUTER_API_KEY"}
	case "moonshot":
		return []string{"MOONSHOT_API_KEY"}
	case "zhipu":
		return []string{"ZHIPU_API_KEY", "GLM_API_KEY"}
	case "qwen":
		return []string{"DASHSCOPE_API_KEY", "QWEN_API_KEY"}
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
