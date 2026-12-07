package ui

import (
	"sort"
	"strings"
	"time"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

// classEntry é uma aula de uma disciplina num dia da semana.
type classEntry struct {
	d          api.Diary
	start, end string // "13:00"
}

func classesOn(diaries []api.Diary, weekday int) []classEntry {
	var out []classEntry
	for _, d := range diaries {
		for dia, b := range d.DayBlocks() {
			if ptWeekdays[dia] == weekday {
				out = append(out, classEntry{d, b.Start, b.End})
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].start < out[j].start })
	return out
}

type classState int

const (
	classLater classState = iota
	classLive
	classDone
)

func clockOn(day time.Time, hhmm string) time.Time {
	t, err := time.ParseInLocation("15:04", strings.TrimSpace(hhmm), day.Location())
	if err != nil {
		return day
	}
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, day.Location())
}

// state diz se a aula já passou, está rolando ou ainda vai começar (e quanto já andou).
func (c classEntry) state(now time.Time) (classState, float64) {
	s, e := clockOn(now, c.start), clockOn(now, c.end)
	switch {
	case !now.Before(e):
		return classDone, 100
	case !now.Before(s):
		total := e.Sub(s).Minutes()
		if total <= 0 {
			return classLive, 0
		}
		return classLive, now.Sub(s).Minutes() / total * 100
	}
	return classLater, 0
}

// nextClass devolve a aula em andamento ou a próxima de hoje.
func nextClass(diaries []api.Diary, now time.Time) (*classEntry, classState) {
	list := classesOn(diaries, int(now.Weekday()))
	for i := range list {
		if st, _ := list[i].state(now); st != classDone {
			st, _ := list[i].state(now)
			return &list[i], st
		}
	}
	return nil, classDone
}

// ── Atividades (Classroom + avaliações do SUAP) ───────────────────────────────

type activityKind int

const (
	kindTask activityKind = iota // Google Classroom
	kindExam                     // avaliação do SUAP
)

type activity struct {
	kind        activityKind
	title       string
	course      string
	professor   string
	due         time.Time
	link        string
	late        bool
	description string
	materials   []api.TaskMaterial
	task        *api.Task
	// Monitor: aguardando vaga para a IA resolver, e a data recomendada para entregar.
	queued  bool
	startAt time.Time // ainda não começou: quando o monitor começa sozinho
	recAt   time.Time
	group   activityGroup
}

// activityGroup é o estado que separa a aba Atividades; a ordem das constantes é a da tela.
type activityGroup int

const (
	groupReady    activityGroup = iota // a IA terminou e há o que entregar
	groupTodo                          // ainda no prazo (ou sem prazo), falta fazer
	groupExam                          // avaliação marcada no SUAP
	groupLate                          // passou do prazo há até uma semana
	groupArchived                      // atrasada há mais de uma semana, sem nada pronto
)

var groupTitles = map[activityGroup]string{
	groupReady:    "Pronta para entregar",
	groupTodo:     "Falta fazer",
	groupExam:     "Provas e avaliações",
	groupLate:     "Atrasadas",
	groupArchived: "Arquivadas",
}

// ActivitiesByCourse agrupa a aba Atividades por disciplina em vez de por estado (tecla d).
var ActivitiesByCourse bool

// ShowArchived abre o grupo "Arquivadas" (tecla A); fechado, elas nem entram na navegação.
var ShowArchived bool

func normClassText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch r {
		case 'á', 'à', 'ã', 'â':
			b.WriteRune('a')
		case 'é', 'ê':
			b.WriteRune('e')
		case 'í':
			b.WriteRune('i')
		case 'ó', 'ô', 'õ':
			b.WriteRune('o')
		case 'ú', 'ü':
			b.WriteRune('u')
		case 'ç':
			b.WriteRune('c')
		default:
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
			} else {
				b.WriteRune(' ')
			}
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// FindCourseProfessor busca o nome do professor da matéria cruzando com os diários do SUAP
func FindCourseProfessor(courseName string, diaries []api.Diary) string {
	norm := normClassText(courseName)
	if norm == "" {
		return ""
	}

	// 1. Tenta correspondência direta com o nome ou descrição do diário
	for _, d := range diaries {
		dNorm := normClassText(d.Nome())
		descNorm := normClassText(d.Disciplina.Descricao)
		if (dNorm != "" && (strings.Contains(norm, dNorm) || strings.Contains(dNorm, norm))) ||
			(descNorm != "" && (strings.Contains(norm, descNorm) || strings.Contains(descNorm, norm))) {
			if prof := diaryProf(d); prof != "" {
				return prof
			}
		}
	}

	// 2. Mapeamentos por siglas e palavras-chave comuns
	if strings.Contains(norm, "dsw") || strings.Contains(norm, "sistemas web") || strings.Contains(norm, "projeto integrador") {
		for _, d := range diaries {
			dNorm := normClassText(d.Nome())
			if strings.Contains(dNorm, "sistemas web") || strings.Contains(dNorm, "desenvolvimento de sistema") {
				if prof := diaryProf(d); prof != "" {
					return prof
				}
			}
		}
	}

	if strings.Contains(norm, "apoo") || strings.Contains(norm, "orientado a objetos") {
		for _, d := range diaries {
			dNorm := normClassText(d.Nome())
			if strings.Contains(dNorm, "orientado a objetos") {
				if prof := diaryProf(d); prof != "" {
					return prof
				}
			}
		}
	}

	if strings.Contains(norm, "edl") || strings.Contains(norm, "dados lineares") {
		for _, d := range diaries {
			dNorm := normClassText(d.Nome())
			if strings.Contains(dNorm, "dados lineares") {
				if prof := diaryProf(d); prof != "" {
					return prof
				}
			}
		}
	}

	if strings.Contains(norm, "banco de dados") || strings.Contains(norm, "bd") {
		for _, d := range diaries {
			dNorm := normClassText(d.Nome())
			if strings.Contains(dNorm, "banco de dados") {
				if prof := diaryProf(d); prof != "" {
					return prof
				}
			}
		}
	}

	return ""
}

