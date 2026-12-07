package watch

import (
	"sort"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
)

// PubClass é uma aula no quadro de horários (já com as trocas de dia aplicadas).
type PubClass struct {
	DiaryID int     `json:"diaryId"`
	Course  string  `json:"course"`
	Sigla   string  `json:"sigla,omitempty"`
	Start   string  `json:"start"` // "13:00"
	End     string  `json:"end"`
	Room    string  `json:"room,omitempty"`
	Prof    string  `json:"prof,omitempty"`
	Moved   bool    `json:"moved,omitempty"` // veio de outro dia (troca detectada pelas aulas lançadas)
	Faltas  int     `json:"faltas,omitempty"`
	Freq    float64 `json:"freq,omitempty"`
}

// PubDay é um dia da semana: 0 = domingo … 6 = sábado.
type PubDay struct {
	Weekday int        `json:"weekday"`
	Classes []PubClass `json:"classes"`
}

// schedule monta a semana a partir do cache do SUAP; não faz nenhuma chamada de rede.
func schedule(cfg *config.Config) []PubDay {
	week := make([]PubDay, 7)
	for i := range week {
		week[i] = PubDay{Weekday: i, Classes: []PubClass{}}
	}
	if cfg == nil || cfg.Matricula == "" {
		return week
	}
	snap := data.New(cfg).FromCache()
	if snap == nil {
		return week
	}
	moved := map[[2]int]bool{} // (diário, dia novo)
	for _, a := range snap.Adjustments {
		if a.Status != "ignored" {
			moved[[2]int{a.DiaryID, a.To}] = true
		}
	}
	for _, d := range snap.Diaries {
		for dia, b := range d.DayBlocks() {
			wd := api.WeekdayOf(dia)
			if wd < 0 {
				continue
			}
			c := PubClass{
				DiaryID: d.ID, Course: d.Nome(), Sigla: d.Disciplina.Sigla,
				Start: b.Start, End: b.End, Prof: d.ProfNames(), Moved: moved[[2]int{d.ID, wd}],
				Faltas: d.Disciplina.QtdFaltas, Freq: d.Disciplina.Frequencia,
			}
			if d.Local != nil {
				c.Room = d.Local.Sala
			}
			week[wd].Classes = append(week[wd].Classes, c)
		}
	}
	for i := range week {
		sort.SliceStable(week[i].Classes, func(a, b int) bool { return week[i].Classes[a].Start < week[i].Classes[b].Start })
	}
	return week
}
