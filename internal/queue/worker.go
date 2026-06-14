package queue

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kagesub/internal/download"
	"kagesub/internal/library"
	"kagesub/internal/media"
	"kagesub/internal/subs"
	"kagesub/internal/translate"
	"kagesub/internal/verify"
)

func (m *Manager) fail(j *Job, err error) {
	m.mutate(func() {
		j.State = Failed
		j.Err = err.Error()
	})
}

func (m *Manager) jobState(id int) State {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.ID == id {
			return j.State
		}
	}
	return Failed
}

// downloadHTTP runs an HTTP download off the worker pool, then hands the file
// to the translation queue.
func (m *Manager) downloadHTTP(j *Job, sha string) {
	ctx, cancel := context.WithCancel(m.ctx)
	m.mutate(func() {
		j.State = Downloading
		j.Stage = "downloading"
		j.cancel = cancel
	})
	path, err := download.HTTP(ctx, j.Source, m.cfg.DownloadsDir(), sha, func(p download.Progress) {
		if p.Total > 0 {
			m.mutate(func() { j.DownFrac = float64(p.Done) / float64(p.Total) })
		}
	})
	if err != nil {
		if ctx.Err() != nil {
			m.mutate(func() { j.State = Canceled })
			return
		}
		m.fail(j, err)
		return
	}
	m.mutate(func() {
		j.srcPath = path
		j.DownFrac = 1
		j.State = Queued
		j.Stage = "queued for translation"
	})
	m.transCh <- j
}

// watchTorrent polls the torrent client until the job's torrent completes.
func (m *Manager) watchTorrent(j *Job) {
	m.mutate(func() {
		j.State = Downloading
		j.Stage = "torrent: fetching metadata"
	})
	for {
		if m.ctx.Err() != nil || m.jobState(j.ID) == Canceled {
			return
		}
		var done bool
		var name string
		var frac float64
		for _, st := range m.torrents.List() {
			if st.Hash == j.hash {
				name = st.Name
				frac = st.Frac()
				if st.HasInfo && st.Total > 0 && st.Done >= st.Total {
					done = true
				}
				break
			}
		}
		m.mutate(func() {
			j.DownFrac = frac
			if name != "" {
				j.Title = name
				j.Stage = "torrent: downloading"
			}
		})
		if done {
			break
		}
		time.Sleep(time.Second)
	}
	path := m.torrents.PathOf(j.hash, m.cfg.DownloadsDir())
	if path == "" || !fileExists(path) {
		m.fail(j, fmt.Errorf("torrent finished but content file not found"))
		return
	}
	m.mutate(func() {
		j.srcPath = path
		j.DownFrac = 1
		j.State = Queued
		j.Stage = "queued for translation"
	})
	m.transCh <- j
}

// worker pulls translation-ready jobs and processes them.
func (m *Manager) worker() {
	defer m.wg.Done()
	for {
		select {
		case <-m.ctx.Done():
			return
		case j := <-m.transCh:
			if j == nil || m.jobState(j.ID) == Canceled {
				continue
			}
			m.processTranslate(j)
		}
	}
}

