package translate_test

import (
	"context"
	"strings"
	"testing"

	"kagesub/internal/subs"
	"kagesub/internal/translate"
	"kagesub/internal/verify"
)

const sample = `[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:01.00,0:00:03.00,Default,,0,0,0,,{\i1}Hello there{\i0}\Nfriend
Dialogue: 0,0:00:04.00,0:00:06.00,Default,,0,0,0,,Believe it!
`

// TestEnginePipeline runs the full protect -> translate -> restore -> verify
// pipeline against the offline Mock backend and asserts that formatting tags
// survive and verification passes.
func TestEnginePipeline(t *testing.T) {
	doc, err := subs.ParseASS(sample)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	eng := translate.New(translate.Mock{})
	recs, err := eng.Translate(context.Background(), doc.Events(), translate.Options{TargetLang: "pl"}, nil)
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("want 2 records, got %d", len(recs))
	}

	// Tags must be restored into the translated event text.
	first := doc.Events()[0].Text
	if !strings.Contains(first, `{\i1}`) || !strings.Contains(first, `\N`) {
		t.Errorf("formatting tags not restored: %q", first)
	}
	if strings.Contains(first, "⟦") {
		t.Errorf("placeholder left unrestored: %q", first)
	}
	if !strings.Contains(first, "[pl]") {
		t.Errorf("mock did not translate: %q", first)
	}

	// Verification should find no structural/formatting errors.
	rep := verify.Check(recs, verify.Options{})
	if !rep.OK() {
		t.Errorf("verify reported errors: %s\n%+v", rep.Summary(), rep.Findings)
	}

	// Serializing back must keep timing and only swap text.
	out := doc.Serialize()
	if !strings.Contains(out, "0:00:01.00,0:00:03.00") {
		t.Errorf("timing changed:\n%s", out)
	}
}

// TestVerifyCatchesDroppedTag ensures the formatting check actually fires.
func TestVerifyCatchesDroppedTag(t *testing.T) {
	rec := translate.Record{
		Event:       &subs.Event{Index: 1, StartMS: 0, EndMS: 3000},
		Source:      `{\i1}Hello{\i0}`,
		Translation: `Witaj`, // dropped both tags
	}
	rec.Event.Text = rec.Translation
	rep := verify.Check([]translate.Record{rec}, verify.Options{})
	if rep.Warnings == 0 {
		t.Errorf("expected a formatting warning for dropped tags, got: %s", rep.Summary())
	}
}
