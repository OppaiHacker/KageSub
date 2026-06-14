// Package config holds persisted user settings and the on-disk folder layout
// KageSub works inside:
//
//	<base>/videos              intake — drop videos here, the app reads them
//	<base>/videos/finished     originals are moved here after translation
//	<base>/translated/<series>/<series>_epN.ext   translated copies, grouped
//	<base>/torrents            .torrent files to pick up
//	<base>/downloads           scratch area for HTTP/torrent downloads
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Settings is the persisted configuration.
type Settings struct {
	// Translation
	Backend     string `json:"backend"`      // auto | ollama | libretranslate | mock
	OllamaURL   string `json:"ollama_url"`   // default http://localhost:11434
	OllamaModel string `json:"ollama_model"` // e.g. qwen2.5:7b
	LibreURL    string `json:"libre_url"`
	LibreAPIKey string `json:"libre_api_key"`
	SourceLang  string `json:"source_lang"` // default source, "auto" allowed
	TargetLang  string `json:"target_lang"` // default target
	UseGlossary bool   `json:"use_glossary"`

	// Pipeline
	Concurrency int  `json:"concurrency"`   // parallel translation workers
	MuxDefault  bool `json:"mux_default"`   // mark translated track default
	KeepSidecar bool `json:"keep_sidecar"`  // also write a sidecar subtitle

	// Torrent
	TorrentPort int `json:"torrent_port"` // 0 = pick a free one

	// Layout
	BaseDir string `json:"-"` // root, not serialized (it locates this file)
}

// Default returns sane defaults rooted at baseDir.
func Default(baseDir string) Settings {
	return Settings{
		Backend:     "auto",
		OllamaURL:   "",
		OllamaModel: "",
		SourceLang:  "auto",
		TargetLang:  "en",
		UseGlossary: true,
		Concurrency: 2,
		MuxDefault:  false,
		KeepSidecar: false,
		TorrentPort: 0,
		BaseDir:     baseDir,
	}
}

const fileName = "kagesub.json"

// ConfigPath is where settings live for a given base dir.
func ConfigPath(baseDir string) string { return filepath.Join(baseDir, fileName) }

// Load reads settings from baseDir, falling back to defaults for any missing
// file or field.
func Load(baseDir string) Settings {
	s := Default(baseDir)
	data, err := os.ReadFile(ConfigPath(baseDir))
	if err != nil {
		return s
	}
	_ = json.Unmarshal(data, &s) // best-effort; defaults remain on error
	s.BaseDir = baseDir
	if s.Concurrency < 1 {
		s.Concurrency = 1
	}
	return s
}

// Save writes settings to <base>/kagesub.json.
func (s Settings) Save() error {
	if err := os.MkdirAll(s.BaseDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ConfigPath(s.BaseDir), data, 0o644)
}

// Directory accessors.
func (s Settings) VideosDir() string     { return filepath.Join(s.BaseDir, "videos") }
func (s Settings) FinishedDir() string   { return filepath.Join(s.VideosDir(), "finished") }
func (s Settings) TranslatedDir() string { return filepath.Join(s.BaseDir, "translated") }
func (s Settings) TorrentsDir() string   { return filepath.Join(s.BaseDir, "torrents") }
func (s Settings) DownloadsDir() string  { return filepath.Join(s.BaseDir, "downloads") }

// EnsureDirs creates the folder layout.
func (s Settings) EnsureDirs() error {
	for _, d := range []string{
		s.VideosDir(), s.FinishedDir(), s.TranslatedDir(),
		s.TorrentsDir(), s.DownloadsDir(),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}
