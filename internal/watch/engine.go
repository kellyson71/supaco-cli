package watch

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
	"github.com/kellyson71/supaco-cli/internal/notify"
)

const (
	coursesTTL = 6 * time.Hour    // a lista de turmas quase nunca muda
	resyncTTL  = 30 * time.Minute // entregas e notas não mexem na sonda: ressincroniza de tempos em tempos
	maxWorkers = 2                // resoluções com IA ao mesmo tempo
)

// Engine roda os ciclos de verificação.
type Engine struct {
	// Log recebe uma linha por acontecimento (nil = silencioso).
	Log func(string)
	// hold adia a publicação: o laço do monitor publica uma vez só, já com o próximo horário.
	hold bool
}

func (e *Engine) publish() {
	if !e.hold {
		Publish()
	}
}

func (e *Engine) logf(format string, args ...interface{}) {
	if e.Log != nil {
		e.Log(fmt.Sprintf("[%s] ", time.Now().Format("15:04:05")) + fmt.Sprintf(format, args...))
	}
}

func sortItems(items []*Item) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Due.IsZero() != b.Due.IsZero() {
			return !a.Due.IsZero()
		}
		if !a.Due.Equal(b.Due) {
			return a.Due.Before(b.Due)
		}
		return a.FirstSeen.After(b.FirstSeen)
	})
}

// courseResult é o que um ciclo trouxe de uma turma.
type courseResult struct {
	id      string
	teacher string
	probe   string
	synced  bool
	tasks   []api.Task
	err     error
}

