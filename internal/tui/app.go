// Package tui is the KageSub dashboard: a queue-driven terminal UI for adding
// media (local files, HTTP links, torrents), translating it with a local engine
// across a multithreaded worker pool, and tracking everything live.
package tui

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/charmbracelet/bubbles/filepicker"
	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"kagesub/internal/config"
	"kagesub/internal/download"
	"kagesub/internal/library"
	"kagesub/internal/queue"
	"kagesub/internal/translate"
)

type view int

const (
	vBoot view = iota
	vMenu
	vLibrary
	vLibPicker
	vDownloads
	vTorrents
	vTorrentAdd
	vQueue
	vSettings
	vConfirm
)

type confirmAction int

const (
	confirmNone confirmAction = iota
	confirmCancelJob
	confirmRemoveTorrent
)// pickerTypes restricts the file picker to media + subtitle files.
var pickerTypes = []string{
	".mkv", ".mp4", ".m4v", ".avi", ".mov", ".webm", ".ts", ".wmv", ".flv",
	".mpg", ".mpeg", ".m2ts", ".ogv", ".srt", ".ass", ".ssa", ".vtt",
}


type model struct {
	cfg         config.Settings
	mgr         *queue.Manager
	backendNote string
	torrentErr  string

	view   view
	width  int
	height int

	bootStep int

	menuCur int

	// library
	intake []string
	libCur int
	fp     filepicker.Model
	libMsg string

	// downloads
	dlInput textinput.Model
	dlMsg   string

	// torrents
	torStatuses []download.TorrentStatus
	torFiles    []string
	torCur      int
	torInput    textinput.Model
	torMsg      string

	// queue
	jobs []queue.Job
	qCur int

	// settings
	setCur int
	models []string
	setMsg string

	// confirm
	prevView   view
	confTitle  string
	confDetail string
	confAction confirmAction
	confInput  textinput.Model

	spin spinner.Model
	prog progress.Model
}

