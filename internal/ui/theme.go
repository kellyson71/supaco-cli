package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Paleta: tons frios com um acento violeta. Poucas cores, bastante contraste de texto.
var (
	cAccent  = lipgloss.Color("#A78BFA")
	cAccent2 = lipgloss.Color("#22D3EE")
	cOK      = lipgloss.Color("#34D399")
	cWarn    = lipgloss.Color("#FBBF24")
	cBad     = lipgloss.Color("#F87171")
	cText    = lipgloss.Color("#E2E8F0")
	cDim     = lipgloss.Color("#94A3B8")
	cFaint   = lipgloss.Color("#475569")
	cLine    = lipgloss.Color("#334155")
	cBrand   = lipgloss.Color("#7C3AED")
	cOnColor = lipgloss.Color("#0B1020")
)

func fg(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

var (
	sText   = fg(cText)
	sBold   = fg(cText).Bold(true)
	sDim    = fg(cDim)
	sFaint  = fg(cFaint)
	sAccent = fg(cAccent).Bold(true)
	sCyan   = fg(cAccent2)
	sOK     = fg(cOK).Bold(true)
	sWarn   = fg(cWarn).Bold(true)
	sBad    = fg(cBad).Bold(true)
)

// Tone mapeia um estado para cor.
type Tone int

const (
	ToneNeutral Tone = iota
	ToneOK
	ToneWarn
	ToneBad
	ToneInfo
)

func toneColor(t Tone) lipgloss.Color {
	switch t {
	case ToneOK:
		return cOK
	case ToneWarn:
		return cWarn
	case ToneBad:
		return cBad
	case ToneInfo:
		return cAccent2
	}
	return cLine
}

// pill é um selo colorido ("  Aprovado  ").
func pill(text string, t Tone) string {
	c := toneColor(t)
	if t == ToneNeutral {
		return lipgloss.NewStyle().Foreground(cDim).Background(cLine).Padding(0, 1).Render(text)
	}
	return lipgloss.NewStyle().Foreground(cOnColor).Background(c).Bold(true).Padding(0, 1).Render(text)
}

// chip é um selo discreto: só texto colorido entre colchetes finos.
func chip(text string, t Tone) string {
	return fg(toneColor(t)).Bold(true).Render(text)
}

// card desenha uma caixa com borda arredondada na cor do estado.
func card(inner string, w int, t Tone) string {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(toneColor(t)).
		Padding(0, 2).
		Width(w - 2).
		Render(inner)
}

// section é o título de uma seção: "── Título ───────  detalhe".
func section(title, detail string, w int) string {
	left := sAccent.Render(title)
	if detail != "" {
		left += "  " + sDim.Render(detail)
	}
	rule := w - lipgloss.Width(left) - 1
	if rule < 0 {
		rule = 0
	}
	return left + " " + sFaint.Render(strings.Repeat("─", rule))
}

// bar desenha uma barra de progresso de largura w com meias-células para mais resolução.
func bar(pct float64, w int, c lipgloss.Color) string {
	if w < 2 {
		w = 2
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	cells := pct / 100 * float64(w)
	full := int(cells)
	half := cells-float64(full) >= 0.5
	empty := w - full
	s := fg(c).Render(strings.Repeat("━", full))
	if half && empty > 0 {
		s += fg(c).Render("╸")
		empty--
	}
	return s + fg(cLine).Render(strings.Repeat("━", empty))
}

// truncate corta pelo tamanho visível, com reticências.
func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(s, w, "…")
}

// padRight preenche com espaços até w colunas visíveis.
func padRight(s string, w int) string {
	if d := w - lipgloss.Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func padLeft(s string, w int) string {
	if d := w - lipgloss.Width(s); d > 0 {
		return strings.Repeat(" ", d) + s
	}
	return s
}

// columns coloca dois blocos lado a lado com uma calha entre eles.
func columns(left, right string, lw, rw int) string {
	return lipgloss.JoinHorizontal(lipgloss.Top,
		lipgloss.NewStyle().Width(lw).Render(left), "   ",
		lipgloss.NewStyle().Width(rw).Render(right))
}

// gradeTone: notas de 0 a 100, média 60, final a partir de 20.
func gradeTone(g float64) Tone {
	switch {
	case g >= 60:
		return ToneOK
	case g >= 20:
		return ToneWarn
	}
	return ToneBad
}

func gradeStr(g float64) string {
	if g == float64(int(g)) {
		return fmt.Sprintf("%d", int(g))
	}
	return fmt.Sprintf("%.1f", g)
}

// ── datas em português ────────────────────────────────────────────────────────

var (
	ptWeekdayNames = [7]string{"Domingo", "Segunda-feira", "Terça-feira", "Quarta-feira", "Quinta-feira", "Sexta-feira", "Sábado"}
	ptWeekdayShort = [7]string{"dom", "seg", "ter", "qua", "qui", "sex", "sáb"}
	ptMonthNames   = [13]string{"", "janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}
	ptMonthShort   = [13]string{"", "jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"}
)

var ptWeekdays = map[string]int{
	"Segunda": 1, "Segunda-feira": 1, "Terça": 2, "Terça-feira": 2, "Quarta": 3, "Quarta-feira": 3,
	"Quinta": 4, "Quinta-feira": 4, "Sexta": 5, "Sexta-feira": 5, "Sábado": 6, "Domingo": 0,
}

func todayStr() string {
	n := time.Now()
	return fmt.Sprintf("%s, %d de %s", ptWeekdayNames[n.Weekday()], n.Day(), ptMonthNames[n.Month()])
}

func dayStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// dueLabel descreve um prazo de forma humana e devolve o tom: "hoje 23:59", "amanhã", "em 3 dias", "atrasada há 2 dias".
func dueLabel(due time.Time) (string, Tone) {
	if due.IsZero() {
		return "sem prazo", ToneNeutral
	}
	now := time.Now()
	days := int(dayStart(due).Sub(dayStart(now)).Hours()/24 + 0.5)
	hm := due.Format("15:04")
	switch {
	case due.Before(now) && days == 0:
		return "venceu hoje " + hm, ToneBad
	case days < 0:
		if days == -1 {
			return "atrasada desde ontem", ToneBad
		}
		return fmt.Sprintf("atrasada há %d dias", -days), ToneBad
	case days == 0:
		return "hoje " + hm, ToneBad
	case days == 1:
		return "amanhã " + hm, ToneWarn
	case days <= 3:
		return fmt.Sprintf("em %d dias · %s", days, ptWeekdayShort[due.Weekday()]), ToneWarn
	case days <= 7:
		return fmt.Sprintf("em %d dias · %s", days, ptWeekdayShort[due.Weekday()]), ToneInfo
	}
	return fmt.Sprintf("%d %s", due.Day(), ptMonthShort[due.Month()]), ToneNeutral
}

// ago: "agora", "há 3 min", "há 2 h", "há 4 dias".
func ago(t time.Time) string {
	if t.IsZero() {
		return "nunca"
	}
	d := time.Since(t)
	switch {
	case d < 30*time.Second:
		return "agora"
	case d < time.Hour:
		return fmt.Sprintf("há %d min", int(d.Minutes())+1)
	case d < 48*time.Hour:
		return fmt.Sprintf("há %d h", int(d.Hours()))
	}
	return fmt.Sprintf("há %d dias", int(d.Hours()/24))
}

const logoASCII = `  ____  _   _ ____   _    ____ ___
 / ___|| | | |  _ \ / \  / ___/ _ \
 \___ \| | | | |_) / _ \| |  | | | |
  ___) | |_| |  __/ ___ \ |__| |_| |
 |____/ \___/|_| /_/   \_\____\___/`

// logo pinta o ASCII com degradê vertical.
func logo() string {
	cols := []lipgloss.Color{"#C4B5FD", "#A78BFA", "#8B5CF6", "#7C3AED", "#6D28D9"}
	lines := strings.Split(logoASCII, "\n")
	for i, l := range lines {
		lines[i] = fg(cols[i%len(cols)]).Bold(true).Render(l)
	}
	return strings.Join(lines, "\n")
}
