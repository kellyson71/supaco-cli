package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
)

// ── Helpers de formatação ─────────────────────────────────────────────────────

// ToolLabel formata o nome de exibição de uma IA.
func ToolLabel(tool string) string {
	switch strings.ToLower(tool) {
	case "claude":
		return "Claude Code"
	case "agy":
		return "Gemini (Antigravity)"
	case "codex":
		return "Codex CLI"
	case "baseline":
		return "baseline"
	}
	if tool == "" {
		return "—"
	}
	return tool
}

func toolLabel(tool string) string {
	return ToolLabel(tool)
}

func durStr(d time.Duration) string {
	if d < time.Second {
		return "<1s"
	}
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
}

func elapsedStr(rec *ai.AutoTaskRecord) string {
	if rec.Status == ai.StatusRunning {
		return "rodando " + sDim.Render(durStr(time.Since(rec.StartedAt)))
	}
	if rec.FinishedAt.IsZero() {
		return sDim.Render("—")
	}
	return durStr(rec.FinishedAt.Sub(rec.StartedAt))
}

// spinChar retorna um caractere animado para indicar atividade em andamento.
func spinChar(tick int) string {
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	return frames[tick%len(frames)]
}

// statusBadge renderiza o selo de status colorido.
func statusBadge(s ai.AutoTaskStatus, tick int) string {
	switch s {
	case ai.StatusCompleted:
		return pill("✓ CONCLUÍDO", ToneOK)
	case ai.StatusRunning:
		return lipgloss.JoinHorizontal(lipgloss.Top,
			fg(cAccent2).Bold(true).Render(spinChar(tick)+" "),
			pill("RODANDO", ToneInfo))
	case ai.StatusFallbackGemini:
		return pill("⚡ FALLBACK GEMINI", ToneWarn)
	case ai.StatusFailed:
		return pill("✗ FALHOU", ToneBad)
	case ai.StatusPending:
		return pill("PENDING", ToneWarn)
	default:
		return pill(string(s), ToneNeutral)
	}
}

// ── Tabela de status (vigiar status) ───────────────────────────────────────────

// RenderWatchStatus renderiza uma tabela com histórico de resoluções.
func RenderWatchStatus(records []*ai.AutoTaskRecord, width int, tick int) string {
	if width > maxContentWidth {
		width = maxContentWidth
	}
	if width < 60 {
		width = 60
	}

	header := lipgloss.NewStyle().Foreground(cText).Background(cBrand).Bold(true).Padding(0, 1).Render(" SUPACO WATCH — HISTÓRICO ")
	out := []string{header, ""}

	if len(records) == 0 {
		body := sDim.Render("  Nenhuma atividade registrada. O watcher detecta e resolve automaticamente.") + "\n\n" +
			sDim.Render("  Comandos: ") + sCyan.Render("supaco vigiar agora <n>") + sDim.Render(" resolve agora · ") +
			sCyan.Render("supaco vigiar") + sDim.Render(" abre o painel interativo")
		out = append(out, body)
		return strings.Join(out, "\n")
	}

	colNumW := 4
	colStatusW := 20
	colToolW := 12
	colDurW := 16
	restW := width - colNumW - colStatusW - colToolW - colDurW - 2
	if restW < 20 {
		restW = 20
	}
	colTaskW := restW*2/3 - 2
	colCourseW := restW - colTaskW

	hdrStyle := lipgloss.NewStyle().Foreground(cDim)
	sep := fg(cLine).Render(strings.Repeat("─", width))

	headerRow := fmt.Sprintf("  %s %s %s %s %s %s %s",
		hdrStyle.Width(colNumW-2).Render("#"),
		hdrStyle.Width(colStatusW-2).Render("STATUS"),
		hdrStyle.Width(colToolW-2).Render("IA"),
		hdrStyle.Width(colTaskW).Render("ATIVIDADE"),
		hdrStyle.Width(colCourseW).Render("DISCIPLINA"),
		hdrStyle.Width(colDurW-2).Render("INÍCIO"),
		hdrStyle.Render("DURAÇÃO"),
	)
	out = append(out, sep, headerRow, sep)

	for i, r := range records {
		num := sDim.Render(fmt.Sprintf(" %d ", i+1))
		status := statusBadge(r.Status, tick)
		status = padRight(status, colStatusW)
		tool := sText.Render(padRight(toolLabel(r.ToolUsed), colToolW))
		title := truncate(r.Title, colTaskW)
		course := truncate(r.Course, colCourseW)
		inicio := sDim.Render(padRight(r.StartedAt.Format("02/01 15:04"), colDurW))
		dur := elapsedStr(r)

		row := fmt.Sprintf("%s %s %s %s %s %s %s",
			num, status, tool,
			sText.Render(padRight(title, colTaskW)),
			sDim.Render(padRight(course, colCourseW)),
			inicio, dur,
		)

		if r.Status == ai.StatusRunning {
			row = lipgloss.NewStyle().Background(lipgloss.Color("#0F172A")).Render(row)
		}
		out = append(out, row)

		if r.Status == ai.StatusFailed && r.Error != "" {
			errLine := sDim.Render(fmt.Sprintf("  ↳ %s", truncate(r.Error, width-4)))
			out = append(out, errLine)
		}
	}
	out = append(out, sep)

	footer := sDim.Render("  Dica: Rode ") + sCyan.Render("supaco vigiar") + sDim.Render(" para o painel interativo completo.")
	out = append(out, "", footer)

	return strings.Join(out, "\n")
}

