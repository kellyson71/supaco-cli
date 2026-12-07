// Package watch é o monitor de atividades do Classroom.
//
// Em vez de baixar tudo a cada ciclo, ele sonda cada turma com uma consulta de poucos
// bytes e só sincroniza a turma que mudou. O que descobre vira eventos (atividade nova,
// nota lançada, prazo chegando) e um retrato público em island.json, regravado apenas
// quando algo muda: a Dynamic Island lê esse arquivo por inotify, sem polling.
package watch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
)

const stateVersion = 1

// Situação da sessão do Google.
const (
	AuthOK       = "ok"
	AuthExpired  = "expired"  // o Google recusou o refresh token: precisa de novo login
	AuthUnlinked = "unlinked" // nenhuma conta conectada
)

// Tipos de evento.
const (
	EvNew       = "new"       // atividade nova
	EvUpdated   = "updated"   // o professor mudou o prazo ou o enunciado
	EvDueSoon   = "due_soon"  // prazo em 24 h ou em 3 h
	EvTurnedIn  = "turned_in" // entrega detectada
	EvGraded    = "graded"    // nota lançada
	EvReturned  = "returned"  // devolvida sem nota
	EvStarted   = "started"   // resolução com IA começou
	EvDone      = "done"      // resolução concluída
	EvFailed    = "failed"    // resolução falhou
	EvAsking    = "asking"    // a resolução parou esperando resposta da pessoa
	EvAuth      = "auth"      // sessão do Google caiu
	EvReconnect = "reconnect" // sessão do Google voltou
)

// Item é uma atividade acompanhada pelo monitor.
type Item struct {
	api.Task
	FirstSeen time.Time `json:"first_seen"`
	// Baseline: já existia quando o monitor começou a vigiar; avisa prazos, mas não resolve sozinho.
	Baseline bool `json:"baseline,omitempty"`
	// Reminded guarda o último lembrete de prazo enviado ("24h" ou "3h").
	Reminded string `json:"reminded,omitempty"`
	// Ignored: a pessoa disse que não vai entregar; some da lista, dos lembretes e do auto-resolve.
	Ignored bool `json:"ignored,omitempty"`
	// Asked guarda a última fase do pedido de entrega já anunciada (rec, due, last).
	Asked string `json:"asked,omitempty"`
	// Snooze: "Depois" na ilha; o pedido some até esta hora.
	Snooze     time.Time `json:"snooze,omitempty"`
	AutoOpened time.Time `json:"auto_opened,omitempty"`
	// Kept: a pessoa restaurou a atividade, então ela não vai para "Arquivadas" pelo atraso.
	Kept bool `json:"kept,omitempty"`
	// StartAsked: última fase do convite para começar já anunciada ("new", "third").
	StartAsked string `json:"start_asked,omitempty"`
}

// ArchiveAfter: atrasada há mais que isso, a atividade sai da lista principal e vai para
// "Arquivadas", mesmo resolvida (o Classroom não tira da lista o que nunca foi entregue).
const ArchiveAfter = 7 * 24 * time.Hour

// Archived diz se a atividade está arquivada pelo atraso. Restaurar (Kept) traz de volta de vez.
func (it *Item) Archived(now time.Time) bool {
	return !it.Kept && !it.Due.IsZero() && now.Sub(it.Due) > ArchiveAfter
}

type CourseState struct {
	Name     string    `json:"name"`
	Teacher  string    `json:"teacher,omitempty"`
	Link     string    `json:"link,omitempty"`
	Probe    string    `json:"probe,omitempty"`
	SyncedAt time.Time `json:"synced_at"`
	Denied   bool      `json:"denied,omitempty"`
}

type Event struct {
	Seq      int64     `json:"seq"`
	Kind     string    `json:"kind"`
	TaskID   string    `json:"task_id,omitempty"`
	Title    string    `json:"title"`
	Subtitle string    `json:"subtitle,omitempty"`
	At       time.Time `json:"at"`
}

