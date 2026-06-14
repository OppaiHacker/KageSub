// Package download fetches media for the queue, either over HTTP(S) (resumable,
// with optional checksum verification) or via BitTorrent (embedded peer-to-peer
// client; pieces are integrity-checked against the .torrent by the protocol).
package download

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// Progress reports bytes downloaded so far. Total is -1 if unknown.
type Progress struct {
	Done  int64
	Total int64
}

// HTTP downloads rawurl into destDir, resuming a prior partial download when the
// server supports Range requests. If wantSHA (hex sha256) is non-empty the
// finished file is verified and removed on mismatch. cb receives progress.
func HTTP(ctx context.Context, rawurl, destDir, wantSHA string, cb func(Progress)) (string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	name := filenameFromURL(rawurl)
	dest := filepath.Join(destDir, name)
	part := dest + ".part"

	var existing int64
	if fi, err := os.Stat(part); err == nil {
		existing = fi.Size()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawurl, nil)
	if err != nil {
		return "", err
	}
	if existing > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existing))
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var f *os.File
	var total int64 = -1

	switch resp.StatusCode {
	case http.StatusOK: // server ignored Range; start fresh
		existing = 0
		f, err = os.Create(part)
		total = resp.ContentLength
	case http.StatusPartialContent: // resume
		f, err = os.OpenFile(part, os.O_WRONLY|os.O_APPEND, 0o644)
		if t := totalFromContentRange(resp.Header.Get("Content-Range")); t > 0 {
			total = t
		} else if resp.ContentLength > 0 {
			total = existing + resp.ContentLength
		}
	case http.StatusRequestedRangeNotSatisfiable: // already complete
		if existing > 0 {
			return finalize(part, dest, wantSHA)
		}
		return "", fmt.Errorf("download: range not satisfiable and no partial file")
	default:
		return "", fmt.Errorf("download: unexpected status %s", resp.Status)
	}
	if err != nil {
		return "", err
	}

	cw := &countingWriter{done: existing, total: total, cb: cb}
	if _, err := io.Copy(io.MultiWriter(f, cw), resp.Body); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return finalize(part, dest, wantSHA)
}

// finalize verifies the checksum (if requested) and promotes .part to its final
// name.
func finalize(part, dest, wantSHA string) (string, error) {
	if wantSHA != "" {
		got, err := SHA256File(part)
		if err != nil {
			return "", err
		}
		if !strings.EqualFold(got, wantSHA) {
			os.Remove(part)
			return "", fmt.Errorf("checksum mismatch: got %s want %s", got, wantSHA)
		}
	}
	if err := os.Rename(part, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// SHA256File returns the hex sha256 of a file.
func SHA256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func filenameFromURL(rawurl string) string {
	u, err := url.Parse(rawurl)
	if err == nil {
		if base := path.Base(u.Path); base != "" && base != "." && base != "/" {
			return sanitizeName(base)
		}
	}
	return "download.bin"
}

func sanitizeName(s string) string {
	s = filepath.Base(s) // strip any path components
	if s == "" || s == "." || s == ".." {
		return "download.bin"
	}
	return s
}

// totalFromContentRange parses "bytes 200-1023/1024" -> 1024.
func totalFromContentRange(cr string) int64 {
	i := strings.LastIndexByte(cr, '/')
	if i < 0 {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(cr[i+1:]), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

type countingWriter struct {
	done  int64
	total int64
	cb    func(Progress)
}

func (c *countingWriter) Write(p []byte) (int, error) {
	c.done += int64(len(p))
	if c.cb != nil {
		c.cb(Progress{Done: c.done, Total: c.total})
	}
	return len(p), nil
}
