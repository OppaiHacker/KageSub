// Package queue is the multithreaded job engine. A job enters as a local file,
// an HTTP link, or a torrent; it is downloaded (if needed) off the worker pool,
// then translated by one of N concurrent workers, then placed into the library:
// the translated copy goes to translated/<series>/, the original moves to
// videos/finished/.
package queue

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"kagesub/internal/config"
	"kagesub/internal/download"
	"kagesub/internal/media"
	"kagesub/internal/translate"
)

// Kind is how a job's source arrives.
type Kind int

const (
	KindLocal Kind = iota
	KindHTTP
	KindTorrent
)

func (k Kind) String() string {
	switch k {
	case KindHTTP:
		return "http"
	case KindTorrent:
		return "torrent"
	default:
		return "local"
	}
}

// State is a job's lifecycle position.
type State int

const (
	Queued State = iota
	Downloading
	Translating
	Placing
	Done
	Failed
	Canceled
)

func (s State) String() string {
	switch s {
	case Downloading:
		return "downloading"
	case Translating:
		return "translating"
	case Placing:
		return "placing"
	case Done:
		return "done"
	case Failed:
		return "failed"
	case Canceled:
		return "canceled"
	default:
		return "queued"
	}
}

// Job is one unit of work. Snapshot returns copies of these; callers never see
// the live struct.
type Job struct {
	ID        int
	Kind      Kind
	Source    string // local path, URL, magnet, or .torrent path
	Title     string
	State     State
	Stage     string
	DownFrac  float64
	TransFrac float64
	Series    string
	Outputs   []string
	Verify    string
	Err       string

	// internal
	hash     string // torrent infohash
	srcPath  string // resolved input file once downloaded
	cancel   context.CancelFunc
}

// Manager owns the job list and worker pool.
type Manager struct {
	mu       sync.Mutex
	jobs     []*Job
	nextID   int
	transCh  chan *Job
	cfg      config.Settings
	backend  translate.Backend
	torrents *download.Torrents
	wg       sync.WaitGroup
	started  bool
	ctx      context.Context
	cancel   context.CancelFunc
}

// NewManager builds a manager. torrents may be nil (torrent jobs then fail).
func NewManager(cfg config.Settings, backend translate.Backend, torrents *download.Torrents) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		transCh:  make(chan *Job, 256),
		cfg:      cfg,
		backend:  backend,
		torrents: torrents,
		ctx:      ctx,
		cancel:   cancel,
	}
}

// SetBackend swaps the translation backend (e.g. after a settings change).
func (m *Manager) SetBackend(b translate.Backend) {
	m.mu.Lock()
	m.backend = b
	m.mu.Unlock()
}

// Start launches n translation workers (min 1).
func (m *Manager) Start(n int) {
	if m.started {
		return
	}
	m.started = true
	if n < 1 {
		n = 1
	}
	for i := 0; i < n; i++ {
		m.wg.Add(1)
		go m.worker()
	}
}

// Snapshot returns a copy of every job for rendering.
func (m *Manager) Snapshot() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, len(m.jobs))
	for i, j := range m.jobs {
		out[i] = *j
	}
	return out
}

func (m *Manager) mutate(f func()) {
	m.mu.Lock()
	f()
	m.mu.Unlock()
}

func (m *Manager) add(kind Kind, source, title string) *Job {
	m.mu.Lock()
	m.nextID++
	j := &Job{ID: m.nextID, Kind: kind, Source: source, Title: title, State: Queued}
	m.jobs = append(m.jobs, j)
	m.mu.Unlock()
	return j
}

// AddLocal enqueues a local file directly for translation.
func (m *Manager) AddLocal(path string) {
	j := m.add(KindLocal, path, filepath.Base(path))
	j.srcPath = path
	m.transCh <- j
}

// AddHTTP enqueues an HTTP(S) download; optional hex sha256 for verification.
func (m *Manager) AddHTTP(url, sha string) {
	j := m.add(KindHTTP, url, lastURLSegment(url))
	go m.downloadHTTP(j, sha)
}

// AddTorrentFile enqueues a .torrent file.
func (m *Manager) AddTorrentFile(path string) error {
	if m.torrents == nil {
		return fmt.Errorf("torrent engine unavailable")
	}
	hash, err := m.torrents.AddFile(path)
	if err != nil {
		return err
	}
	j := m.add(KindTorrent, path, filepath.Base(path))
	j.hash = hash
	go m.watchTorrent(j)
	return nil
}

// AddMagnet enqueues a magnet URI.
func (m *Manager) AddMagnet(uri string) error {
	if m.torrents == nil {
		return fmt.Errorf("torrent engine unavailable")
	}
	hash, err := m.torrents.AddMagnet(uri)
	if err != nil {
		return err
	}
	j := m.add(KindTorrent, uri, "magnet "+shorten(uri))
	j.hash = hash
	go m.watchTorrent(j)
	return nil
}

// Cancel aborts a job (its download or translation context).
func (m *Manager) Cancel(id int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.ID == id {
			if j.cancel != nil {
				j.cancel()
			}
			if j.hash != "" && m.torrents != nil {
				m.torrents.Remove(j.hash)
			}
			if j.State == Queued || j.State == Downloading {
				j.State = Canceled
			}
			return
		}
	}
}

// HasTorrents reports whether the embedded torrent engine is available.
func (m *Manager) HasTorrents() bool { return m.torrents != nil }

// TorrentList returns a snapshot of active torrents (empty if unavailable).
func (m *Manager) TorrentList() []download.TorrentStatus {
	if m.torrents == nil {
		return nil
	}
	return m.torrents.List()
}

// TorrentPause/Resume/Remove delegate to the torrent client.
func (m *Manager) TorrentPause(hash string) {
	if m.torrents != nil {
		m.torrents.Pause(hash)
	}
}
func (m *Manager) TorrentResume(hash string) {
	if m.torrents != nil {
		m.torrents.Resume(hash)
	}
}
func (m *Manager) TorrentRemove(hash string) {
	if m.torrents != nil {
		m.torrents.Remove(hash)
	}
}

// Settings returns the active configuration.
func (m *Manager) Settings() config.Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// SetSettings updates configuration used for future jobs.
func (m *Manager) SetSettings(cfg config.Settings) {
	m.mu.Lock()
	m.cfg = cfg
	m.mu.Unlock()
}

// Close stops workers and the torrent client.
func (m *Manager) Close() {
	m.cancel()
	if m.torrents != nil {
		m.torrents.Close()
	}
}

func lastURLSegment(u string) string {
	u = strings.SplitN(u, "?", 2)[0]
	if i := strings.LastIndexByte(u, '/'); i >= 0 && i+1 < len(u) {
		return u[i+1:]
	}
	return u
}

func shorten(s string) string {
	if len(s) > 24 {
		return s[:24] + "…"
	}
	return s
}

// pickSubtitle auto-selects a text subtitle track, preferring the source
// language when known.
func pickSubtitle(info *media.Info, srcLang string) (media.Stream, bool) {
	subsList := info.Subtitles()
	var first *media.Stream
	for i := range subsList {
		s := subsList[i]
		if !s.SubtitleTextBased() {
			continue
		}
		if first == nil {
			first = &subsList[i]
		}
		if srcLang != "" && srcLang != "auto" && strings.HasPrefix(strings.ToLower(s.Lang), strings.ToLower(srcLang)) {
			return s, true
		}
	}
	if first != nil {
		return *first, true
	}
	return media.Stream{}, false
}
