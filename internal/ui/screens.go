package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/data"
	"github.com/kellyson71/supaco-cli/internal/zueira"
)

type dataSnap = data.Snapshot

func empty(msg string) string { return "\n  " + sDim.Render(msg) + "\n" }

// ── Faltas: helpers ───────────────────────────────────────────────────────────

func absenceTone(d api.Diary) (Tone, string) {
	left := d.PodeEFaltar()
	switch d.AbsenceLevel() {
	case api.AbsenceOver:
		return ToneBad, "reprovado por falta"
	case api.AbsenceCritical:
		return ToneBad, fmt.Sprintf("só pode faltar %d×", left)
	case api.AbsenceCaution:
		return ToneWarn, fmt.Sprintf("pode faltar %d×", left)
	}
	if d.MaxFaltas() == 0 {
		return ToneNeutral, "sem dados"
	}
	return ToneOK, fmt.Sprintf("pode faltar %d×", left)
}

func riskCounts(diaries []api.Diary) (bad, warn int) {
	for _, d := range diaries {
		switch d.AbsenceLevel() {
		case api.AbsenceOver, api.AbsenceCritical:
			bad++
		case api.AbsenceCaution:
			warn++
		}
	}
	return
}

func outlookText(d api.Diary) (string, Tone) {
	o := d.Outlook()
	if d.HasPartial() && (o.Kind == api.OutlookPassed || o.Kind == api.OutlookFailed) {
		return fmt.Sprintf("projeção: média %s mantendo as notas parciais", gradeStr(math.Round(o.Average))), ToneInfo
	}
	switch o.Kind {
	case api.OutlookPassed:
		return fmt.Sprintf("aprovado · média %s", gradeStr(o.Average)), ToneOK
	case api.OutlookFailed:
		return fmt.Sprintf("reprovado · média %s", gradeStr(o.Average)), ToneBad
	case api.OutlookSecured:
		return "média 60 garantida ✓", ToneOK
	case api.OutlookNeeds:
		where := "em cada etapa restante"
		if o.StagesLeft == 1 {
			where = "na etapa restante"
		}
		t := ToneInfo
		if o.Needed > 90 {
			t = ToneBad
		} else if o.Needed > 70 {
			t = ToneWarn
		}
		return fmt.Sprintf("precisa de %s %s", gradeStr(o.Needed), where), t
	case api.OutlookFinal:
		if o.HasNeeded {
			return fmt.Sprintf("vai para a final · precisa de %s", gradeStr(o.Needed)), ToneWarn
		}
		return "vai para a final", ToneWarn
	}
	return "sem notas lançadas", ToneNeutral
}

// ── Início ────────────────────────────────────────────────────────────────────

func ViewHome(s *dataSnap, w int) string {
	now := time.Now()
	var head []string
	sub := todayStr()
	if s.Semestre != "" {
		sub += "  ·  semestre " + s.Semestre
	}
	head = append(head, sBold.Render("Olá!")+"  "+sDim.Render(sub))
	if s.Academic != nil {
		head = append(head, sDim.Render(s.Academic.CursoNome()))
	}

	stats := homeStats(s, w)

	wide := w >= 100
	lw, rw := w, w
	if wide {
		lw = (w - 3) * 11 / 20
		rw = w - 3 - lw
	}
	left := homeToday(s, lw, now) + "\n\n" + homeAlerts(s, lw)
	if n := pendingAdjustments(s); n > 0 {
		head = append(head, sWarn.Render(fmt.Sprintf("↻ %s de horário para confirmar", plural(n, "ajuste", "ajustes")))+sDim.Render("  (aba Semana)"))
	}
	right := homeUpcoming(s, rw) + "\n\n" + homeCanSkip(s, rw)

	body := left + "\n\n" + right
	if wide {
		body = columns(left, right, lw, rw)
	}
	return strings.Join(head, "\n") + "\n\n" + stats + "\n\n" + body
}

func stat(label, value string, t Tone) string {
	return sDim.Render(label) + "\n" + fg(toneColor2(t)).Bold(true).Render(value)
}

func toneColor2(t Tone) lipgloss.Color {
	if t == ToneNeutral {
		return cText
	}
	return toneColor(t)
}

func homeStats(s *dataSnap, w int) string {
	var tiles []string
	if s.Academic != nil {
		ira := s.Academic.IRAFloat()
		tiles = append(tiles, stat("IRA", fmt.Sprintf("%.2f", ira), gradeTone(ira)))
	}
	if avg, ok := api.OverallAverage(s.Diaries); ok {
		tiles = append(tiles, stat("Média do semestre", gradeStr(math.Round(avg*10)/10), gradeTone(avg)))
	}
	if s.Completion != nil {
		tiles = append(tiles, stat("Curso concluído", fmt.Sprintf("%.0f%%", s.Completion.Percentual()), ToneInfo))
	}
	acts := activities(s)
	pending := 0
	for _, a := range acts {
		if a.due.Before(time.Now().AddDate(0, 0, 7)) {
			pending++
		}
	}
	tiles = append(tiles, stat("Próx. 7 dias", plural(pending, "atividade", "atividades"), ToneNeutral))
	if s.Messages != nil && s.Messages.Count > 0 {
		tiles = append(tiles, stat("Mensagens", plural(s.Messages.Count, "nova", "novas"), ToneWarn))
	}
	cell := (w - 2*(len(tiles)-1)) / len(tiles)
	for i := range tiles {
		tiles[i] = lipgloss.NewStyle().Width(cell).Render(tiles[i])
	}
	parts := make([]string, 0, len(tiles)*2)
	for i, t := range tiles {
		if i > 0 {
			parts = append(parts, "  ")
		}
		parts = append(parts, t)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, parts...)
}

