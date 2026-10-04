// Package cache guarda cada recurso do SUAP com seu próprio prazo.
//
// Estratégia stale-while-revalidate: dados vencidos continuam disponíveis para exibir na hora
// (a UI mostra o que tem e atualiza em segundo plano), e só somem quando passam de MaxAge.
// O cache é separado por matrícula, então trocar de conta não mistura dados.
package cache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
)

const version = 3

// TTL: depois disso o dado é considerado "velho" e deve ser atualizado.
// MaxAge: depois disso nem como fallback offline vale mais.
var (
	TTLAcademic    = 24 * time.Hour
	TTLPeriods     = 24 * time.Hour
	TTLDiaries     = 6 * time.Hour // horários/professores quase não mudam
	TTLBoletim     = 15 * time.Minute
	TTLCompletion  = 12 * time.Hour
	TTLMessages    = 5 * time.Minute
	TTLEvaluations = 30 * time.Minute
	TTLTasks       = 10 * time.Minute
	TTLStages      = 30 * time.Minute
	TTLLessons     = 20 * time.Minute
	TTLCalendar    = 24 * time.Hour

	MaxAge = 30 * 24 * time.Hour
)

type Entry[T any] struct {
	At   time.Time `json:"at"`
	Data T         `json:"data"`
}

func (e *Entry[T]) Fresh(ttl time.Duration) bool {
	return e != nil && !e.At.IsZero() && time.Since(e.At) < ttl
}

func (e *Entry[T]) Usable() bool {
	return e != nil && !e.At.IsZero() && time.Since(e.At) < MaxAge
}

type Cache struct {
	Version   int    `json:"version"`
	Matricula string `json:"matricula"`
	Semestre  string `json:"semestre"`

	Academic    *Entry[*api.AcademicData]        `json:"academic,omitempty"`
	Periods     *Entry[[]api.Period]             `json:"periods,omitempty"`
	Diaries     *Entry[[]api.Diary]              `json:"diaries,omitempty"`
	Boletim     *Entry[[]api.BoletimEntry]       `json:"boletim,omitempty"`
	Stages      *Entry[map[string][]api.Partial] `json:"stages,omitempty"`
	Completion  *Entry[*api.CompletionReqs]      `json:"completion,omitempty"`
	Messages    *Entry[*api.MessagesResponse]    `json:"messages,omitempty"`
	Evaluations *Entry[[]api.Evaluation]         `json:"evaluations,omitempty"`
	Tasks       *Entry[[]api.Task]               `json:"tasks,omitempty"`
	Shifts      *Entry[[]api.Shift]              `json:"shifts,omitempty"`
	Lessons     *Entry[[]api.Aula]               `json:"lessons,omitempty"`
	Calendar    *Entry[*api.Calendar]            `json:"calendar,omitempty"`
	Frequency   *Entry[*api.Frequency]           `json:"frequency,omitempty"`
}

var mu sync.Mutex

func path() string { return filepath.Join(config.Dir(), "cache.json") }

// Load lê o cache da matrícula informada. Nunca devolve nil.
func Load(matricula string) *Cache {
	mu.Lock()
	defer mu.Unlock()
	return load(matricula)
}

func load(matricula string) *Cache {
	empty := &Cache{Version: version, Matricula: matricula}
	data, err := os.ReadFile(path())
	if err != nil {
		return empty
	}
	var c Cache
	if json.Unmarshal(data, &c) != nil || c.Version != version || (matricula != "" && c.Matricula != matricula) {
		return empty
	}
	return &c
}

// Update aplica a alteração sobre o que está em disco e grava de forma atômica.
// Assim, processos/goroutines que atualizam recursos diferentes não sobrescrevem um ao outro.
func Update(matricula string, fn func(c *Cache)) *Cache {
	mu.Lock()
	defer mu.Unlock()
	c := load(matricula)
	c.Matricula = matricula
	fn(c)
	save(c)
	return c
}

func save(c *Cache) {
	dir := filepath.Dir(path())
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	data, err := json.Marshal(c)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "cache-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return
	}
	tmp.Close()
	os.Chmod(tmp.Name(), 0600)
	os.Rename(tmp.Name(), path())
}

func Invalidate() { os.Remove(path()) }

// MarkStale zera os horários de gravação para forçar a atualização na próxima carga,
// mantendo os dados antigos visíveis enquanto a rede responde.
func MarkStale(matricula string) {
	Update(matricula, func(c *Cache) {
		if c.Academic != nil {
			c.Academic.At = time.Time{}
		}
		if c.Periods != nil {
			c.Periods.At = time.Time{}
		}
		if c.Diaries != nil {
			c.Diaries.At = time.Time{}
		}
		if c.Boletim != nil {
			c.Boletim.At = time.Time{}
		}
		if c.Stages != nil {
			c.Stages.At = time.Time{}
		}
		if c.Completion != nil {
			c.Completion.At = time.Time{}
		}
		if c.Messages != nil {
			c.Messages.At = time.Time{}
		}
		if c.Evaluations != nil {
			c.Evaluations.At = time.Time{}
		}
		if c.Tasks != nil {
			c.Tasks.At = time.Time{}
		}
		if c.Lessons != nil {
			c.Lessons.At = time.Time{}
		}
	})
}

func New[T any](v T) *Entry[T] { return &Entry[T]{At: time.Now(), Data: v} }

// Oldest devolve a hora da atualização mais antiga entre os recursos principais.
func (c *Cache) Updated() time.Time {
	var newest time.Time
	for _, t := range []time.Time{entryAt(c.Boletim), entryAt(c.Diaries), entryAt(c.Academic)} {
		if t.After(newest) {
			newest = t
		}
	}
	return newest
}

func entryAt[T any](e *Entry[T]) time.Time {
	if e == nil {
		return time.Time{}
	}
	return e.At
}
