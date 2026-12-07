package watch

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/config"
)

// Entrega planejada. A resolução começa quando a pessoa manda (ou sozinha na metade do prazo,
// ver StartAt), e a entrega não sai logo depois: há uma data recomendada (proporcional ao
// prazo, só notificação) e, a 2 h do prazo, a ilha fica fixa perguntando se é para enviar.
// Sem resposta, a 30 min do prazo o supaco abre a atividade no Chrome da escola e envia
// sozinho; se a conferência achar problema grave, para antes do Entregar para revisão.

// Fases do pedido de entrega, em ordem.
const (
	AskNone    = ""
	AskRec     = "rec" // chegou a data recomendada
	AskDue     = "due" // 2 h antes: a ilha fica fixa perguntando
	AskOverdue = "overdue"
	AskLast    = "last" // 30 min antes: envia sozinho se ninguém respondeu
)

var askOrder = map[string]int{AskNone: 0, AskRec: 1, AskDue: 2, AskLast: 3, AskOverdue: 4}

// Eventos da entrega.
const (
	EvDeliverRec  = "deliver_rec"  // hora recomendada de entregar
	EvDeliverDue  = "deliver_due"  // dia do prazo: Enviar / Revisar e enviar
	EvDeliverOpen = "deliver_open" // última hora: abriu sozinho
	EvDeliverOK   = "deliver_ok"   // entrega confirmada no Classroom
	EvDeliverFail = "deliver_fail" // não confirmou ou a conferência barrou
)

// RecommendedAt calcula quando entregar: ~60% do caminho entre a postagem e o prazo, com pelo
// menos 2 dias depois de chegar e 1 dia antes do prazo, à noite (20h). Se a resolução terminou
// depois disso, espera meio dia para não entregar logo depois de fazer. Zero = sem prazo.
func RecommendedAt(posted, due, finished time.Time) time.Time {
	if due.IsZero() {
		return time.Time{}
	}
	if posted.IsZero() || !posted.Before(due) {
		posted = due.Add(-72 * time.Hour)
	}
	span := due.Sub(posted)
	rec := posted.Add(time.Duration(float64(span) * 0.6))
	if min := posted.Add(48 * time.Hour); rec.Before(min) {
		rec = min
	}
	if max := due.Add(-24 * time.Hour); rec.After(max) {
		rec = max
	}
	// à noite, horário em que se entrega de verdade
	rec = time.Date(rec.Year(), rec.Month(), rec.Day(), 20, 0, 0, 0, rec.Location())
	if !finished.IsZero() && rec.Before(finished.Add(12*time.Hour)) {
		rec = finished.Add(12 * time.Hour)
	}
	// prazo curto: nunca depois do pedido do dia do prazo
	if ask := DueAskAt(due); rec.After(ask) {
		rec = ask
	}
	// prazo no mesmo dia em que chegou: o único momento de entregar é o pedido do dia
	if rec.Before(posted) {
		rec = DueAskAt(due)
		if rec.Before(posted) {
			rec = posted
		}
	}
	return rec
}

// PinBefore e SendBefore: quanto antes do prazo a ilha fica fixa e quando o envio sai sozinho.
const (
	PinBefore  = 2 * time.Hour
	SendBefore = 30 * time.Minute
)

// DueAskAt é quando a ilha passa a ficar fixa perguntando se é para enviar.
func DueAskAt(due time.Time) time.Time { return due.Add(-PinBefore) }

// LastCallAt é quando o supaco envia sozinho se ninguém respondeu.
func LastCallAt(due time.Time) time.Time { return due.Add(-SendBefore) }

// AskAt diz em que fase o pedido está agora (para quem já tem algo pronto para entregar).
func AskAt(rec, due, now time.Time) string {
	switch {
	case due.IsZero():
		return AskNone
	case !now.Before(due):
		return AskOverdue
	case !now.Before(LastCallAt(due)):
		return AskLast
	case !now.Before(DueAskAt(due)):
		return AskDue
	case !rec.IsZero() && !now.Before(rec):
		return AskRec
	}
	return AskNone
}

// Ready diz se a resolução deixou algo pronto para entregar (ver ready).
func Ready(rec *ai.AutoTaskRecord) bool { return ready(rec) }

// ready diz se a atividade tem algo pronto para entregar (resolução concluída com entrega/).
func ready(rec *ai.AutoTaskRecord) bool {
	if rec == nil || rec.Active() || rec.Status != ai.StatusCompleted || rec.RepoDir == "" {
		return false
	}
	docs, code := ai.DeliveryPlan(rec.RepoDir, rec.Folder)
	return len(docs) > 0 || code
}

