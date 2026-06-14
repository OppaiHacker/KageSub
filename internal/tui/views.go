package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"kagesub/internal/queue"
)

type menuEntry struct {
	key   string
	label string
	desc  string
}

func mainMenu() []menuEntry {
	return []menuEntry{
		{"1", "Library", "intake folder & add files"},
		{"2", "Downloads", "add HTTP/HTTPS links"},
		{"3", "Torrents", "add & monitor P2P"},
		{"4", "Queue", "live job monitor"},
		{"s", "Settings", ""},
		{"q", "Quit", ""},
	}
}

func (m model) viewMenu() string {
	var b strings.Builder
	b.WriteString(styleHeading.Render("What do you want to do?") + "\n\n")
	entries := mainMenu()
	for i, e := range entries {
		line := styleKey.Render("["+e.key+"] ") + e.label
		if e.desc != "" {
			line += "  " + styleFaint.Render("— "+e.desc)
		}
		if i == m.menuCur {
			b.WriteString(styleSelected.Render("➜ " + plain(line)) + "\n")
		} else {
			b.WriteString("  " + styleItem.Render(line) + "\n")
		}
	}
	b.WriteString("\n" + styleFaint.Render("base folder: "+m.cfg.BaseDir) + "\n")
	b.WriteString(styleFaint.Render("intake ./videos · originals → ./videos/finished · output → ./translated/<series>/") + "\n")
	if m.torrentErr != "" {
		b.WriteString(styleWarn.Render("⚠ "+m.torrentErr) + "\n")
	}
	b.WriteString("\n" + helpBar([2]string{"↑/↓", "move"}, [2]string{"enter/1-4", "open"}, [2]string{"q", "quit"}))
	return b.String()
}

func (m model) viewLibrary() string {
	var b strings.Builder
	b.WriteString(styleHeading.Render("Intake — "+m.cfg.VideosDir()) + "\n\n")
	if len(m.intake) == 0 {
		b.WriteString(styleFaint.Render("No videos in the intake folder.\n"))
		b.WriteString(styleFaint.Render("Drop files into ") + styleItem.Render(m.cfg.VideosDir()) + styleFaint.Render(" and press r, or p to browse.\n"))
	} else {
		h := maxInt(4, m.height-14)
		start, end := windowed(len(m.intake), m.libCur, h)
		for i := start; i < end; i++ {
			name := baseName(m.intake[i])
			if i == m.libCur {
				b.WriteString(styleCursor.Render("▸ ") + styleSelected.Render(" "+name+" ") + "\n")
			} else {
				b.WriteString("  " + styleItem.Render(name) + "\n")
			}
		}
	}
	if m.libMsg != "" {
		b.WriteString("\n" + styleOK.Render("✓ "+m.libMsg) + "\n")
	}
	b.WriteString("\n" + helpBar(
		[2]string{"enter", "enqueue"}, [2]string{"a", "enqueue all"},
		[2]string{"p", "browse files"}, [2]string{"r", "rescan"}, [2]string{"b", "back"},
	))
	return b.String()
}

func (m model) viewLibPicker() string {
	return lipgloss.JoinVertical(lipgloss.Left,
		styleHeading.Render("Pick a video or subtitle file")+styleFaint.Render("  (filtered to media)"),
		"",
		m.fp.View(),
		"",
		helpBar([2]string{"↑/↓", "navigate"}, [2]string{"enter", "enqueue"}, [2]string{"esc", "back"}),
	)
}

func (m model) viewDownloads() string {
	var b strings.Builder
	b.WriteString(styleHeading.Render("Add downloads") + "\n")
	b.WriteString(styleFaint.Render("One link per line. Optional sha256 after a space for integrity check.\n\n"))
	b.WriteString(m.dlInput.View() + "\n")
	if m.dlMsg != "" {
		b.WriteString("\n" + styleOK.Render("✓ "+m.dlMsg) + "\n")
	}
	b.WriteString("\n" + helpBar([2]string{"enter", "enqueue"}, [2]string{"esc", "back"}))
	return b.String()
}