// ── Live tail (vigiar live) ────────────────────────────────────────────────────

// RenderWatchLive renderiza a tela de monitoramento em tempo real.
func RenderWatchLive(rec *ai.AutoTaskRecord, logContent string, tick int, width, height int) string {
	if width > maxContentWidth {
		width = maxContentWidth
	}
	if width < 60 {
		width = 60
	}

	header := lipgloss.NewStyle().Bold(true).Foreground(cText).Background(cBrand).Padding(0, 1).Render(" SUPACO WATCH — LIVE TAIL ")
	title := sBold.Render(truncate(rec.Title, width-6))
	course := sCyan.Bold(true).Render(truncate(rec.Course, width-6))
	toolInfo := sDim.Render(fmt.Sprintf("IA: %s  ·  Pasta: %s", toolLabel(rec.ToolUsed), rec.Folder))

	var topStatus string
	switch rec.Status {
	case ai.StatusRunning:
		topStatus = sCyan.Render(spinChar(tick%10) + " em andamento")
	case ai.StatusCompleted:
		topStatus = sOK.Render("✓ Concluído")
	case ai.StatusFailed:
		topStatus = sBad.Render("✗ Falhou")
	case ai.StatusFallbackGemini:
		topStatus = sWarn.Render("⚡ Fallback Gemini")
	default:
		topStatus = sWarn.Render("Status: " + string(rec.Status))
	}

	headerBox := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(cAccent).
		Padding(0, 1).
		Width(width - 2).
		Render(strings.Join([]string{
			header, "",
			title, course, toolInfo, "",
			topStatus,
		}, "\n"))

	bodyHeight := height - 12
	if bodyHeight < 5 {
		bodyHeight = 5
	}
	logBox := renderLogBox(logContent, width-4, bodyHeight)

	footer := sDim.Render("  q para sair · log sendo atualizado automaticamente")
	footer = lipgloss.NewStyle().Width(width).Render(footer)

	return lipgloss.JoinVertical(lipgloss.Top,
		"\n"+headerBox,
		"\n"+logBox,
		"\n"+footer,
	)
}

