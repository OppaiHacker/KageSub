package media

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// MuxSubtitle appends a translated subtitle file to a video as a new track,
// copying all existing streams. newSubOrder is the subtitle-relative index the
// new track will occupy (i.e. the original subtitle count), used to tag its
// language/title/disposition.
func MuxSubtitle(ctx context.Context, video, subPath, outPath, lang, title string, makeDefault bool, newSubOrder, totalMS int, cb func(float64)) error {
	args := []string{
		"-y",
		"-i", video,
		"-i", subPath,
		"-map", "0:v?",
		"-map", "0:a?",
		"-map", "0:s?",
		"-map", "0:t?", // attachments (e.g. ASS fonts) for MKV
		"-map", "1:0",
		"-c", "copy",
	}
	// Subtitle codec depends on the output container.
	if isMP4Like(outPath) {
		args = append(args, "-c:s", "mov_text")
	}
	subSpec := fmt.Sprintf("s:%d", newSubOrder)
	if lang != "" {
		args = append(args, "-metadata:"+subSpec, "language="+toISO639_2(lang))
	}
	if title != "" {
		args = append(args, "-metadata:"+subSpec, "title="+title)
	}
	if makeDefault {
		args = append(args, "-disposition:"+subSpec, "default")
	}
	args = append(args, "-progress", "pipe:1", "-nostats", outPath)
	return runFFmpeg(ctx, args, totalMS, cb)
}

// SuggestMuxedPath proposes an output path that won't clobber the source.
func SuggestMuxedPath(video, lang string) string {
	ext := filepath.Ext(video)
	base := strings.TrimSuffix(video, ext)
	// Prefer MKV for output since it carries ASS + fonts losslessly.
	outExt := ext
	if outExt == "" {
		outExt = ".mkv"
	}
	return fmt.Sprintf("%s.%s-kagesub%s", base, lang, outExt)
}

// SuggestSidecarPath proposes a sidecar subtitle path (e.g. video.pl.ass).
func SuggestSidecarPath(video, lang, subExt string) string {
	ext := filepath.Ext(video)
	base := strings.TrimSuffix(video, ext)
	return fmt.Sprintf("%s.%s%s", base, lang, subExt)
}

func isMP4Like(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mov":
		return true
	}
	return false
}

// toISO639_2 maps a few common 2-letter codes to the 3-letter codes Matroska
// prefers. Unknown codes pass through unchanged.
func toISO639_2(code string) string {
	m := map[string]string{
		"en": "eng", "pl": "pol", "ja": "jpn", "es": "spa", "de": "deu",
		"fr": "fra", "it": "ita", "pt": "por", "ru": "rus", "uk": "ukr",
		"zh": "zho", "ko": "kor", "ar": "ara", "tr": "tur", "nl": "nld",
		"cs": "ces",
	}
	if v, ok := m[strings.ToLower(code)]; ok {
		return v
	}
	return code
}
