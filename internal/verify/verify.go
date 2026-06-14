// Package verify checks a finished translation for the failure modes that
// matter for subtitles, without needing a human to read every line. It is the
// automated half of quality control; the TUI surfaces the findings so a human
// can fix the few lines that are actually flagged.
//
// Layers:
//   - structural: nothing failed, no empty lines, no dropped placeholders
//   - formatting: inline tag multiset preserved (italics, positioning, breaks)
//   - readability: characters-per-second within a legible budget
//   - fidelity:    line not left identical to the source (likely untranslated)
package verify

import (
	"fmt"
	"strings"

	"kagesub/internal/subs"
	"kagesub/internal/translate"
)

// Severity ranks a finding.
type Severity int

const (
	Info Severity = iota
	Warn
	Error
)

func (s Severity) String() string {
	switch s {
	case Error:
		return "ERROR"
	case Warn:
		return "WARN"
	default:
		return "INFO"
	}
}

// Finding is one issue tied to a subtitle line.
type Finding struct {
	EventIndex int // subs.Event.Index (1-based)
	Severity   Severity
	Code       string
	Message    string
}

// Options tunes the checks.
type Options struct {
	CPSLimit float64 // max characters-per-second before a readability warning
}

func (o Options) cpsLimit() float64 {
	if o.CPSLimit <= 0 {
		return 21 // common professional ceiling (~17-21)
	}
	return o.CPSLimit
}

// Report aggregates findings.
type Report struct {
	Findings []Finding
	Total    int
	Errors   int
	Warnings int
}

// OK reports whether the translation passed with no errors.
func (r Report) OK() bool { return r.Errors == 0 }

// Summary is a one-line headline for the UI.
func (r Report) Summary() string {
	if r.Total == 0 {
		return "nothing to verify"
	}
	if r.Errors == 0 && r.Warnings == 0 {
		return fmt.Sprintf("all %d lines passed", r.Total)
	}
	return fmt.Sprintf("%d lines: %d errors, %d warnings", r.Total, r.Errors, r.Warnings)
}

// Check runs all verification layers over the translation records.
func Check(records []translate.Record, opt Options) Report {
	limit := opt.cpsLimit()
	rep := Report{Total: len(records)}

	add := func(f Finding) {
		rep.Findings = append(rep.Findings, f)
		switch f.Severity {
		case Error:
			rep.Errors++
		case Warn:
			rep.Warnings++
		}
	}

	for _, rec := range records {
		idx := 0
		if rec.Event != nil {
			idx = rec.Event.Index
		}

		// Structural: did the backend fail this line?
		if rec.Err != "" {
			add(Finding{idx, Error, "failed", "backend error: " + rec.Err})
			continue
		}

		tr := rec.Translation
		if strings.TrimSpace(subsStrip(tr)) == "" {
			add(Finding{idx, Error, "empty", "translation is empty"})
			continue
		}

		// Structural: every protected tag must have been restored.
		if leftovers := subs.LeftoverSentinels(tr); len(leftovers) > 0 {
			add(Finding{idx, Error, "placeholder", fmt.Sprintf("unrestored placeholder(s): %s", strings.Join(leftovers, " "))})
		}

		// Formatting: inline tag multiset must match the source.
		if !sameSig(subs.TagSignature(rec.Source), subs.TagSignature(tr)) {
			add(Finding{idx, Warn, "tags", "inline formatting tags differ from source"})
		}

		// Readability: characters-per-second budget.
		if rec.Event != nil {
			if cps := rec.Event.CPS(); cps > limit {
				add(Finding{idx, Warn, "cps", fmt.Sprintf("reading speed %.0f cps exceeds %.0f (line too long for its duration)", cps, limit)})
			}
		}

		// Fidelity: identical to source usually means untranslated.
		if looksUntranslated(rec.Source, tr) {
			add(Finding{idx, Warn, "unchanged", "translation identical to source (possibly untranslated)"})
		}
	}
	return rep
}

func sameSig(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// looksUntranslated reports when source and translation are the same once tags
// and whitespace are removed, and the text has letters (so it's not just "!!").
func looksUntranslated(src, tr string) bool {
	s := strings.ToLower(strings.Join(strings.Fields(subsStrip(src)), " "))
	t := strings.ToLower(strings.Join(strings.Fields(subsStrip(tr)), " "))
	if s == "" || s != t {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || r > 127 {
			return true
		}
	}
	return false
}

// subsStrip removes inline tags for text-content comparison.
func subsStrip(s string) string {
	sig := subs.TagSignature(s)
	out := s
	for tag := range sig {
		out = strings.ReplaceAll(out, tag, " ")
	}
	return out
}