func renderLogBox(content string, width, height int) string {
	lines := strings.Split(ansi.Strip(content), "\n")
	if len(lines) > height {
		lines = lines[len(lines)-height:]
	}
	var rendered []string
	for _, l := range lines {
		switch {
		case strings.Contains(l, "✓") || strings.Contains(l, "sucesso"):
			l = sOK.Render(l)
		case strings.Contains(l, "⚠") || strings.Contains(l, "aviso") || strings.Contains(l, "Fallback"):
			l = fg(cWarn).Render(l)
		case strings.Contains(l, "✗") || strings.Contains(l, "Falha") || strings.Contains(l, "erro"):
			l = sBad.Render(l)
		case strings.Contains(l, "Executando") || strings.Contains(l, "Iniciando"):
			l = sCyan.Render(l)
		default:
			l = sText.Render(l)
		}
		rendered = append(rendered, truncate(l, width))
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(cLine).
		Width(width).
		Height(height).
		Padding(0, 1).
		Render(strings.Join(rendered, "\n"))

	return box
}

// ── Estatísticas (vigiar stats) ────────────────────────────────────────────────

// RenderWatchStats renderiza o dashboard de estatísticas.
func RenderWatchStats(stats *ai.AutoStats, width int) string {
	if width > maxContentWidth {
		width = maxContentWidth
	}
	if width < 60 {
		width = 60
	}

	header := lipgloss.NewStyle().Bold(true).Foreground(cText).Background(cBrand).Padding(0, 1).Render(" SUPACO WATCH — ESTATÍSTICAS ")

	cardW := (width - 6) / 2
	if cardW < 20 {
		cardW = 20
	}

	statsCards := []struct {
		label string
		value string
		tone  Tone
	}{
		{"Total registradas", fmt.Sprintf("%d", stats.Total), ToneInfo},
		{"Taxa de sucesso", fmt.Sprintf("%.1f%%", stats.SuccessRate), successTone(stats.SuccessRate)},
		{"Concluídas", fmt.Sprintf("%d", stats.Completed), ToneOK},
		{"Falhas", fmt.Sprintf("%d", stats.Failed), ToneBad},
		{"Em andamento", fmt.Sprintf("%d", stats.Running), ToneInfo},
		{"Fallback Gemini", fmt.Sprintf("%d", stats.Fallback), ToneWarn},
		{"Tempo médio", durStr(stats.AvgDuration), ToneNeutral},
		{"Streak (dias seguidos)", fmt.Sprintf("%d", stats.Streak), ToneOK},
	}

	var cards []string
	for _, c := range statsCards {
		content := lipgloss.JoinVertical(lipgloss.Center,
			sDim.Render(c.label),
			fg(toneColor(c.tone)).Bold(true).Render(c.value),
		)
		cards = append(cards, card(content, cardW, c.tone))
	}

	var rows []string
	for i := 0; i < len(cards); i += 2 {
		if i+1 < len(cards) {
			rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, cards[i], "  ", cards[i+1]))
		} else {
			rows = append(rows, cards[i])
		}
	}

	toolRow := lipgloss.JoinHorizontal(lipgloss.Top,
		sDim.Render("Claude Code: ")+sBold.Render(fmt.Sprintf("%d", stats.ClaudeCount)),
		"   "+sDim.Render("Gemini: ")+sBold.Render(fmt.Sprintf("%d", stats.AgyCount)),
		"   "+sDim.Render("Codex: ")+sBold.Render(fmt.Sprintf("%d", stats.CodexCount)),
	)

	footer := sDim.Render("💡 Dica: Rode ") + sCyan.Render("supaco vigiar") + sDim.Render(" para o painel interativo.")

	content := lipgloss.JoinVertical(lipgloss.Left,
		"", header, "",
		strings.Join(rows, "\n\n"),
		"",
		toolRow, "",
		footer,
	)
	return lipgloss.NewStyle().MarginLeft(1).Render(content)
}

func successTone(pct float64) Tone {
	switch {
	case pct >= 90:
		return ToneOK
	case pct >= 70:
		return ToneWarn
	default:
		return ToneBad
	}
}

// ── Help (vigiar help) ────────────────────────────────────────────────────────

// RenderWatchHelp exibe o manual de ajuda dos comandos do vigiar.
func RenderWatchHelp() string {
	header := lipgloss.NewStyle().Bold(true).Foreground(cText).Background(cBrand).Padding(0, 1).Render(" SUPACO WATCH — AJUDA ")

	rows := []struct {
		cmd  string
		desc string
	}{
		{"vigiar", "Painel interativo moderno com acompanhamento em tempo real"},
		{"vigiar --daemon", "Execução silenciosa em background (ideal para systemd)"},
		{"vigiar agora [n]", "Resolve atividade #n (ou todas novas) imediatamente"},
		{"vigiar live [n]", "Acompanha o log da tarefa em tempo real"},
		{"vigiar status", "Tabela resumida do histórico de resoluções"},
		{"vigiar stats", "Dashboard analítico com taxa de acerto e streak"},
		{"vigiar stop <n>", "Interrompe uma tarefa em andamento"},
		{"vigiar retry <n>", "Reinicia a resolução de uma tarefa que falhou"},
		{"vigiar logs [n]", "Exibe o log completo da resolução"},
		{"vigiar config …", "Configura intervalo, auto-resolve, IA e notificações"},
		{"vigiar service …", "Instala e gerencia o serviço systemd do usuário"},
	}

	var lines []string
	lines = append(lines, header, "")
	for _, r := range rows {
		cmd := sCyan.Bold(true).Render(r.cmd)
		desc := sDim.Render(r.desc)
		lines = append(lines, fmt.Sprintf("  %-24s %s", cmd, desc))
	}
	lines = append(lines, "")
	lines = append(lines, sDim.Render("  Configurações rápidas:"))
	lines = append(lines, fmt.Sprintf("    %s  intervalo (ex: 5m, 10m, 30s)", sCyan.Render("supaco vigiar config interval")))
	lines = append(lines, fmt.Sprintf("    %s  IA padrão (claude | agy | codex)", sCyan.Render("supaco vigiar config tool")))
	lines = append(lines, fmt.Sprintf("    %s  liga/desliga auto-resolve (on|off)", sCyan.Render("supaco vigiar config auto")))
	lines = append(lines, fmt.Sprintf("    %s  notificações desktop (on|off)", sCyan.Render("supaco vigiar config notify")))
	lines = append(lines, fmt.Sprintf("    %s  adiciona/remove cursos a ignorar", sCyan.Render("supaco vigiar config ignore")))

	return lipgloss.NewStyle().MarginLeft(1).Render(strings.Join(lines, "\n"))
}