func homeToday(s *dataSnap, w int, now time.Time) string {
	list := classesOn(s.Diaries, int(now.Weekday()))
	out := []string{section("Hoje", fmt.Sprintf("%d aulas", len(list)), w)}
	if len(list) == 0 {
		return strings.Join(append(out, "  "+sOK.Render("Sem aulas hoje ✓")), "\n")
	}
	for _, c := range list {
		st, pct := c.state(now)
		name := truncate(c.d.Nome(), w-22)
		clock := c.start + "–" + c.end
		switch st {
		case classDone:
			out = append(out, "  "+sFaint.Render("✓ "+clock+"  "+name))
		case classLive:
			out = append(out, "  "+sCyan.Render("▶ ")+sCyan.Render(clock)+"  "+sBold.Render(name))
			out = append(out, "    "+bar(pct, 14, cAccent2)+"  "+sDim.Render(fmt.Sprintf("%.0f%%", pct)+salaSuffix(c.d)))
		default:
			out = append(out, "  "+sDim.Render("· ")+sCyan.Render(clock)+"  "+sText.Render(name))
		}
	}
	return strings.Join(out, "\n")
}

func salaSuffix(d api.Diary) string {
	if r := d.SalaShort(); r != "" {
		return "  ·  " + r
	}
	return ""
}

func homeAlerts(s *dataSnap, w int) string {
	var rows []string
	for _, d := range s.Diaries {
		if t, txt := absenceTone(d); t == ToneBad || t == ToneWarn {
			rows = append(rows, "  "+chip("● faltas", t)+" "+sText.Render(truncate(d.Nome(), w-34))+"  "+sDim.Render(txt))
		}
	}
	for _, d := range s.Diaries {
		o := d.Outlook()
		if o.Kind == api.OutlookFinal || (o.Kind == api.OutlookNeeds && o.Needed > 70) || o.Kind == api.OutlookFailed {
			txt, t := outlookText(d)
			rows = append(rows, "  "+chip("● notas ", t)+" "+sText.Render(truncate(d.Nome(), w-40))+"  "+sDim.Render(txt))
		}
	}
	out := []string{section("Atenção", "", w)}
	if len(rows) == 0 {
		return strings.Join(append(out, "  "+sOK.Render("Tudo certo por aqui ✓")), "\n")
	}
	if len(rows) > 6 {
		rows = append(rows[:6], "  "+sDim.Render(fmt.Sprintf("+%d alertas…", len(rows)-6)))
	}
	return strings.Join(append(out, rows...), "\n")
}

func homeUpcoming(s *dataSnap, w int) string {
	acts := activities(s)
	out := []string{section("Próximas atividades", "", w)}
	if !s.TasksLinked && len(acts) == 0 {
		out = append(out, "  "+sDim.Render("Nada marcado no SUAP."))
	}
	n := 0
	for _, a := range acts {
		if n == 6 {
			break
		}
		out = append(out, activityRow(a, w, false, -1)...)
		n++
	}
	if !s.TasksLinked {
		out = append(out, "", "  "+sDim.Render("Conecte o Google Classroom: ")+sCyan.Render("supaco google login"))
	} else if s.TasksErr != nil {
		out = append(out, "", "  "+sWarn.Render("Classroom: "+s.TasksErr.Error()))
	}
	return strings.Join(out, "\n")
}

func wrapWords(text string, maxWidth int) []string {
	if maxWidth <= 5 {
		return []string{truncate(text, maxWidth)}
	}
	if lipgloss.Width(text) <= maxWidth {
		return []string{text}
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{text}
	}
	var lines []string
	var cur strings.Builder
	curLen := 0
	for _, w := range words {
		wLen := lipgloss.Width(w)
		if wLen > maxWidth {
			w = truncate(w, maxWidth)
			wLen = lipgloss.Width(w)
		}
		if curLen == 0 {
			cur.WriteString(w)
			curLen = wLen
		} else if curLen+1+wLen <= maxWidth {
			cur.WriteString(" ")
			cur.WriteString(w)
			curLen += 1 + wLen
		} else {
			lines = append(lines, cur.String())
			cur.Reset()
			cur.WriteString(w)
			curLen = wLen
		}
	}
	if cur.Len() > 0 {
		lines = append(lines, cur.String())
	}
	return lines
}

