package subs

import (
	"strings"
	"testing"
)

const sampleASS = `[Script Info]
Title: Test
ScriptType: v4.00+

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour
Style: Default,Arial,20,&H00FFFFFF

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:01.00,0:00:03.50,Default,,0,0,0,,{\i1}Hello,{\i0} world\Nsecond line
Comment: 0,0:00:00.00,0:00:00.00,Default,,0,0,0,,this is a note
Dialogue: 0,0:00:04.00,0:00:06.00,Default,Naruto,0,0,0,,Believe it!
`

func TestASSRoundTrip(t *testing.T) {
	doc, err := ParseASS(sampleASS)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	evs := doc.Events()
	if len(evs) != 2 {
		t.Fatalf("want 2 dialogue events (comment excluded), got %d", len(evs))
	}
	if evs[0].StartMS != 1000 || evs[0].EndMS != 3500 {
		t.Errorf("timing parse: got %d..%d", evs[0].StartMS, evs[0].EndMS)
	}
	if evs[0].Text != `{\i1}Hello,{\i0} world\Nsecond line` {
		t.Errorf("text with embedded commas mis-parsed: %q", evs[0].Text)
	}
	if evs[1].Style != "Default" {
		t.Errorf("style: got %q", evs[1].Style)
	}
	// Untouched serialize must reproduce the input.
	if got := doc.Serialize(); strings.TrimRight(got, "\n") != strings.TrimRight(sampleASS, "\n") {
		t.Errorf("round-trip mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, sampleASS)
	}
}

func TestASSTranslateReplacesOnlyText(t *testing.T) {
	doc, _ := ParseASS(sampleASS)
	doc.Events()[1].Text = "Uwierz w to!"
	out := doc.Serialize()
	if !strings.Contains(out, "Dialogue: 0,0:00:04.00,0:00:06.00,Default,Naruto,0,0,0,,Uwierz w to!") {
		t.Errorf("translated line not serialized correctly:\n%s", out)
	}
	if !strings.Contains(out, "Comment: 0,0:00:00.00,0:00:00.00,Default,,0,0,0,,this is a note") {
		t.Errorf("comment line should be preserved verbatim")
	}
}

const sampleSRT = `1
00:00:01,000 --> 00:00:03,500
<i>Hello</i> world

2
00:00:04,000 --> 00:00:06,000
Believe it!
Second line
`

func TestSRTRoundTrip(t *testing.T) {
	doc, err := ParseSRT(sampleSRT)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	evs := doc.Events()
	if len(evs) != 2 {
		t.Fatalf("want 2 cues, got %d", len(evs))
	}
	if evs[0].StartMS != 1000 || evs[0].EndMS != 3500 {
		t.Errorf("timing: %d..%d", evs[0].StartMS, evs[0].EndMS)
	}
	if evs[1].Text != "Believe it!\nSecond line" {
		t.Errorf("multiline text: %q", evs[1].Text)
	}
	got := strings.ReplaceAll(doc.Serialize(), "\r\n", "\n")
	if strings.TrimRight(got, "\n") != strings.TrimRight(sampleSRT, "\n") {
		t.Errorf("round-trip mismatch:\n%s", got)
	}
}

func TestProtectRestore(t *testing.T) {
	in := `{\i1}Hello,{\i0} <b>world</b>\Nnext`
	prot, toks := Protect(in)
	if strings.Contains(prot, `{\i1}`) || strings.Contains(prot, "<b>") || strings.Contains(prot, `\N`) {
		t.Errorf("protect left raw tags: %q", prot)
	}
	if len(LeftoverSentinels(prot)) != len(toks) {
		t.Errorf("sentinel count mismatch: %d placeholders, %d tokens", len(LeftoverSentinels(prot)), len(toks))
	}
	// Simulate a translation that keeps placeholders but changes prose.
	translated := strings.Replace(prot, "Hello,", "Czesc,", 1)
	translated = strings.Replace(translated, "next", "dalej", 1)
	restored := Restore(translated, toks)
	if restored != `{\i1}Czesc,{\i0} <b>world</b>\Ndalej` {
		t.Errorf("restore: %q", restored)
	}
	if len(LeftoverSentinels(restored)) != 0 {
		t.Errorf("restore left sentinels: %q", restored)
	}
}

func TestTagSignature(t *testing.T) {
	a := `{\i1}Hello{\i0}\Nworld`
	b := `{\i1}Witaj{\i0}\Nswiecie`
	if !equalSig(TagSignature(a), TagSignature(b)) {
		t.Errorf("matching formatting should have equal signatures")
	}
	c := `Witaj swiecie` // dropped all tags
	if equalSig(TagSignature(a), TagSignature(c)) {
		t.Errorf("dropped tags should change signature")
	}
}

func TestCPS(t *testing.T) {
	e := &Event{StartMS: 0, EndMS: 1000, Text: `{\i1}12345{\i0}`}
	if got := e.CPS(); got != 5 {
		t.Errorf("CPS should ignore tags: want 5, got %v", got)
	}
}

func equalSig(a, b map[string]int) bool {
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
