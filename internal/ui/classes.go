package ui

import (
	"sort"
	"strings"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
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
}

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

func activities(s *dataSnap) []activity {
	var out []activity
	for i := range s.Tasks {
		t := &s.Tasks[i]
		if t.Professor == "" {
			t.Professor = FindCourseProfessor(t.Course, s.Diaries)
		}
		out = append(out, activity{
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
			kind:      kindExam,
			title:     title,
			course:    courseClean,
			professor: prof,
			due:       due,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].due.IsZero() != out[j].due.IsZero() {
			return !out[i].due.IsZero()
		}
		return out[i].due.Before(out[j].due)
	})
	return out
}
