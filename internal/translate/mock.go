package translate

import (
	"context"
	"strings"
)

// Mock is an offline, dependency-free backend that tags each line with the
// target language code. It preserves placeholders so the full pipeline
// (protect -> translate -> restore -> verify -> re-mux) can be exercised with
// no model pulled and no service running. Useful for demos and tests.
type Mock struct{}

func (Mock) Name() string                            { return "mock" }
func (Mock) Health(context.Context) error            { return nil }

func (Mock) Translate(_ context.Context, lines []string, opt Options) ([]string, error) {
	tag := opt.TargetLang
	if tag == "" {
		tag = "xx"
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = "[" + tag + "] " + strings.TrimSpace(l)
	}
	return out, nil
}
