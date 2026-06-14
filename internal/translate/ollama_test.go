package translate_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"kagesub/internal/subs"
	"kagesub/internal/translate"
)

// TestOllamaReal exercises the real Ollama HTTP path if a server with a model
// is reachable. It skips otherwise, so it is safe in CI without Ollama.
func TestOllamaReal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	probe := translate.NewOllama("", "")
	models, err := probe.ListModels(ctx)
	if err != nil || len(models) == 0 {
		t.Skip("ollama not running or no models installed")
	}
	o := translate.NewOllama("", translate.PickOllamaModel(models))
	if err := o.Health(ctx); err != nil {
		t.Skipf("ollama health: %v", err)
	}

	// Translate through the full Engine so tag protection is real too.
	doc, _ := subs.ParseSRT("1\n00:00:01,000 --> 00:00:04,000\n<i>Hello,</i> how are you?\n\n2\n00:00:05,000 --> 00:00:08,000\nI will protect everyone.\n")
	recs, err := translate.New(o).Translate(ctx, doc.Events(),
		translate.Options{SourceLang: "en", TargetLang: "pl", UseGlossary: false}, nil)
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("want 2 records, got %d", len(recs))
	}
	for i, r := range recs {
		if r.Err != "" {
			t.Errorf("line %d error: %s", i, r.Err)
		}
		if strings.TrimSpace(r.Translation) == "" {
			t.Errorf("line %d empty translation", i)
		}
		t.Logf("line %d: %q -> %q", i, r.Source, r.Translation)
	}
}
