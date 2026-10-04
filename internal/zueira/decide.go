// Package zueira decide se dá para faltar uma aula, ponderando vários fatores (port do modo
// zueira do supaco-react): faltas sobrando, notas, avaliações, tarefas, histórico e fase do semestre.
package zueira

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
)

type Verdict int

const (
	Estourou Verdict = iota
	Zerou
	MelhorNao
	Depende
	Pode
)

func (v Verdict) String() string {
	return [...]string{"estourou", "zerou", "melhor-nao", "depende", "pode"}[v]
}

type Reason string

const (
	Folga          Reason = "folga"
	Sobra          Reason = "sobra"
	RetaFinal      Reason = "reta-final"
	NotaBoa        Reason = "nota-boa"
	Cansado        Reason = "cansado"
	PrecisaPouco   Reason = "precisa-pouco"
	AulaUnica      Reason = "aula-unica"
	Cedo           Reason = "cedo"
	Sextou         Reason = "sextou"
	ProfRelaxado   Reason = "prof-relaxado"
	Comeco         Reason = "comeco"
	SemNota        Reason = "sem-nota"
	NotaBaixa      Reason = "nota-baixa"
	Prova          Reason = "prova"
	Limite         Reason = "limite"
	GastandoRapido Reason = "gastando-rapido"
	DuasSeguidas   Reason = "duas-seguidas"
	Cara           Reason = "cara"
	Precisa        Reason = "precisa"
	Tarefa         Reason = "tarefa"
	Vicio          Reason = "vicio"
	Sequencia      Reason = "sequencia"
	ZerouR         Reason = "zerou"
	EstourouR      Reason = "estourou"
)

type Factor struct {
	Reason Reason
	Weight int
	Label  string
}

// Target é uma ocorrência futura de uma aula.
type Target struct {
	D         api.Diary
	Start     string // "13:00"
	End       string
	Lessons   int // quantas faltas custa
	Date      time.Time
	DaysAhead int
	When      string // "hoje", "amanhã", "quinta"
}

type Facts struct {
	Left, After, Cost, Used, Limit int
	Progress                       float64
	HasProgress                    bool
	WeeksLeft                      int
	HasWeeks                       bool
	Remaining                      int
	Avg                            float64
	HasAvg                         bool
	HasGrades                      bool
	ExamIn                         int
	HasExam                        bool
	DayLessons                     int
	Name                           string
	Need                           float64
	HasNeed                        bool
	NeedSigla                      string
	Task                           string
	Start                          string
	Weekday                        string
	WeekdayPct                     float64
	ProfDone, ProfExpected         int
	Streak                         int
}

type Decision struct {
	Target  Target
	Verdict Verdict
	Factors []Factor
	Main    Reason
	Facts   Facts
	Score   int
}

type Ctx struct {
	Diaries []api.Diary
	Now     time.Time
	Aulas   []api.Aula
	Cal     *api.Calendar
	Evals   []api.Evaluation
	Tasks   []api.Task
}

var weekdayPlural = [7]string{"domingos", "segundas", "terças", "quartas", "quintas", "sextas", "sábados"}
var weekdayName = [7]string{"domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"}

var accents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "ê", "e", "è", "e", "í", "i", "ì", "i",
	"ó", "o", "ô", "o", "õ", "o", "ò", "o", "ú", "u", "ù", "u", "ü", "u", "ç", "c",
)

func flat(s string) string { return accents.Replace(strings.ToLower(s)) }

func plural(v int, one, many string) string {
	if v == 1 {
		return fmt.Sprintf("%d %s", v, one)
	}
	return fmt.Sprintf("%d %s", v, many)
}

