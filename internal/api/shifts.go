package api

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Trocas de horário que o SUAP não registra: o horário do diário é fixo, mas a aula pode passar
// para outro dia. A prova está nas aulas lançadas: um dia previsto que nunca tem aula e outro,
// fora do horário, que sempre tem. (Mesma regra do supaco-react, lib/shifts.ts.)

const (
	minMissing = 3 // dias previstos que passaram sem nenhuma aula lançada
	minExtra   = 3 // aulas lançadas em dia fora do horário
)

var weekdayNames = [7]string{"Domingo", "Segunda", "Terça", "Quarta", "Quinta", "Sexta", "Sábado"}

// WeekdayOf converte "Terça" / "Terça-feira" em 0..6 (domingo = 0); -1 se desconhecido.
func WeekdayOf(dia string) int {
	dia = strings.TrimSuffix(strings.TrimSpace(dia), "-feira")
	for i, n := range weekdayNames {
		if n == dia {
			return i
		}
	}
	return -1
}

// Shift: as aulas de `From` (dia previsto no SUAP) na verdade acontecem em `To`.
type Shift struct {
	DiaryID int `json:"diary_id"`
	From    int `json:"from"`
	To      int `json:"to"`
	Missed  int `json:"missed"` // vezes que o dia previsto passou sem aula
	Held    int `json:"held"`   // aulas já lançadas no dia novo
	// Horário do dia previsto (o mesmo é usado no dia novo, a não ser que a pessoa corrija).
	Start string `json:"start"`
	End   string `json:"end"`
}

// ShiftDecision é o que a pessoa decidiu sobre uma troca; sem decisão ela vale como detectada.
type ShiftDecision struct {
	Status string `json:"status"` // "confirmed" | "ignored"
	Start  string `json:"start,omitempty"`
}

// AppliedShift é uma troca já resolvida: com o horário efetivo e a situação atual.
type AppliedShift struct {
	Shift
	Name             string
	Status           string // "auto" | "confirmed" | "ignored"
	EffStart, EffEnd string
}

func ShiftKey(id, from, to int) string { return fmt.Sprintf("%d:%d>%d", id, from, to) }
func (s Shift) Key() string            { return ShiftKey(s.DiaryID, s.From, s.To) }

func clockMin(hhmm string) int {
	var h, m int
	fmt.Sscanf(strings.TrimSpace(hhmm), "%d:%d", &h, &m)
	return h*60 + m
}

func AddMinutes(hhmm string, delta int) string {
	t := ((clockMin(hhmm)+delta)%1440 + 1440) % 1440
	return fmt.Sprintf("%02d:%02d", t/60, t%60)
}

// WeekdayName: "segunda", "terça"… (minúsculo, para frases).
func WeekdayName(d int) string { return strings.ToLower(weekdayNames[d%7]) }

// DetectShifts olha só as aulas já lançadas. `calStart` (opcional) é o início do semestre.
func DetectShifts(diaries []Diary, aulas []Aula, now time.Time, calStart time.Time) []Shift {
	var out []Shift
	today := now.Format("2006-01-02")
	for _, d := range diaries {
		var dates []string
		seen := map[string]bool{}
		for _, a := range aulas {
			if a.MatchesDiary(d) && !seen[a.Data] {
				seen[a.Data] = true
				dates = append(dates, a.Data)
			}
		}
		if len(dates) < 4 {
			continue
		}
		sort.Strings(dates)
		first, ok := ParseDay(dates[0])
		if !ok {
			continue
		}
		// contar a partir da primeira aula lançada: antes disso o professor pode não ter começado
		start := first
		if !calStart.IsZero() && calStart.After(first) {
			start = calStart
		}

		launched := map[int]int{}
		for _, ds := range dates {
			if t, ok := ParseDay(ds); ok {
				launched[int(t.Weekday())]++
			}
		}
		var scheduled []int
		inSched := map[int]bool{}
		for _, h := range d.Horarios {
			if w := WeekdayOf(h.Dia); w >= 0 && !inSched[w] {
				inSched[w] = true
				scheduled = append(scheduled, w)
			}
		}

		type miss struct{ day, expected int }
		var missing []miss
		for _, day := range scheduled {
			expected := 0
			for t := start; t.Format("2006-01-02") < today; t = t.AddDate(0, 0, 1) {
				if int(t.Weekday()) == day {
					expected++
				}
			}
			if expected >= minMissing && launched[day] == 0 {
				missing = append(missing, miss{day, expected})
			}
		}
		sort.SliceStable(missing, func(i, j int) bool { return missing[i].expected > missing[j].expected })

		type extra struct{ day, n int }
		var extras []extra
		for day, n := range launched {
			if !inSched[day] && day != 0 && n >= minExtra {
				extras = append(extras, extra{day, n})
			}
		}
		sort.Slice(extras, func(i, j int) bool {
			return extras[i].n > extras[j].n || (extras[i].n == extras[j].n && extras[i].day < extras[j].day)
		})

		for i, m := range missing {
			if i >= len(extras) {
				continue
			}
			start, end := "", ""
			for _, h := range d.Horarios {
				if WeekdayOf(h.Dia) == m.day {
					if start == "" || h.Start() < start {
						start = h.Start()
					}
					if h.End() > end {
						end = h.End()
					}
				}
			}
			out = append(out, Shift{DiaryID: d.ID, From: m.day, To: extras[i].day, Missed: m.expected, Held: extras[i].n, Start: start, End: end})
		}
	}
	return out
}

// ApplyShifts move os horários do dia previsto para o dia novo (altera os diários recebidos) e
// devolve todas as trocas com a situação atual. As ignoradas não mudam nada; se a pessoa corrigiu
// a hora, o bloco anda a mesma diferença.
func ApplyShifts(diaries []Diary, shifts []Shift, saved map[string]ShiftDecision) []AppliedShift {
	var out []AppliedShift
	for _, sh := range shifts {
		idx := -1
		for i := range diaries {
			if diaries[i].ID == sh.DiaryID {
				idx = i
			}
		}
		if idx < 0 {
			continue
		}
		dec := saved[sh.Key()]
		ap := AppliedShift{Shift: sh, Name: diaries[idx].Nome(), Status: "auto", EffStart: sh.Start, EffEnd: sh.End}
		if dec.Status == "ignored" {
			ap.Status = "ignored"
			out = append(out, ap)
			continue
		}
		if dec.Status == "confirmed" {
			ap.Status = "confirmed"
		}
		delta := 0
		if dec.Start != "" && sh.Start != "" {
			delta = clockMin(dec.Start) - clockMin(sh.Start)
		}
		ap.EffStart, ap.EffEnd = AddMinutes(sh.Start, delta), AddMinutes(sh.End, delta)
		hs := append([]DiaryHorario(nil), diaries[idx].Horarios...)
		moved := false
		for j := range hs {
			if WeekdayOf(hs[j].Dia) != sh.From {
				continue
			}
			hs[j].Dia = weekdayNames[sh.To]
			if delta != 0 {
				hs[j].Horario = AddMinutes(hs[j].Start(), delta) + " - " + AddMinutes(hs[j].End(), delta)
			}
			moved = true
		}
		if moved {
			diaries[idx].Horarios = hs
			diaries[idx].Moved = append(diaries[idx].Moved, sh)
		}
		out = append(out, ap)
	}
	return out
}
