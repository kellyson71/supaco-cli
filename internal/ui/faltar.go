package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/kellyson71/supaco-cli/internal/zueira"
)

// Zueira liga as frases e os memes; desligado, só mostra os motivos (modo sério).
var Zueira = true

func zctx(s *dataSnap) zueira.Ctx {
	return zueira.Ctx{Diaries: s.Diaries, Now: time.Now(), Aulas: s.Aulas, Cal: s.Calendar, Evals: s.Evaluations, Tasks: s.Tasks}
}

func verdictTone(v zueira.Verdict) Tone {
	switch v {
	case zueira.Pode:
		return ToneOK
	case zueira.Depende:
		return ToneWarn
	}
	return ToneBad
}

func verdictChip(v zueira.Verdict) string {
	switch v {
	case zueira.Pode:
		return chip("✓ pode faltar", ToneOK)
	case zueira.Depende:
		return chip("~ depende", ToneWarn)
	case zueira.MelhorNao:
		return chip("✗ melhor ir", ToneBad)
	case zueira.Zerou:
		return chip("✗ sem faltas", ToneBad)
	}
	return chip("✗ estourou", ToneBad)
}

func verdictPill(v zueira.Verdict) string {
	switch v {
	case zueira.Pode:
		return pill("PODE FALTAR", ToneOK)
	case zueira.Depende:
		return pill("DEPENDE", ToneWarn)
	case zueira.MelhorNao:
		return pill("MELHOR IR", ToneBad)
	case zueira.Zerou:
		return pill("NÃO PODE", ToneBad)
	}
	return pill("JÁ ESTOUROU", ToneBad)
}

// ZSeen guarda frases/memes já exibidos para o "outra" não repetir (só a TUI usa).
var ZSeen zueira.Seen

// quote mostra a legenda do meme e a frase.
func quote(line, meme string, w int) []string {
	bar := sAccent.Render("│ ")
	var out []string
	if cap := zueira.Captions[meme]; cap != "" {
		out = append(out, bar+fg(cAccent2).Bold(true).Render("▣ “"+strings.ToUpper(cap)+"”"))
	}
	for _, l := range strings.Split(lipgloss.NewStyle().Width(w-4).Render(sText.Render(line)), "\n") {
		out = append(out, bar+strings.TrimRight(l, " "))
	}
	return out
}

// factorLine resume os motivos (os que mais pesam).
func factorLine(d zueira.Decision, max int) string {
	var parts []string
	for _, f := range d.Factors {
		if f.Weight == 0 || len(parts) == max {
			continue
		}
		mark := sOK.Render("+")
		if f.Weight < 0 {
			mark = sBad.Render("−")
		}
		parts = append(parts, mark+" "+sDim.Render(f.Label))
	}
	return strings.Join(parts, sFaint.Render("  ·  "))
}

// ViewCanSkip: "posso faltar?" para os próximos dias com aula.
func ViewCanSkip(s *dataSnap, w, roll int) string {
	ctx := zctx(s)
	groups := zueira.DayGroups(s.Diaries, ctx.Now, 5)
	if len(groups) == 0 {
		return empty("Nenhuma aula nos próximos dias.")
	}
	head := sDim.Render("Pesa faltas, notas, avaliações, tarefas e histórico.")
	if !Zueira {
		head += "\n" + sFaint.Render("modo sério · z liga a zueira")
	}
	out := []string{head, ""}
	for _, g := range groups {
		dd := zueira.DecideDay(g.Targets, ctx)
		title := fmt.Sprintf("%s · %s, %d %s", strings.ToUpper(g.When[:1])+g.When[1:], ptWeekdayShort[g.Date.Weekday()], g.Date.Day(), ptMonthShort[g.Date.Month()])
		l1 := sAccent.Render(title)
		pillS := verdictPill(dd.Verdict)
		l1 += strings.Repeat(" ", max(2, w-lipgloss.Width(l1)-lipgloss.Width(pillS))) + pillS
		out = append(out, l1)
		if Zueira {
			line, meme := zueira.Say(dd.Pivot, ctx.Now, roll, ZSeen)
			out = append(out, quote(line, meme, w)...)
		}
		for _, d := range dd.Decisions {
			t := d.Target
			row := "  " + sCyan.Render(t.Start+"–"+t.End) + "  " + sText.Render(truncate(t.D.Nome(), w-44))
			c := verdictChip(d.Verdict)
			row += strings.Repeat(" ", max(2, w-lipgloss.Width(row)-lipgloss.Width(c))) + c
			out = append(out, row)
			if fl := factorLine(d, 3); fl != "" {
				out = append(out, "     "+truncate(fl, w-6))
			}
		}
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}

// RememberSeen registra o que apareceu na tela para a próxima troca fugir disso.
func RememberSeen(s *dataSnap, roll int) {
	ctx := zctx(s)
	for _, g := range zueira.DayGroups(s.Diaries, ctx.Now, 5) {
		dd := zueira.DecideDay(g.Targets, ctx)
		line, meme := zueira.Say(dd.Pivot, ctx.Now, roll, ZSeen)
		ZSeen.Lines = append([]string{line}, ZSeen.Lines...)
		ZSeen.Memes = append([]string{meme}, ZSeen.Memes...)
	}
	if len(ZSeen.Lines) > 24 {
		ZSeen.Lines = ZSeen.Lines[:24]
	}
	if len(ZSeen.Memes) > 12 {
		ZSeen.Memes = ZSeen.Memes[:12]
	}
}

// nextVerdicts mapeia (disciplina, dia da semana) → decisão da próxima ocorrência da aula.
func nextVerdicts(s *dataSnap) map[string]zueira.Decision {
	ctx := zctx(s)
	out := map[string]zueira.Decision{}
	for _, t := range zueira.Upcoming(s.Diaries, ctx.Now, 80) {
		k := verdictKey(t.D.ID, int(t.Date.Weekday()), t.Start)
		if _, ok := out[k]; !ok {
			out[k] = zueira.Decide(t, ctx)
		}
	}
	return out
}

func verdictKey(id, weekday int, start string) string {
	return fmt.Sprintf("%d/%d/%s", id, weekday, start)
}

// homeCanSkip: bloco curto do Início com o veredito do próximo dia de aula.
func homeCanSkip(s *dataSnap, w int) string {
	ctx := zctx(s)
	groups := zueira.DayGroups(s.Diaries, ctx.Now, 1)
	out := []string{section("Posso faltar?", "aba 9", w)}
	if len(groups) == 0 {
		return strings.Join(append(out, "  "+sDim.Render("Sem aulas nos próximos dias.")), "\n")
	}
	g := groups[0]
	dd := zueira.DecideDay(g.Targets, ctx)
	out = append(out, "  "+sBold.Render(g.When)+"  "+verdictPill(dd.Verdict))
	if Zueira {
		line, meme := zueira.Say(dd.Pivot, ctx.Now, 0, zueira.Seen{})
		for _, l := range quote(line, meme, w-2) {
			out = append(out, "  "+l)
		}
	} else if fl := factorLine(dd.Pivot, 3); fl != "" {
		out = append(out, "  "+truncate(fl, w-4))
	}
	return strings.Join(out, "\n")
}
