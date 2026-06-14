// Package library manages the on-disk media pipeline: scanning the intake
// folder, grouping files into series, moving processed originals aside, and
// placing translated copies into per-series folders.
package library

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var videoExts = map[string]bool{
	".mkv": true, ".mp4": true, ".m4v": true, ".avi": true, ".mov": true,
	".webm": true, ".ts": true, ".wmv": true, ".flv": true, ".mpg": true,
	".mpeg": true, ".m2ts": true, ".ogv": true,
}

// IsVideo reports whether a path looks like a video by extension.
func IsVideo(path string) bool { return videoExts[strings.ToLower(filepath.Ext(path))] }

// ScanIntake lists video files directly inside dir (non-recursive, so the
// finished/ subfolder is ignored).
func ScanIntake(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if IsVideo(e.Name()) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out, nil
}

var (
	reBrackets = regexp.MustCompile(`[\[\(\{][^\]\)\}]*[\]\)\}]`)
	reQuality  = regexp.MustCompile(`(?i)\b(2160p|1080p|720p|480p|4k|x264|x265|h\.?264|h\.?265|hevc|avc|10bit|8bit|bluray|blu-ray|bdrip|brrip|webrip|web-dl|webdl|web|hdtv|dvdrip|remux|aac|flac|opus|dts|ac3|ddp?5\.1|dual[ ._-]?audio|multi(?:sub)?|subs?|uncensored|repack|proper|batch)\b`)
	// Episode markers, in priority order. Each captures the episode number.
	reEpisode = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bS\d{1,2}\s*E(\d{1,3})\b`),
		regexp.MustCompile(`(?i)\bEp(?:isode)?[ ._-]*(\d{1,3})\b`),
		regexp.MustCompile(`(?i)\bE(\d{1,3})\b`),
		regexp.MustCompile(`(?i)[ ._-]-[ ._-]*(\d{1,3})(?:[ ._-]|$)`), // "Series - 012"
		regexp.MustCompile(`(?i)[ ._-]#(\d{1,3})\b`),
	}
	reSep = regexp.MustCompile(`[ ._]+`)
)

// ParseName extracts a normalized series slug and an episode number (0 if none)
// from a media filename.
func ParseName(filename string) (slug string, episode int) {
	name := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	name = reBrackets.ReplaceAllString(name, " ")
	name = strings.ReplaceAll(name, "_", " ")
	name = strings.ReplaceAll(name, ".", " ")

	cut := len(name)
	for _, re := range reEpisode {
		if loc := re.FindStringSubmatchIndex(name); loc != nil {
			if n, err := strconv.Atoi(name[loc[2]:loc[3]]); err == nil {
				episode = n
				if loc[0] < cut {
					cut = loc[0]
				}
				break
			}
		}
	}

	series := name[:cut]
	series = reQuality.ReplaceAllString(series, " ")
	slug = slugify(series)
	if slug == "" {
		// Episode marker ate everything — fall back to the whole cleaned name.
		slug = slugify(reQuality.ReplaceAllString(name, " "))
	}
	if slug == "" {
		slug = "untitled"
	}
	return slug, episode
}

// slugify lowercases, keeps alphanumerics, and joins words with underscores.
func slugify(s string) string {
	s = reSep.ReplaceAllString(strings.TrimSpace(s), " ")
	var b strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127:
			b.WriteRune(r)
			prevUnderscore = false
		case r == ' ' || r == '-':
			if !prevUnderscore && b.Len() > 0 {
				b.WriteByte('_')
				prevUnderscore = true
			}
		}
	}
	return strings.Trim(b.String(), "_")
}

// TranslatedTarget returns the series folder slug and the filename for the
// translated copy, preserving the original container extension.
func TranslatedTarget(originalPath string) (series, outName string) {
	slug, ep := ParseName(originalPath)
	ext := filepath.Ext(originalPath)
	if ep > 0 {
		return slug, fmt.Sprintf("%s_ep%d%s", slug, ep, ext)
	}
	return slug, slug + ext
}

// MoveToFinished moves the processed original into finishedDir, avoiding
// clobbering with a numeric suffix.
func MoveToFinished(orig, finishedDir string) (string, error) {
	if err := os.MkdirAll(finishedDir, 0o755); err != nil {
		return "", err
	}
	dest := uniquePath(filepath.Join(finishedDir, filepath.Base(orig)))
	if err := moveFile(orig, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// PlaceTranslated moves the translated video into translatedDir/<series>/ under
// outName (created from TranslatedTarget). srcTmp is consumed.
func PlaceTranslated(srcTmp, translatedDir, series, outName string) (string, error) {
	dir := filepath.Join(translatedDir, series)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dest := uniquePath(filepath.Join(dir, outName))
	if err := moveFile(srcTmp, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// uniquePath appends " (n)" before the extension until the path is free.
func uniquePath(path string) string {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
}

// moveFile renames, falling back to copy+remove across filesystems.
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		in.Close()
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		in.Close()
		out.Close()
		return err
	}
	in.Close()
	if err := out.Close(); err != nil {
		return err
	}
	return os.Remove(src)
}
