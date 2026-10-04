package zueira

import (
	"testing"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
)

func diary(faltas, ch int) api.Diary {
	return api.Diary{
		ID:         1,
		Disciplina: api.DiaryDisciplina{Descricao: "Banco de Dados", Sigla: "TEC.1"},
		Horarios:   []api.DiaryHorario{{Dia: "Quarta", Horario: "13:00 - 13:45"}, {Dia: "Quarta", Horario: "13:45 - 14:30"}},
		Boletim:    &api.BoletimEntry{CodigoDiario: "1", Disciplina: "TEC.1 - Banco de Dados", CargaHoraria: ch, NumeroFaltas: faltas, QuantidadeAvaliacoes: 2, Situacao: "Cursando"},
	}
}

func target(d api.Diary, now time.Time) Target {
	ts := Upcoming([]api.Diary{d}, now, 1)
	return ts[0]
}

// quarta-feira 08:00, a aula é às 13:00
var now = time.Date(2025, 10, 1, 8, 0, 0, 0, time.Local)

func TestVerdicts(t *testing.T) {
	cases := []struct {
		name       string
		faltas, ch int
		want       Verdict
	}{
		{"estourou", 20, 60, Estourou}, // limite 15
		{"zerou", 14, 60, Zerou},       // sobra 1, custa 2
		{"folga", 0, 80, Pode},         // limite 20, sobra 20
	}
	for _, c := range cases {
		d := diary(c.faltas, c.ch)
		got := Decide(target(d, now), Ctx{Diaries: []api.Diary{d}, Now: now})
		if got.Verdict != c.want {
			t.Errorf("%s: %v (score %d, %+v)", c.name, got.Verdict, got.Score, got.Factors)
		}
	}
}

func TestUpcomingCostAndSay(t *testing.T) {
	d := diary(0, 80)
	tg := target(d, now)
	if tg.Lessons != 2 || tg.When != "hoje" || tg.Start != "13:00" || tg.End != "14:30" {
		t.Fatalf("%+v", tg)
	}
	dec := Decide(tg, Ctx{Diaries: []api.Diary{d}, Now: now})
	line, meme := Say(dec, now, 0, Seen{})
	if line == "" || Captions[meme] == "" {
		t.Fatalf("line=%q meme=%q", line, meme)
	}
	// determinístico no mesmo dia, varia com roll
	l2, _ := Say(dec, now, 0, Seen{})
	if l2 != line {
		t.Error("mesma entrada deve dar a mesma frase")
	}
}

func TestExamBlocks(t *testing.T) {
	d := diary(0, 80)
	ev := []api.Evaluation{{Sigla: "A1", Data: "2025-10-02", Diario: "TEC.1 - Banco de Dados"}}
	dec := Decide(target(d, now), Ctx{Diaries: []api.Diary{d}, Now: now, Evals: ev})
	found := false
	for _, f := range dec.Factors {
		if f.Reason == Prova {
			found = true
		}
	}
	if !found {
		t.Errorf("avaliação amanhã deveria pesar: %+v", dec.Factors)
	}
}