func activityRow(a activity, w int, selected bool, idx int) []string {
	label, t := dueLabel(a.due)
	icon := sCyan.Render("◆")
	if a.kind == kindExam {
		icon = sAccent.Render("✎")
	}
	numPrefix := ""
	if idx >= 0 {
		numPrefix = sDim.Render(fmt.Sprintf("[%d] ", idx+1))
	}
	cursor := "  "
	titleStyle := sText
	if selected {
		cursor = sAccent.Render("▌ ")
		titleStyle = sBold
	}
	var autoBadge string
	if a.task != nil {
		if rec := ai.GetAutoRecord(a.task.ID); rec != nil {
			switch rec.Status {
			case ai.StatusCompleted:
				switch {
				case a.group != groupReady:
					autoBadge = " " + pill("✓ resolvida, sem entrega/", ToneNeutral) // nada separado para entregar
				case a.recAt.IsZero():
					autoBadge = " " + pill("✓ PRONTA", ToneOK)
				case !time.Now().Before(a.recAt):
					autoBadge = " " + pill("➤ ENTREGAR", ToneWarn)
				default:
					// resolvida, mas espera a data recomendada: não entregar logo depois de fazer
					autoBadge = " " + pill("✓ entregar "+shortDay(a.recAt), ToneOK)
				}
			case ai.StatusRunning:
				autoBadge = " " + pill("⚙ RODANDO", ToneInfo)
			case ai.StatusFallbackGemini:
				autoBadge = " " + pill("⚡ GEMINI", ToneWarn)
			case ai.StatusFailed:
				autoBadge = " " + pill("✗ FALHOU", ToneBad)
			}
		}
	}
	switch {
	case a.queued && autoBadge == "":
		autoBadge = " " + pill("⏳ NA FILA", ToneNeutral)
	case !a.startAt.IsZero() && autoBadge == "":
		autoBadge = " " + pill("▶ começa "+shortDay(a.startAt), ToneNeutral) // enter começa agora
	}
	due := chip(label, t) + autoBadge

	// Metadados da segunda linha (Disciplina, Professor, Anexos)
	var metaParts []string
	if a.kind == kindExam {
		metaParts = append(metaParts, "Avaliação")
	}
	if a.course != "" {
		metaParts = append(metaParts, a.course)
	}
	if a.professor != "" {
		metaParts = append(metaParts, "Prof. "+a.professor)
	}
	if len(a.materials) > 0 {
		metaParts = append(metaParts, fmt.Sprintf("📎 %s", plural(len(a.materials), "anexo", "anexos")))
	}

	// Montagem do título sem truncamento (com quebra de linha suave se necessário)
	prefix := cursor + icon + " " + numPrefix
	prefixW := lipgloss.Width(prefix)
	dueW := lipgloss.Width(due)
	availW := w - prefixW - dueW - 1
	if availW < 10 {
		availW = max(5, w-prefixW)
	}

	titleLines := wrapWords(a.title, availW)
	var out []string
	for i, tl := range titleLines {
		if i == 0 && prefixW+lipgloss.Width(tl)+dueW+1 <= w {
			gap := w - prefixW - lipgloss.Width(tl) - dueW
			if gap < 1 {
				gap = 1
			}
			out = append(out, prefix+titleStyle.Render(tl)+strings.Repeat(" ", gap)+due)
		} else if i == 0 {
			out = append(out, prefix+titleStyle.Render(tl))
		} else {
			indent := cursor + "    "
			if idx >= 0 {
				indent += strings.Repeat(" ", lipgloss.Width(numPrefix))
			}
			if lipgloss.Width(indent)+lipgloss.Width(tl) > w {
				tl = truncate(tl, max(5, w-lipgloss.Width(indent)))
			}
			out = append(out, indent+titleStyle.Render(tl))
		}
	}

	// Linha de metadados quebrada se necessário para caber em w
	metaText := strings.Join(metaParts, "  ·  ")
	metaMax := w - 4
	if metaMax < 10 {
		metaMax = 10
	}
	metaLines := wrapWords(metaText, metaMax)
	for _, ml := range metaLines {
		if lipgloss.Width("    "+ml) > w {
			ml = truncate(ml, max(5, w-4))
		}
		out = append(out, "    "+sDim.Render(ml))
	}

	return out
}

// ── Hoje ──────────────────────────────────────────────────────────────────────

