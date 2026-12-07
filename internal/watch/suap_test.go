package watch

import (
	"testing"

	"github.com/kellyson71/supaco-cli/internal/api"
)

func TestIsClassCancel(t *testing.T) {
	yes := []string{"Aula cancelada hoje", "AULAS SUSPENSAS na quinta", "Não haverá aula amanhã", "Nao teremos aula dia 12", "Cancelada a aula de EDL", "Aula remarcada para sexta", "Reposição de aula"}
	no := []string{"Nota da prova disponível", "Material da aula 3", "Lembrete: entrega do relatório"}
	for _, s := range yes {
		if !IsClassCancel(s) {
			t.Errorf("devia reconhecer: %q", s)
		}
	}
	for _, s := range no {
		if IsClassCancel(s) {
			t.Errorf("não devia reconhecer: %q", s)
		}
	}
}

func TestApplySuapMessages(t *testing.T) {
	st := emptyState()
	first := suapRead{msgsOK: true, messages: []api.Message{{ID: 1, Assunto: "Boas-vindas"}}}
	applySuap(st, first) // primeira leitura: só anota
	if len(st.Events) != 0 {
		t.Fatalf("primeira leitura não deve avisar: %+v", st.Events)
	}
	next := suapRead{msgsOK: true, messages: []api.Message{
		{ID: 1, Assunto: "Boas-vindas"},
		{ID: 2, Assunto: "Não haverá aula na quinta", Remetente: "Prof. Ana"},
		{ID: 3, Assunto: "Material novo"},
	}}
	applySuap(st, next)
	if len(st.Events) != 2 || st.Events[0].Kind != EvClassCancel || st.Events[1].Kind != EvSuapMessage {
		t.Fatalf("eventos: %+v", st.Events)
	}
	applySuap(st, next)
	if len(st.Events) != 2 {
		t.Fatalf("não deve repetir: %+v", st.Events)
	}
}
