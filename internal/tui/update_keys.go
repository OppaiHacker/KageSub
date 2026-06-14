package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"kagesub/internal/config"
	"kagesub/internal/translate"
)

type modelsMsg struct{ models []string }

func modelsCmd(cfg config.Settings) tea.Cmd {
	return func() tea.Msg {
		o := translate.NewOllama(cfg.OllamaURL, cfg.OllamaModel)
		ms, _ := o.ListModels(context.Background())
		return modelsMsg{models: ms}
	}
}

var backendChoices = []string{"auto", "ollama", "libretranslate", "mock"}

func (m model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}

	switch m.view {
	case vBoot:
		m.view = vMenu // any key skips
		return m, nil
	case vMenu:
		return m.keyMenu(k)
	case vLibrary:
		return m.keyLibrary(k)
	case vLibPicker:
		return m.keyLibPicker(msg)
	case vDownloads:
		return m.keyDownloads(msg, k)
	case vTorrents:
		return m.keyTorrents(k)
	case vTorrentAdd:
		return m.keyTorrentAdd(msg, k)
	case vQueue:
		return m.keyQueue(k)
	case vSettings:
		return m.keySettings(k)
	case vConfirm:
		return m.keyConfirm(msg, k)
	}
	return m, nil
}

func (m model) menuSelect(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "1":
		m.menuCur = 0
		m.view = vLibrary
		m.intakeScan()
	case "2":
		m.menuCur = 1
		m.view = vDownloads
		m.dlInput.Focus()
	case "3":
		m.menuCur = 2
		m.view = vTorrents
		m.torrentFolderScan()
	case "4":
		m.menuCur = 3
		m.view = vQueue
	case "s":
		m.menuCur = 4
		m.view = vSettings
		return m, modelsCmd(m.cfg)
	case "q":
		return m, tea.Quit
	}
	return m, nil
}

func (m model) keyMenu(k string) (tea.Model, tea.Cmd) {
	entries := mainMenu()
	switch k {
	case "up", "k":
		m.menuCur = clampInt(m.menuCur-1, 0, len(entries)-1)
	case "down", "j":
		m.menuCur = clampInt(m.menuCur+1, 0, len(entries)-1)
	case "enter":
		return m.menuSelect(entries[m.menuCur].key)
	default:
		// direct hotkeys
		for i, e := range entries {
			if e.key == k {
				m.menuCur = i
				return m.menuSelect(k)
			}
		}
	}
	return m, nil
}

func (m model) keyLibrary(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc", "b":
		m.view = vMenu
	case "up", "k":
		m.libCur = clampInt(m.libCur-1, 0, maxInt(0, len(m.intake)-1))
	case "down", "j":
		m.libCur = clampInt(m.libCur+1, 0, maxInt(0, len(m.intake)-1))
	case "enter":
		if len(m.intake) > 0 {
			p := m.intake[m.libCur]
			m.mgr.AddLocal(p)
			m.libMsg = "enqueued " + baseName(p)
		}
	case "a":
		for _, p := range m.intake {
			m.mgr.AddLocal(p)
		}
		m.libMsg = fmt.Sprintf("enqueued all %d files", len(m.intake))
	case "p":
		m.view = vLibPicker
		return m, m.fp.Init()
	case "r":
		m.intakeScan()
		m.libMsg = "rescanned intake"
	}
	return m, nil
}

func (m model) keyLibPicker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "esc" {
		m.view = vLibrary
		return m, nil
	}
	var cmd tea.Cmd
	m.fp, cmd = m.fp.Update(msg)
	if ok, path := m.fp.DidSelectFile(msg); ok {
		m.mgr.AddLocal(path)
		m.libMsg = "enqueued " + baseName(path)
		m.view = vLibrary
	}
	return m, cmd
}

func (m model) keyDownloads(msg tea.KeyMsg, k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc":
		m.dlInput.Blur()
		m.view = vMenu
		return m, nil
	case "enter":
		n := 0
		for _, line := range strings.Split(m.dlInput.Value(), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			sha := ""
			if len(fields) > 1 {
				sha = fields[1]
			}
			m.mgr.AddHTTP(fields[0], sha)
			n++
		}
		m.dlInput.SetValue("")
		m.dlMsg = fmt.Sprintf("enqueued %d download(s)", n)
		return m, nil
	}
	var cmd tea.Cmd
	m.dlInput, cmd = m.dlInput.Update(msg)
	return m, cmd
}

func (m model) keyTorrents(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc", "b":
		m.view = vMenu
	case "up", "k":
		m.torCur = clampInt(m.torCur-1, 0, maxInt(0, len(m.torStatuses)-1))
	case "down", "j":
		m.torCur = clampInt(m.torCur+1, 0, maxInt(0, len(m.torStatuses)-1))
	case "a":
		if !m.mgr.HasTorrents() {
			m.torMsg = "torrent engine unavailable"
			return m, nil
		}
		m.view = vTorrentAdd
		m.torInput.Focus()
	case "f":
		m.torrentFolderScan()
		n := 0
		for _, f := range m.torFiles {
			if err := m.mgr.AddTorrentFile(f); err == nil {
				n++
			}
		}
		m.torMsg = fmt.Sprintf("added %d torrent file(s) from folder", n)
	case "p":
		if len(m.torStatuses) > 0 {
			m.mgr.TorrentPause(m.torStatuses[m.torCur].Hash)
		}
	case "r":
		if len(m.torStatuses) > 0 {
			m.mgr.TorrentResume(m.torStatuses[m.torCur].Hash)
		}
	case "x":
		if len(m.torStatuses) > 0 {
			m.prevView = vTorrents
			m.confTitle = "Remove Torrent"
			m.confDetail = "Torrent: " + m.torStatuses[m.torCur].Name
			m.confAction = confirmRemoveTorrent
			m.confInput.SetValue("")
			m.confInput.Focus()
			m.view = vConfirm
		}
	}
	return m, nil
}

