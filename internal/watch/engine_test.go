package watch

import (
	"testing"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
)

func task(id string, due time.Time) api.Task {
	return api.Task{ID: id, Title: "Atividade " + id, Course: "Banco de Dados", CourseID: "c1", Kind: api.KindCode, State: api.StatePending, Due: due}
}

func kinds(st *State) []string {
	var out []string
	for _, ev := range st.Events {
		out = append(out, ev.Kind)
	}
	return out
}

func lastKind(st *State) string {
	if len(st.Events) == 0 {
		return ""
	}
	return st.Events[len(st.Events)-1].Kind
}

// A primeira sincronização só registra o que já existia: nada de evento nem de auto-resolução.
func TestFirstSyncIsBaseline(t *testing.T) {
	t.Setenv("SUPACO_DIR", t.TempDir())
	st := emptyState()
	applyCourse(st, "c1", []api.Task{task("a", time.Time{}), task("b", time.Now().Add(2*time.Hour))})
	remind(st)
	st.Baselined = true

	if len(st.Events) != 0 {
		t.Fatalf("a primeira sincronização gerou eventos: %v", kinds(st))
	}
	if !st.Tasks["a"].Baseline || st.Tasks["b"].Reminded != "3h" {
		t.Errorf("baseline=%v reminded=%q", st.Tasks["a"].Baseline, st.Tasks["b"].Reminded)
	}
	if got := pickDispatch(st, &config.Config{VigiarAutoResolve: true}); len(got) != 0 {
		t.Errorf("atividades antigas não devem ser resolvidas sozinhas: %v", got)
	}
}

func TestTransitionsBecomeEvents(t *testing.T) {
	t.Setenv("SUPACO_DIR", t.TempDir())
	st := emptyState()
	st.Baselined = true
	due := time.Now().Add(72 * time.Hour)

	applyCourse(st, "c1", []api.Task{task("a", due)})
	if lastKind(st) != EvNew || st.Tasks["a"].Baseline {
		t.Fatalf("atividade nova: eventos=%v", kinds(st))
	}

	moved := task("a", due.Add(24*time.Hour))
	applyCourse(st, "c1", []api.Task{moved})
	if lastKind(st) != EvUpdated {
		t.Errorf("prazo alterado: eventos=%v", kinds(st))
	}

	turned := moved
	turned.State = api.StateTurnedIn
	applyCourse(st, "c1", []api.Task{turned})
	if lastKind(st) != EvTurnedIn {
		t.Errorf("entrega: eventos=%v", kinds(st))
	}

	grade := 9.5
	graded := turned
	graded.State, graded.Grade, graded.MaxPoints = api.StateReturned, &grade, 10
	applyCourse(st, "c1", []api.Task{graded})
	if ev := st.Events[len(st.Events)-1]; ev.Kind != EvGraded || ev.Subtitle != "Banco de Dados · 9.5/10" {
		t.Errorf("nota: %+v", ev)
	}

	// repetir o mesmo retrato não gera nada
	n := len(st.Events)
	applyCourse(st, "c1", []api.Task{graded})
	if len(st.Events) != n {
		t.Errorf("retrato repetido gerou eventos: %v", kinds(st)[n:])
	}

	// o que o professor apaga some
	applyCourse(st, "c1", nil)
	if len(st.Tasks) != 0 {
		t.Errorf("atividade apagada continuou no estado")
	}
}

func TestRemindOncePerThreshold(t *testing.T) {
	st := emptyState()
	st.Baselined = true
	st.Tasks["a"] = &Item{Task: task("a", time.Now().Add(20*time.Hour))}

	remind(st)
	remind(st)
	if len(st.Events) != 1 || st.Tasks["a"].Reminded != "24h" {
		t.Fatalf("lembrete de 24 h: eventos=%v", kinds(st))
	}
	st.Tasks["a"].Due = time.Now().Add(2 * time.Hour)
	remind(st)
	remind(st)
	if len(st.Events) != 2 || st.Tasks["a"].Reminded != "3h" {
		t.Errorf("lembrete de 3 h: eventos=%v", kinds(st))
	}
}