// ── Dashboard TUI Interativo (supaco vigiar) ──────────────────────────────────

type watchFilter int

const (
	filterAll watchFilter = iota
	filterRunning
	filterCompleted
	filterFailed
)

type watchTickMsg time.Time
type watchCheckFinishedMsg struct {
	count int
	err   error
}
type watchStatusClearMsg struct{}

// WatchModel é o modelo Bubble Tea do painel interativo do Watcher.
type WatchModel struct {
	cfg         *config.Config
	svc         *data.Service
	records     []*ai.AutoTaskRecord
	stats       *ai.AutoStats
	cursor      int
	filter      watchFilter
	width       int
	height      int
	tick        int
	statusMsg   string
	statusTone  Tone
	checking    bool
	showHelp    bool
	viewport    viewport.Model
	viewportLog string
	ready       bool
}

// NewWatchModel cria um novo modelo interativo.
func NewWatchModel(cfg *config.Config) *WatchModel {
	m := &WatchModel{
		cfg:      cfg,
		svc:      data.New(cfg),
		records:  ai.ListAutoRecords(),
		stats:    ai.ComputeAutoStats(),
		viewport: viewport.New(80, 10),
	}
	return m
}

func (m *WatchModel) Init() tea.Cmd {
	return tea.Batch(
		watchTickCmd(),
	)
}

func watchTickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return watchTickMsg(t)
	})
}

func (m *WatchModel) filteredRecords() []*ai.AutoTaskRecord {
	if m.filter == filterAll {
		return m.records
	}
	var out []*ai.AutoTaskRecord
	for _, r := range m.records {
		switch m.filter {
		case filterRunning:
			if r.Status == ai.StatusRunning {
				out = append(out, r)
			}
		case filterCompleted:
			if r.Status == ai.StatusCompleted || r.Status == ai.StatusFallbackGemini {
				out = append(out, r)
			}
		case filterFailed:
			if r.Status == ai.StatusFailed {
				out = append(out, r)
			}
		}
	}
	return out
}

func (m *WatchModel) selectedRecord() *ai.AutoTaskRecord {
	filtered := m.filteredRecords()
	if len(filtered) == 0 || m.cursor < 0 || m.cursor >= len(filtered) {
		return nil
	}
	return filtered[m.cursor]
}