func day0(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func daysBetween(a, b time.Time) int {
	return int(math.Round(day0(b).Sub(day0(a)).Hours() / 24))
}

func toMin(hhmm string) int {
	var h, m int
	fmt.Sscanf(strings.TrimSpace(hhmm), "%d:%d", &h, &m)
	return h*60 + m
}

func weekdayOf(dia string) int {
	switch strings.TrimSuffix(strings.TrimSuffix(dia, "-feira"), " ") {
	case "Domingo":
		return 0
	case "Segunda":
		return 1
	case "Terça":
		return 2
	case "Quarta":
		return 3
	case "Quinta":
		return 4
	case "Sexta":
		return 5
	case "Sábado":
		return 6
	}
	return -1
}

// classItem é a aula de uma disciplina num dia da semana, com horário e nº de aulas (45 min).
type classItem struct {
	d          api.Diary
	start, end string
	lessons    int
}

func classesOn(diaries []api.Diary, weekday int) []classItem {
	var out []classItem
	for _, d := range diaries {
		start, end, total, found := "", "", 0, false
		for _, h := range d.Horarios {
			if weekdayOf(h.Dia) != weekday {
				continue
			}
			s, e := h.Start(), h.End()
			if !found || s < start {
				start = s
			}
			if !found || e > end {
				end = e
			}
			found = true
			n := int(math.Round(float64(toMin(e)-toMin(s)) / 45))
			if n < 1 {
				n = 1
			}
			total += n
		}
		if found {
			out = append(out, classItem{d, start, end, total})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].start < out[j].start })
	return out
}

// Upcoming devolve as próximas aulas que ainda não começaram, de hoje em diante.
func Upcoming(diaries []api.Diary, now time.Time, max int) []Target {
	var out []Target
	mm := now.Hour()*60 + now.Minute()
	for i := 0; i <= 7 && len(out) < max; i++ {
		d := day0(now).AddDate(0, 0, i)
		for _, c := range classesOn(diaries, int(d.Weekday())) {
			if i == 0 && toMin(c.start) <= mm {
				continue
			}
			when := weekdayName[d.Weekday()]
			if i == 0 {
				when = "hoje"
			} else if i == 1 {
				when = "amanhã"
			}
			if len(out) < max {
				out = append(out, Target{D: c.d, Start: c.start, End: c.end, Lessons: c.lessons, Date: d, DaysAhead: i, When: when})
			}
		}
	}
	return out
}

type DayGroup struct {
	Date    time.Time
	When    string
	Targets []Target
}

// DayGroups agrupa as próximas aulas por dia (o primeiro só com o que ainda não começou).
func DayGroups(diaries []api.Diary, now time.Time, max int) []DayGroup {
	var groups []DayGroup
	for _, t := range Upcoming(diaries, now, 60) {
		if n := len(groups); n > 0 && groups[n-1].Date.Equal(t.Date) {
			groups[n-1].Targets = append(groups[n-1].Targets, t)
		} else if len(groups) < max {
			groups = append(groups, DayGroup{Date: t.Date, When: t.When, Targets: []Target{t}})
		}
	}
	return groups
}