// Cycle faz uma verificação. Com full, ignora as sondas e ressincroniza todas as turmas.
// Devolve erro só para falhas que pedem nova tentativa em breve (rede, limite do Google).
func (e *Engine) Cycle(full bool) error {
	cfg, _ := config.Load()
	defer e.CheckDeadlines()
	ai.ReapStale()

	if !cfg.GoogleLinked() {
		Mutate(func(st *State) { st.Auth, st.LastError = AuthUnlinked, "" })
		e.publish()
		return nil
	}
	cls := data.New(cfg).Classroom
	prev := Load()

	// 1. Turmas (em cache por horas)
	courses := map[string]api.Course{}
	refreshCourses := full || len(prev.Courses) == 0 || time.Since(prev.CoursesAt) > coursesTTL
	if refreshCourses {
		list, err := cls.Courses()
		if err != nil {
			return e.fail(err)
		}
		for _, c := range list {
			courses[c.ID] = c
		}
	} else {
		for id, cs := range prev.Courses {
			courses[id] = api.Course{ID: id, Name: cs.Name, Link: cs.Link}
		}
	}

	// 2. Sonda cada turma; sincroniza só as que mudaram ou estão há muito sem revisão
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		results []courseResult
		sem     = make(chan struct{}, 4)
	)
	for _, course := range courses {
		wg.Add(1)
		go func(course api.Course) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res := courseResult{id: course.ID}
			old := prev.Courses[course.ID]
			if refreshCourses || old == nil || old.Teacher == "" {
				res.teacher, _ = cls.Teacher(course) // sem o nome, o documento só fica sem "Prof."
			}
			res.probe, res.err = cls.Probe(course.ID)
			if res.err == nil && (full || old == nil || old.Probe != res.probe || time.Since(old.SyncedAt) > resyncTTL) {
				res.tasks, res.err = cls.SyncCourse(course)
				res.synced = res.err == nil
			}
			mu.Lock()
			results = append(results, res)
			mu.Unlock()
		}(course)
	}
	wg.Wait()

	// Sessão caída ou rede fora valem para o ciclo todo; turma negada é só dela
	var soft error
	for _, r := range results {
		switch {
		case r.err == nil, errors.Is(r.err, api.ErrClassroomDenied):
		case errors.Is(r.err, api.ErrClassroomAuth):
			return e.fail(r.err)
		default:
			soft = r.err
		}
	}

	// 3. Aplica o que chegou e gera os eventos
	var (
		fresh    []Event
		dispatch []api.Task
	)
	suap, suapLabels := suapGrades(cfg)
	Mutate(func(st *State) {
		before := st.Seq
		if st.Auth == AuthExpired {
			st.push(EvReconnect, "", "Classroom reconectado", "O monitor voltou a verificar")
		}
		st.Auth = AuthOK

		if refreshCourses {
			for id := range st.Courses {
				if _, ok := courses[id]; !ok {
					delete(st.Courses, id)
				}
			}
			for id, it := range st.Tasks {
				if _, ok := courses[it.CourseID]; !ok && it.CourseID != "" {
					delete(st.Tasks, id)
				}
			}
			st.CoursesAt = time.Now()
		}
		for _, r := range results {
			course := courses[r.id]
			cs := st.Courses[r.id]
			if cs == nil {
				cs = &CourseState{}
				st.Courses[r.id] = cs
			}
			cs.Name, cs.Link = course.Name, course.Link
			if r.teacher != "" {
				cs.Teacher = r.teacher
			}
			cs.Denied = errors.Is(r.err, api.ErrClassroomDenied)
			if r.synced {
				cs.Probe, cs.SyncedAt = r.probe, time.Now()
				applyCourse(st, r.id, r.tasks)
			}
			for _, it := range st.Tasks {
				if it.CourseID == r.id && it.Professor == "" {
					it.Professor = cs.Teacher
				}
			}
		}
		applySuapGrades(st, suap, suapLabels)
		st.Baselined = true

		if soft == nil {
			st.LastSync, st.LastError, st.Fails = time.Now(), "", 0
		} else {
			st.LastError = soft.Error()
			st.Fails++
		}
		for _, ev := range st.Events {
			if ev.Seq > before {
				fresh = append(fresh, ev)
			}
		}
		dispatch = pickDispatch(st, cfg)
	})

	for _, ev := range fresh {
		e.logf("%s — %s", ev.Title, ev.Subtitle)
		if cfg.VigiarNotify && !cfg.VigiarIsland && !criticalEvent(ev.Kind) {
			urgency := "normal"
			if ev.Kind == EvDueSoon || ev.Kind == EvDeliverDue || ev.Kind == EvDeliverOpen {
				urgency = "critical"
			}
			_ = notify.Send("SUPACO · "+ev.Title, ev.Subtitle, urgency)
		}
	}
	for _, t := range dispatch {
		if _, err := ai.StartResolution(t, ai.Tool(cfg.WatchTool())); err != nil {
			e.logf("Não consegui iniciar a resolução de %s: %v", t.Title, err)
		} else {
			e.logf("Resolução automática iniciada: %s (%s)", t.Title, t.Course)
		}
	}
	e.publish()
	return soft
}

// fail registra a falha do ciclo. A sessão só é dada como perdida com ErrClassroomAuth.
func (e *Engine) fail(err error) error {
	lost := errors.Is(err, api.ErrClassroomAuth)
	Mutate(func(st *State) {
		st.LastError = err.Error()
		st.Fails++
		if lost && st.Auth != AuthExpired {
			st.Auth = AuthExpired
			st.push(EvAuth, "", "Classroom desconectado", authHint())
		}
	})
	e.logf("Falha ao consultar o Classroom: %v", err)
	e.publish()
	if lost {
		return nil // tentar de novo não resolve: espera o login
	}
	return err
}

// authHint explica a queda da sessão. Um app OAuth em modo "Teste" perde o refresh token
// sete dias depois do consentimento, e isso só se resolve publicando o app no Google Cloud.
func authHint() string {
	cfg, _ := config.Load()
	if age := time.Since(cfg.GoogleLinkedAt); !cfg.GoogleLinkedAt.IsZero() && age > 6*24*time.Hour && age < 9*24*time.Hour {
		return "A sessão pode ter vencido pelo modo Teste do OAuth: confira a configuração no Google Cloud"
	}
	return "Toque para entrar de novo com a conta Google"
}