type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(600*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

type bootTickMsg struct{}

func bootTick() tea.Cmd {
	return tea.Tick(60*time.Millisecond, func(time.Time) tea.Msg { return bootTickMsg{} })
}

// Run boots the pipeline (config, backend, torrent client, workers) and starts
// the dashboard. initialPath, if set, is enqueued immediately.
func Run(initialPath string) error {
	base, _ := os.Getwd()
	if v := os.Getenv("KAGESUB_DIR"); v != "" {
		base = v
	}
	cfg := config.Load(base)
	if err := cfg.EnsureDirs(); err != nil {
		return err
	}
	_ = cfg.Save() // ensure config is created with defaults or current user settings

	backend, note := translate.Resolve(context.Background(), translateCfg(cfg))

	var torErr string
	tor, err := download.NewTorrents(cfg.DownloadsDir(), cfg.TorrentPort)
	if err != nil {
		torErr = "torrent engine disabled: " + err.Error()
		tor = nil
	}

	mgr := queue.NewManager(cfg, backend, tor)
	mgr.Start(cfg.Concurrency)
	if initialPath != "" && library.IsVideo(initialPath) {
		mgr.AddLocal(initialPath)
	}

	m := newModel(cfg, mgr, note, torErr)
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, runErr := p.Run()
	mgr.Close()
	return runErr
}

func newModel(cfg config.Settings, mgr *queue.Manager, note, torErr string) model {
	fp := filepicker.New()
	wd, _ := os.Getwd()
	fp.CurrentDirectory = wd
	fp.AllowedTypes = pickerTypes
	fp.DirAllowed = true
	fp.FileAllowed = true
	fp.AutoHeight = false
	fp.Height = 14

	dl := textinput.New()
	dl.Placeholder = "https://host/clip.mkv   (optional sha256 after a space; multiple lines OK)"
	dl.CharLimit = 0

	tor := textinput.New()
	tor.Placeholder = "magnet:?xt=…   or   /path/to/file.torrent"
	tor.CharLimit = 0

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colAccent)

	pr := progress.New(progress.WithSolidFill(string(colAccent)))

	ci := textinput.New()
	ci.CharLimit = 16

	return model{
		cfg:         cfg,
		mgr:         mgr,
		backendNote: note,
		torrentErr:  torErr,
		view:        vBoot,
		fp:          fp,
		dlInput:     dl,
		torInput:    tor,
		confInput:   ci,
		spin:        sp,
		prog:        pr,
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(bootTick(), tick(), m.spin.Tick, m.fp.Init())
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.fp.Height = maxInt(6, msg.Height-12)
		m.prog.Width = maxInt(16, msg.Width/3)
		return m, nil

	case bootTickMsg:
		if m.view != vBoot {
			return m, nil
		}
		m.bootStep++
		if m.bootStep > len(bannerLines)+8 {
			m.view = vMenu
			return m, nil
		}
		return m, bootTick()

	case tickMsg:
		m.jobs = m.mgr.Snapshot()
		m.torStatuses = m.mgr.TorrentList()
		return m, tick()

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case modelsMsg:
		m.models = msg.models
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	// Non-key delegation for the active widget.
	switch m.view {
	case vLibPicker:
		var cmd tea.Cmd
		m.fp, cmd = m.fp.Update(msg)
		return m, cmd
	case vDownloads:
		var cmd tea.Cmd
		m.dlInput, cmd = m.dlInput.Update(msg)
		return m, cmd
	case vTorrentAdd:
		var cmd tea.Cmd
		m.torInput, cmd = m.torInput.Update(msg)
		return m, cmd
	case vConfirm:
		var cmd tea.Cmd
		m.confInput, cmd = m.confInput.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m model) View() string {
	if m.width == 0 {
		return "starting KageSub…"
	}
	var body string
	switch m.view {
	case vBoot:
		return m.viewBoot()
	case vMenu:
		body = m.viewMenu()
	case vLibrary:
		body = m.viewLibrary()
	case vLibPicker:
		body = m.viewLibPicker()
	case vDownloads:
		body = m.viewDownloads()
	case vTorrents:
		body = m.viewTorrents()
	case vTorrentAdd:
		body = m.viewTorrentAdd()
	case vQueue:
		body = m.viewQueue()
	case vSettings:
		body = m.viewSettings()
	case vConfirm:
		body = m.viewConfirm()
	}
	return shell(lipgloss.JoinVertical(lipgloss.Left, m.header(), "", body, "", m.statusFooter()))
}

func (m model) statusFooter() string {
	running, done, failed := 0, 0, 0
	for _, j := range m.jobs {
		switch j.State {
		case queue.Done:
			done++
		case queue.Failed:
			failed++
		default:
			running++
		}
	}
	s := styleFaint.Render("engine: ") + styleMuted.Render(m.backendNote)
	s += styleFaint.Render("   jobs: ") +
		styleItem.Render(itoa(running)+" active") + styleFaint.Render(" · ") +
		styleOK.Render(itoa(done)+" done") + styleFaint.Render(" · ") +
		styleErr.Render(itoa(failed)+" failed")
	return s
}

func viewLabel(v view) string {
	switch v {
	case vLibrary, vLibPicker:
		return "library"
	case vDownloads:
		return "downloads"
	case vTorrents, vTorrentAdd:
		return "torrents"
	case vQueue:
		return "queue"
	case vSettings:
		return "settings"
	}
	return "menu"
}

func translateCfg(c config.Settings) translate.Config {
	return translate.Config{
		Backend:     c.Backend,
		OllamaURL:   c.OllamaURL,
		OllamaModel: c.OllamaModel,
		LibreURL:    c.LibreURL,
		LibreAPIKey: c.LibreAPIKey,
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// intakeScan refreshes the intake list.
func (m *model) intakeScan() {
	files, _ := library.ScanIntake(m.cfg.VideosDir())
	m.intake = files
	m.libCur = clampInt(m.libCur, 0, maxInt(0, len(files)-1))
}

// torrentFolderScan lists .torrent files awaiting add.
func (m *model) torrentFolderScan() {
	entries, _ := os.ReadDir(m.cfg.TorrentsDir())
	var out []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".torrent" {
			out = append(out, filepath.Join(m.cfg.TorrentsDir(), e.Name()))
		}
	}
	m.torFiles = out
}