func (m *WatchModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ready = true
		vpH := m.height - 22
		if vpH < 5 {
			vpH = 5
		}
		vpW := m.width - 6
		if vpW > maxContentWidth {
			vpW = maxContentWidth
		}
		if vpW < 40 {
			vpW = 40
		}
		m.viewport.Width = vpW
		m.viewport.Height = vpH
		m.updateViewportContent()

	case watchTickMsg:
		m.tick++
		m.records = ai.ListAutoRecords()
		m.stats = ai.ComputeAutoStats()
		filtered := m.filteredRecords()
		if len(filtered) > 0 && m.cursor >= len(filtered) {
			m.cursor = len(filtered) - 1
		}
		m.updateViewportContent()
		cmds = append(cmds, watchTickCmd())

	case watchCheckFinishedMsg:
		m.checking = false
		m.records = ai.ListAutoRecords()
		m.stats = ai.ComputeAutoStats()
		if msg.err != nil {
			m.setStatus("✗ Erro ao checar Classroom: "+msg.err.Error(), ToneBad)
		} else if msg.count == 0 {
			m.setStatus("✓ Nenhuma nova atividade pendente no Classroom.", ToneOK)
		} else {
			m.setStatus(fmt.Sprintf("✓ %d nova(s) atividade(s) disparada(s) em 2º plano!", msg.count), ToneOK)
		}

	case watchStatusClearMsg:
		m.statusMsg = ""

	case tea.KeyMsg:
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			return m, tea.Quit

		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
				m.updateViewportContent()
			}

		case "down", "j":
			filtered := m.filteredRecords()
			if m.cursor < len(filtered)-1 {
				m.cursor++
				m.updateViewportContent()
			}

		case "tab":
			m.filter = (m.filter + 1) % 4
			m.cursor = 0
			m.updateViewportContent()

		case "1":
			m.filter = filterAll
			m.cursor = 0
			m.updateViewportContent()
		case "2":
			m.filter = filterRunning
			m.cursor = 0
			m.updateViewportContent()
		case "3":
			m.filter = filterCompleted
			m.cursor = 0
			m.updateViewportContent()
		case "4":
			m.filter = filterFailed
			m.cursor = 0
			m.updateViewportContent()

		case "pgup":
			m.viewport.HalfViewUp()
		case "pgdown":
			m.viewport.HalfViewDown()

		case "?", "h":
			m.showHelp = !m.showHelp

		case "c":
			// Força verificação agora
			if !m.checking {
				m.checking = true
				m.setStatus("🔍 Verificando novas atividades no Google Classroom...", ToneInfo)
				cmds = append(cmds, func() tea.Msg {
					count, err := ai.CheckAndDispatch(m.cfg, m.svc, false, func(string) {})
					return watchCheckFinishedMsg{count: count, err: err}
				})
			}

		case "o":
			// Abrir resultado
			if rec := m.selectedRecord(); rec != nil {
				res := openResult(rec)
				m.setStatus(res, ToneOK)
			}

		case "e":
			// Entregar atividade (copia URL do Git e abre Classroom)
			if rec := m.selectedRecord(); rec != nil {
				subURL, _, _, _ := ai.GetSubmissionURL(rec.Course, rec.Title, "")
				_ = clipboard.WriteAll(subURL)
				if rec.Link != "" {
					openURL(rec.Link)
				}
				m.setStatus("✓ Link copiado! Abrindo entrega no Classroom...", ToneOK)
			}

		case "r":
			// Retry da atividade
			if rec := m.selectedRecord(); rec != nil {
				if rec.Status == ai.StatusRunning {
					m.setStatus("Atividade já está sendo resolvida.", ToneWarn)
				} else {
					m.setStatus("Reiniciando resolução de '"+truncate(rec.Title, 25)+"'...", ToneInfo)
					_ = ai.RetryAutoTask(rec.TaskID, m.svc.GoogleToken(), func(string) {})
					m.records = ai.ListAutoRecords()
				}
			}

		case "s":
			// Parar atividade
			if rec := m.selectedRecord(); rec != nil {
				if rec.Status != ai.StatusRunning {
					m.setStatus("Atividade não está rodando.", ToneNeutral)
				} else {
					if err := ai.StopAutoTask(rec.TaskID); err != nil {
						m.setStatus("✗ "+err.Error(), ToneBad)
					} else {
						m.setStatus("✓ Tarefa interrompida: "+rec.Title, ToneOK)
					}
					m.records = ai.ListAutoRecords()
				}
			}

		case "a":
			// Alternar Auto-resolve
			m.cfg.VigiarAutoResolve = !m.cfg.VigiarAutoResolve
			_ = m.cfg.Save()
			stateStr := "DESATIVADO"
			tone := ToneWarn
			if m.cfg.VigiarAutoResolve {
				stateStr = "ATIVADO"
				tone = ToneOK
			}
			m.setStatus("Auto-resolve agora: "+stateStr, tone)

		case "t":
			// Trocar IA preferida
			cur := m.cfg.WatchTool()
			switch cur {
			case "claude":
				m.cfg.VigiarTool = "agy"
			case "agy":
				m.cfg.VigiarTool = "codex"
			default:
				m.cfg.VigiarTool = "claude"
			}
			_ = m.cfg.Save()
			m.setStatus("IA padrão alterada para: "+ToolLabel(m.cfg.VigiarTool), ToneInfo)

		case "n":
			// Alternar notificações desktop
			m.cfg.VigiarNotify = !m.cfg.VigiarNotify
			_ = m.cfg.Save()
			notStr := "DESATIVADAS"
			if m.cfg.VigiarNotify {
				notStr = "ATIVADAS"
			}
			m.setStatus("Notificações desktop: "+notStr, ToneInfo)

		case "space", "enter":
			// Força scroll para o fim do log
			m.viewport.GotoBottom()
		}
	}

	return m, tea.Batch(cmds...)
}

func (m *WatchModel) setStatus(msg string, tone Tone) {
	m.statusMsg = msg
	m.statusTone = tone
}

