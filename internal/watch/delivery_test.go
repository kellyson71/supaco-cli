package watch

import (
	"testing"
	"time"
)

func at(day, hour, min int) time.Time {
	return time.Date(2026, 11, day, hour, min, 0, 0, time.Local)
}

func TestRecommendedAt(t *testing.T) {
	cases := []struct {
		name                string
		posted, due, finish time.Time
		want                time.Time
	}{
		// prazo de 14 dias: ~60% do caminho, à noite
		{"duas semanas", at(1, 10, 0), at(15, 23, 59), time.Time{}, at(10, 20, 0)},
		// prazo de 3 dias: pelo menos 2 dias depois de chegar
		{"três dias", at(1, 10, 0), at(4, 23, 59), time.Time{}, at(3, 20, 0)},
		// terminou tarde: espera meio dia depois de fazer
		{"resolvida tarde", at(1, 10, 0), at(15, 23, 59), at(10, 9, 0), at(10, 21, 0)},
		// prazo curtíssimo: nunca depois do pedido do dia do prazo
		{"um dia", at(1, 8, 0), at(2, 12, 0), time.Time{}, at(1, 20, 0)},
		// postada no fim do dia do prazo: entrega no pedido do dia
		{"mesmo dia", at(2, 9, 0), at(2, 23, 59), time.Time{}, at(2, 21, 59)},
	}
	for _, c := range cases {
		if got := RecommendedAt(c.posted, c.due, c.finish); !got.Equal(c.want) {
			t.Errorf("%s: %v, esperado %v", c.name, got.Format("02 15:04"), c.want.Format("02 15:04"))
		}
	}
}

func TestDueAskAndPhases(t *testing.T) {
	due := at(15, 23, 59)
	if got := DueAskAt(due); !got.Equal(at(15, 21, 59)) {
		t.Errorf("fixa 2 h antes: %v", got)
	}
	if got := LastCallAt(due); !got.Equal(at(15, 23, 29)) {
		t.Errorf("envia 30 min antes: %v", got)
	}
	rec := at(10, 20, 0)
	for _, c := range []struct {
		now  time.Time
		want string
	}{
		{at(5, 12, 0), AskNone},
		{at(11, 8, 0), AskRec},
		{at(15, 21, 0), AskRec},    // dia do prazo, mas ainda longe: só a recomendação
		{at(15, 22, 30), AskDue},   // a 2 h: fixa
		{at(15, 23, 40), AskLast},  // a 30 min: envia
		{at(16, 1, 0), AskOverdue}, // permanece até confirmação ou decisão explícita
	} {
		if got := AskAt(rec, due, c.now); got != c.want {
			t.Errorf("%s: %q, esperado %q", c.now.Format("02 15:04"), got, c.want)
		}
	}
}