func Decide(t Target, c Ctx) Decision {
	s := t.D
	cost := t.Lessons
	limit := s.MaxFaltas()
	used := s.NumeroFaltas()
	left := limit - used
	after := left - cost
	dow := int(t.Date.Weekday())
	name := s.Nome()

	var progress float64
	var hasProgress, hasWeeks bool
	var weeksLeft int
	var calStart time.Time
	var hasStart bool
	if c.Cal != nil {
		st, ok1 := c.Cal.Start()
		en, ok2 := c.Cal.End()
		calStart, hasStart = st, ok1
		if ok1 && ok2 {
			if total := daysBetween(st, en); total > 0 {
				progress = math.Max(0, math.Min(1, float64(daysBetween(st, c.Now))/float64(total)))
				hasProgress = true
			}
		}
		if ok2 {
			weeksLeft = int(math.Max(0, math.Ceil(float64(daysBetween(c.Now, en))/7)))
			hasWeeks = true
		}
	}
	remaining := s.CargaHoraria() - s.CargaHorariaCumprida()
	if remaining < 0 {
		remaining = 0
	}

	// notas: etapa fechada vale mais; sem ela, a média das avaliações lançadas
	grades, partialFlags := s.Grades()
	closed := false
	for _, g := range grades {
		if g != nil {
			closed = true
		}
	}
	if s.Boletim != nil && s.Boletim.MediaFinalDisciplina.OK {
		closed = true
	}
	stage := s.StageProgress()
	var partials []float64
	for _, p := range s.Parciais {
		if p.Nota != nil {
			partials = append(partials, *p.Nota)
		}
	}
	hasGrades := closed || len(partials) > 0
	var avg float64
	var hasAvg bool
	avgLabel := "parcial"
	if closed {
		avg, hasAvg = s.CurrentAverage()
		anyPartial := false
		for _, p := range partialFlags {
			anyPartial = anyPartial || p
		}
		if !anyPartial {
			avgLabel = "média"
		}
	} else if len(partials) > 0 {
		var sum float64
		for _, p := range partials {
			sum += p
		}
		avg, hasAvg = sum/float64(len(partials)), true
	}

	// avaliação próxima
	examIn, hasExam := 0, false
	for _, e := range c.Evals {
		ed, ok := api.ParseDay(e.Data)
		if !ok {
			continue
		}
		if !((s.Disciplina.Sigla != "" && strings.Contains(e.Diario, s.Disciplina.Sigla)) || strings.EqualFold(api.CleanName(e.Diario), name)) {
			continue
		}
		if d := daysBetween(t.Date, ed); d >= 0 && d <= 7 && (!hasExam || d < examIn) {
			examIn, hasExam = d, true
		}
	}

	var mine []api.Aula
	for _, a := range c.Aulas {
		if a.MatchesDiary(s) {
			mine = append(mine, a)
		}
	}
	sort.SliceStable(mine, func(i, j int) bool { return mine[i].Data > mine[j].Data })
	missedLast := len(mine) > 0 && mine[0].Absences() > 0
	dayClasses := classesOn(c.Diaries, dow)
	dayLessons := 0
	for _, dc := range dayClasses {
		dayLessons += dc.lessons
	}

	// tarefa do Classroom da matéria no dia da aula
	fname := flat(name)
	task := ""
	for _, tk := range c.Tasks {
		if tk.HasDue() && sameDay(tk.Due, t.Date) {
			fc := flat(tk.Course)
			if strings.Contains(fc, fname) || strings.Contains(fname, fc) {
				task = tk.Title
				break
			}
		}
	}

	// histórico nesse dia da semana, em todas as matérias
	var dowLessons, dowAbs int
	dowDates := map[string]bool{}
	for _, a := range c.Aulas {
		if d, ok := a.Day(); ok && int(d.Weekday()) == dow {
			dowLessons += a.Lessons()
			dowAbs += a.Absences()
			dowDates[a.Data] = true
		}
	}
	var weekdayPct float64
	if dowLessons > 0 {
		weekdayPct = float64(dowAbs) / float64(dowLessons)
	}

	// aulas lançadas pelo professor x previstas no horário até ontem
	profExpected := 0
	if hasStart {
		days := map[int]bool{}
		for _, h := range s.Horarios {
			days[weekdayOf(h.Dia)] = true
		}
		for d := calStart; d.Format("2006-01-02") < c.Now.Format("2006-01-02"); d = d.AddDate(0, 0, 1) {
			if days[int(d.Weekday())] {
				profExpected++
			}
		}
	}
	doneDays := map[string]bool{}
	for _, a := range mine {
		doneDays[a.Data] = true
	}
	profDone := len(doneDays)

	f := Facts{
		Left: left, After: after, Cost: cost, Used: used, Limit: limit, Progress: progress, HasProgress: hasProgress,
		WeeksLeft: weeksLeft, HasWeeks: hasWeeks, Remaining: remaining, Avg: avg, HasAvg: hasAvg, HasGrades: hasGrades,
		ExamIn: examIn, HasExam: hasExam, DayLessons: dayLessons, Name: name, NeedSigla: "próxima", Task: task, Start: t.Start,
		Weekday: weekdayPlural[dow], WeekdayPct: weekdayPct, ProfDone: profDone, ProfExpected: profExpected,
		Streak: CurrentStreak(c.Aulas),
	}
	if stage != nil {
		if stage.HasNeeded {
			f.Need, f.HasNeed = stage.Needed, true
		}
		if stage.Next != "" {
			f.NeedSigla = stage.Next
		}
	}

	var factors []Factor
	add := func(r Reason, w int, label string) { factors = append(factors, Factor{r, w, label}) }

	if left < 0 {
		add(EstourouR, -10, plural(-left, "falta", "faltas")+" além do limite")
		return Decision{t, Estourou, factors, EstourouR, f, -10}
	}
	if after < 0 {
		label := fmt.Sprintf("sobra %d, essa custa %d", left, cost)
		if left == 0 {
			label = "nenhuma falta sobrando"
		}
		add(ZerouR, -10, label)
		return Decision{t, Zerou, factors, ZerouR, f, -10}
	}

	usedPct := 0.0
	if limit > 0 {
		usedPct = float64(used) / float64(limit)
	}
	pct := func(v float64) int { return int(math.Round(v * 100)) }

	// contra faltar
	if after <= 2 {
		add(Limite, -3, "sobraria "+plural(after, "falta", "faltas"))
	}
	if hasExam {
		if examIn == 0 {
			add(Prova, -3, "avaliação no mesmo dia")
		} else {
			add(Prova, -3, "avaliação em "+plural(examIn, "dia", "dias"))
		}
	}
	if f.HasNeed && f.Need > 70 {
		add(Precisa, -2, fmt.Sprintf("precisa de %s na %s", gradeStr(f.Need), f.NeedSigla))
	}
	if hasAvg && avg < api.PassGrade {
		add(NotaBaixa, -2, fmt.Sprintf("%s %d", avgLabel, int(math.Round(avg))))
	}
	if hasProgress && usedPct-progress > 0.2 && used > 0 {
		add(GastandoRapido, -2, fmt.Sprintf("%d%% das faltas em %d%% do semestre", pct(usedPct), pct(progress)))
	}
	if task != "" {
		add(Tarefa, -1, "tarefa do Classroom para o dia")
	}
	if missedLast {
		add(DuasSeguidas, -1, "faltou a última aula")
	}
	if cost >= 3 {
		add(Cara, -1, fmt.Sprintf("custa %d faltas de uma vez", cost))
	}
	if len(dowDates) >= 3 && weekdayPct >= 0.4 {
		add(Vicio, -1, fmt.Sprintf("faltou %d%% das %s", pct(weekdayPct), f.Weekday))
	}
	if f.Streak >= 5 {
		add(Sequencia, -1, fmt.Sprintf("%d dias seguidos sem faltar", f.Streak))
	}
	if hasProgress && progress < 0.25 {
		add(Comeco, -1, fmt.Sprintf("começo do semestre (%d%%)", pct(progress)))
	}
	// não ter nota é normal em boa parte do semestre: só informa
	if !hasGrades {
		add(SemNota, 0, "sem nota lançada")
	}

	// a favor
	if left >= remaining && remaining > 0 {
		add(Sobra, 3, fmt.Sprintf("%d faltas para %s", left, plural(remaining, "aula restante", "aulas restantes")))
	}
	if hasProgress && progress > 0.8 && after >= 3 {
		if hasWeeks {
			add(RetaFinal, 2, plural(weeksLeft, "semana", "semanas")+" para acabar")
		} else {
			add(RetaFinal, 2, "fim do semestre")
		}
	}
	if after >= 6 {
		add(Folga, 2, fmt.Sprintf("%d faltas sobrando", left))
	} else if after >= 3 {
		add(Folga, 1, fmt.Sprintf("%d faltas sobrando", left))
	}
	if f.HasNeed && f.Need <= 30 {
		if f.Need == 0 {
			add(PrecisaPouco, 1, "etapa já garantida em 60")
		} else {
			add(PrecisaPouco, 1, fmt.Sprintf("só precisa de %s na %s", gradeStr(f.Need), f.NeedSigla))
		}
	}
	if hasAvg && avg >= 80 {
		add(NotaBoa, 1, fmt.Sprintf("%s %d", avgLabel, int(math.Round(avg))))
	}
	if len(dayClasses) == 1 {
		add(AulaUnica, 1, "única aula do dia")
	}
	if dayLessons >= 5 {
		add(Cansado, 1, fmt.Sprintf("%d aulas no dia", dayLessons))
	}
	if toMin(t.Start) <= 7*60+45 {
		add(Cedo, 1, "aula às "+t.Start)
	}
	if dow == 5 && len(dayClasses) > 0 && dayClasses[len(dayClasses)-1].start == t.Start && toMin(t.Start) >= 15*60 {
		add(Sextou, 1, "última aula de sexta")
	}
	if profExpected >= 4 && profDone >= 2 && float64(profDone)/float64(profExpected) < 0.6 {
		add(ProfRelaxado, 1, fmt.Sprintf("professor lançou %d de %d aulas", profDone, profExpected))
	}

	score := 0
	for _, fc := range factors {
		score += fc.Weight
	}
	verdict := MelhorNao
	switch {
	case score >= 1:
		verdict = Pode
	case score >= -2:
		verdict = Depende
	}

	var pro, con []Factor
	for _, fc := range factors {
		if fc.Weight > 0 {
			pro = append(pro, fc)
		} else if fc.Weight < 0 {
			con = append(con, fc)
		}
	}
	sort.SliceStable(pro, func(i, j int) bool { return pro[i].Weight > pro[j].Weight })
	sort.SliceStable(con, func(i, j int) bool { return con[i].Weight < con[j].Weight })
	main := Folga
	switch {
	case verdict == Pode && len(pro) > 0:
		main = pro[0].Reason
	case len(con) > 0:
		main = con[0].Reason
	case len(pro) > 0:
		main = pro[0].Reason
	}
	// no "pode", se o que mais chama atenção é um porém, ele vira o assunto
	if verdict == Pode && len(con) > 0 && con[0].Weight <= -1 && len(pro) > 0 && pro[0].Reason == Folga {
		main = con[0].Reason
	}
	sort.SliceStable(factors, func(i, j int) bool { return abs(factors[i].Weight) > abs(factors[j].Weight) })
	return Decision{t, verdict, factors, main, f, score}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func gradeStr(g float64) string {
	if g == math.Trunc(g) {
		return fmt.Sprintf("%d", int(g))
	}
	return fmt.Sprintf("%.1f", g)
}

// CurrentStreak: dias de aula seguidos, até o último lançado, sem nenhuma falta.
func CurrentStreak(aulas []api.Aula) int {
	type day struct{ abs int }
	days := map[string]int{}
	for _, a := range aulas {
		days[a.Data] += a.Absences()
	}
	keys := make([]string, 0, len(days))
	for k := range days {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	run := 0
	for _, k := range keys {
		if days[k] == 0 {
			run++
		} else {
			run = 0
		}
	}
	return run
}

// DayDecision: faltar todas as aulas que restam no dia — vale o pior caso entre elas.
type DayDecision struct {
	Decisions []Decision
	Verdict   Verdict
	Pivot     Decision
	Lessons   int
}

func DecideDay(targets []Target, c Ctx) *DayDecision {
	if len(targets) == 0 {
		return nil
	}
	ds := make([]Decision, len(targets))
	lessons := 0
	for i, t := range targets {
		ds[i] = Decide(t, c)
		lessons += t.Lessons
	}
	worst := ds[0]
	for _, d := range ds[1:] {
		if d.Verdict < worst.Verdict || (d.Verdict == worst.Verdict && d.Score < worst.Score) {
			worst = d
		}
	}
	pivot := worst
	if worst.Verdict == Pode {
		for _, d := range ds {
			if d.Main != Folga {
				pivot = d
				break
			}
		}
	}
	return &DayDecision{ds, worst.Verdict, pivot, lessons}
}