func (m *WatchModel) updateViewportContent() {
	rec := m.selectedRecord()
	if rec == nil {
		m.viewport.SetContent(sDim.Render("Nenhuma atividade selecionada."))
		return
	}
	content, _ := os.ReadFile(rec.LogFile)
	if len(content) == 0 {
		m.viewport.SetContent(sDim.Render("Aguardando logs do processo..."))
		return
	}
	lines := strings.Split(ansi.Strip(string(content)), "\n")
	var rendered []string
	w := m.viewport.Width
	for _, l := range lines {
		switch {
		case strings.Contains(l, "✓") || strings.Contains(l, "sucesso"):
			l = sOK.Render(l)
		case strings.Contains(l, "⚠") || strings.Contains(l, "aviso") || strings.Contains(l, "Fallback"):
			l = fg(cWarn).Render(l)
		case strings.Contains(l, "✗") || strings.Contains(l, "Falha") || strings.Contains(l, "erro"):
			l = sBad.Render(l)
		case strings.Contains(l, "Executando") || strings.Contains(l, "Iniciando"):
			l = sCyan.Render(l)
		default:
			l = sText.Render(l)
		}
		rendered = append(rendered, truncate(l, w))
	}
	m.viewport.SetContent(strings.Join(rendered, "\n"))
	m.viewport.GotoBottom()
}