func diaryProf(d api.Diary) string {
	if len(d.Professores) == 0 {
		return ""
	}
	var names []string
	for _, p := range d.Professores {
		if strings.TrimSpace(p.Nome) != "" {
			names = append(names, strings.TrimSpace(p.Nome))
		}
	}
	return strings.Join(names, ", ")
}

// activities devolve a lista da aba na ordem da tela, sem as arquivadas se o grupo está fechado.
func activities(s *dataSnap) []activity {
	all := allActivities(s)
	if ShowArchived {
		return all
	}
	out := all[:0:0]
	for _, a := range all {
		if a.group != groupArchived {
			out = append(out, a)
		}
	}
	return out
}

func allActivities(s *dataSnap) []activity {
	var out []activity
	now := time.Now()
	wst := watch.Load()
	runs := map[string]*ai.AutoTaskRecord{}
	for _, rec := range ai.ListAutoRecords() {
		runs[rec.TaskID] = rec
	}
	cfg := loadCfg()
	// O monitor sabe o estado atual (entregue, prazo mudou); o cache do painel pode ter dias.
	tasks := s.Tasks
	if len(wst.Tasks) > 0 {
		tasks = nil
		for _, it := range wst.Pending() {
			t := it.Task
			t.Late = !t.Due.IsZero() && t.Due.Before(now)
			tasks = append(tasks, t)
		}
	}
	for i := range tasks {
		t := &tasks[i]
		it := wst.Tasks[t.ID]
		if it != nil && it.Ignored {
			continue // "vigiar ignorar": não vai entregar
		}
		if t.Professor == "" {
			t.Professor = FindCourseProfessor(t.Course, s.Diaries)
		}
		var recAt time.Time
		rec := runs[t.ID]
		if rec != nil && rec.Status == ai.StatusCompleted && !t.Due.IsZero() {
			posted := t.Created
			if posted.IsZero() && it != nil {
				posted = it.FirstSeen
			}
			recAt = watch.RecommendedAt(posted, t.Due, rec.FinishedAt)
		}
		auto := rec == nil && it != nil && !it.Baseline && t.Kind.Auto() && cfg.IsAutoResolve() && !cfg.ShouldIgnoreCourse(t.Course)
		var startAt time.Time
		if auto {
			startAt = watch.StartAt(it)
		}
		queued := auto && !now.Before(startAt)
		hasReady := watch.Ready(rec)
		group := groupTodo
		switch {
		case it != nil && it.Archived(now): // sem o monitor não há como restaurar: fica em Atrasadas
			group = groupArchived
		case hasReady:
			group = groupReady
		case !t.Due.IsZero() && t.Due.Before(now):
			group = groupLate
		}
		out = append(out, activity{
			startAt:     startAt,
			group:       group,
			queued:      queued,
			recAt:       recAt,
			kind:        kindTask,
			title:       t.Title,
			course:      t.Course,
			professor:   t.Professor,
			due:         t.Due,
			link:        t.Link,
			late:        t.Late,
			description: t.Description,
			materials:   t.Materials,
			task:        t,
		})
	}
	today := dayStart(time.Now())
	for _, e := range s.Evaluations {
		due, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(e.Data), time.Local)
		if err != nil || due.Before(today) {
			continue
		}
		title := e.Descricao
		if title == "" {
			title = e.Tipo
		}
		if e.Sigla != "" && !strings.Contains(title, e.Sigla) {
			title = e.Sigla + " · " + title
		}
		courseClean := api.CleanName(e.Diario)
		prof := FindCourseProfessor(courseClean, s.Diaries)
		out = append(out, activity{
			group:     groupExam,
			kind:      kindExam,
			title:     title,
			course:    courseClean,
			professor: prof,
			due:       due,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ActivitiesByCourse {
			if ci, cj := normClassText(out[i].course), normClassText(out[j].course); ci != cj {
				return ci < cj
			}
		}
		if out[i].group != out[j].group {
			return out[i].group < out[j].group
		}
		if out[i].due.IsZero() != out[j].due.IsZero() {
			return !out[i].due.IsZero()
		}
		return out[i].due.Before(out[j].due)
	})
	return out
}

func loadCfg() *config.Config {
	cfg, _ := config.Load()
	return cfg
}

// ignoredCount conta as atividades que a pessoa mandou ignorar (ficam fora da lista).
func ignoredCount() int { return len(watch.Load().Ignored()) }

// returnedRecently: atividades devolvidas ou com nota nas últimas duas semanas.
func returnedRecently() []*watch.Item {
	var out []*watch.Item
	for _, it := range watch.Load().Tasks {
		if it.Handled.IsZero() || time.Since(it.Handled) > 14*24*time.Hour {
			continue
		}
		if it.Grade != nil || it.State == api.StateReturned {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Handled.After(out[j].Handled) })
	if len(out) > 6 {
		out = out[:6]
	}
	return out
}