func ViewToday(s *dataSnap, w int) string {
	now := time.Now()
	list := classesOn(s.Diaries, int(now.Weekday()))
	head := sBold.Render(ptWeekdayNames[now.Weekday()]) + "  " + sDim.Render(fmt.Sprintf("%d de %s", now.Day(), ptMonthNames[now.Month()]))
	if len(list) == 0 {
		return head + "\n\n  " + sOK.Render("Nenhuma aula hoje. Aproveite o dia!") + "\n"
	}
	var out []string
	verdicts := nextVerdicts(s)
	var upcoming []zueira.Target
	for _, c := range list {
		if st, _ := c.state(now); st == classLater {
			upcoming = append(upcoming, zueira.Target{D: c.d, Start: c.start, End: c.end, Lessons: lessonsOf(c), Date: dayStart(now), When: "hoje"})
		}
	}
	banner := ""
	if dd := zueira.DecideDay(upcoming, zctx(s)); dd != nil {
		bl := []string{sDim.Render("Posso faltar o resto do dia?  ") + verdictPill(dd.Verdict)}
		if Zueira {
			line, meme := zueira.Say(dd.Pivot, now, 0, zueira.Seen{})
			bl = append(bl, quote(line, meme, w)...)
		} else if fl := factorLine(dd.Pivot, 3); fl != "" {
			bl = append(bl, truncate(fl, w))
		}
		banner = strings.Join(bl, "\n") + "\n\n"
	}
	for _, c := range list {
		st, pct := c.state(now)
		d := c.d
		t, txt := absenceTone(d)
		barColor := toneColor(t)
		var tag string
		leftC := cLine
		switch st {
		case classLive:
			tag, leftC = pill("EM ANDAMENTO", ToneInfo), cAccent2
		case classDone:
			tag = sFaint.Render("encerrada")
		default:
			tag = sDim.Render("mais tarde")
		}
		nameStyle := sBold
		if st == classDone {
			nameStyle = sDim
		}
		bw := lipgloss.NewStyle().Foreground(leftC).Render("▌")
		clock := sCyan.Render(fmt.Sprintf("%s – %s", c.start, c.end))
		title := nameStyle.Render(truncate(d.Nome(), w-34))
		l1 := bw + " " + clock + "  " + title
		l1 += strings.Repeat(" ", max(2, w-lipgloss.Width(l1)-lipgloss.Width(tag))) + tag
		meta := strings.TrimSpace(strings.Trim(d.ProfNames()+salaSuffix(d), " ·"))
		l2 := bw + "               " + sDim.Render(truncate(meta, w-18))
		lines := []string{l1, l2}
		barW := max(8, min(28, w-16-2-8-2-22))
		if st == classLive {
			lines = append(lines, bw+"               "+bar(pct, barW, cAccent2)+"  "+sDim.Render(fmt.Sprintf("%.0f%% da aula", pct)))
		}
		if dec, ok := verdicts[verdictKey(d.ID, int(now.Weekday()), c.start)]; ok && st == classLater {
			lines = append(lines, bw+"               "+verdictChip(dec.Verdict)+"  "+truncate(factorLine(dec, 2), w-34))
		}
		if d.MaxFaltas() > 0 {
			lines = append(lines, bw+"               "+bar(d.AbsenceUsagePct(), barW, barColor)+"  "+
				sDim.Render(fmt.Sprintf("%d/%d", d.NumeroFaltas(), d.MaxFaltas()))+"  "+chip(txt, t))
		}
		out = append(out, strings.Join(lines, "\n"))
	}
	return head + "\n\n" + banner + strings.Join(out, "\n\n")
}

func lessonsOf(c classEntry) int {
	n := 0
	for _, h := range c.d.Horarios {
		if ptWeekdays[h.Dia] == int(time.Now().Weekday()) {
			n++
		}
	}
	if n < 1 {
		n = 1
	}
	return n
}

// ── Semana ────────────────────────────────────────────────────────────────────

// ViewWeek: grade da semana; `sel` é a troca de horário selecionada (−1 = nenhuma).
func ViewWeek(s *dataSnap, w int) string { return ViewWeekSel(s, w, -1, false) }

func ViewWeekSel(s *dataSnap, w, sel int, numbered bool) string {
	notice := ViewAdjustments(s, w, sel, numbered)
	if notice != "" {
		notice += "\n\n"
	}
	verdicts := nextVerdicts(s)
	today := int(time.Now().Weekday())
	days := []int{1, 2, 3, 4, 5}
	if len(classesOn(s.Diaries, 6)) > 0 {
		days = append(days, 6)
	}
	if w >= 90 {
		gap := 1
		cw := (w - gap*(len(days)-1)) / len(days)
		var cols []string
		for i, day := range days {
			if i > 0 {
				cols = append(cols, strings.Repeat(" ", gap))
			}
			cols = append(cols, weekColumn(s, verdicts, day, cw, day == today))
		}
		return notice + lipgloss.JoinHorizontal(lipgloss.Top, cols...)
	}
	var out []string
	for _, day := range days {
		out = append(out, weekList(s, verdicts, day, w, day == today))
	}
	return notice + strings.Join(out, "\n\n")
}

func movedMark(d api.Diary) string {
	if len(d.Moved) > 0 {
		return " ↔"
	}
	return ""
}

func dayTitle(day int, today bool) string {
	name := strings.ToUpper(ptWeekdayShort[day])
	if today {
		return pill(name+" · HOJE", ToneInfo)
	}
	return sAccent.Render(name)
}

