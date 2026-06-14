// Package subs parses and serializes subtitle files (ASS/SSA and SRT) while
// keeping timing and styling separate from the translatable text. The goal is
// lossless round-tripping: everything except the dialogue text survives a
// parse -> translate -> serialize cycle byte-for-byte.
package subs

import (
	"fmt"
	"strings"
)

// Format identifies a subtitle container.
type Format string

const (
	FormatASS Format = "ass"
	FormatSRT Format = "srt"
)

// Event is a single translatable line. Text is mutable: the translator writes
// the translation back into it. Everything else is metadata used for
// verification (timing -> reading speed) and re-assembly.
type Event struct {
	Index   int    // 1-based position among translatable events
	StartMS int    // start time, milliseconds
	EndMS   int    // end time, milliseconds
	Style   string // ASS style name; empty for SRT
	Text    string // dialogue text, including inline tags
}

// DurationMS is how long the line is on screen.
func (e *Event) DurationMS() int {
	d := e.EndMS - e.StartMS
	if d < 0 {
		return 0
	}
	return d
}

// CPS returns characters-per-second, the standard subtitle readability metric.
// Lines above ~20 CPS are hard to read in the time available.
func (e *Event) CPS() float64 {
	d := e.DurationMS()
	if d <= 0 {
		return 0
	}
	runes := len([]rune(stripTags(e.Text)))
	return float64(runes) / (float64(d) / 1000.0)
}

// Document is a parsed subtitle file.
type Document interface {
	// Format reports the container kind.
	Format() Format
	// Events returns the translatable events in file order. The returned
	// pointers are live: writing to Event.Text changes what Serialize emits.
	Events() []*Event
	// Serialize renders the document back to its on-disk text form.
	Serialize() string
}

// Parse auto-detects the format from the raw bytes and parses accordingly.
func Parse(data []byte) (Document, error) {
	s := string(data)
	trimmed := strings.TrimLeft(strings.TrimPrefix(s, "\xEF\xBB\xBF"), " \t\r\n")
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "[script info]"), strings.Contains(lower, "[v4+ styles]"), strings.Contains(lower, "[events]"):
		return ParseASS(s)
	default:
		return ParseSRT(s)
	}
}

// ParseByExt parses using a known file extension (".ass", ".ssa", ".srt").
// Falls back to content detection for anything else.
func ParseByExt(data []byte, ext string) (Document, error) {
	switch strings.ToLower(strings.TrimPrefix(ext, ".")) {
	case "ass", "ssa":
		return ParseASS(string(data))
	case "srt":
		return ParseSRT(string(data))
	default:
		return Parse(data)
	}
}

// --- time helpers -----------------------------------------------------------

// parseASSTime parses "H:MM:SS.cs" (centisecond precision) into milliseconds.
func parseASSTime(s string) (int, error) {
	s = strings.TrimSpace(s)
	var h, m, sec, cs int
	// ASS centiseconds are exactly two digits.
	n, err := fmt.Sscanf(s, "%d:%d:%d.%d", &h, &m, &sec, &cs)
	if err != nil || n != 4 {
		return 0, fmt.Errorf("bad ASS timestamp %q", s)
	}
	return ((h*60+m)*60+sec)*1000 + cs*10, nil
}

// formatASSTime renders milliseconds as "H:MM:SS.cs".
func formatASSTime(ms int) string {
	if ms < 0 {
		ms = 0
	}
	cs := (ms % 1000) / 10
	sec := ms / 1000 % 60
	m := ms / 60000 % 60
	h := ms / 3600000
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, sec, cs)
}

// parseSRTTime parses "HH:MM:SS,mmm" into milliseconds. A '.' separator is
// tolerated since some tools emit it.
func parseSRTTime(s string) (int, error) {
	s = strings.TrimSpace(s)
	s = strings.Replace(s, ".", ",", 1)
	var h, m, sec, milli int
	n, err := fmt.Sscanf(s, "%d:%d:%d,%d", &h, &m, &sec, &milli)
	if err != nil || n != 4 {
		return 0, fmt.Errorf("bad SRT timestamp %q", s)
	}
	return ((h*60+m)*60+sec)*1000 + milli, nil
}

// formatSRTTime renders milliseconds as "HH:MM:SS,mmm".
func formatSRTTime(ms int) string {
	if ms < 0 {
		ms = 0
	}
	milli := ms % 1000
	sec := ms / 1000 % 60
	m := ms / 60000 % 60
	h := ms / 3600000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, sec, milli)
}

// detectNewline reports the dominant line ending so we can preserve it.
func detectNewline(s string) string {
	if strings.Contains(s, "\r\n") {
		return "\r\n"
	}
	return "\n"
}