func posted(it *Item) time.Time {
	if !it.Created.IsZero() {
		return it.Created
	}
	return it.FirstSeen
}

// planDelivery avança as fases do pedido de entrega e devolve o que deve abrir sozinho agora.
func planDelivery(st *State, runs map[string]*ai.AutoTaskRecord, cfg *config.Config) (open []string) {
	return planDeliveryAt(st, runs, cfg, time.Now())
}

func planDeliveryAt(st *State, runs map[string]*ai.AutoTaskRecord, cfg *config.Config, now time.Time) (open []string) {
	for _, it := range st.Pending() {
		rec := runs[it.ID]
		if !it.Pending() || it.Ignored || it.Due.IsZero() || !ready(rec) {
			continue
		}
		recAt := RecommendedAt(posted(it), it.Due, rec.FinishedAt)
		ask := AskAt(recAt, it.Due, now)
		// A snoozed last call remains eligible after the snooze ends.
		if ask == AskLast && !cfg.EntregaNaoAbrir && !now.Before(it.Snooze) && it.AutoOpened.IsZero() {
			it.AutoOpened = now
			open = append(open, it.ID)
		}
		if askOrder[ask] <= askOrder[it.Asked] {
			continue
		}
		it.Asked = ask
		left := dueText(it.Due, now)
		switch ask {
		case AskRec:
			st.push(EvDeliverRec, it.ID, it.Title, it.Course+" · bom dia para entregar · prazo "+left)
		case AskDue:
			if n := ai.PendingDecisions(rec.RepoDir, rec.Folder); n > 0 {
				st.decide = append(st.decide, it.ID)
				st.push(EvDeliverDue, it.ID, it.Title, fmt.Sprintf("%s · prazo %s · %d pergunta(s) antes de enviar", it.Course, left, n))
			} else {
				st.push(EvDeliverDue, it.ID, it.Title, it.Course+" · prazo "+left+" · enviar agora?")
			}
		case AskOverdue:
			// The ordinary deadline reminder emits the overdue event once.
		case AskLast:
			if !cfg.EntregaNaoAbrir && !now.Before(it.Snooze) {
				st.push(EvDeliverOpen, it.ID, it.Title, it.Course+" · prazo "+left+" · enviando sozinho")
			} else {
				st.push(EvDeliverDue, it.ID, it.Title, it.Course+" · última hora: prazo "+left)
			}
		}
	}
	return open
}

// openDelivery roda `supaco entregar <id> --enviar` em segundo plano: anexa e clica em Entregar.
// A conferência de `entregar` troca para revisão (para antes do Entregar) se achar algo grave.
func openDelivery(id string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	logDir := filepath.Join(config.Dir(), "logs")
	_ = os.MkdirAll(logDir, 0755)
	out, _ := os.OpenFile(filepath.Join(logDir, "entrega-auto.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	cmd := exec.Command(self, "entregar", id, "--auto", "--enviar")
	cmd.Stdout, cmd.Stderr = out, out
	if out != nil {
		fmt.Fprintf(out, "\n=== %s · abrindo entrega de %s\n", time.Now().Format("02/01 15:04"), id)
	}
	if err := cmd.Start(); err != nil {
		if out != nil {
			out.Close()
		}
		return err
	}
	go func() {
		_ = cmd.Wait()
		if out != nil {
			out.Close()
		}
	}()
	return nil
}

// openDecide abre, numa janela de terminal, a conversa com as perguntas pendentes.
func openDecide(id string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return exec.Command(self, "vigiar", "decidir", id).Start()
}

// Snooze adia o pedido de entrega da atividade (o botão "Depois" da ilha).
func Snooze(id string, d time.Duration) (found bool) {
	Mutate(func(st *State) {
		if it := st.Tasks[id]; it != nil {
			now := time.Now()
			until := now.Add(d)
			// Never snooze through the deadline.
			if now.Before(it.Due) && until.After(it.Due) {
				until = it.Due
			}
			it.Snooze, found = until, true
		}
	})
	Publish()
	return found
}

// Delivered registra o resultado de uma entrega feita pelo supaco.
func Delivered(id string, ok bool, detail string) {
	Mutate(func(st *State) {
		it := st.Tasks[id]
		title, course := id, ""
		if it != nil {
			title, course = it.Title, it.Course
			it.Snooze = time.Time{}
		}
		if ok {
			st.push(EvDeliverOK, id, title, course+" · entrega confirmada no Classroom")
		} else {
			st.push(EvDeliverFail, id, title, course+" · "+detail)
		}
	})
	Publish()
}
