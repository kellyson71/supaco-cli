package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kellyson71/supaco-cli/internal/config"
)

// O painel desenha qualquer aba sem estado nenhum em disco (primeira execução).
func TestWatchPanelRendersEmpty(t *testing.T) {
	t.Setenv("SUPACO_DIR", t.TempDir())
	m := NewWatchModel(&config.Config{})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	for tab := wtPending; tab < wtCount; tab++ {
		m.tab = tab
		if out := m.View(); !strings.Contains(out, "SUPACO") {
			t.Errorf("aba %d sem cabeçalho:\n%s", tab, out)
		}
	}
	m.showHelp = true
	if !strings.Contains(m.View(), "Teclas") {
		t.Error("a ajuda não foi desenhada")
	}
}

func TestModelLabel(t *testing.T) {
	for model, want := range map[string]string{"claude-sonnet-5-5": "Sonnet 5.5", "claude-opus-5-5": "Opus 5.5", "sonnet": "Sonnet"} {
		if got := modelLabel(model); got != want {
			t.Errorf("modelLabel(%q) = %q, esperado %q", model, got, want)
		}
	}
}