// State é a memória do monitor entre ciclos (e entre reinícios).
type State struct {
	Version   int                     `json:"version"`
	Courses   map[string]*CourseState `json:"courses"`
	CoursesAt time.Time               `json:"courses_at"`
	Tasks     map[string]*Item        `json:"tasks"`
	Baselined bool                    `json:"baselined"`

	Auth      string    `json:"auth"`
	LastSync  time.Time `json:"last_sync"`
	NextCheck time.Time `json:"next_check"`
	LastError string    `json:"last_error,omitempty"`
	Fails     int       `json:"fails,omitempty"`
	Heartbeat time.Time `json:"heartbeat,omitempty"`
	DaemonPID int       `json:"daemon_pid,omitempty"`

	Notifications []Event `json:"notifications,omitempty"`
	Seq           int64   `json:"seq"`
	Events        []Event `json:"events,omitempty"`

	// decide: atividades cuja conversa de decisões deve abrir neste ciclo (não vai para o disco).
	decide []string

	// SuapGrades guarda as notas do boletim ("diário:etapa" → nota) para avisar as novas.
	SuapGrades map[string]string `json:"suap_grades,omitempty"`
	// SuapMsgs guarda os IDs das mensagens do SUAP já vistas (nil = ainda não leu nenhuma vez).
	SuapMsgs     []int `json:"suap_msgs,omitempty"`
	SuapMsgsRead bool  `json:"suap_msgs_read,omitempty"`
}

func statePath() string { return filepath.Join(config.Dir(), "watch.json") }

// IslandPath é o arquivo que a interface lê.
func IslandPath() string { return filepath.Join(config.Dir(), "island.json") }

func emptyState() *State {
	return &State{Version: stateVersion, Courses: map[string]*CourseState{}, Tasks: map[string]*Item{}, Auth: AuthOK}
}

// Load lê o estado do disco. Nunca devolve nil.
func Load() *State {
	data, err := os.ReadFile(statePath())
	if err != nil {
		return emptyState()
	}
	st := emptyState()
	if json.Unmarshal(data, st) != nil || st.Version != stateVersion {
		return emptyState()
	}
	if st.Courses == nil {
		st.Courses = map[string]*CourseState{}
	}
	if st.Tasks == nil {
		st.Tasks = map[string]*Item{}
	}
	return st
}

// Mutate aplica a alteração sobre o que está em disco, sob trava entre processos:
// o monitor e os workers gravam o mesmo arquivo sem perder a mudança um do outro.
func Mutate(fn func(st *State)) *State {
	defer config.Lock("watch")()
	st := Load()
	fn(st)
	if data, err := json.Marshal(st); err == nil {
		_ = config.WriteFileAtomic(statePath(), data, 0600)
	}
	return st
}

// push registra um evento; a interface mostra o mais recente uma única vez (pelo seq).
func (st *State) push(kind, taskID, title, subtitle string) {
	st.Seq++
	ev := Event{Seq: st.Seq, Kind: kind, TaskID: taskID, Title: title, Subtitle: subtitle, At: time.Now()}
	st.Events = append(st.Events, ev)
	if criticalEvent(kind) {
		// Keep only the newest undelivered alert for each task (or authentication).
		kept := st.Notifications[:0]
		for _, old := range st.Notifications {
			if old.TaskID != taskID {
				kept = append(kept, old)
			}
		}
		st.Notifications = append(kept, ev)
	}
	if len(st.Events) > 30 {
		st.Events = st.Events[len(st.Events)-30:]
	}
}

// Pending devolve as atividades por entregar (fora as ignoradas), da mais urgente para a menos.
func (st *State) Pending() []*Item { return st.pick(false) }

// Ignored devolve as atividades por entregar que a pessoa mandou ignorar.
func (st *State) Ignored() []*Item { return st.pick(true) }

func (st *State) pick(ignored bool) []*Item {
	var out []*Item
	for _, it := range st.Tasks {
		if it.Pending() && it.Ignored == ignored {
			out = append(out, it)
		}
	}
	sortItems(out)
	return out
}

// SetIgnored marca ou restaura uma atividade e republica o retrato. Devolve false se ela não existe.
// Restaurar também tira a atividade de "Arquivadas" de vez.
func SetIgnored(id string, ignored bool) (found bool) {
	Mutate(func(st *State) {
		if it := st.Tasks[id]; it != nil {
			it.Ignored, it.Kept, found = ignored, !ignored, true
		}
	})
	Publish()
	return found
}
