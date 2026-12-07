package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/kellyson71/supaco-cli/internal/ai"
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
		{"vigiar", "Painel das atividades: pendentes, ignoradas, notas e histórico"},
		{"vigiar --daemon", "Monitor em segundo plano (é o que o serviço systemd roda)"},
		{"vigiar sync", "Verifica o Classroom agora (acorda o monitor, se houver)"},
		{"vigiar agora [n|id]", "Sem argumento lista as pendentes; com ele resolve em 2º plano"},
		{"vigiar retomar [n|id]", "Reabre a sessão do Claude em que a atividade foi feita"},
		{"vigiar ignorar <n|id>", "Tira da lista uma atividade que você não vai entregar"},
		{"vigiar restaurar <id>", "Devolve à lista uma atividade ignorada"},
		{"vigiar abrir [n]", "Abre resultado (PDF no navegador / GitHub / Nemo)"},
		{"vigiar terminal [n]", "Abre o terminal (Kitty) na pasta da atividade"},
		{"vigiar nemo [n]", "Abre a pasta da atividade diretamente no Nemo"},
		{"vigiar live [n|id]", "Abre a sessão da IA ao vivo: falas, comandos e retornos"},
		{"vigiar status", "Tabela resumida do histórico de resoluções"},
		{"vigiar stats", "Dashboard analítico com taxa de acerto e streak"},
		{"vigiar stop <n|id>", "Interrompe uma tarefa em andamento"},
		{"vigiar retry <n|id>", "Reinicia a resolução de uma tarefa que falhou"},
		{"vigiar logs [n]", "Exibe o log completo da resolução"},
		{"vigiar config …", "Configura intervalo, auto-resolve, IA e notificações"},
		{"vigiar service …", "Instala e gerencia o serviço systemd do usuário"},
		{"entregar <n|id>", "Publica a pasta, abre a atividade e anexa o link (o Entregar final é seu)"},
		{"entregar script", "Instala o userscript do Classroom no Tampermonkey"},
		{"doc <respostas.md>", "Gera o PDF de respostas no modelo padrão, em entrega/"},
		{"ilha install", "Instala as vistas na Dynamic Island do Quickshell"},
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
