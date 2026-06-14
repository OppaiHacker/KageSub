package tui

import (
	"os"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"kagesub/internal/config"
	"kagesub/internal/queue"
	"kagesub/internal/translate"
)

func step(m model, msg tea.Msg) model {
	nm, _ := m.Update(msg)
	return nm.(model)
}

// TestDashboardSettings drives the dashboard headlessly: navigate to settings,
// change the target language, save, and confirm it persisted and applied.
func TestDashboardSettings(t *testing.T) {
	base := t.TempDir()
	cfg := config.Default(base)
	cfg.Backend = "mock"
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	mgr := queue.NewManager(cfg, translate.Mock{}, nil)
	mgr.Start(1)
	defer mgr.Close()

	m := newModel(cfg, mgr, "mock", "")
	m = step(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	// Open Settings (menu item index 4).
	m.menuCur = 4
	m = step(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.view != vSettings {
		t.Fatalf("want settings view, got %v", m.view)
	}

	// Field 3 is target language; cycle it once (en -> pl).
	m.setCur = 3
	before := m.cfg.TargetLang
	m = step(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.cfg.TargetLang == before {
		t.Fatalf("target language did not change from %q", before)
	}
	changed := m.cfg.TargetLang

	// Save.
	m = step(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	if _, err := os.Stat(config.ConfigPath(base)); err != nil {
		t.Fatalf("settings file not written: %v", err)
	}
	if got := mgr.Settings().TargetLang; got != changed {
		t.Errorf("manager target lang = %q, want %q", got, changed)
	}

	// Back to menu.
	m = step(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.view != vMenu {
		t.Errorf("esc should return to menu, got %v", m.view)
	}
}

// TestDashboardMenuNav checks menu movement and entering the queue view.
func TestDashboardMenuNav(t *testing.T) {
	base := t.TempDir()
	cfg := config.Default(base)
	cfg.Backend = "mock"
	cfg.EnsureDirs()
	mgr := queue.NewManager(cfg, translate.Mock{}, nil)
	mgr.Start(1)
	defer mgr.Close()

	m := newModel(cfg, mgr, "mock", "")
	m = step(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m = step(m, tea.KeyMsg{Type: tea.KeyDown})
	if m.menuCur != 1 {
		t.Errorf("down should move menu cursor to 1, got %d", m.menuCur)
	}
	// Jump to Queue (index 3).
	m.menuCur = 3
	m = step(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.view != vQueue {
		t.Errorf("want queue view, got %v", m.view)
	}
	_ = m.View() // must not panic
}
