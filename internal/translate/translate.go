// Package translate turns parsed subtitle events into translated ones using
// 100% local, free backends — Ollama (local LLM) or LibreTranslate (local MT
// server). No paid API, no network egress beyond your own machine.
//
// The Engine owns the format-preservation pipeline (tag protection, batching,
// glossary consistency, progress reporting). A Backend only has to translate a
// batch of already-protected plain strings; everything fragile lives here so
// every backend benefits from it.
package translate

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"kagesub/internal/subs"
)

// Options controls a translation run.
type Options struct {
	SourceLang string            // ISO code or "auto"
	TargetLang string            // ISO code, e.g. "pl"
	BatchSize  int               // lines per backend call (default 24)
	UseGlossary bool             // build a frozen term list first (LLM backends)
	Glossary   map[string]string // source term -> target term (frozen)
}

func (o Options) batchSize() int {
	if o.BatchSize <= 0 {
		return 24
	}
	return o.BatchSize
}

// Stage marks where a run is in its lifecycle, for the UI.
type Stage string

const (
	StageGlossary    Stage = "building glossary"
	StageTranslating Stage = "translating"
	StageDone        Stage = "done"
)

// Progress is streamed to the UI as a run proceeds.
type Progress struct {
	Stage Stage
	Done  int // events translated so far
	Total int // events to translate
	Note  string
}

// Record is the before/after for one event, consumed by verification and the
// review UI.
type Record struct {
	Event       *subs.Event
	Source      string // original text, tags included
	Translation string // restored translation (also written to Event.Text)
	Err         string // non-empty if this line failed
}

// Backend translates batches of protected plain strings. Implementations must
// return exactly len(lines) results in the same order, or an error.
type Backend interface {
	Name() string
	// Health verifies the backend is reachable and usable.
	Health(ctx context.Context) error
	// Translate one batch. Input lines have inline tags already replaced by
	// opaque placeholders that must be preserved verbatim.
	Translate(ctx context.Context, lines []string, opt Options) ([]string, error)
}

// GlossaryBuilder is implemented by backends able to extract a consistent term
// list (LLMs). MT backends omit it.
type GlossaryBuilder interface {
	BuildGlossary(ctx context.Context, samples []string, opt Options) (map[string]string, error)
}

// Engine runs the pipeline over a backend.
type Engine struct {
	Backend Backend
}

// New returns an Engine bound to a backend.
func New(b Backend) *Engine { return &Engine{Backend: b} }

// Translate protects, batches, translates, restores, and writes translations
// back into the events' Text fields. It streams Progress on ch (which it does
// NOT close — the caller owns it) and returns one Record per translated event.
func (e *Engine) Translate(ctx context.Context, events []*subs.Event, opt Options, ch chan<- Progress) ([]Record, error) {
	// Select non-empty, translatable events.
	type item struct {
		ev     *subs.Event
		source string
		prot   string
		tokens []string
	}
	var items []item
	for _, ev := range events {
		if strings.TrimSpace(stripForCheck(ev.Text)) == "" {
			continue // pure tags / blank — leave untouched
		}
		prot, toks := subs.Protect(ev.Text)
		items = append(items, item{ev: ev, source: ev.Text, prot: prot, tokens: toks})
	}
	total := len(items)
	send := func(p Progress) {
		if ch != nil {
			p.Total = total
			ch <- p
		}
	}

	if total == 0 {
		send(Progress{Stage: StageDone})
		return nil, nil
	}

	// Optional glossary pre-pass for consistency (LLM backends only).
	if opt.UseGlossary && opt.Glossary == nil {
		if gb, ok := e.Backend.(GlossaryBuilder); ok {
			send(Progress{Stage: StageGlossary, Note: "scanning for names & terms"})
			samples := make([]string, 0, len(items))
			for _, it := range items {
				samples = append(samples, stripForCheck(it.source))
			}
			gl, err := gb.BuildGlossary(ctx, dedupeCap(samples, 250), opt)
			if err == nil {
				opt.Glossary = gl
				send(Progress{Stage: StageGlossary, Note: fmt.Sprintf("locked %d terms", len(gl))})
			} else {
				send(Progress{Stage: StageGlossary, Note: "skipped (" + err.Error() + ")"})
			}
		}
	}

	records := make([]Record, total)
	for i := range items {
		records[i] = Record{Event: items[i].ev, Source: items[i].source}
	}

	bs := opt.batchSize()
	done := 0
	for start := 0; start < total; start += bs {
		if err := ctx.Err(); err != nil {
			return records, err
		}
		end := start + bs
		if end > total {
			end = total
		}
		batch := items[start:end]
		lines := make([]string, len(batch))
		for i, it := range batch {
			lines[i] = it.prot
		}

		out, err := e.Backend.Translate(ctx, lines, opt)
		if err != nil || len(out) != len(lines) {
			// Record the failure per line but keep going so one bad batch does
			// not sink the whole file.
			msg := "batch failed"
			if err != nil {
				msg = err.Error()
			} else {
				msg = fmt.Sprintf("backend returned %d/%d lines", len(out), len(lines))
			}
			for i := range batch {
				records[start+i].Err = msg
			}
			done += len(batch)
			send(Progress{Stage: StageTranslating, Done: done, Note: msg})
			continue
		}

		for i, it := range batch {
			tr := subs.Restore(out[i], it.tokens)
			it.ev.Text = tr
			records[start+i].Translation = tr
		}
		done += len(batch)
		send(Progress{Stage: StageTranslating, Done: done})
	}

	send(Progress{Stage: StageDone, Done: done})
	return records, nil
}

// stripForCheck removes placeholders/tags to test if a line carries real text.
func stripForCheck(s string) string {
	s = subs.Restore(s, nil) // no-op, keeps signature symmetric
	return strings.TrimSpace(stripTagsLoose(s))
}

func stripTagsLoose(s string) string {
	// Cheap: drop {...} and <...> and backslash escapes for emptiness test.
	var b strings.Builder
	depthCurly := 0
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '{':
			depthCurly++
		case r == '}':
			if depthCurly > 0 {
				depthCurly--
			}
		case depthCurly > 0:
			// inside override block, skip
		case r == '\\' && i+1 < len(runes) && (runes[i+1] == 'N' || runes[i+1] == 'n' || runes[i+1] == 'h'):
			i++
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// dedupeCap returns up to n unique, non-empty samples preserving first-seen order.
func dedupeCap(in []string, n int) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
		if len(out) >= n {
			break
		}
	}
	return out
}

// SortedGlossary renders a glossary deterministically for prompts.
func SortedGlossary(g map[string]string) string {
	if len(g) == 0 {
		return ""
	}
	keys := make([]string, 0, len(g))
	for k := range g {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s => %s\n", k, g[k])
	}
	return b.String()
}
