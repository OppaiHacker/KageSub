package subs

import (
	"fmt"
	"strconv"
	"strings"
)

// srtDoc is a parsed SubRip file.
type srtDoc struct {
	events  []*Event
	newline string
}

// ParseSRT parses an SRT document. It is liberal about blank-line separation
// and indices, which real-world files are frequently sloppy about.
func ParseSRT(s string) (Document, error) {
	nl := detectNewline(s)
	body := strings.ReplaceAll(s, "\r\n", "\n")
	body = strings.TrimPrefix(body, "\xEF\xBB\xBF")

	blocks := splitSRTBlocks(body)
	doc := &srtDoc{newline: nl}
	idx := 0
	for _, b := range blocks {
		lines := strings.Split(b, "\n")
		// Drop a leading numeric index line if present.
		if len(lines) > 0 {
			if _, err := strconv.Atoi(strings.TrimSpace(lines[0])); err == nil {
				lines = lines[1:]
			}
		}
		if len(lines) == 0 {
			continue
		}
		start, end, ok := parseSRTTiming(lines[0])
		if !ok {
			continue
		}
		text := strings.Join(lines[1:], "\n")
		idx++
		doc.events = append(doc.events, &Event{
			Index:   idx,
			StartMS: start,
			EndMS:   end,
			Text:    text,
		})
	}
	if len(doc.events) == 0 {
		return nil, fmt.Errorf("SRT: no cues found")
	}
	return doc, nil
}

func (d *srtDoc) Format() Format   { return FormatSRT }
func (d *srtDoc) Events() []*Event { return d.events }

func (d *srtDoc) Serialize() string {
	var b strings.Builder
	for i, ev := range d.events {
		if i > 0 {
			b.WriteString(d.newline)
		}
		b.WriteString(strconv.Itoa(i + 1))
		b.WriteString(d.newline)
		b.WriteString(formatSRTTime(ev.StartMS))
		b.WriteString(" --> ")
		b.WriteString(formatSRTTime(ev.EndMS))
		b.WriteString(d.newline)
		// Convert internal "\n" back to the document newline.
		b.WriteString(strings.ReplaceAll(ev.Text, "\n", d.newline))
		b.WriteString(d.newline)
	}
	return b.String()
}

// splitSRTBlocks splits on runs of one or more blank lines.
func splitSRTBlocks(body string) []string {
	var blocks []string
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			blocks = append(blocks, strings.Join(cur, "\n"))
			cur = nil
		}
	}
	for _, ln := range strings.Split(body, "\n") {
		if strings.TrimSpace(ln) == "" {
			flush()
			continue
		}
		cur = append(cur, ln)
	}
	flush()
	return blocks
}

// parseSRTTiming parses "HH:MM:SS,mmm --> HH:MM:SS,mmm" (ignoring any trailing
// position coordinates).
func parseSRTTiming(line string) (start, end int, ok bool) {
	parts := strings.SplitN(line, "-->", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	s, err1 := parseSRTTime(parts[0])
	endField := strings.TrimSpace(parts[1])
	// Drop optional WebVTT-style cue settings after the end timestamp.
	if i := strings.IndexAny(endField, " \t"); i >= 0 {
		endField = endField[:i]
	}
	e, err2 := parseSRTTime(endField)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return s, e, true
}
