package download

import (
	"sync"

	"github.com/anacrolix/torrent"
)

// TorrentStatus is a snapshot of one torrent for the UI.
type TorrentStatus struct {
	Hash    string
	Name    string
	Done    int64
	Total   int64
	Peers   int
	Paused  bool
	Seeding bool
	HasInfo bool
}

// Frac returns completion as 0..1 (0 when total is unknown).
func (s TorrentStatus) Frac() float64 {
	if s.Total <= 0 {
		return 0
	}
	return float64(s.Done) / float64(s.Total)
}

// Torrents is an embedded BitTorrent client. Pieces are verified against the
// .torrent's hashes by the protocol, so completed data is integrity-checked
// for free.
type Torrents struct {
	client *torrent.Client
	mu     sync.Mutex
	paused map[string]bool
}

// NewTorrents starts a client storing data under dataDir. port 0 lets the
// library choose.
func NewTorrents(dataDir string, port int) (*Torrents, error) {
	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = dataDir
	cfg.Seed = true // be a good peer while/after downloading
	if port > 0 {
		cfg.ListenPort = port
	}
	cl, err := torrent.NewClient(cfg)
	if err != nil {
		return nil, err
	}
	return &Torrents{client: cl, paused: map[string]bool{}}, nil
}

// AddFile adds a .torrent file and begins downloading once metadata is ready.
func (m *Torrents) AddFile(path string) (string, error) {
	t, err := m.client.AddTorrentFromFile(path)
	if err != nil {
		return "", err
	}
	m.start(t)
	return t.InfoHash().HexString(), nil
}

// AddMagnet adds a magnet URI.
func (m *Torrents) AddMagnet(uri string) (string, error) {
	t, err := m.client.AddMagnet(uri)
	if err != nil {
		return "", err
	}
	m.start(t)
	return t.InfoHash().HexString(), nil
}

func (m *Torrents) start(t *torrent.Torrent) {
	go func() {
		<-t.GotInfo()
		m.mu.Lock()
		paused := m.paused[t.InfoHash().HexString()]
		m.mu.Unlock()
		if !paused {
			t.DownloadAll()
		}
	}()
}

// List returns a status snapshot of all torrents.
func (m *Torrents) List() []TorrentStatus {
	var out []TorrentStatus
	for _, t := range m.client.Torrents() {
		hash := t.InfoHash().HexString()
		st := TorrentStatus{Hash: hash}
		m.mu.Lock()
		st.Paused = m.paused[hash]
		m.mu.Unlock()
		select {
		case <-t.GotInfo():
			st.HasInfo = true
			st.Name = t.Name()
			st.Total = t.Length()
			st.Done = t.BytesCompleted()
			st.Seeding = st.Total > 0 && st.Done >= st.Total
		default:
			st.Name = "fetching metadata… " + shortHash(hash)
		}
		st.Peers = t.Stats().ActivePeers
		out = append(out, st)
	}
	return out
}

// Pause stops downloading a torrent (it stays in the list, resumable).
func (m *Torrents) Pause(hash string) {
	if t, ok := m.find(hash); ok {
		t.DisallowDataDownload()
		m.mu.Lock()
		m.paused[hash] = true
		m.mu.Unlock()
	}
}

// Resume restarts a paused torrent.
func (m *Torrents) Resume(hash string) {
	if t, ok := m.find(hash); ok {
		t.AllowDataDownload()
		t.DownloadAll()
		m.mu.Lock()
		m.paused[hash] = false
		m.mu.Unlock()
	}
}

// Remove drops a torrent from the client (data on disk is left in place).
func (m *Torrents) Remove(hash string) {
	if t, ok := m.find(hash); ok {
		t.Drop()
		m.mu.Lock()
		delete(m.paused, hash)
		m.mu.Unlock()
	}
}

// PathOf returns the on-disk path of a completed single-file torrent, or "".
func (m *Torrents) PathOf(hash, dataDir string) string {
	t, ok := m.find(hash)
	if !ok {
		return ""
	}
	select {
	case <-t.GotInfo():
	default:
		return ""
	}
	files := t.Files()
	if len(files) == 0 {
		return ""
	}
	// Return the largest file (the actual video in most torrents).
	best := files[0]
	for _, f := range files {
		if f.Length() > best.Length() {
			best = f
		}
	}
	return dataDir + "/" + best.Path()
}

func (m *Torrents) find(hash string) (*torrent.Torrent, bool) {
	for _, t := range m.client.Torrents() {
		if t.InfoHash().HexString() == hash {
			return t, true
		}
	}
	return nil, false
}

// Close shuts the client down.
func (m *Torrents) Close() {
	if m.client != nil {
		m.client.Close()
	}
}

func shortHash(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}