func (m model) viewTorrents() string {
	var b strings.Builder
	b.WriteString(styleHeading.Render("Torrents") + "\n")
	if !m.mgr.HasTorrents() {
		b.WriteString("\n" + styleWarn.Render("Torrent engine unavailable.") + "\n")
		if m.torrentErr != "" {
			b.WriteString(styleFaint.Render(m.torrentErr) + "\n")
		}
		b.WriteString("\n" + helpBar([2]string{"b", "back"}))
		return b.String()
	}
	b.WriteString(styleFaint.Render("data dir: "+m.cfg.DownloadsDir()+" · .torrent intake: "+m.cfg.TorrentsDir()) + "\n\n")

	if len(m.torStatuses) == 0 {
		b.WriteString(styleFaint.Render("No active torrents. Press a to add, or f to add every .torrent in the folder.\n"))
	} else {
		h := maxInt(3, m.height-15)
		start, end := windowed(len(m.torStatuses), m.torCur, h)
		for i := start; i < end; i++ {
			s := m.torStatuses[i]
			cur := "  "
			if i == m.torCur {
				cur = styleCursor.Render("▸ ")
			}
			state := styleAccent2(progressState(s))
			bar := m.prog.ViewAs(s.Frac())
			line := fmt.Sprintf("%s  %s  %s  %d peers", padRight(trunc(s.Name, 34), 34), bar, state, s.Peers)
			b.WriteString(cur + line + "\n")
		}
	}
	if len(m.torFiles) > 0 {
		b.WriteString("\n" + styleFaint.Render(fmt.Sprintf("%d .torrent file(s) waiting in folder (press f to add all)", len(m.torFiles))) + "\n")
	}
	if m.torMsg != "" {
		b.WriteString(styleMuted.Render(m.torMsg) + "\n")
	}
	b.WriteString("\n" + helpBar(
		[2]string{"a", "add"}, [2]string{"f", "add folder"}, [2]string{"p", "pause"},
		[2]string{"r", "resume"}, [2]string{"x", "remove"}, [2]string{"b", "back"},
	))
	return b.String()
}

func (m model) viewTorrentAdd() string {
	return lipgloss.JoinVertical(lipgloss.Left,
		styleHeading.Render("Add a torrent"),
		styleFaint.Render("Paste a magnet link or a path to a .torrent file."),
		"",
		m.torInput.View(),
		"",
		helpBar([2]string{"enter", "add"}, [2]string{"esc", "back"}),
	)
}

func (m model) viewQueue() string {
	var b strings.Builder
	b.WriteString(styleHeading.Render(fmt.Sprintf("Queue — %d workers", m.cfg.Concurrency)) + "\n\n")
	if len(m.jobs) == 0 {
		b.WriteString(styleFaint.Render("Nothing queued yet. Add files from Library, Downloads, or Torrents.\n"))
		b.WriteString("\n" + helpBar([2]string{"b", "back"}))
		return b.String()
	}
	h := maxInt(4, m.height-13)
	start, end := windowed(len(m.jobs), m.qCur, h)
	for i := start; i < end; i++ {
		j := m.jobs[i]
		cur := "  "
		if i == m.qCur {
			cur = styleCursor.Render("▸ ")
		}
		b.WriteString(cur + m.renderJob(j) + "\n")
	}
	b.WriteString("\n" + helpBar([2]string{"↑/↓", "browse"}, [2]string{"x", "cancel"}, [2]string{"b", "back"}))
	return b.String()
}

func (m model) renderJob(j queue.Job) string {
	title := trunc(j.Title, 30)
	var status, detail string
	switch j.State {
	case queue.Downloading:
		status = styleAccent2(j.Kind.String() + " ↓")
		detail = m.prog.ViewAs(j.DownFrac)
	case queue.Translating:
		status = styleWarn.Render("translating")
		detail = m.prog.ViewAs(j.TransFrac) + " " + styleFaint.Render(j.Stage)
	case queue.Placing:
		status = styleWarn.Render("placing")
		detail = styleFaint.Render(j.Stage)
	case queue.Done:
		status = styleOK.Render("done")
		detail = styleFaint.Render(j.Verify)
		if len(j.Outputs) > 0 {
			detail = styleFaint.Render("→ " + baseName(j.Outputs[0]))
		}
	case queue.Failed:
		status = styleErr.Render("failed")
		detail = styleErr.Render(trunc(j.Err, 48))
	case queue.Canceled:
		status = styleFaint.Render("canceled")
	default:
		status = styleMuted.Render("queued")
	}
	return fmt.Sprintf("%s  %s  %s", padRight(title, 30), padRight(status, 14), detail)
}