func (m *WatchModel) View() string {
	w := m.width
	if w > maxContentWidth {
		w = maxContentWidth
	}
	if w < 60 {
		w = 60
	}

	// 1. Cabeçalho Moderno
	titleBadge := lipgloss.NewStyle().Foreground(cText).Background(cBrand).Bold(true).Padding(0, 1).Render(" SUPACO WATCHER ")
	subTitle := sBold.Render("Monitor & Auto-Resolver de Atividades")
	topLine := lipgloss.JoinHorizontal(lipgloss.Center, titleBadge, "  ", subTitle)

	// Status do Watcher / Config
	autoPill := pill("AUTO-RESOLVE: ON", ToneOK)
	if !m.cfg.IsAutoResolve() {
		autoPill = pill("AUTO-RESOLVE: OFF", ToneWarn)
	}
	toolPill := pill(fmt.Sprintf("IA: %s", ToolLabel(m.cfg.WatchTool())), ToneInfo)
	intervalPill := sDim.Render(fmt.Sprintf("Checagem: %s", m.cfg.WatchInterval()))
	notifyPill := sDim.Render(fmt.Sprintf("Notificações: %s", boolStrRaw(m.cfg.VigiarNotify)))

	if m.checking {
		intervalPill = fg(cAccent2).Bold(true).Render(spinChar(m.tick) + " checando classroom...")
	}

	configLine := lipgloss.JoinHorizontal(lipgloss.Center,
		autoPill, "  ",
		toolPill, "  ",
		intervalPill, "  ·  ",
		notifyPill,
	)

	headBox := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(cAccent).
		Padding(0, 1).
		Width(w - 2).
		Render(strings.Join([]string{topLine, "", configLine}, "\n"))

	// 2. Mini Cards de Estatísticas
	statsCards := []string{
		chip(fmt.Sprintf("Total: %d", m.stats.Total), ToneNeutral),
		chip(fmt.Sprintf("✓ Concluídas: %d", m.stats.Completed), ToneOK),
		chip(fmt.Sprintf("⚙ Rodando: %d", m.stats.Running), ToneInfo),
		chip(fmt.Sprintf("✗ Falhas: %d", m.stats.Failed), ToneBad),
		chip(fmt.Sprintf("Taxa: %.0f%%", m.stats.SuccessRate), successTone(m.stats.SuccessRate)),
		chip(fmt.Sprintf("Streak: %d dias", m.stats.Streak), ToneOK),
	}
	statsRow := lipgloss.JoinHorizontal(lipgloss.Center, strings.Join(statsCards, "   "))

	// 3. Abas de Filtro
	filtered := m.filteredRecords()
	tabItem := func(name string, f watchFilter, count int) string {
		txt := fmt.Sprintf("%s (%d)", name, count)
		if m.filter == f {
			return lipgloss.NewStyle().Foreground(cText).Background(cAccent).Bold(true).Padding(0, 1).Render(txt)
		}
		return sDim.Render(fmt.Sprintf(" %s ", txt))
	}

	runningCount := 0
	completedCount := 0
	failedCount := 0
	for _, r := range m.records {
		switch r.Status {
		case ai.StatusRunning:
			runningCount++
		case ai.StatusCompleted, ai.StatusFallbackGemini:
			completedCount++
		case ai.StatusFailed:
			failedCount++
		}
	}

	tabsRow := lipgloss.JoinHorizontal(lipgloss.Left,
		tabItem("1: Todas", filterAll, len(m.records)), " ",
		tabItem("2: Rodando", filterRunning, runningCount), " ",
		tabItem("3: Concluídas", filterCompleted, completedCount), " ",
		tabItem("4: Falhas", filterFailed, failedCount),
	)

	// 4. Lista de Atividades
	colNumW := 3
	colStatusW := 19
	colToolW := 14
	colDurW := 14
	restW := w - colNumW - colStatusW - colToolW - colDurW - 6
	if restW < 20 {
		restW = 20
	}
	colTaskW := restW*3/5 - 1
	colCourseW := restW - colTaskW

	hdrStyle := lipgloss.NewStyle().Foreground(cDim)
	sep := fg(cLine).Render(strings.Repeat("─", w-2))

	tblHeader := fmt.Sprintf("  %s %s %s %s %s %s",
		hdrStyle.Width(colNumW).Render("#"),
		hdrStyle.Width(colStatusW).Render("STATUS"),
		hdrStyle.Width(colToolW).Render("IA"),
		hdrStyle.Width(colTaskW).Render("ATIVIDADE"),
		hdrStyle.Width(colCourseW).Render("DISCIPLINA"),
		hdrStyle.Render("DURAÇÃO"),
	)

	var rows []string
	rows = append(rows, tblHeader, sep)

	if len(filtered) == 0 {
		rows = append(rows, sDim.Render("  Nenhuma atividade neste filtro."))
	} else {
		maxVisibleRows := 6
		startIdx := 0
		if m.cursor >= maxVisibleRows {
			startIdx = m.cursor - maxVisibleRows + 1
		}
		endIdx := startIdx + maxVisibleRows
		if endIdx > len(filtered) {
			endIdx = len(filtered)
		}

		for i := startIdx; i < endIdx; i++ {
			r := filtered[i]
			num := sDim.Render(fmt.Sprintf("%2d", i+1))
			status := padRight(statusBadge(r.Status, m.tick), colStatusW)
			tool := sText.Render(padRight(toolLabel(r.ToolUsed), colToolW))
			title := truncate(r.Title, colTaskW)
			course := truncate(r.Course, colCourseW)
			dur := elapsedStr(r)

			cursorPrefix := "  "
			if i == m.cursor {
				cursorPrefix = sAccent.Render("▌ ")
			}

			row := fmt.Sprintf("%s%s %s %s %s %s %s",
				cursorPrefix, num, status, tool,
				sText.Render(padRight(title, colTaskW)),
				sDim.Render(padRight(course, colCourseW)),
				dur,
			)

			if i == m.cursor {
				row = lipgloss.NewStyle().Background(lipgloss.Color("#1E1B4B")).Render(row)
			}
			rows = append(rows, row)
		}
	}

	// 5. Painel de Detalhes e Log da tarefa selecionada
	var detailPanel string
	if rec := m.selectedRecord(); rec != nil {
		repoShort := rec.RepoDir
		if home, _ := os.UserHomeDir(); home != "" {
			repoShort = strings.Replace(repoShort, home, "~", 1)
		}
		folderShort := filepath.Join(repoShort, rec.Folder)

		metaLine := sCyan.Bold(true).Render(truncate(rec.Title, w-8)) + " · " + sDim.Render(rec.Course)
		pathLine := sDim.Render("Pasta: ") + sText.Render(folderShort)

		var infoLine string
		if rec.Status == ai.StatusRunning {
			infoLine = fg(cAccent2).Bold(true).Render(spinChar(m.tick)+" Executando...") + " · " + sDim.Render("Início: "+rec.StartedAt.Format("15:04:05"))
		} else if rec.Status == ai.StatusCompleted {
			infoLine = sOK.Render("✓ Concluído com sucesso") + " · " + sDim.Render(durStr(rec.FinishedAt.Sub(rec.StartedAt)))
		} else if rec.Status == ai.StatusFailed {
			infoLine = sBad.Render("✗ Falhou: ") + sDim.Render(truncate(rec.Error, w-20))
		}

		vpBox := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(cLine).
			Padding(0, 1).
			Width(w - 2).
			Render(strings.Join([]string{
				metaLine,
				pathLine,
				infoLine,
				"",
				m.viewport.View(),
			}, "\n"))
		detailPanel = vpBox
	} else {
		detailPanel = sDim.Render("  Selecione uma atividade para ver detalhes e acompanhar os logs.")
	}

	// 6. Rodapé com atalhos e aviso de status
	statusArea := ""
	if m.statusMsg != "" {
		statusArea = pill(" "+m.statusMsg+" ", m.statusTone) + "\n"
	}

	hints := strings.Join([]string{
		chip("c", ToneInfo) + sDim.Render(" checar"),
		chip("o", ToneInfo) + sDim.Render(" abrir"),
		chip("r", ToneInfo) + sDim.Render(" refazer"),
		chip("s", ToneInfo) + sDim.Render(" parar"),
		chip("e", ToneInfo) + sDim.Render(" entregar"),
		chip("a", ToneInfo) + sDim.Render(" auto-resolve"),
		chip("t", ToneInfo) + sDim.Render(" IA"),
		chip("tab", ToneInfo) + sDim.Render(" filtro"),
		chip("?", ToneInfo) + sDim.Render(" ajuda"),
		chip("q", ToneInfo) + sDim.Render(" sair"),
	}, " · ")

	if m.showHelp {
		hints = sCyan.Render("Atalhos:") + sDim.Render(" c: Checar Classroom | o: Abrir PDF/Código/Pasta | r: Rerun | s: Parar | e: Copiar Git p/ Entrega | a: Ligar/Desligar Auto-resolve | t: Trocar IA | n: Notificações | space: Ir ao fim do log | q: Sair")
	}

	footer := lipgloss.NewStyle().Width(w).Render(statusArea + "  " + hints)

	content := lipgloss.JoinVertical(lipgloss.Left,
		headBox,
		"",
		"  "+statsRow,
		"",
		"  "+tabsRow,
		strings.Join(rows, "\n"),
		"",
		detailPanel,
		"",
		footer,
	)

	return lipgloss.NewStyle().Margin(0, 1).Render(content)
}

