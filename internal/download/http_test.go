package download

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHTTPDownloadAndChecksum(t *testing.T) {
	payload := []byte("KageSub test payload " + strings.Repeat("x", 2048))
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	ctx := context.Background()

	// Correct checksum -> success, file named from URL.
	p, err := HTTP(ctx, srv.URL+"/clip.mp4", dir, hexSum, nil)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if filepath.Base(p) != "clip.mp4" {
		t.Errorf("filename: got %q", filepath.Base(p))
	}
	got, _ := os.ReadFile(p)
	if string(got) != string(payload) {
		t.Errorf("content mismatch")
	}

	// Wrong checksum -> error, partial removed.
	os.Remove(p)
	if _, err := HTTP(ctx, srv.URL+"/clip2.mp4", dir, "deadbeef", nil); err == nil {
		t.Errorf("expected checksum mismatch error")
	}
}
