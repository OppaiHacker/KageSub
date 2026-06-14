package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Libre is a backend for a local LibreTranslate server (default
// http://localhost:5000). LibreTranslate runs Argos/OPUS-MT neural models fully
// offline and free. It is lighter than an LLM but has no notion of glossary or
// tone — pure phrase translation — so the Engine's structural verification
// matters more here.
type Libre struct {
	BaseURL string
	APIKey  string
	client  *http.Client
}

// NewLibre builds a LibreTranslate backend.
func NewLibre(baseURL, apiKey string) *Libre {
	if baseURL == "" {
		baseURL = "http://localhost:5000"
	}
	return &Libre{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  apiKey,
		client:  &http.Client{Timeout: 120 * time.Second},
	}
}

func (l *Libre) Name() string { return "libretranslate" }

// Health verifies the server is up by listing supported languages.
func (l *Libre) Health(ctx context.Context) error {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(cctx, http.MethodGet, l.BaseURL+"/languages", nil)
	resp, err := l.client.Do(req)
	if err != nil {
		return fmt.Errorf("libretranslate not reachable at %s (%w)", l.BaseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("libretranslate returned %s", resp.Status)
	}
	return nil
}

// Translate sends the whole batch in a single array request.
func (l *Libre) Translate(ctx context.Context, lines []string, opt Options) ([]string, error) {
	src := opt.SourceLang
	if src == "" {
		src = "auto"
	}
	reqBody := map[string]any{
		"q":      lines,
		"source": src,
		"target": opt.TargetLang,
		"format": "text",
	}
	if l.APIKey != "" {
		reqBody["api_key"] = l.APIKey
	}
	bj, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.BaseURL+"/translate", bytes.NewReader(bj))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := l.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		if e.Error != "" {
			return nil, fmt.Errorf("libretranslate: %s", e.Error)
		}
		return nil, fmt.Errorf("libretranslate returned %s", resp.Status)
	}
	// translatedText is an array when q is an array.
	var out struct {
		TranslatedText []string `json:"translatedText"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.TranslatedText) != len(lines) {
		return nil, fmt.Errorf("libretranslate returned %d/%d lines", len(out.TranslatedText), len(lines))
	}
	return out.TranslatedText, nil
}
