package ui

import (
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/config"
)

// ── Sessão ao vivo (supaco vigiar live) ───────────────────────────────────────
// A resolução em segundo plano roda sem terminal; esta tela mostra a conversa dela
// enquanto acontece: o que a IA diz, cada ferramenta que chama e o que volta.

type sessionTickMsg time.Time

type sessionModel struct {
	rec    *ai.AutoTaskRecord
	vp     viewport.Model
	lines  []string // transcrição crua, uma entrada por linha do log
	offset int64    // quanto do log já foi lido
	tail   string   // linha ainda sem quebra no fim do log
	follow bool     // acompanha o fim conforme chega coisa nova
	width  int
	height int
	tick   int
	note   string
	armed  bool // "s" pede confirmação antes de parar
}

func newSessionModel(rec *ai.AutoTaskRecord) *sessionModel {
	m := &sessionModel{rec: rec, follow: true, width: 100, height: 30, vp: viewport.New(98, 20)}
	m.read()
	m.layout()
	return m
}

func (m *sessionModel) Init() tea.Cmd { return sessionTick() }

func sessionTick() tea.Cmd {
	return tea.Tick(400*time.Millisecond, func(t time.Time) tea.Msg { return sessionTickMsg(t) })
}

// read traz só o que foi acrescentado ao log desde a última leitura.
func (m *sessionModel) read() bool {
	f, err := os.Open(m.rec.LogFile)
	if err != nil {
		return false
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() < m.offset {
		// log recomeçou (a atividade foi refeita)
		m.offset, m.lines, m.tail = 0, nil, ""
	}
	if _, err := f.Seek(m.offset, io.SeekStart); err != nil {
		return false
	}
	data, _ := io.ReadAll(f)
	if len(data) == 0 {
		return false
	}
	m.offset += int64(len(data))
	parts := strings.Split(m.tail+string(data), "\n")
	m.tail = parts[len(parts)-1]
	m.lines = append(m.lines, parts[:len(parts)-1]...)
	return true
}

// styleLine dá cor ao tipo de linha: fala da IA, chamada de ferramenta, retorno, marcos do supaco.
func styleLine(line string) lipgloss.Style {
	trim := strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(trim, "→"):
		return sCyan.Bold(true)
	case strings.HasPrefix(trim, "⎿"):
		return sFaint
	case strings.HasPrefix(trim, "✓"):
		return sOK
	case strings.HasPrefix(trim, "⚠"):
		return sWarn
	case strings.HasPrefix(trim, "["):
		return sAccent
	}
	return sText
}

func (m *sessionModel) layout() {
	w := max(m.width-4, 40)
	m.vp.Width, m.vp.Height = w, max(m.height-7, 5)
	var out []string
	for _, line := range m.lines {
		line = ansi.Strip(strings.ReplaceAll(line, "\t", "    "))
		st := styleLine(line)
		for _, piece := range strings.Split(ansi.Wrap(line, w, ""), "\n") {
			out = append(out, st.Render(piece))
		}
	}
	if len(out) == 0 {
		out = []string{sDim.Render("Esperando a IA começar…")}
	}
	m.vp.SetContent(strings.Join(out, "\n"))
	if m.follow {
		m.vp.GotoBottom()
	}
}

func (m *sessionModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()

	case sessionTickMsg:
		m.tick++
		if rec := ai.GetAutoRecord(m.rec.TaskID); rec != nil {
			m.rec = rec
		}
		if m.read() {
			m.layout()
		}
		return m, sessionTick()

	case watchNoteMsg:
		m.note = msg.text

	case tea.KeyMsg:
		k := msg.String()
		if k != "s" {
			m.armed = false
		}
		switch k {
		case "q", "esc", "ctrl+c":
			return m, tea.Quit
		case "f", "end", "G":
			m.follow = true
			m.vp.GotoBottom()
		case "g", "home":
			m.follow = false
			m.vp.GotoTop()
		case "s":
			if !m.rec.Active() {
				break
			}
			if !m.armed {
				m.armed, m.note = true, "Aperte s de novo para parar a resolução"
				break
			}
			m.armed = false
			if err := ai.StopAutoTask(m.rec.TaskID); err != nil {
				m.note = err.Error()
			} else {
				m.note = "Resolução interrompida"
			}
		case "e":
			if m.rec.Active() {
				m.note = "A IA ainda está trabalhando; dá para retomar a conversa quando ela terminar"
				break
			}
			cmd, err := ai.ResumeCmd(m.rec)
			if err != nil {
				m.note = err.Error()
				break
			}
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			return m, tea.ExecProcess(cmd, func(error) tea.Msg { return watchNoteMsg{"De volta à transcrição", ToneInfo} })
		default:
			var cmd tea.Cmd
			m.vp, cmd = m.vp.Update(msg)
			// rolar para cima solta o fim; voltar ao fim retoma o acompanhamento
			m.follow = m.vp.AtBottom()
			return m, cmd
		}
	}
	return m, nil
}

func (m *sessionModel) View() string {
	w := max(m.width-4, 40)
	cfg, _ := config.Load()
	tool := ToolLabel(m.rec.ToolUsed)
	if m.rec.ToolUsed == string(ai.ToolClaude) {
		tool += " · " + modelLabel(cfg.Model())
	}

	var status string
	switch {
	case m.rec.Active():
		step := m.rec.Step
		if step == "" {
			step = m.rec.Phase
		}
		status = sCyan.Render(spinChar(m.tick)+" "+tool) + sDim.Render(" · "+truncate(step, max(10, w-60))+" · "+durStr(time.Since(m.rec.StartedAt)))
	case m.rec.Status == ai.StatusFailed:
		status = sBad.Render("✗ falhou") + sDim.Render(" · "+tool+" · "+truncate(m.rec.Error, max(10, w-50)))
	default:
		status = sOK.Render("✓ pronta") + sDim.Render(" · "+tool+" · levou "+durStr(m.rec.FinishedAt.Sub(m.rec.StartedAt)))
	}
	title := lipgloss.NewStyle().Bold(true).Foreground(cText).Background(cBrand).Padding(0, 1).Render("SUPACO · Sessão")

	key := func(k, label string) string { return sCyan.Bold(true).Render(k) + sDim.Render(" "+label) }
	keys := []string{key("↑ ↓", "rolar")}
	if m.follow {
		keys = append(keys, sDim.Render("acompanhando o fim"))
	} else {
		keys = append(keys, key("f", "voltar ao fim"))
	}
	if m.rec.Active() {
		keys = append(keys, key("s", "parar"))
	} else if m.rec.RepoDir != "" {
		keys = append(keys, key("e", "retomar a conversa"))
	}
	keys = append(keys, key("q", "sair"))
	footer := strings.Join(keys, sFaint.Render(" · "))
	if m.note != "" {
		footer = chip(m.note, ToneWarn)
	}

	return lipgloss.NewStyle().Margin(1, 2).Render(strings.Join([]string{
		title + "  " + status,
		sBold.Render(truncate(m.rec.Title, w-2)) + sDim.Render("  "+truncate(m.rec.Course, 40)),
		sFaint.Render(strings.Repeat("─", w)),
		m.vp.View(),
		"",
		footer,
	}, "\n"))
}

// RunSessionView abre a transcrição ao vivo de uma resolução.
func RunSessionView(rec *ai.AutoTaskRecord) error {
	_, err := tea.NewProgram(newSessionModel(rec), tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
	return err
}
