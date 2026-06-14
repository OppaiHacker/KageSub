// Package media wraps ffmpeg/ffprobe for the operations KageSub needs:
// inspecting a video's subtitle tracks, extracting a chosen track to a text
// file, muxing a translated track back in, and transcoding to another
// container/codec. Everything shells out to the system ffmpeg.
package media

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Stream is one elementary stream from ffprobe.
type Stream struct {
	Index     int    // absolute stream index in the file
	Type      string // "video", "audio", "subtitle", ...
	Codec     string // codec_name
	Lang      string // tags.language (ISO 639-2), may be empty
	Title     string // tags.title, may be empty
	Default   bool
	Forced    bool
	subOrder  int // 0-based position among subtitle streams
	WidthPx   int
	HeightPx  int
	ChannelsN int
}

// SubtitleTextBased reports whether a subtitle stream is text (extractable to
// ASS/SRT) rather than bitmap (PGS/VOBSUB — would need OCR).
func (s Stream) SubtitleTextBased() bool {
	switch strings.ToLower(s.Codec) {
	case "ass", "ssa", "subrip", "srt", "mov_text", "webvtt", "text", "stl":
		return true
	default:
		return false
	}
}

// PreferredExt returns the extraction extension for a text subtitle stream.
func (s Stream) PreferredExt() string {
	switch strings.ToLower(s.Codec) {
	case "ass", "ssa":
		return ".ass"
	default:
		return ".srt"
	}
}

// SubOrder is the 0-based index of this stream among subtitle streams.
func (s Stream) SubOrder() int { return s.subOrder }

// Label is a human description for lists.
func (s Stream) Label() string {
	parts := []string{fmt.Sprintf("#%d", s.Index), s.Codec}
	if s.Lang != "" {
		parts = append(parts, s.Lang)
	}
	if s.Title != "" {
		parts = append(parts, "\""+s.Title+"\"")
	}
	flags := []string{}
	if s.Default {
		flags = append(flags, "default")
	}
	if s.Forced {
		flags = append(flags, "forced")
	}
	if !s.SubtitleTextBased() {
		flags = append(flags, "bitmap/OCR-needed")
	}
	if len(flags) > 0 {
		parts = append(parts, "["+strings.Join(flags, ",")+"]")
	}
	return strings.Join(parts, "  ")
}

// Info is the result of probing a media file.
type Info struct {
	Path       string
	DurationMS int
	Streams    []Stream
}

// Subtitles returns the subtitle streams in file order.
func (in *Info) Subtitles() []Stream {
	var out []Stream
	for _, s := range in.Streams {
		if s.Type == "subtitle" {
			out = append(out, s)
		}
	}
	return out
}

// CountSubtitles returns how many subtitle streams exist (the index a newly
// appended track will take).
func (in *Info) CountSubtitles() int { return len(in.Subtitles()) }

// Probe runs ffprobe and parses streams + duration.
func Probe(ctx context.Context, path string) (*Info, error) {
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_streams",
		"-show_format",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe failed for %s: %w", filepath.Base(path), err)
	}

	var raw struct {
		Streams []struct {
			Index       int    `json:"index"`
			CodecName   string `json:"codec_name"`
			CodecType   string `json:"codec_type"`
			Width       int    `json:"width"`
			Height      int    `json:"height"`
			Channels    int    `json:"channels"`
			Disposition struct {
				Default int `json:"default"`
				Forced  int `json:"forced"`
			} `json:"disposition"`
			Tags map[string]string `json:"tags"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parse ffprobe output: %w", err)
	}

	info := &Info{Path: path}
	if secs, err := strconv.ParseFloat(strings.TrimSpace(raw.Format.Duration), 64); err == nil {
		info.DurationMS = int(secs * 1000)
	}
	subOrder := 0
	for _, s := range raw.Streams {
		st := Stream{
			Index:     s.Index,
			Type:      s.CodecType,
			Codec:     s.CodecName,
			Default:   s.Disposition.Default == 1,
			Forced:    s.Disposition.Forced == 1,
			WidthPx:   s.Width,
			HeightPx:  s.Height,
			ChannelsN: s.Channels,
		}
		if s.Tags != nil {
			st.Lang = firstNonEmpty(s.Tags["language"], s.Tags["LANGUAGE"])
			st.Title = firstNonEmpty(s.Tags["title"], s.Tags["TITLE"])
		}
		if s.CodecType == "subtitle" {
			st.subOrder = subOrder
			subOrder++
		}
		info.Streams = append(info.Streams, st)
	}
	return info, nil
}

// ExtractSubtitle writes the chosen subtitle stream to outPath as text.
func ExtractSubtitle(ctx context.Context, input string, stream Stream, outPath string) error {
	if !stream.SubtitleTextBased() {
		return fmt.Errorf("stream #%d is %s (bitmap); OCR is required and not yet supported", stream.Index, stream.Codec)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-y",
		"-i", input,
		"-map", fmt.Sprintf("0:%d", stream.Index),
		outPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("extract subtitle: %w\n%s", err, tail(out))
	}
	return nil
}

// firstNonEmpty returns the first non-empty string.
func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// tail returns the last ~1200 bytes of command output for error context.
func tail(b []byte) string {
	const n = 1200
	if len(b) > n {
		b = b[len(b)-n:]
	}
	return strings.TrimSpace(string(b))
}

// readProgress parses ffmpeg's `-progress pipe:1` stream and reports a 0..1
// fraction via cb, using the known total duration.
func readProgress(r *bufio.Scanner, totalMS int, cb func(float64)) {
	for r.Scan() {
		line := r.Text()
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "out_time_us", "out_time_ms":
			if cb == nil || totalMS <= 0 {
				continue
			}
			n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil {
				continue
			}
			var ms float64
			if k == "out_time_us" {
				ms = float64(n) / 1000.0
			} else {
				ms = float64(n)
			}
			f := ms / float64(totalMS)
			if f > 1 {
				f = 1
			}
			cb(f)
		case "progress":
			if v == "end" && cb != nil {
				cb(1)
			}
		}
	}
}
