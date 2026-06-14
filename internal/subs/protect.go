package subs

import (
	"fmt"
	"regexp"
	"strings"
)

// Inline ASS override blocks: {\i1}, {\an8}, {\pos(...)}, drawing commands, etc.
var assOverrideRe = regexp.MustCompile(`\{[^}]*\}`)

// ASS escapes / line controls outside of override blocks: \N (hard break),
// \n (soft break), \h (hard space).
var assEscapeRe = regexp.MustCompile(`\\[Nnh]`)

// sentinel wraps a placeholder index using rare bracket runes the model will
// not translate or reflow. Example: ⟦0⟧.
func sentinel(i int) string { return fmt.Sprintf("⟦%d⟧", i) }

// Protect replaces every inline tag / escape with an opaque placeholder so the
// translator never sees, reorders, or mangles formatting. It returns the
// protected text plus the ordered list of original fragments for Restore.
//
// Protecting is format-agnostic: SRT can carry <i>/<b>/<font> HTML-ish tags and
// the occasional ASS override, so we protect those too.
func Protect(text string) (protected string, tokens []string) {
	repl := func(s string) string {
		tokens = append(tokens, s)
		return sentinel(len(tokens) - 1)
	}
	out := assOverrideRe.ReplaceAllStringFunc(text, repl)
	out = assEscapeRe.ReplaceAllStringFunc(out, repl)
	out = htmlTagRe.ReplaceAllStringFunc(out, repl)
	return out, tokens
}

// htmlTagRe matches SRT inline markup such as <i>, </i>, <font color="#fff">.
var htmlTagRe = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)

// Restore re-inserts protected fragments. It walks high-to-low so that
// placeholder ⟦10⟧ is not partially matched by ⟦1⟧.
func Restore(text string, tokens []string) string {
	for i := len(tokens) - 1; i >= 0; i-- {
		text = strings.ReplaceAll(text, sentinel(i), tokens[i])
	}
	return text
}

// LeftoverSentinels reports placeholder indices the model failed to echo back
// (dropped a tag) — a structural verification failure.
func LeftoverSentinels(text string) []string {
	return sentinelScanRe.FindAllString(text, -1)
}

var sentinelScanRe = regexp.MustCompile(`⟦\d+⟧`)

// TagSignature is an order-independent multiset of the inline tags in a line.
// Two lines with the same signature carry the same formatting, which is what
// verification checks across the original and the translation.
func TagSignature(text string) map[string]int {
	sig := map[string]int{}
	for _, m := range assOverrideRe.FindAllString(text, -1) {
		sig[m]++
	}
	for _, m := range assEscapeRe.FindAllString(text, -1) {
		sig[m]++
	}
	for _, m := range htmlTagRe.FindAllString(text, -1) {
		sig[m]++
	}
	return sig
}

// stripTags removes inline tags for length/readability measurement.
func stripTags(text string) string {
	out := assOverrideRe.ReplaceAllString(text, "")
	out = assEscapeRe.ReplaceAllString(out, " ")
	out = htmlTagRe.ReplaceAllString(out, "")
	return strings.TrimSpace(out)
}
