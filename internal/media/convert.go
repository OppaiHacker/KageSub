package media

import (
	"bufio"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// ConvertPreset is a named transcoding recipe.
type ConvertPreset struct {
	ID    string
	Label string
	Ext   string   // output container extension
	Args  []string // codec args inserted before the output path
}

// ConvertPresets are the format options offered after translation.
var ConvertPresets = []ConvertPreset{
	{
		ID:    "remux-mkv",
		Label: "Remux to MKV — copy all streams, no re-encode (instant, lossless)",
		Ext:   ".mkv",
		Args:  []string{"-c", "copy"},
	},
	{
		ID:    "remux-mp4",
		Label: "Remux to MP4 — copy video/audio, subs to mov_text (fast)",
		Ext:   ".mp4",
		Args:  []string{"-c:v", "copy", "-c:a", "copy", "-c:s", "mov_text"},
	},
	{
		ID:    "h264-mp4",
		Label: "Re-encode H.264 + AAC (MP4) — broad compatibility",
		Ext:   ".mp4",
		Args:  []string{"-c:v", "libx264", "-crf", "20", "-preset", "medium", "-c:a", "aac", "-b:a", "192k", "-c:s", "mov_text"},
	},
	{
		ID:    "h265-mp4",
		Label: "Re-encode H.265/HEVC + AAC (MP4) — smaller files",
		Ext:   ".mp4",
		Args:  []string{"-c:v", "libx265", "-crf", "24", "-preset", "medium", "-c:a", "aac", "-b:a", "192k", "-c:s", "mov_text"},
	},
	{
		ID:    "webm-vp9",
		Label: "Re-encode VP9 + Opus (WebM) — web streaming",
		Ext:   ".webm",
		Args:  []string{"-c:v", "libvpx-vp9", "-crf", "32", "-b:v", "0", "-c:a", "libopus"},
	},
}

// PresetByID looks up a preset.
func PresetByID(id string) (ConvertPreset, bool) {
	for _, p := range ConvertPresets {
		if p.ID == id {
			return p, true
		}
	}
	return ConvertPreset{}, false
}

// Convert transcodes input to outPath using a preset, reporting 0..1 progress.
func Convert(ctx context.Context, input, outPath string, preset ConvertPreset, totalMS int, cb func(float64)) error {
	args := []string{"-y", "-i", input, "-map", "0:v?", "-map", "0:a?"}
	// WebM can't carry most subtitle codecs; drop subs there.
	if preset.Ext != ".webm" {
		args = append(args, "-map", "0:s?")
	}
	args = append(args, preset.Args...)
	args = append(args, "-progress", "pipe:1", "-nostats", outPath)
	return runFFmpeg(ctx, args, totalMS, cb)
}

// runFFmpeg executes ffmpeg, streaming progress from stdout and capturing
// stderr for error reporting.
func runFFmpeg(ctx context.Context, args []string, totalMS int, cb func(float64)) error {
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	readProgress(bufio.NewScanner(stdout), totalMS, cb)
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("ffmpeg failed: %w\n%s", err, tail([]byte(stderr.String())))
	}
	return nil
}