func TestDispatchPolicy(t *testing.T) {
	t.Setenv("SUPACO_DIR", t.TempDir())
	st := emptyState()
	st.Baselined = true
	code, quiz, ignored, skipped := task("code", time.Time{}), task("quiz", time.Time{}), task("ign", time.Time{}), task("skip", time.Time{})
	quiz.Kind = api.KindQuiz
	skipped.Course = "Inglês"
	applyCourse(st, "c1", []api.Task{code, quiz, ignored, skipped})
	st.Tasks["ign"].Ignored = true

	cfg := &config.Config{VigiarAutoResolve: true, VigiarIgnoreCourses: []string{"inglês"}}
	if got := pickDispatch(st, cfg); len(got) != 0 {
		t.Errorf("acabou de chegar: quem começa é a pessoa, mas já escolheu %v", got)
	}
	for _, it := range st.Tasks {
		it.FirstSeen = time.Now().Add(-3 * 24 * time.Hour) // sem prazo: passou dos 2 dias
	}
	got := pickDispatch(st, cfg)
	if len(got) != 1 || got[0].ID != "code" {
		t.Errorf("só a atividade de código deveria ser resolvida sozinha, veio %v", got)
	}
	cfg.VigiarAutoResolve = false
	if got := pickDispatch(st, cfg); len(got) != 0 {
		t.Errorf("auto-resolver desligado ainda escolheu %v", got)
	}
	if n := len(st.Pending()); n != 3 {
		t.Errorf("a ignorada deveria sair das pendentes: %d", n)
	}
}

func TestNextDelay(t *testing.T) {
	day := time.Date(2026, 10, 5, 15, 0, 0, 0, time.Local)
	night := time.Date(2026, 10, 5, 2, 0, 0, 0, time.Local)
	cases := []struct {
		name  string
		cfg   *config.Config
		fails int
		now   time.Time
		want  time.Duration
	}{
		{"de dia, padrão", &config.Config{}, 0, day, 5 * time.Minute},
		{"de madrugada espaça", &config.Config{}, 0, night, 30 * time.Minute},
		{"intervalo escolhido à mão vale sempre", &config.Config{VigiarInterval: "2m"}, 0, night, 2 * time.Minute},
		{"primeira falha", &config.Config{}, 1, day, 30 * time.Second},
		{"terceira falha", &config.Config{}, 3, day, 2 * time.Minute},
		{"recuo tem teto", &config.Config{}, 40, day, 30 * time.Minute},
	}
	for _, c := range cases {
		if got := nextDelay(c.cfg, c.fails, c.now); got != c.want {
			t.Errorf("%s: %v, esperado %v", c.name, got, c.want)
		}
	}
}

func TestDueText(t *testing.T) {
	now := time.Date(2026, 10, 5, 15, 0, 0, 0, time.Local) // segunda-feira
	cases := map[string]time.Time{
		"sem prazo":          {},
		"em 30 min":          now.Add(29*time.Minute + 30*time.Second),
		"em 3 h":             now.Add(3 * time.Hour),
		"amanhã 23:59":       time.Date(2026, 10, 6, 23, 59, 0, 0, time.Local),
		"quinta 08:00":       time.Date(2026, 10, 8, 8, 0, 0, 0, time.Local),
		"20/10 23:59":        time.Date(2026, 10, 20, 23, 59, 0, 0, time.Local),
		"atrasada há 5 h":    now.Add(-5 * time.Hour),
		"atrasada há 3 dias": now.Add(-80 * time.Hour),
	}
	for want, due := range cases {
		if got := dueText(due, now); got != want {
			t.Errorf("dueText = %q, esperado %q", got, want)
		}
	}
}
