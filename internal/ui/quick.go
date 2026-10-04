package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Quick renderiza uma tela como saída de comando (sem abrir a TUI).
func Quick(cmd string, s *dataSnap, width int) string {
	if width > maxContentWidth {
		width = maxContentWidth
	}
	if width < 50 {
		width = 50
	}
	var title, body string
	switch cmd {
	case "status":
		title, body = "Resumo", ViewHome(s, width-2)
	case "hoje":
		title, body = "Aulas de hoje", ViewToday(s, width-2)
	case "semana":
		title, body = "Grade da semana", ViewWeek(s, width-2)
	case "faltar":
		title, body = "Posso faltar?", ViewCanSkip(s, width-2, 0)
	case "faltas":
		title, body = "Frequência e faltas", ViewAbsences(s, width-2)
	case "notas":
		title, body = "Notas do semestre", ViewGrades(s, width-2)
	case "atividades":
		title = "Atividades"
		body, _ = ViewActivities(s, width-2, -1)
		body = stripCursor(body)
	case "perfil":
		title, body = "Perfil", ViewProfile(s, width-2)
	case "msgs":
		title, body = "Mensagens", ViewMessages(s, width-2)
	}
	body = lipgloss.NewStyle().MarginLeft(2).Render(clamp(body, width-2))
	return quickHeader(title, s.Semestre) + "\n" + body
}

// clamp corta qualquer linha que passe da largura (rede de segurança para terminais estreitos).
func clamp(s string, w int) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if lipgloss.Width(l) > w {
			lines[i] = truncate(l, w)
		}
	}
	return strings.Join(lines, "\n")
}

func stripCursor(s string) string { return strings.ReplaceAll(s, "▌ ", "  ") }

func quickHeader(title, semestre string) string {
	brand := lipgloss.NewStyle().Foreground(cText).Background(cBrand).Bold(true).Padding(0, 1).Render("SUPACO")
	out := brand + "  " + sBold.Render(title)
	if semestre != "" {
		out += sDim.Render("  ·  " + semestre)
	}
	return out + "\n"
}

// QuickAdjustments: lista numerada das trocas de horário e como responder a elas.
func QuickAdjustments(s *dataSnap, width int) string {
	if width > maxContentWidth {
		width = maxContentWidth
	}
	body := ViewAdjustments(s, width-2, -1, true)
	if body == "" {
		body = "  " + sDim.Render("Nenhum ajuste de horário: as aulas lançadas batem com o horário do SUAP.")
	} else {
		body = lipgloss.NewStyle().MarginLeft(2).Render(clamp(body, width-2))
	}
	return quickHeader("Ajustes de horário", s.Semestre) + "\n" + body
}