func boolStrRaw(b bool) string {
	if b {
		return "ON"
	}
	return "OFF"
}

// RunWatchTUI inicia o painel interativo do Watcher.
func RunWatchTUI(cfg *config.Config) error {
	m := NewWatchModel(cfg)
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

// openResult abre o resultado (PDF, GitHub ou diretório local)
func openResult(rec *ai.AutoTaskRecord) string {
	if rec == nil {
		return "Nenhuma atividade selecionada."
	}
	targetDir := filepath.Join(rec.RepoDir, rec.Folder)
	if _, err := os.Stat(targetDir); err != nil {
		return fmt.Sprintf("Pasta não encontrada: %s", targetDir)
	}

	files, _ := os.ReadDir(targetDir)
	for _, f := range files {
		if !f.IsDir() && strings.ToLower(filepath.Ext(f.Name())) == ".pdf" {
			openURL(filepath.Join(targetDir, f.Name()))
			return fmt.Sprintf("Abrindo PDF: %s", f.Name())
		}
	}

	codeExts := map[string]bool{".py": true, ".js": true, ".ts": true, ".c": true, ".cpp": true, ".java": true, ".sql": true, ".html": true, ".css": true, ".rs": true, ".go": true}
	hasCode := false
	for _, f := range files {
		if !f.IsDir() && codeExts[strings.ToLower(filepath.Ext(f.Name()))] {
			hasCode = true
			break
		}
	}
	if hasCode {
		remote, err := exec.Command("git", "-C", rec.RepoDir, "remote", "get-url", "origin").Output()
		if err == nil && strings.TrimSpace(string(remote)) != "" {
			baseURL := gitRemoteToURL(strings.TrimSpace(string(remote)))
			branchOut, _ := exec.Command("git", "-C", rec.RepoDir, "rev-parse", "--abbrev-ref", "HEAD").Output()
			branch := strings.TrimSpace(string(branchOut))
			if branch == "" || branch == "HEAD" {
				branch = "main"
			}
			url := fmt.Sprintf("%s/tree/%s/%s", baseURL, branch, rec.Folder)
			openURL(url)
			return fmt.Sprintf("Abrindo no GitHub: %s", rec.Folder)
		}
	}

	openURL(targetDir)
	return fmt.Sprintf("Abrindo pasta: %s", targetDir)
}

func gitRemoteToURL(remote string) string {
	r := strings.TrimSuffix(remote, ".git")
	if strings.HasPrefix(r, "git@github.com:") {
		return "https://github.com/" + strings.TrimPrefix(r, "git@github.com:")
	}
	if strings.HasPrefix(r, "https://") {
		if idx := strings.Index(r, "@github.com/"); idx != -1 {
			return "https://github.com/" + r[idx+len("@github.com/"):]
		}
		return r
	}
	return r
}