func gradeText(t api.Task) string {
	if t.Grade == nil {
		return ""
	}
	g := strconv.FormatFloat(*t.Grade, 'f', -1, 64)
	if t.MaxPoints > 0 {
		return g + "/" + strconv.FormatFloat(t.MaxPoints, 'f', -1, 64)
	}
	return g
}

// applyCourse compara as atividades recebidas de uma turma com as conhecidas.
func applyCourse(st *State, courseID string, tasks []api.Task) {
	now := time.Now()
	seen := map[string]bool{}
	for _, t := range tasks {
		seen[t.ID] = true
		old := st.Tasks[t.ID]
		if old == nil {
			it := &Item{Task: t, FirstSeen: now, Baseline: !st.Baselined}
			st.Tasks[t.ID] = it
			if st.Baselined && t.Pending() {
				sub := t.Course + " · " + dueText(t.Due, now) + " · começar agora?"
				if !t.Kind.Auto() {
					sub = t.Course + " · " + t.Kind.Label() + ", precisa de você"
				}
				st.push(EvNew, t.ID, t.Title, sub)
			}
			continue
		}

		was := old.Task
		switch {
		case was.Pending() && t.State == api.StateTurnedIn:
			st.push(EvTurnedIn, t.ID, t.Title, t.Course+" · entregue")
		case t.Grade != nil && (was.Grade == nil || *was.Grade != *t.Grade):
			st.push(EvGraded, t.ID, t.Title, t.Course+" · "+gradeText(t))
		case t.State == api.StateReturned && was.State != api.StateReturned:
			st.push(EvReturned, t.ID, t.Title, t.Course+" · devolvida pelo professor")
		case t.Pending() && was.Pending() && !t.Due.Equal(was.Due):
			old.Reminded, old.Asked = "", ""
			old.AutoOpened, old.Snooze = time.Time{}, time.Time{}
			if !old.Ignored {
				st.push(EvUpdated, t.ID, t.Title, t.Course+" · novo prazo: "+dueText(t.Due, now))
			}
		case t.Pending() && was.Pending() && t.Description != was.Description && !old.Ignored:
			st.push(EvUpdated, t.ID, t.Title, t.Course+" · o enunciado mudou")
		}
		if t.Professor == "" {
			t.Professor = was.Professor
		}
		old.Task = t
	}
	// o que sumiu da turma foi apagado pelo professor ou saiu da janela de 60 dias
	for id, it := range st.Tasks {
		if it.CourseID == courseID && !seen[id] {
			delete(st.Tasks, id)
		}
	}
}

// remind avisa uma vez quando o prazo entra em 24 h e outra em 3 h.
func remind(st *State) {
	remindAt(st, time.Now())
}

func remindAt(st *State, now time.Time) {
	for _, it := range st.Tasks {
		if !it.Pending() || it.Due.IsZero() {
			continue
		}
		it.Late = it.Due.Before(now)
		if it.Ignored {
			continue
		}
		left := it.Due.Sub(now)
		mark := ""
		switch {
		case left <= 0:
			mark = "overdue"
		case left <= time.Hour:
			mark = "1h"
		case left <= 3*time.Hour:
			mark = "3h"
		case left <= 24*time.Hour:
			mark = "24h"
		}
		rank := map[string]int{"": 0, "24h": 1, "3h": 2, "1h": 3, "overdue": 4}
		if rank[mark] <= rank[it.Reminded] {
			continue
		}
		it.Reminded = mark
		// na primeira execução só anota: nada de rajada de lembretes antigos
		if st.Baselined {
			st.push(EvDueSoon, it.ID, it.Title, it.Course+" · "+dueText(it.Due, now))
		}
	}
}

