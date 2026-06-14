package translate

import (
	"context"
	"strings"
)

// Config selects and configures a backend.
type Config struct {
	Backend     string // "auto", "ollama", "libretranslate", "mock"
	OllamaURL   string
	OllamaModel string
	LibreURL    string
	LibreAPIKey string
}

// Resolve picks a concrete backend from config. For "auto" it prefers a running
// Ollama with an installed model, then a running LibreTranslate, and finally the
// offline Mock so the app is always usable. The returned note explains the
// choice for display in the UI.
func Resolve(ctx context.Context, cfg Config) (Backend, string) {
	switch strings.ToLower(cfg.Backend) {
	case "ollama":
		o := newOllamaResolved(ctx, cfg)
		return o, "Ollama (local LLM): " + o.Model
	case "libretranslate", "libre":
		return NewLibre(cfg.LibreURL, cfg.LibreAPIKey), "LibreTranslate (local MT)"
	case "mock":
		return Mock{}, "Mock backend (offline echo — for testing only)"
	}

	// auto
	o := newOllamaResolved(ctx, cfg)
	if o.Health(ctx) == nil {
		return o, "auto -> Ollama (local LLM): " + o.Model
	}
	lib := NewLibre(cfg.LibreURL, cfg.LibreAPIKey)
	if lib.Health(ctx) == nil {
		return lib, "auto -> LibreTranslate (local MT)"
	}
	return Mock{}, "auto -> no local engine found; using Mock. Start Ollama (ollama serve + ollama pull qwen2.5:7b) or LibreTranslate."
}

// newOllamaResolved builds an Ollama backend, auto-selecting an installed model
// when none was configured.
func newOllamaResolved(ctx context.Context, cfg Config) *Ollama {
	o := NewOllama(cfg.OllamaURL, cfg.OllamaModel)
	if cfg.OllamaModel == "" {
		if models, err := o.ListModels(ctx); err == nil && len(models) > 0 {
			o.Model = PickOllamaModel(models)
		}
	}
	return o
}

// PickOllamaModel chooses the best translation-capable installed model by a
// simple preference order; falls back to the first one.
func PickOllamaModel(installed []string) string {
	prefer := []string{"aya", "qwen2.5", "qwen2", "gemma2", "gemma3", "llama3.1", "llama3", "mistral"}
	for _, p := range prefer {
		for _, m := range installed {
			if strings.Contains(strings.ToLower(m), p) {
				return m
			}
		}
	}
	if len(installed) > 0 {
		return installed[0]
	}
	return "qwen2.5:7b"
}
