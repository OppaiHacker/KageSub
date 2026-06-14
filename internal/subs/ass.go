package subs

import (
	"fmt"
	"strings"
)

// assDoc is a parsed ASS/SSA file. To guarantee lossless round-tripping we keep
// every physical line. Dialogue lines are additionally parsed into fields so we
// can swap out just the text; all other lines (headers, styles, comments) are
// emitted verbatim.
type assDoc struct {
	lines   []assLine
	newline string
	colSep  string // separator originally seen after "Format:" ("," or ", ")
	events  []*Event
}

type assLine struct {
	raw    string   // original text, used when ev == nil
	ev     *Event   // non-nil for a Dialogue line we own
	prefix string   // "Dialogue" (kept for completeness)
	fields []string // field values in Format order
	textIx int      // index of the Text field within fields
}

// ParseASS parses an ASS/SSA document.
func ParseASS(s string) (Document, error) {
	nl := detectNewline(s)
	// Normalize for splitting but remember the original newline for output.
	body := strings.ReplaceAll(s, "\r\n", "\n")
	rawLines := strings.Split(body, "\n")

	doc := &assDoc{newline: nl, colSep: ","}
	var format []string
	textIx := -1
	inEvents := false
	idx := 0

	for _, ln := range rawLines {
		trimmed := strings.TrimSpace(ln)
		lower := strings.ToLower(trimmed)

		if strings.HasPrefix(lower, "[") && strings.HasSuffix(lower, "]") {
			inEvents = lower == "[events]"
			doc.lines = append(doc.lines, assLine{raw: ln})
			continue
		}

		if inEvents && strings.HasPrefix(lower, "format:") {
			cols := splitTrim(trimmed[len("format:"):])
			format = cols
			for i, c := range cols {
				if strings.EqualFold(c, "text") {
					textIx = i
				}
			}
			doc.lines = append(doc.lines, assLine{raw: ln})
			continue
		}

		if inEvents && strings.HasPrefix(lower, "dialogue:") && textIx >= 0 {
			fields := splitDialogue(trimmed[len("dialogue:"):], len(format))
			if len(fields) == len(format) {
				idx++
				ev := &Event{Index: idx, Text: strings.TrimSpace(fields[textIx])}
				ev.Style = fieldByName(format, fields, "Style")
				if v := fieldByName(format, fields, "Start"); v != "" {
					ev.StartMS, _ = parseASSTime(v)
				}
				if v := fieldByName(format, fields, "End"); v != "" {
					ev.EndMS, _ = parseASSTime(v)
				}
				// Field values are stored trimmed; Text is reattached from ev.
				trimmedFields := make([]string, len(fields))
				for i, f := range fields {
					trimmedFields[i] = strings.TrimSpace(f)
				}
				al := assLine{ev: ev, prefix: "Dialogue", fields: trimmedFields, textIx: textIx}
				doc.lines = append(doc.lines, al)
				doc.events = append(doc.events, ev)
				continue
			}
		}

		doc.lines = append(doc.lines, assLine{raw: ln})
	}

	if textIx < 0 {
		return nil, fmt.Errorf("ASS: no [Events] Format line with a Text column found")
	}
	return doc, nil
}

func (d *assDoc) Format() Format    { return FormatASS }
func (d *assDoc) Events() []*Event  { return d.events }

func (d *assDoc) Serialize() string {
	out := make([]string, 0, len(d.lines))
	for _, al := range d.lines {
		if al.ev == nil {
			out = append(out, al.raw)
			continue
		}
		fields := make([]string, len(al.fields))
		copy(fields, al.fields)
		fields[al.textIx] = al.ev.Text
		// Refresh timing fields in case the translator (or an edit) moved them;
		// normally untouched.
		out = append(out, al.prefix+": "+strings.Join(fields, ","))
	}
	return strings.Join(out, d.newline)
}

// --- field helpers ----------------------------------------------------------

func splitTrim(s string) []string {
	parts := strings.Split(s, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// splitDialogue splits a Dialogue value line into exactly n fields. The final
// field (Text) keeps any commas it contains.
func splitDialogue(s string, n int) []string {
	s = strings.TrimSpace(s)
	if n <= 0 {
		return []string{s}
	}
	return strings.SplitN(s, ",", n)
}

func fieldByName(format, fields []string, name string) string {
	for i, c := range format {
		if strings.EqualFold(c, name) && i < len(fields) {
			return strings.TrimSpace(fields[i])
		}
	}
	return ""
}