// pickDispatch escolhe o que resolver sozinho agora: atividades novas, de tipo que vira
// arquivo, fora das matérias ignoradas e que ainda não tiveram nenhuma tentativa.
func pickDispatch(st *State, cfg *config.Config) []api.Task {
	if !cfg.IsAutoResolve() {
		return nil
	}
	running := 0
	tried := map[string]bool{}
	for _, rec := range ai.ListAutoRecords() {
		tried[rec.TaskID] = true
		if rec.Active() {
			running++
		}
	}
	var out []api.Task
	for _, it := range st.Pending() {
		if running+len(out) >= maxWorkers {
			break
		}
		// só a partir da metade do prazo: antes disso, quem decide começar é a pessoa (start.go)
		if it.Baseline || tried[it.ID] || !it.Kind.Auto() || cfg.ShouldIgnoreCourse(it.Course) || it.Archived(time.Now()) || time.Now().Before(StartAt(it)) {
			continue
		}
		out = append(out, it.Task)
	}
	return out
}

// dueText descreve o prazo em relação a agora: "em 3 h", "amanhã 23:59", "atrasada há 2 dias".
func dueText(due, now time.Time) string {
	if due.IsZero() {
		return "sem prazo"
	}
	left := due.Sub(now)
	switch {
	case left < -48*time.Hour:
		return fmt.Sprintf("atrasada há %d dias", int(-left.Hours()/24))
	case left < -time.Hour:
		return fmt.Sprintf("atrasada há %d h", int(-left.Hours()))
	case left <= 0:
		return "prazo acabou de vencer"
	case left < time.Hour:
		return fmt.Sprintf("em %d min", int(left.Minutes())+1)
	case left < 12*time.Hour:
		return fmt.Sprintf("em %d h", int(left.Hours()+0.5))
	}
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()) }
	switch days := int(day(due).Sub(day(now)).Hours()/24 + 0.5); {
	case days == 0:
		return "hoje " + due.Format("15:04")
	case days == 1:
		return "amanhã " + due.Format("15:04")
	case days < 7:
		return strings.ToLower(weekdays[due.Weekday()]) + " " + due.Format("15:04")
	}
	return due.Format("02/01 15:04")
}

var weekdays = [...]string{"Domingo", "Segunda", "Terça", "Quarta", "Quinta", "Sexta", "Sábado"}

// DueText é o dueText em relação a agora, para as interfaces.
func DueText(due time.Time) string { return dueText(due, time.Now()) }

// CheckDeadlines only reads local state: network/auth failures cannot stop the clock.
func (e *Engine) CheckDeadlines() {
	cfg, _ := config.Load()
	runs := map[string]*ai.AutoTaskRecord{}
	for _, rec := range ai.ListAutoRecords() {
		runs[rec.TaskID] = rec
	}
	var fresh []Event
	var open, decide []string
	Mutate(func(st *State) {
		before := st.Seq
		remind(st)
		if st.Baselined {
			askStart(st, runs, time.Now())
			open = planDelivery(st, runs, cfg)
			decide = st.decide
		}
		for _, ev := range st.Events {
			if ev.Seq > before {
				fresh = append(fresh, ev)
			}
		}
	})
	for _, ev := range fresh {
		e.logf("%s — %s", ev.Title, ev.Subtitle)
	}
	for _, id := range decide {
		if err := openDecide(id); err != nil {
			e.logf("não abri as decisões de %s: %v", id, err)
		}
	}
	for _, id := range open {
		if err := openDelivery(id); err != nil {
			Mutate(func(st *State) {
				if it := st.Tasks[id]; it != nil {
					it.AutoOpened = time.Time{}
				}
			})
			Delivered(id, false, "não consegui abrir o Classroom: "+err.Error())
		}
	}
	e.publish()
	if cfg.VigiarNotify {
		flushNotifications(notify.Send)
	}
}