func (m model) keyTorrentAdd(msg tea.KeyMsg, k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc":
		m.torInput.Blur()
		m.view = vTorrents
		return m, nil
	case "enter":
		val := strings.TrimSpace(m.torInput.Value())
		if val != "" {
			var err error
			if strings.HasPrefix(val, "magnet:") {
				err = m.mgr.AddMagnet(val)
			} else {
				err = m.mgr.AddTorrentFile(val)
			}
			if err != nil {
				m.torMsg = "error: " + err.Error()
			} else {
				m.torMsg = "added torrent"
			}
		}
		m.torInput.SetValue("")
		m.torInput.Blur()
		m.view = vTorrents
		return m, nil
	}
	var cmd tea.Cmd
	m.torInput, cmd = m.torInput.Update(msg)
	return m, cmd
}

func (m model) keyQueue(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc", "b":
		m.view = vMenu
	case "up", "k":
		m.qCur = clampInt(m.qCur-1, 0, maxInt(0, len(m.jobs)-1))
	case "down", "j":
		m.qCur = clampInt(m.qCur+1, 0, maxInt(0, len(m.jobs)-1))
	case "x":
		if len(m.jobs) > 0 {
			m.prevView = vQueue
			m.confTitle = "Cancel Job"
			m.confDetail = "Job: " + m.jobs[m.qCur].Title
			m.confAction = confirmCancelJob
			m.confInput.SetValue("")
			m.confInput.Focus()
			m.view = vConfirm
		}
	}
	return m, nil
}

const settingsFields = 9

func (m model) keySettings(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc", "b":
		m.view = vMenu
	case "up", "k":
		m.setCur = clampInt(m.setCur-1, 0, settingsFields-1)
	case "down", "j":
		m.setCur = clampInt(m.setCur+1, 0, settingsFields-1)
	case "left", "h":
		m.changeField(-1)
	case "right", "l", "enter":
		m.changeField(+1)
	case "s":
		if err := m.cfg.Save(); err != nil {
			m.setMsg = "save error: " + err.Error()
			return m, nil
		}
		m.mgr.SetSettings(m.cfg)
		backend, note := translate.Resolve(context.Background(), translateCfg(m.cfg))
		m.backendNote = note
		m.mgr.SetBackend(backend)
		m.setMsg = "saved · " + note
		return m, modelsCmd(m.cfg)
	}
	return m, nil
}

func (m *model) changeField(d int) {
	switch m.setCur {
	case 0:
		m.cfg.Backend = cycle(backendChoices, m.cfg.Backend, d)
	case 1:
		if len(m.models) > 0 {
			m.cfg.OllamaModel = cycle(m.models, m.cfg.OllamaModel, d)
		}
	case 2:
		m.cfg.SourceLang = cycle(langCodes(true), m.cfg.SourceLang, d)
	case 3:
		m.cfg.TargetLang = cycle(langCodes(false), m.cfg.TargetLang, d)
	case 4:
		m.cfg.Concurrency = clampInt(m.cfg.Concurrency+d, 1, 8)
	case 5:
		m.cfg.UseGlossary = !m.cfg.UseGlossary
	case 6:
		m.cfg.MuxDefault = !m.cfg.MuxDefault
	case 7:
		m.cfg.KeepSidecar = !m.cfg.KeepSidecar
	case 8:
		m.cfg.TorrentPort = clampInt(m.cfg.TorrentPort+d, 0, 65535)
	}
}

// cycle returns the next/prev element relative to cur (wrapping).
func cycle(list []string, cur string, d int) string {
	idx := 0
	for i, v := range list {
		if v == cur {
			idx = i
			break
		}
	}
	idx = (idx + d + len(list)) % len(list)
	return list[idx]
}

func langCodes(includeAuto bool) []string {
	var out []string
	for _, l := range translate.CommonLangs {
		if l.Code == "auto" && !includeAuto {
			continue
		}
		out = append(out, l.Code)
	}
	return out
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, "/\\"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func (m model) keyConfirm(msg tea.KeyMsg, k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc":
		m.view = m.prevView
		return m, nil
	case "enter":
		val := strings.TrimSpace(m.confInput.Value())
		if strings.ToLower(val) == "yes" {
			switch m.confAction {
			case confirmCancelJob:
				if len(m.jobs) > 0 {
					m.mgr.Cancel(m.jobs[m.qCur].ID)
				}
			case confirmRemoveTorrent:
				if len(m.torStatuses) > 0 {
					m.mgr.TorrentRemove(m.torStatuses[m.torCur].Hash)
				}
			}
		}
		m.view = m.prevView
		return m, nil
	}
	var cmd tea.Cmd
	m.confInput, cmd = m.confInput.Update(msg)
	return m, cmd
}