// processTranslate runs extract -> translate -> verify -> mux -> place.
func (m *Manager) processTranslate(j *Job) {
	ctx, cancel := context.WithCancel(m.ctx)
	m.mutate(func() {
		j.State = Translating
		j.Stage = "preparing"
		j.cancel = cancel
		j.TransFrac = 0
	})

	src := j.srcPath
	tmp, err := os.MkdirTemp(m.cfg.DownloadsDir(), "job-")
	if err != nil {
		m.fail(j, err)
		return
	}
	defer os.RemoveAll(tmp)

	var doc subs.Document
	var videoPath string
	var info *media.Info

	if isSubtitleFile(src) {
		data, err := os.ReadFile(src)
		if err != nil {
			m.fail(j, err)
			return
		}
		doc, err = subs.ParseByExt(data, filepath.Ext(src))
		if err != nil {
			m.fail(j, err)
			return
		}
	} else {
		info, err = media.Probe(ctx, src)
		if err != nil {
			m.fail(j, err)
			return
		}
		stream, ok := pickSubtitle(info, m.cfg.SourceLang)
		if !ok {
			m.fail(j, fmt.Errorf("no text subtitle track to translate"))
			return
		}
		subOut := filepath.Join(tmp, "src"+stream.PreferredExt())
		if err := media.ExtractSubtitle(ctx, src, stream, subOut); err != nil {
			m.fail(j, err)
			return
		}
		data, err := os.ReadFile(subOut)
		if err != nil {
			m.fail(j, err)
			return
		}
		doc, err = subs.ParseByExt(data, stream.PreferredExt())
		if err != nil {
			m.fail(j, err)
			return
		}
		videoPath = src
	}

	// Translate.
	opt := translate.Options{
		SourceLang:  m.cfg.SourceLang,
		TargetLang:  m.cfg.TargetLang,
		UseGlossary: m.cfg.UseGlossary,
	}
	progCh := make(chan translate.Progress, 64)
	go func() {
		for p := range progCh {
			m.mutate(func() {
				if p.Total > 0 {
					j.TransFrac = float64(p.Done) / float64(p.Total)
				}
				j.Stage = string(p.Stage)
			})
		}
	}()
	recs, err := translate.New(m.backendNow()).Translate(ctx, doc.Events(), opt, progCh)
	close(progCh)
	if err != nil && len(recs) == 0 {
		if ctx.Err() != nil {
			m.mutate(func() { j.State = Canceled })
			return
		}
		m.fail(j, err)
		return
	}
	rep := verify.Check(recs, verify.Options{})
	m.mutate(func() { j.Verify = rep.Summary() })

	// Place outputs.
	m.mutate(func() {
		j.State = Placing
		j.Stage = "writing output"
	})
	series, outName := library.TranslatedTarget(originalName(videoPath, src))

	var outputs []string
	if videoPath == "" {
		// Subtitle-only input: place the translated subtitle file.
		tmpOut := filepath.Join(tmp, outName)
		if err := os.WriteFile(tmpOut, []byte(doc.Serialize()), 0o644); err != nil {
			m.fail(j, err)
			return
		}
		final, err := library.PlaceTranslated(tmpOut, m.cfg.TranslatedDir(), series, outName)
		if err != nil {
			m.fail(j, err)
			return
		}
		outputs = append(outputs, final)
	} else {
		subExt := ".srt"
		if doc.Format() == subs.FormatASS {
			subExt = ".ass"
		}
		subTemp := filepath.Join(tmp, "translated"+subExt)
		if err := os.WriteFile(subTemp, []byte(doc.Serialize()), 0o644); err != nil {
			m.fail(j, err)
			return
		}
		muxTmp := filepath.Join(tmp, outName)
		if err := media.MuxSubtitle(ctx, videoPath, subTemp, muxTmp, m.cfg.TargetLang,
			"KageSub "+m.cfg.TargetLang, m.cfg.MuxDefault, info.CountSubtitles(), info.DurationMS,
			func(f float64) { m.mutate(func() { j.Stage = fmt.Sprintf("muxing %.0f%%", f*100) }) }); err != nil {
			m.fail(j, err)
			return
		}
		final, err := library.PlaceTranslated(muxTmp, m.cfg.TranslatedDir(), series, outName)
		if err != nil {
			m.fail(j, err)
			return
		}
		outputs = append(outputs, final)

		if m.cfg.KeepSidecar {
			sc := strings.TrimSuffix(final, filepath.Ext(final)) + subExt
			_ = os.WriteFile(sc, []byte(doc.Serialize()), 0o644)
			outputs = append(outputs, sc)
		}
	}

	// Move the original into finished/ if it lives inside our managed tree.
	if moved := m.moveOriginalToFinished(originalName(videoPath, src)); moved != "" {
		// recorded only implicitly; original is now in finished/
		_ = moved
	}

	m.mutate(func() {
		j.Series = series
		j.Outputs = outputs
		j.TransFrac = 1
		j.State = Done
		j.Stage = "done"
	})
}

// backendNow reads the backend under lock (it can be swapped via settings).
func (m *Manager) backendNow() translate.Backend {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.backend
}

// moveOriginalToFinished relocates the source into videos/finished/ when it is
// inside the managed base dir (intake or downloads); external files are left
// untouched.
func (m *Manager) moveOriginalToFinished(orig string) string {
	absBase, _ := filepath.Abs(m.cfg.BaseDir)
	absOrig, err := filepath.Abs(orig)
	if err != nil || !strings.HasPrefix(absOrig, absBase) {
		return ""
	}
	dest, err := library.MoveToFinished(orig, m.cfg.FinishedDir())
	if err != nil {
		return ""
	}
	return dest
}

func originalName(videoPath, src string) string {
	if videoPath != "" {
		return videoPath
	}
	return src
}

func isSubtitleFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".srt", ".ass", ".ssa", ".vtt":
		return true
	}
	return false
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}
