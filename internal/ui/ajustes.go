package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/kellyson71/supaco-cli/internal/api"
)

func plainWeekday(d int) string { return api.WeekdayName(d) }

// ViewAdjustments: "Ajustes de horário" — as trocas de dia detectadas pelas aulas lançadas.
// As pendentes pedem confirmação; as confirmadas e as desfeitas ficam numa lista.
// `sel` marca a troca selecionada (−1 = nenhuma); `numbered` mostra "1." para uso em comandos.
func ViewAdjustments(s *dataSnap, w, sel int, numbered bool) string {
	if len(s.Adjustments) == 0 {
		return ""
	}
	var out []string
	var rest []int
	for i, a := range s.Adjustments {
		if a.Status != "auto" {
			rest = append(rest, i)
			continue
		}
		tone := ToneInfo
		if i == sel {
			tone = ToneWarn
		}
		title := sBold.Render(truncate(fmt.Sprintf("%s parece ter mudado de %s para %s", a.Name, plainWeekday(a.From), plainWeekday(a.To)), w-8))
		if numbered {
			title = sAccent.Render(fmt.Sprintf("%d. ", i+1)) + title
		}
		body := fmt.Sprintf("O SUAP ainda mostra %s, mas %s passou %s sem nenhuma aula lançada e já saíram %d aulas na %s. Usei o mesmo horário de antes (%s–%s); se a aula começa em outra hora, ajuste.",
			plainWeekday(a.From), plainWeekday(a.From), times(a.Missed), a.Held, plainWeekday(a.To), a.EffStart, a.EffEnd)
		hint := sFaint.Render("c está certo · +/− ajustar hora · x voltar ao horário do SUAP")
		if numbered {
			hint = sFaint.Render(fmt.Sprintf("supaco horario confirmar %d · hora %d HH:MM · ignorar %d", i+1, i+1, i+1))
		}
		out = append(out, card(title+"\n"+lipgloss.NewStyle().Width(w-8).Render(sDim.Render(body))+"\n"+hint, w, tone))
	}
	if len(rest) > 0 {
		lines := []string{sAccent.Render("↻ Ajustes de horário")}
		for _, i := range rest {
			a := s.Adjustments[i]
			mark := "  "
			if i == sel {
				mark = sAccent.Render("▌ ")
			}
			num := ""
			if numbered {
				num = sDim.Render(fmt.Sprintf("%d. ", i+1))
			}
			if a.Status == "ignored" {
				lines = append(lines, mark+num+sDim.Render(truncate(fmt.Sprintf("%s · %s → %s (desfeito)", a.Name, plainWeekday(a.From), plainWeekday(a.To)), w-24))+sFaint.Render("  x aplicar de novo"))
				continue
			}
			lines = append(lines, mark+num+sBold.Render(a.Name)+sDim.Render(fmt.Sprintf(" · %s → %s, %s–%s", plainWeekday(a.From), plainWeekday(a.To), a.EffStart, a.EffEnd))+sFaint.Render("  x desfazer · +/− hora"))
		}
		out = append(out, card(strings.Join(lines, "\n"), w, ToneNeutral))
	}
	return strings.Join(out, "\n")
}

func times(n int) string {
	if n == 1 {
		return "1 vez"
	}
	return fmt.Sprintf("%d vezes", n)
}

// pendingAdjustments conta as trocas que ainda esperam resposta.
func pendingAdjustments(s *dataSnap) int {
	n := 0
	for _, a := range s.Adjustments {
		if a.Status == "auto" {
			n++
		}
	}
	return n
}