func weekColumn(s *dataSnap, verdicts map[string]zueira.Decision, day, cw int, today bool) string {
	title := dayTitle(day, today)
	rule := fg(cLine).Render(strings.Repeat("─", cw))
	lines := []string{title, rule}
	list := classesOn(s.Diaries, day)
	if len(list) == 0 {
		lines = append(lines, sFaint.Render("sem aulas"))
	}
	now := time.Now()
	for _, c := range list {
		clock := sCyan.Render(c.start + "–" + c.end)
		nameStyle := sText
		if today {
			if st, _ := c.state(now); st == classDone {
				nameStyle, clock = sFaint, sFaint.Render(c.start+"–"+c.end)
			} else if st == classLive {
				nameStyle = sBold
			}
		}
		name := lipgloss.NewStyle().Width(cw).Render(nameStyle.Render(c.d.Nome() + movedMark(c.d)))
		meta := sDim.Render(truncate(c.d.SalaShort(), cw))
		lines = append(lines, clock, name, meta)
		if dec, ok := verdicts[verdictKey(c.d.ID, day, c.start)]; ok && !(today && classPassed(c, now)) {
			lines = append(lines, truncate(verdictChip(dec.Verdict), cw))
		}
		lines = append(lines, "")
	}
	return lipgloss.NewStyle().Width(cw).Render(strings.Join(lines, "\n"))
}

func weekList(s *dataSnap, verdicts map[string]zueira.Decision, day, w int, today bool) string {
	lines := []string{dayTitle(day, today)}
	list := classesOn(s.Diaries, day)
	if len(list) == 0 {
		lines = append(lines, "  "+sFaint.Render("sem aulas"))
	}
	for _, c := range list {
		suffix := salaSuffix(c.d)
		mark := ""
		if dec, ok := verdicts[verdictKey(c.d.ID, day, c.start)]; ok && !(today && classPassed(c, time.Now())) {
			mark = "  " + verdictChip(dec.Verdict)
		}
		lines = append(lines, "  "+sCyan.Render(c.start+"–"+c.end)+"  "+sText.Render(truncate(c.d.Nome()+movedMark(c.d), w-17-lipgloss.Width(suffix)-lipgloss.Width(mark)))+sDim.Render(suffix)+mark)
	}
	return strings.Join(lines, "\n")
}

// ── Faltas ────────────────────────────────────────────────────────────────────