func (m model) viewSettings() string {
	c := m.cfg
	model := c.OllamaModel
	if model == "" {
		model = styleFaintStr("(auto-select)")
	}
	rows := []struct{ label, val string }{
		{"Backend", c.Backend},
		{"Ollama model", model},
		{"Source language", c.SourceLang},
		{"Target language", c.TargetLang},
		{"Workers (concurrency)", itoa(c.Concurrency)},
		{"Glossary pre-pass", onOff(c.UseGlossary)},
		{"Mux as default track", onOff(c.MuxDefault)},
		{"Also write sidecar", onOff(c.KeepSidecar)},
		{"Torrent port (0=auto)", itoa(c.TorrentPort)},
	}
	var b strings.Builder
	b.WriteString(styleHeading.Render("Settings") + styleFaint.Render("  (saved to "+c.BaseDir+"/kagesub.json)") + "\n\n")
	for i, r := range rows {
		marker := "  "
		label := styleMuted.Render(padRight(r.label, 24))
		val := styleItem.Render(r.val)
		if i == m.setCur {
			marker = styleCursor.Render("▸ ")
			val = styleSelected.Render(" " + r.val + " ")
		}
		b.WriteString(marker + label + val + "\n")
	}
	if m.setMsg != "" {
		b.WriteString("\n" + styleOK.Render(m.setMsg) + "\n")
	}
	b.WriteString("\n" + helpBar(
		[2]string{"↑/↓", "field"}, [2]string{"←/→", "change"}, [2]string{"s", "save & apply"}, [2]string{"b", "back"},
	))
	return b.String()
}

// --- small render helpers ---------------------------------------------------

func (m model) viewBoot() string {
	n := maxInt(0, minInt(m.bootStep, len(bannerLines)))
	out := styleBanner.Render(strings.Join(bannerLines[:n], "\n"))
	if n == len(bannerLines) {
		out += "\n\n" + styleTitle.Render("KageSub") + styleTag.Render("  local subtitle translator")
		out += "\n\n" + m.spin.View() + styleFaint.Render(" booting engine...")
	}
	return lipgloss.NewStyle().Padding(1, 2).Render(out)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (m model) header() string {
	var logo string
	// Check if terminal is wide enough for the full ASCII art
	bannerWidth := 21 // The banner is roughly 21 chars wide
	if m.width == 0 || m.width >= bannerWidth+4 {
		logo = styleBanner.Render(strings.Join(bannerLines, "\n"))
	} else {
		logo = styleBanner.Render("影 KAGESUB")
	}

	engine := styleStatusOff.Render("engine off")
	if m.backendNote != "" {
		engine = styleStatusOn.Render(m.backendNote)
	}

	status := styleFaint.Render("engine: ") + engine
	return logo + "\n" + styleTitle.Render("KageSub") + styleTag.Render("  local subtitle translator") + "\n" + status + "\n"
}

func (m model) viewConfirm() string {
	var b strings.Builder
	b.WriteString(styleErr.Render("⚠ "+m.confTitle) + "\n\n")
	b.WriteString(m.confDetail + "\n\n")
	b.WriteString("type " + styleErr.Render("yes") + " and press enter: " + m.confInput.View() + "\n")
	b.WriteString("\n" + helpBar([2]string{"esc", "cancel"}, [2]string{"enter", "confirm"}))
	return b.String()
}

func progressState(s interface {
	Frac() float64
}) string {
	f := s.Frac()
	if f >= 1 {
		return "complete"
	}
	return fmt.Sprintf("%3.0f%%", f*100)
}

func styleAccent2(s string) string { return lipgloss.NewStyle().Foreground(colAccent2).Render(s) }
func styleFaintStr(s string) string { return styleFaint.Render(s) }

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func windowed(n, cursor, h int) (int, int) {
	if h <= 0 || n <= h {
		return 0, n
	}
	start := cursor - h/2
	if start < 0 {
		start = 0
	}
	end := start + h
	if end > n {
		end = n
		start = end - h
	}
	return start, end
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

func padRight(s string, n int) string {
	r := []rune(plain(s))
	if len(r) >= n {
		return s
	}
	return s + strings.Repeat(" ", n-len(r))
}

// plain strips ANSI styling for width calculations (approximate: lipgloss
// renders escape codes; we measure the visible text by removing them).
func plain(s string) string {
	var b strings.Builder
	inEsc := false
	for _, r := range s {
		if r == '\x1b' {
			inEsc = true
			continue
		}
		if inEsc {
			if r == 'm' {
				inEsc = false
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
