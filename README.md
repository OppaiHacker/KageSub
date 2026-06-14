# 影 KageSub

A terminal **dashboard** (Go + [Bubble Tea](https://github.com/charmbracelet/bubbletea)) that translates video subtitles with a **100% local, free** engine. It manages a queue of jobs — sourced from local files, HTTP links, or torrents — translates them across a **multithreaded worker pool**, and files the results into a tidy, series-grouped library. No paid APIs, nothing leaves your machine.

```
add (file / link / torrent)  →  download  →  extract sub  →  translate  →  verify  →  mux  →  file away
                                   (P2P/HTTP)   (ffmpeg)      (local LLM)   (4 checks)  (ffmpeg)  (grouped)
```

## Requirements

- **ffmpeg** + **ffprobe** on `PATH`.
- A local translation engine (auto-detected):
  - **[Ollama](https://ollama.com)** *(recommended)* — `ollama serve` then `ollama pull qwen2.5:7b` (or `aya`, `gemma2`). An instruction-tuned LLM handles honorifics, tone, and glossary consistency.
  - **[LibreTranslate](https://github.com/LibreTranslate/LibreTranslate)** — `docker run -p 5000:5000 libretranslate/libretranslate`.
  - **Mock** — built-in offline echo; runs the entire pipeline with nothing installed.

## Build & run

```sh
go build -o bin/kagesub .
./bin/kagesub                 # open the dashboard
./bin/kagesub /path/clip.mkv  # also enqueue a file on start
KAGESUB_DIR=~/anime ./bin/kagesub   # work inside a specific base folder
```

## Folder layout

Created automatically under the base dir (default: current directory, or `KAGESUB_DIR`):

```
videos/                         intake — drop videos here
videos/finished/                originals moved here after translation
translated/<series>/<series>_epN.ext   translated copies, grouped by series
torrents/                       .torrent files to pick up
downloads/                      scratch for HTTP + torrent downloads
kagesub.json                    saved settings
```

Series grouping is automatic: `[Grp] Sword Art Online - 01 [1080p].mkv` and
`Sword.Art.Online.S01E02.1080p.mkv` both land in `translated/sword_art_online/`
as `sword_art_online_ep1.mkv` and `sword_art_online_ep2.mkv`.

## Dashboard

| Section | What it does |
|---|---|
| **Library** | Scans `./videos`; enqueue one, enqueue all, or browse for any file (picker filtered to media + subtitle types). |
| **Downloads** | Paste HTTP/HTTPS links (one per line). Resumable; an optional `sha256` after a space is verified on completion. |
| **Torrents** | Add a magnet or `.torrent` (or `f` to pull every `.torrent` from the folder). Monitor progress, pause, resume, remove. Embedded BitTorrent client — pieces are checksum-verified against the `.torrent` by the protocol. |
| **Queue** | Live monitor of all jobs and their state (`downloading → translating → placing → done`), with per-job progress and cancel. |
| **Settings** | Backend, Ollama model, default source/target language, worker count, glossary toggle, mux-default, sidecar, torrent port. Saved to `kagesub.json` and applied live. |

### Concurrency

The queue runs *N* translation workers (Settings → Workers). Downloads (HTTP and
torrent) run off the worker pool, so fetching and translating happen in parallel;
finished downloads are handed to the next free worker. (Note: a single Ollama
server serializes model inference, so raise workers mainly when using
LibreTranslate or to overlap downloads with translation.)

### Checksums / integrity

- **HTTP**: provide a hex `sha256` and the finished file is verified (removed on mismatch).
- **Torrent**: every piece is verified against the SHA-1 hashes in the metainfo by the BitTorrent protocol — corrupt data is re-fetched automatically.

---

## How translation works

The fragile parts live in the `Engine`; a backend only translates a batch of plain strings.

1. **Parse, keep structure separate.** ASS/SRT parsed losslessly — timing, styles, comments, headers preserved; only dialogue text is touched.
2. **Protect inline tags.** ASS overrides (`{\i1}`, `{\an8}`), breaks (`\N`), HTML-ish SRT tags (`<i>`) → opaque `⟦0⟧` placeholders, restored after. The model never mangles formatting.
3. **Glossary pre-pass (LLM backends).** The model freezes one consistent target rendering for recurring names/terms, injected into every batch → consistent terminology file-wide.
4. **Index-keyed JSON batches.** Lines go out numbered and must return the same indices, so alignment can't drift; per-line fallback on any parse/count problem.

## How verification works

Four automatic layers (`internal/verify`); in the automated queue the summary is stored per job:

- **Structural** — no batch failed, no empty lines, every placeholder restored.
- **Formatting** — inline-tag multiset matches the source (catches dropped italics / `\N`).
- **Readability** — characters-per-second vs. on-screen duration (flags too-fast lines).
- **Fidelity** — a line left identical to the source (likely untranslated).

---

## Project layout

```
internal/config/    persisted settings + folder layout
internal/library/   series detection/grouping, intake scan, move/place
internal/download/  HTTP (resumable + sha256) and embedded BitTorrent client
internal/queue/     multithreaded job engine: download → translate → place
internal/subs/      ASS + SRT parse/serialize, tag protection, CPS
internal/media/     ffprobe/ffmpeg: probe, extract, mux, convert
internal/translate/ Engine + Ollama / LibreTranslate / Mock backends, glossary
internal/verify/    four-layer automated QC
internal/tui/       Bubble Tea dashboard
main.go
```

## Tests

```sh
go test ./...
```

- `subs` — lossless round-trip, tag protect/restore, CPS.
- `library` — series-name parsing and grouping.
- `download` — HTTP download + checksum verify (httptest).
- `translate` — full pipeline (Mock) + dropped-tag detection; real Ollama path (skips if absent).
- `media` — generates a real video with ffmpeg, then probes/extracts/muxes/converts.
- `queue` — local video through the multithreaded pipeline into the grouped library.
- `tui` — drives the dashboard headlessly (settings save, navigation).

## Limits

- **Bitmap subtitles** (PGS/VOBSUB) are listed but need OCR — not translatable yet.
- Translation quality scales with the local model; for JP→EN/PL anime use `qwen2.5:7b` or `aya`, not the tiny test models.
- MKV output carries ASS + fonts losslessly; MP4 downgrades subtitles to `mov_text`.
