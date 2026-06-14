// Command kagesub is a terminal dashboard for translating video subtitles with
// a local, free engine. It manages a queue of jobs sourced from local files,
// HTTP links, or torrents; translates them across a multithreaded worker pool;
// and files the results into a tidy library, grouping episodes by series.
package main

import (
	"fmt"
	"os"

	"kagesub/internal/tui"
)

func main() {
	args := os.Args[1:]
	for _, a := range args {
		if a == "-h" || a == "--help" {
			usage()
			return
		}
	}

	var path string
	if len(args) > 0 {
		path = args[0]
	}

	if err := tui.Run(path); err != nil {
		fmt.Fprintln(os.Stderr, "kagesub:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`KageSub — local subtitle translator (TUI dashboard)

Usage:
  kagesub [path-to-video]      open the dashboard (optionally enqueue a file)

Dashboard:
  Library    drop videos in ./videos (or browse) and enqueue them
  Downloads  paste HTTP/HTTPS links (resumable, optional sha256 verify)
  Torrents   add magnets or .torrent files, monitor/pause/resume/remove
  Queue      live monitor of the multithreaded translation pipeline
  Settings   backend, default source/target language, worker count — persisted

Folder layout (created under the base dir):
  ./videos              intake — files you drop here are read
  ./videos/finished     originals moved here after translation
  ./translated/<series>/<series>_epN.ext   translated copies, grouped by series
  ./torrents            .torrent files to pick up
  ./downloads           scratch space for HTTP + torrent downloads

Translation backends (local & free, auto-detected):
  Ollama          ollama serve && ollama pull qwen2.5:7b   (recommended)
  LibreTranslate  docker run -p 5000:5000 libretranslate/libretranslate
  Mock            offline echo, exercises the whole pipeline for testing

Environment:
  KAGESUB_DIR       base folder (default: current directory)
  KAGESUB_BACKEND   auto | ollama | libretranslate | mock
  KAGESUB_MODEL     Ollama model tag (e.g. qwen2.5:7b, aya:8b)
  OLLAMA_HOST, LIBRETRANSLATE_URL, LIBRETRANSLATE_API_KEY

Settings are saved to <base>/kagesub.json. Requires ffmpeg + ffprobe on PATH.
`)
}
