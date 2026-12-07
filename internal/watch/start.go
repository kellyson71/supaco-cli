package watch

import (
	"time"

	"github.com/kellyson71/supaco-cli/internal/ai"
)

// Início da resolução. Atividade nova não é resolvida na hora em que chega: a ilha avisa
// "começar agora?" com o botão de começar. Sem resposta, lembra de novo em 1/3 do caminho até
// o prazo e, na metade, o supaco começa sozinho (se o auto-resolver está ligado). Daí em
// diante segue a entrega planejada (delivery.go).

// EvStartAsk é o lembrete de 1/3 do prazo para começar a atividade.
const EvStartAsk = "start_ask"

// Sem prazo, as mesmas fases em tempo fixo depois de chegar.
const (
	noDueRemind = 24 * time.Hour
	noDueStart  = 48 * time.Hour
)

// arrived é quando a atividade chegou para a pessoa (o supaco viu), e não quando o professor
// criou o rascunho.
func arrived(it *Item) time.Time {
	if !it.FirstSeen.IsZero() {
		return it.FirstSeen
	}
	return it.Created
}

// startPoint devolve o momento em que se passou a fração f do caminho entre chegar e o prazo.
func startPoint(it *Item, f float64, noDue time.Duration) time.Time {
	from := arrived(it)
	if it.Due.IsZero() {
		return from.Add(noDue)
	}
	if !from.Before(it.Due) {
		return from
	}
	return from.Add(time.Duration(float64(it.Due.Sub(from)) * f))
}

// RemindStartAt: 1/3 do caminho, o segundo convite para começar.
func RemindStartAt(it *Item) time.Time { return startPoint(it, 1.0/3, noDueRemind) }

// StartAt: metade do caminho, quando o supaco começa sozinho.
func StartAt(it *Item) time.Time { return startPoint(it, 0.5, noDueStart) }

// askStart manda o lembrete de 1/3 para o que ainda não começou.
func askStart(st *State, runs map[string]*ai.AutoTaskRecord, now time.Time) {
	for _, it := range st.Pending() {
		if it.Baseline || runs[it.ID] != nil || !it.Kind.Auto() || it.StartAsked == "third" || it.Archived(now) {
			continue
		}
		if now.Before(RemindStartAt(it)) || !now.Before(StartAt(it)) {
			continue
		}
		it.StartAsked = "third"
		sub := it.Course + " · ainda não comecei · prazo " + dueText(it.Due, now)
		if !StartAt(it).IsZero() {
			sub += " · começo sozinho " + dueText(StartAt(it), now)
		}
		st.push(EvStartAsk, it.ID, it.Title, sub)
	}
}
