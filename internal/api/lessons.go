package api

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Aula é uma aula lançada pelo professor (minhas-aulas): conteúdo e faltas do dia.
type Aula struct {
	ID         int    `json:"id"`
	Etapa      string `json:"etapa"`
	Conteudo   string `json:"conteudo"`
	Data       string `json:"data"` // normalizada para yyyy-mm-dd
	QtdAulas   Num    `json:"qtd_aulas"`
	Faltas     Num    `json:"faltas"`
	Disciplina string `json:"disciplina"`
}

func (a Aula) Day() (time.Time, bool) { return ParseDay(a.Data) }
func (a Aula) Lessons() int           { return int(a.QtdAulas.V) }
func (a Aula) Absences() int          { return int(a.Faltas.V) }

// MatchesDiary: a aula pertence à disciplina quando a sigla ou o nome batem.
func (a Aula) MatchesDiary(d Diary) bool {
	if s := d.Disciplina.Sigla; s != "" && strings.Contains(a.Disciplina, s) {
		return true
	}
	return strings.EqualFold(CleanName(a.Disciplina), d.Nome())
}

// Calendar é o calendário acadêmico do período.
type Calendar struct {
	Descricao string `json:"descricao"`
	Inicio    string `json:"data_inicio"`
	Fim       string `json:"data_fim"`
}

func (c *Calendar) Start() (time.Time, bool) { return ParseDay(c.Inicio) }
func (c *Calendar) End() (time.Time, bool)   { return ParseDay(c.Fim) }

// Frequency é o total oficial de frequência do período (vale mais que a soma das aulas lançadas).
type Frequency struct {
	TotalAulas  Num `json:"total_aulas"`
	TotalFaltas Num `json:"total_faltas"`
	TotalAbonos Num `json:"total_abonos"`
	Percentual  Num `json:"percentual_frequencia"`
}

// ParseDay lê "yyyy-mm-dd", "dd/mm/yyyy" ou timestamp ISO; devolve meia-noite local.
func ParseDay(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) >= 10 && s[4] == '-' {
		if t, err := time.ParseInLocation("2006-01-02", s[:10], time.Local); err == nil {
			return t, true
		}
	}
	if len(s) >= 10 && s[2] == '/' {
		if t, err := time.ParseInLocation("02/01/2006", s[:10], time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func (c *Client) GetCalendar(ano, periodo int) (*Calendar, error) {
	var cal Calendar
	if err := c.get(fmt.Sprintf("/api/ensino/meu-calendario-academico/%d/%d/", ano, periodo), &cal); err != nil {
		return nil, err
	}
	return &cal, nil
}

func (c *Client) GetFrequency(ano, periodo int) (*Frequency, error) {
	var f Frequency
	if err := c.get(fmt.Sprintf("/api/ensino/frequencia-periodo-letivo/%d/%d/", ano, periodo), &f); err != nil {
		return nil, err
	}
	return &f, nil
}

// GetLessons busca as aulas lançadas de cada mês entre `from` e hoje, em paralelo.
func (c *Client) GetLessons(from time.Time) ([]Aula, error) {
	now := time.Now()
	first := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.Local)
	if limit := time.Date(now.Year(), now.Month()-8, 1, 0, 0, 0, 0, time.Local); first.Before(limit) {
		first = limit
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		all  []Aula
		fail error
		sem  = make(chan struct{}, 4)
	)
	for m := first; !m.After(now); m = m.AddDate(0, 1, 0) {
		wg.Add(1)
		go func(y, mo int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			list, err := getAll[Aula](c, fmt.Sprintf("/api/ensino/minhas-aulas/%d/%d/", y, mo))
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if fail == nil {
					fail = err
				}
				return
			}
			all = append(all, list...)
		}(m.Year(), int(m.Month()))
	}
	wg.Wait()
	for i := range all {
		if d, ok := ParseDay(all[i].Data); ok {
			all[i].Data = d.Format("2006-01-02")
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Data < all[j].Data })
	if len(all) == 0 && fail != nil {
		return nil, fail
	}
	return all, nil
}
