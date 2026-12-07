package watch

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
)

// O retrato público: tudo que a interface precisa, já pronto para exibir e sem segredos.
// Horários vão em milissegundos (o que o JavaScript do QML usa direto).

type PubRun struct {
	Status   string `json:"status"` // running, done, failed
	Tool     string `json:"tool"`
	Phase    string `json:"phase,omitempty"`
	Step     string `json:"step,omitempty"`
	Started  int64  `json:"started"`
	Finished int64  `json:"finished,omitempty"`
	Dir      string `json:"dir,omitempty"`
	Log      string `json:"log,omitempty"`
	Error    string `json:"error,omitempty"`
	// Session: há uma conversa do Claude registrada, então dá para retomar de onde parou.
	Session     bool `json:"session,omitempty"`
	Interactive bool `json:"interactive,omitempty"`
	// Live: a sessão em segundo plano do Claude, que dá para abrir. Waiting: ela espera resposta.
	Live    bool               `json:"live,omitempty"`
	Waiting bool               `json:"waiting,omitempty"`
	Asked   []ai.AskedQuestion `json:"asked,omitempty"`
}

// PubSolved é uma linha do histórico de resoluções (inclui atividades já entregues).
type PubSolved struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Course string  `json:"course"`
	Link   string  `json:"link,omitempty"`
	Open   bool    `json:"open"` // ainda falta entregar
	Run    *PubRun `json:"run"`
}

type PubTask struct {
	Description string             `json:"description,omitempty"`
	Materials   []api.TaskMaterial `json:"materials,omitempty"`
	ID          string             `json:"id"`
	Title       string             `json:"title"`
	Course      string             `json:"course"`
	Kind        string             `json:"kind"`
	KindLabel   string             `json:"kindLabel"`
	Auto        bool               `json:"auto"`
	Due         int64              `json:"due"` // 0 = sem prazo
	Late        bool               `json:"late"`
	Link        string             `json:"link"`
	Points      float64            `json:"points,omitempty"`
	Seen        int64              `json:"seen"`
	Fresh       bool               `json:"fresh,omitempty"` // chegou depois que o monitor começou a vigiar
	Run         *PubRun            `json:"run,omitempty"`
	// Entrega planejada: pronta para entregar, data recomendada e quando a ilha pergunta.
	Ready  bool  `json:"ready,omitempty"`
	Rec    int64 `json:"rec,omitempty"`
	DueAsk int64 `json:"dueAsk,omitempty"`
	Last   int64 `json:"last,omitempty"`
	Snooze int64 `json:"snooze,omitempty"`
	Graded bool  `json:"graded,omitempty"`
	// Antes de enviar: perguntas que ficaram para a pessoa e o parecer do revisor.
	Decisions int   `json:"decisions,omitempty"`
	Reviewed  bool  `json:"reviewed,omitempty"`
	ReviewOK  bool  `json:"reviewOk,omitempty"`
	Suspicion int   `json:"suspicion,omitempty"`
	StartAt   int64 `json:"startAt,omitempty"` // quando começa sozinha, se ninguém mandar antes
}

type PubGrade struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Course string  `json:"course"`
	Grade  float64 `json:"grade"`
	Max    float64 `json:"max,omitempty"`
	At     int64   `json:"at"`
	Link   string  `json:"link"`
}