func ViewAbsences(s *dataSnap, w int) string {
	if len(s.Diaries) == 0 {
		return empty("Nenhuma disciplina encontrada.")
	}
	diaries := append([]api.Diary(nil), s.Diaries...)
	// as mais arriscadas primeiro
	for i := 1; i < len(diaries); i++ {
		for j := i; j > 0 && riskKey(diaries[j]) < riskKey(diaries[j-1]); j-- {
			diaries[j], diaries[j-1] = diaries[j-1], diaries[j]
		}
	}
	bad, warn := riskCounts(s.Diaries)
	summary := sDim.Render("Limite de 25% da carga horária por disciplina")
	if bad+warn > 0 {
		summary += "   " + chip(fmt.Sprintf("%d em risco", bad+warn), ToneWarn)
	} else {
		summary += "   " + chip("tudo em dia ✓", ToneOK)
	}
	out := []string{summary}
	if f := s.Frequency; f != nil && f.TotalAulas.OK {
		abs := f.TotalFaltas.V - f.TotalAbonos.V
		line := fmt.Sprintf("Frequência geral no SUAP: %.1f%% · %d faltas em %d aulas", f.Percentual.V, int(abs), int(f.TotalAulas.V))
		if f.TotalAbonos.V > 0 {
			line += fmt.Sprintf(" (%d abonadas)", int(f.TotalAbonos.V))
		}
		out = append(out, sDim.Render(line))
	}
	progress, hasProgress := semesterProgress(s)
	if hasProgress {
		out = append(out, sDim.Render(fmt.Sprintf("Semestre em %d%%", int(progress*100+0.5))))
	}
	out = append(out, "")
	for _, d := range diaries {
		t, txt := absenceTone(d)
		nameW := w - 26
		l1 := sBold.Render(truncate(d.Nome(), nameW))
		right := chip(txt, t)
		l1 += strings.Repeat(" ", max(2, w-lipgloss.Width(l1)-lipgloss.Width(right))) + right
		bw := w - 28
		l2 := bar(d.AbsenceUsagePct(), bw, toneColor(t)) + "  " +
			sDim.Render(fmt.Sprintf("%d/%d", d.NumeroFaltas(), d.MaxFaltas()))
		l3 := sFaint.Render(fmt.Sprintf("%dh dadas de %dh · frequência %.0f%%", d.CargaHorariaCumprida(), d.CargaHoraria(), d.Frequencia()))
		out = append(out, l1, l2, l3)
		if note := absencePace(d, progress, hasProgress); note != "" {
			out = append(out, note)
		}
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}

func riskKey(d api.Diary) int {
	if d.MaxFaltas() == 0 {
		return 1 << 20
	}
	return d.PodeEFaltar()
}

// ── Notas ─────────────────────────────────────────────────────────────────────

func ViewGrades(s *dataSnap, w int) string {
	if len(s.Diaries) == 0 {
		return empty("Nenhuma nota disponível.")
	}
	head := sDim.Render("Notas de 0 a 100 · média 60 aprova") + "\n" + sFaint.Render("~ = nota parcial (etapa em andamento)")
	if avg, ok := api.OverallAverage(s.Diaries); ok {
		head += "\n" + sDim.Render("Média geral do semestre: ") + fg(toneColor2(gradeTone(avg))).Bold(true).Render(gradeStr(math.Round(avg*10)/10))
	}
	out := []string{head, ""}
	for _, d := range s.Diaries {
		out = append(out, gradeCard(d, w))
	}
	return strings.Join(out, "\n")
}

func gradeCard(d api.Diary, w int) string {
	txt, t := outlookText(d)
	status := ""
	if d.Boletim != nil && d.Boletim.Situacao != "" {
		switch {
		case strings.Contains(strings.ToLower(d.Boletim.Situacao), "aprovad"):
			status = pill("Aprovado", ToneOK)
		case strings.Contains(strings.ToLower(d.Boletim.Situacao), "reprovad"):
			status = pill("Reprovado", ToneBad)
		}
	}
	iw := w - 6
	name := sBold.Render(truncate(d.Nome(), iw-14))
	l1 := name + strings.Repeat(" ", max(2, iw-lipgloss.Width(name)-lipgloss.Width(status))) + status

	var chips []string
	grades, partial := d.Grades()
	for i, g := range grades {
		label := sFaint.Render(fmt.Sprintf("N%d ", i+1))
		if g == nil {
			chips = append(chips, label+sFaint.Render("—"))
			continue
		}
		v := gradeStr(*g)
		if partial[i] {
			v = "~" + v
		}
		chips = append(chips, label+fg(toneColor2(gradeTone(*g))).Bold(true).Render(v))
	}
	if d.Boletim != nil && d.Boletim.NotaAvaliacaoFinal.Nota.OK {
		g := d.Boletim.NotaAvaliacaoFinal.Nota.V
		chips = append(chips, sFaint.Render("Final ")+fg(toneColor2(gradeTone(g))).Bold(true).Render(gradeStr(g)))
	}
	gradesLine := strings.Join(chips, sFaint.Render("  ·  "))
	if avg, ok := d.CurrentAverage(); ok {
		right := sDim.Render("média ") + fg(toneColor2(gradeTone(avg))).Bold(true).Render(gradeStr(math.Round(avg*10)/10))
		gradesLine += strings.Repeat(" ", max(2, iw-lipgloss.Width(gradesLine)-lipgloss.Width(right))) + right
	}
	lines := []string{l1, gradesLine, chip("▸ ", t) + fg(toneColor2(t)).Render(txt)}
	if sp := d.StageProgress(); sp != nil && d.Boletim != nil && !d.Boletim.MediaFinalDisciplina.OK {
		line := fmt.Sprintf("etapa %d: %d/%d avaliações", sp.Etapa, sp.Done, sp.Total)
		if sp.HasAvg {
			line += fmt.Sprintf(" · média %s", gradeStr(math.Round(sp.Avg)))
		}
		if sp.HasNeeded {
			line += fmt.Sprintf(" · precisa de %s em cada restante", gradeStr(sp.Needed))
			if sp.Next != "" {
				line += " (próx.: " + sp.Next + ")"
			}
		}
		lines = append(lines, sFaint.Render(truncate(line, iw)))
	}
	if len(d.Parciais) > 0 && (d.Boletim == nil || !d.Boletim.MediaFinalDisciplina.OK) {
		if pl := partialsLine(d, iw); pl != "" {
			lines = append(lines, pl)
		}
	}
	return card(strings.Join(lines, "\n"), w, t2border(t))
}

func t2border(t Tone) Tone {
	if t == ToneNeutral {
		return ToneNeutral
	}
	return t
}

// ── Atividades ────────────────────────────────────────────────────────────────

// ViewActivities devolve o texto e a linha onde está o item selecionado (para rolar até ele).
// A lista vem separada por estado (pronta, falta fazer, provas, atrasadas), cada grupo por prazo;
// as atrasadas há mais de uma semana ficam num grupo recolhido no fim.
func ViewActivities(s *dataSnap, w, cursor int) (string, int) {
	all := allActivities(s)
	acts := activities(s)
	var out []string
	if !s.TasksLinked {
		out = append(out, card(
			sBold.Render("Google Classroom não conectado")+"\n"+
				sDim.Render("Veja as tarefas do GSA aqui também. Rode no terminal:")+"\n"+
				sCyan.Render("supaco google login"), w, ToneInfo), "")
	} else if s.TasksErr != nil {
		out = append(out, card(sWarn.Render("Classroom: "+s.TasksErr.Error()), w, ToneWarn), "")
	}
	archived := 0
	for _, a := range all {
		if a.group == groupArchived {
			archived++
		}
	}
	if len(acts) == 0 && archived == 0 {
		return strings.Join(append(out, empty("Nenhuma atividade pendente. 🎉")), "\n"), 0
	}
	if len(acts) > 0 {
		out = append(out, activitiesSummary(all, w), "")
	}

	// cabeçalho de cada bloco: o estado, ou a disciplina no modo "d"
	key := func(a activity) string {
		if ActivitiesByCourse {
			return a.course
		}
		return groupTitles[a.group]
	}
	count := map[string]int{}
	lateIn := map[string]int{}
	for _, a := range acts {
		count[key(a)]++
		if a.late {
			lateIn[key(a)]++
		}
	}
	last := "\x00"
	for i, a := range acts {
		if k := key(a); k != last {
			last = k
			detail := fmt.Sprint(count[k])
			switch {
			case ActivitiesByCourse && lateIn[k] > 0:
				detail += " · " + plural(lateIn[k], "atrasada", "atrasadas")
			case !ActivitiesByCourse && a.group == groupArchived:
				detail += " · atrasadas há mais de 7 dias · i mantém na lista · A recolhe"
			}
			title := k
			if title == "" {
				title = "Sem disciplina"
			}
			out = append(out, section(title, detail, w))
		}
		out = append(out, strings.Join(activityRow(a, w, i == cursor, i), "\n"), "")
	}
	if archived > 0 && !ShowArchived {
		out = append(out, "  "+sFaint.Render(truncate(fmt.Sprintf("▸ %s (atrasadas há mais de 7 dias) · A mostra",
			plural(archived, "arquivada", "arquivadas")), w-2)), "")
	}
	out = append(out, activitiesFooter(w)...)
	text := strings.Join(out, "\n")
	// linha real do cursor: procura o marcador
	curLine := 0
	for i, l := range strings.Split(text, "\n") {
		if strings.Contains(l, "▌") {
			curLine = i
			break
		}
	}
	return text, curLine
}

// activitiesSummary: uma linha com o que importa antes da lista (prontas, para hoje, atrasadas).
func activitiesSummary(all []activity, w int) string {
	var ready, todo, soon, late int
	limit := time.Now().Add(24 * time.Hour)
	for _, a := range all {
		switch a.group {
		case groupReady:
			ready++
		case groupTodo:
			todo++
		case groupLate:
			late++
		}
		if a.kind == kindTask && a.group != groupArchived && !a.due.IsZero() && a.due.After(time.Now()) && a.due.Before(limit) {
			soon++
		}
	}
	parts := []string{}
	if ready > 0 {
		parts = append(parts, chip("✓ "+plural(ready, "pronta", "prontas"), ToneOK))
	}
	parts = append(parts, chip(fmt.Sprintf("○ %d a fazer", todo), ToneInfo))
	if soon > 0 {
		parts = append(parts, chip(fmt.Sprintf("⏰ %d em 24 h", soon), ToneWarn))
	}
	if late > 0 {
		parts = append(parts, chip("! "+plural(late, "atrasada", "atrasadas"), ToneBad))
	}
	line := "  " + strings.Join(parts, " ")
	if lipgloss.Width(line) > w {
		line = truncate(line, w)
	}
	return line
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// ── Perfil ────────────────────────────────────────────────────────────────────

func ViewProfile(s *dataSnap, w int) string {
	a := s.Academic
	if a == nil {
		return empty("Sem dados do perfil.")
	}
	ira := a.IRAFloat()
	row := func(k, v string) string { return sDim.Render(padRight(k, 12)) + v }
	lines := []string{
		sAccent.Render("Aluno"),
		row("Matrícula", sCyan.Bold(true).Render(s.Matricula)),
		row("E-mail", sText.Render(a.EmailAcademico)),
		"",
		sAccent.Render("Curso"),
		row("Curso", sBold.Render(a.CursoNome())),
		row("Situação", chip(a.Situacao, ToneOK)),
		row("Ingresso", sText.Render(a.Ingresso)),
		row("Período", sText.Render(fmt.Sprintf("%d", a.PeriodoReferencia))),
		row("IRA", fg(toneColor2(gradeTone(ira))).Bold(true).Render(fmt.Sprintf("%.2f", ira))),
	}
	if s.Completion != nil {
		c := s.Completion
		pct := c.Percentual()
		lines = append(lines, "", sAccent.Render("Conclusão do curso"),
			bar(pct, min(w-20, 50), cAccent)+"  "+sBold.Render(fmt.Sprintf("%.1f%%", pct)),
			sDim.Render(fmt.Sprintf("Obrigatórias: %dh de %dh · pendente %dh", c.Obrigatorios.CHCumprida, c.Obrigatorios.CHEsperada, c.Obrigatorios.CHPendente)),
		)
		if c.Optativos.CHEsperada > 0 {
			lines = append(lines, sDim.Render(fmt.Sprintf("Optativas: %dh de %dh · pendente %dh", c.Optativos.CHCumprida, c.Optativos.CHEsperada, c.Optativos.CHPendente)))
		}
	}
	return card(strings.Join(lines, "\n"), min(w, 80), ToneNeutral)
}

// ── Mensagens ─────────────────────────────────────────────────────────────────

func ViewMessages(s *dataSnap, w int) string {
	m := s.Messages
	if m == nil || len(m.Results) == 0 {
		return empty("Nenhuma mensagem não lida. ✓")
	}
	out := []string{sDim.Render(fmt.Sprintf("%d não lida(s)", m.Count)), ""}
	for _, msg := range m.Results {
		out = append(out,
			sWarn.Render("● ")+sBold.Render(truncate(msg.Assunto, w-4)),
			"  "+sCyan.Render(truncate(msg.Remetente, w/2))+sFaint.Render("  ·  "+msg.Data),
			"")
	}
	return strings.Join(out, "\n")
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// semesterProgress: quanto do semestre já passou, pelo calendário acadêmico.
func semesterProgress(s *dataSnap) (float64, bool) {
	if s.Calendar == nil {
		return 0, false
	}
	st, ok1 := s.Calendar.Start()
	en, ok2 := s.Calendar.End()
	if !ok1 || !ok2 || !en.After(st) {
		return 0, false
	}
	p := float64(time.Since(st)) / float64(en.Sub(st))
	return math.Max(0, math.Min(1, p)), true
}

// absencePace compara o ritmo de faltas com o do semestre (mesma regra do "gastando rápido").
func absencePace(d api.Diary, progress float64, ok bool) string {
	limit := d.MaxFaltas()
	if limit == 0 {
		return ""
	}
	remaining := d.CargaHoraria() - d.CargaHorariaCumprida()
	used := float64(d.NumeroFaltas()) / float64(limit)
	switch {
	case d.PodeEFaltar() >= remaining && remaining > 0 && d.PodeEFaltar() > 0:
		return "  " + sOK.Render("↳ ") + sDim.Render(fmt.Sprintf("%d faltas para %d aulas restantes: já passa por frequência", d.PodeEFaltar(), remaining))
	case ok && used-progress > 0.2 && d.NumeroFaltas() > 0:
		return "  " + sWarn.Render("↳ ") + sDim.Render(fmt.Sprintf("gastando rápido: %d%% das faltas em %d%% do semestre", int(used*100+0.5), int(progress*100+0.5)))
	}
	return ""
}

// partialsLine lista as avaliações de cada etapa em aberto: "E2  A1 70 · A2 —".
func partialsLine(d api.Diary, w int) string {
	byStage := map[int][]string{}
	var order []int
	for _, p := range d.Parciais {
		if _, ok := byStage[p.Etapa]; !ok {
			order = append(order, p.Etapa)
		}
		v := sFaint.Render("—")
		if p.Nota != nil {
			v = fg(toneColor2(gradeTone(*p.Nota))).Render(gradeStr(*p.Nota))
		}
		byStage[p.Etapa] = append(byStage[p.Etapa], sDim.Render(p.Sigla+" ")+v)
	}
	var parts []string
	for _, e := range order {
		// só as etapas que ainda têm algo em aberto
		open := false
		for _, p := range d.Parciais {
			if p.Etapa == e && p.Nota == nil {
				open = true
			}
		}
		if open {
			parts = append(parts, sFaint.Render(fmt.Sprintf("E%d  ", e))+strings.Join(byStage[e], sFaint.Render(" · ")))
		}
	}
	return truncate(strings.Join(parts, sFaint.Render("   |   ")), w)
}

// classPassed: a aula de hoje já começou (o veredito valeria para a semana que vem, não para hoje).
func classPassed(c classEntry, now time.Time) bool {
	st, _ := c.state(now)
	return st != classLater
}

func shortDay(t time.Time) string {
	if sameDay(t, time.Now()) {
		return "hoje"
	}
	if sameDay(t, time.Now().AddDate(0, 0, 1)) {
		return "amanhã"
	}
	return ptWeekdayShort[t.Weekday()] + " " + t.Format("02/01")
}

// activitiesFooter: devolvidas recentemente (com nota) e quantas estão ignoradas.
func activitiesFooter(w int) []string {
	var out []string
	if back := returnedRecently(); len(back) > 0 {
		out = append(out, section("Devolvidas", "últimas 2 semanas", w))
		for _, it := range back {
			grade := sDim.Render("devolvida sem nota")
			if it.Grade != nil {
				g := gradeStr(*it.Grade)
				tone := ToneOK
				if it.MaxPoints > 0 {
					g += "/" + gradeStr(it.MaxPoints)
					if *it.Grade/it.MaxPoints < 0.6 {
						tone = ToneWarn
					}
				}
				grade = chip("★ "+g, tone)
			}
			line := "  " + sText.Render(truncate(it.Title, w-30)) + "  " + grade
			out = append(out, line, "    "+sFaint.Render(truncate(it.Course+" · "+ago(it.Handled), w-6)))
		}
		out = append(out, "")
	}
	if n := ignoredCount(); n > 0 {
		out = append(out, sFaint.Render(truncate(fmt.Sprintf("%s fora da lista · supaco vigiar restaurar <id>", plural(n, "atividade ignorada", "atividades ignoradas")), w)))
	}
	return out
}
