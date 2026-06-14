package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"kagesub/internal/subs"
)

const testASS = `[Script Info]
ScriptType: v4.00+

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour
Style: Default,Arial,20,&H00FFFFFF

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:00.50,0:00:01.50,Default,,0,0,0,,{\i1}Hello{\i0} world
Dialogue: 0,0:00:01.60,0:00:02.00,Default,,0,0,0,,Believe it!
`

// genVideo builds a tiny MKV with one embedded ASS subtitle track. It returns
// the path or skips the test if the local ffmpeg cannot encode it.
func genVideo(t *testing.T, dir string) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	assPath := filepath.Join(dir, "sample.ass")
	if err := os.WriteFile(assPath, []byte(testASS), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "in.mkv")
	for _, vcodec := range []string{"libx264", "mpeg4"} {
		cmd := exec.Command("ffmpeg", "-y",
			"-f", "lavfi", "-i", "color=c=black:s=320x240:d=2",
			"-i", assPath,
			"-map", "0:v", "-map", "1:0",
			"-c:v", vcodec, "-preset", "ultrafast",
			"-c:s", "ass", "-shortest", out)
		if vcodec == "mpeg4" {
			// mpeg4 has no -preset.
			cmd = exec.Command("ffmpeg", "-y",
				"-f", "lavfi", "-i", "color=c=black:s=320x240:d=2",
				"-i", assPath,
				"-map", "0:v", "-map", "1:0",
				"-c:v", "mpeg4", "-c:s", "ass", "-shortest", out)
		}
		if err := cmd.Run(); err == nil {
			return out
		}
	}
	t.Skip("ffmpeg cannot encode a test video with this build")
	return ""
}

func TestMediaPipeline(t *testing.T) {
	dir := t.TempDir()
	in := genVideo(t, dir)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Probe.
	info, err := Probe(ctx, in)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if info.DurationMS <= 0 {
		t.Errorf("duration not detected: %d", info.DurationMS)
	}
	subsList := info.Subtitles()
	if len(subsList) != 1 {
		t.Fatalf("want 1 subtitle track, got %d", len(subsList))
	}
	if !subsList[0].SubtitleTextBased() {
		t.Fatalf("expected text subtitle, got codec %q", subsList[0].Codec)
	}

	// Extract -> parse.
	subOut := filepath.Join(dir, "extracted"+subsList[0].PreferredExt())
	if err := ExtractSubtitle(ctx, in, subsList[0], subOut); err != nil {
		t.Fatalf("extract: %v", err)
	}
	data, _ := os.ReadFile(subOut)
	doc, err := subs.ParseByExt(data, subsList[0].PreferredExt())
	if err != nil {
		t.Fatalf("parse extracted: %v", err)
	}
	if len(doc.Events()) != 2 {
		t.Fatalf("want 2 events extracted, got %d", len(doc.Events()))
	}

	// Mux the (pretend-translated) track back as a new subtitle stream.
	muxed := filepath.Join(dir, "muxed.mkv")
	if err := MuxSubtitle(ctx, in, subOut, muxed, "pl", "KageSub pl", false, info.CountSubtitles(), info.DurationMS, nil); err != nil {
		t.Fatalf("mux: %v", err)
	}
	minfo, err := Probe(ctx, muxed)
	if err != nil {
		t.Fatalf("probe muxed: %v", err)
	}
	if got := minfo.CountSubtitles(); got != 2 {
		t.Fatalf("muxed file should have 2 subtitle tracks, got %d", got)
	}

	// Convert (remux) to MKV.
	preset, _ := PresetByID("remux-mkv")
	conv := filepath.Join(dir, "out.mkv")
	if err := Convert(ctx, muxed, conv, preset, minfo.DurationMS, nil); err != nil {
		t.Fatalf("convert: %v", err)
	}
	if fi, err := os.Stat(conv); err != nil || fi.Size() == 0 {
		t.Fatalf("converted file missing/empty: %v", err)
	}
}