type PubEvent struct {
	Seq      int64  `json:"seq"`
	Kind     string `json:"kind"`
	TaskID   string `json:"taskId,omitempty"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	At       int64  `json:"at"`
}

type Public struct {
	V         int         `json:"v"`
	Daemon    bool        `json:"daemon"`
	Auth      string      `json:"auth"`
	Auto      bool        `json:"auto"`
	Tool      string      `json:"tool"`
	LastSync  int64       `json:"lastSync"`
	Heartbeat int64       `json:"heartbeat"`
	NextCheck int64       `json:"nextCheck"`
	Error     string      `json:"error,omitempty"`
	Tasks     []PubTask   `json:"tasks"`
	Ignored   []PubTask   `json:"ignored"`
	Archived  []PubTask   `json:"archived"` // atrasadas há mais de ArchiveAfter, sem nada pronto
	Solved    []PubSolved `json:"solved"`
	Grades    []PubGrade  `json:"grades"`
	Events    []PubEvent  `json:"events"`
	Week      []PubDay    `json:"week"` // horários de domingo (0) a sábado (6)
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func pubRun(rec *ai.AutoTaskRecord) *PubRun {
	if rec == nil {
		return nil
	}
	run := &PubRun{
		Tool: rec.ToolUsed, Phase: rec.Phase, Step: rec.Step,
		Started: ms(rec.StartedAt), Finished: ms(rec.FinishedAt),
		Log: rec.LogFile, Error: rec.Error,
		Session: rec.SessionID != "", Interactive: rec.Interactive,
		Live: rec.BgID != "", Waiting: rec.Waiting && rec.Active(), Asked: rec.Asked,
	}
	if rec.RepoDir != "" {
		run.Dir = filepath.Join(rec.RepoDir, rec.Folder)
	}
	switch {
	case rec.Active():
		run.Status = "running"
	case rec.Status == ai.StatusFailed:
		run.Status = "failed"
	default:
		run.Status = "done"
	}
	return run
}

// Snapshot monta o retrato público a partir do estado do monitor e das resoluções.
func Snapshot() *Public {
	cfg, _ := config.Load()
	st := Load()

	pub := &Public{
		V: 1, Auth: st.Auth, Auto: cfg.IsAutoResolve(), Tool: cfg.WatchTool(),
		LastSync: ms(st.LastSync), NextCheck: ms(st.NextCheck), Error: st.LastError,
		Daemon: Alive(), Heartbeat: ms(st.Heartbeat),
		Tasks: []PubTask{}, Ignored: []PubTask{}, Archived: []PubTask{}, Grades: []PubGrade{}, Events: []PubEvent{},
		Week: schedule(cfg),
	}
	if !cfg.GoogleLinked() {
		pub.Auth = AuthUnlinked
	}

	runs := map[string]*ai.AutoTaskRecord{}
	for _, rec := range ai.ListAutoRecords() {
		runs[rec.TaskID] = rec
	}
	task := func(it *Item) PubTask {
		p := PubTask{
			ID: it.ID, Title: it.Title, Course: it.Course, Description: it.Description, Materials: it.Materials,
			Kind: string(it.Kind), KindLabel: it.Kind.Label(), Auto: it.Kind.Auto(),
			Due: ms(it.Due), Late: !it.Due.IsZero() && !time.Now().Before(it.Due), Link: it.Link, Points: it.MaxPoints,
			Seen: ms(it.FirstSeen), Fresh: !it.Baseline,
			Run: pubRun(runs[it.ID]),
		}
		p.Snooze = ms(it.Snooze)
		if rec := runs[it.ID]; rec != nil {
			if rec.RepoDir != "" && !rec.Active() {
				p.Decisions = ai.PendingDecisions(rec.RepoDir, rec.Folder)
			}
			if rec.Review != nil {
				p.Reviewed, p.ReviewOK, p.Suspicion = true, rec.Review.OK(), rec.Review.Suspicion
			}
		} else if it.Kind.Auto() && !it.Baseline {
			p.StartAt = ms(StartAt(it))
		}
		if !it.Due.IsZero() {
			p.DueAsk, p.Last = ms(DueAskAt(it.Due)), ms(LastCallAt(it.Due))
		}
		if rec := runs[it.ID]; ready(rec) {
			p.Ready = true
			if !it.Due.IsZero() {
				p.Rec = ms(RecommendedAt(posted(it), it.Due, rec.FinishedAt))
				p.DueAsk, p.Last = ms(DueAskAt(it.Due)), ms(LastCallAt(it.Due))
			}
			if it.Snooze.After(time.Now()) {
				p.Snooze = ms(it.Snooze)
			}
		}
		return p
	}
	now := time.Now()
	for _, it := range st.Pending() {
		if p := task(it); it.Archived(now) {
			pub.Archived = append(pub.Archived, p)
		} else {
			pub.Tasks = append(pub.Tasks, p)
		}
	}
	for _, it := range st.Ignored() {
		pub.Ignored = append(pub.Ignored, task(it))
	}

	// histórico: tudo que já passou por uma IA, do mais recente para o mais antigo
	pub.Solved = []PubSolved{}
	for _, rec := range Solved() {
		it := st.Tasks[rec.TaskID]
		pub.Solved = append(pub.Solved, PubSolved{
			ID: rec.TaskID, Title: rec.Title, Course: rec.Course, Link: rec.Link,
			Open: it != nil && it.Pending(), Run: pubRun(rec),
		})
		if len(pub.Solved) == 15 {
			break
		}
	}

	// notas lançadas nas últimas duas semanas
	for _, it := range st.Tasks {
		if it.Grade == nil || it.Handled.IsZero() || time.Since(it.Handled) > 14*24*time.Hour {
			continue
		}
		pub.Grades = append(pub.Grades, PubGrade{
			ID: it.ID, Title: it.Title, Course: it.Course,
			Grade: *it.Grade, Max: it.MaxPoints, At: ms(it.Handled), Link: it.Link,
		})
	}
	sort.Slice(pub.Grades, func(i, j int) bool { return pub.Grades[i].At > pub.Grades[j].At })
	if len(pub.Grades) > 5 {
		pub.Grades = pub.Grades[:5]
	}

	// eventos do mais novo para o mais antigo
	for i := len(st.Events) - 1; i >= 0 && len(pub.Events) < 12; i-- {
		ev := st.Events[i]
		pub.Events = append(pub.Events, PubEvent{Seq: ev.Seq, Kind: ev.Kind, TaskID: ev.TaskID, Title: ev.Title, Subtitle: ev.Subtitle, At: ms(ev.At)})
	}
	return pub
}

// Solved devolve as resoluções encerradas (prontas ou com falha), da mais recente para a mais antiga.
func Solved() []*ai.AutoTaskRecord {
	var out []*ai.AutoTaskRecord
	for _, rec := range ai.ListAutoRecords() {
		if !rec.Active() {
			out = append(out, rec)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].FinishedAt, out[j].FinishedAt
		if a.IsZero() {
			a = out[i].StartedAt
		}
		if b.IsZero() {
			b = out[j].StartedAt
		}
		return a.After(b)
	})
	return out
}

// Publish regrava island.json somente se o conteúdo mudou: sem mudança, a interface nem acorda.
func Publish() {
	defer config.Lock("island")()
	data, err := json.Marshal(Snapshot())
	if err != nil {
		return
	}
	if old, err := os.ReadFile(IslandPath()); err == nil && bytes.Equal(old, data) {
		return
	}
	_ = config.WriteFileAtomic(IslandPath(), data, 0600)
}

// OnRecord liga as resoluções ao monitor: cada mudança de um worker vira retrato novo,
// e começo, fim e falha viram eventos. É o valor de ai.Hook.
func OnRecord(event string, rec *ai.AutoTaskRecord) {
	switch event {
	case "started":
		Mutate(func(st *State) {
			st.push(EvStarted, rec.TaskID, rec.Title, rec.Course+" · resolvendo com "+toolName(rec.ToolUsed))
		})
	case "done":
		Mutate(func(st *State) {
			st.push(EvDone, rec.TaskID, rec.Title, rec.Course+" · pronta para revisar e entregar")
		})
	case "failed":
		Mutate(func(st *State) {
			st.push(EvFailed, rec.TaskID, rec.Title, rec.Course+" · a resolução falhou")
		})
	case "waiting":
		Mutate(func(st *State) {
			st.push(EvAsking, rec.TaskID, rec.Title, rec.Course+" · o Claude quer te perguntar algo")
		})
	}
	Publish()
	if event == "done" || event == "failed" {
		// libera a vaga: o monitor pode iniciar a próxima da fila
		Poke()
	}
}

func toolName(tool string) string {
	switch tool {
	case "agy":
		return "Gemini"
	case "codex":
		return "Codex"
	}
	return "Claude"
}
