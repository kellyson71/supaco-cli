package watch

import (
	"testing"
	"time"

	"github.com/kellyson71/supaco-cli/internal/ai"
)

func TestStartSchedule(t *testing.T) {
	it := &Item{Task: task("a", at(13, 10, 0)), FirstSeen: at(1, 10, 0)} // 12 dias
	if got := RemindStartAt(it); !got.Equal(at(5, 10, 0)) {
		t.Errorf("1/3: %v", got.Format("02 15:04"))
	}
	if got := StartAt(it); !got.Equal(at(7, 10, 0)) {
		t.Errorf("metade: %v", got.Format("02 15:04"))
	}

	st := emptyState()
	st.Baselined = true
	st.Tasks["a"] = it
	runs := map[string]*ai.AutoTaskRecord{}
	askStart(st, runs, at(4, 10, 0))
	if len(st.Events) != 0 {
		t.Fatal("lembrou antes de 1/3")
	}
	askStart(st, runs, at(5, 11, 0))
	askStart(st, runs, at(5, 12, 0))
	if len(st.Events) != 1 || st.Events[0].Kind != EvStartAsk {
		t.Fatalf("um lembrete em 1/3, veio %v", kinds(st))
	}
	// já começou: nada de convite
	st2 := emptyState()
	st2.Tasks["a"] = &Item{Task: task("a", at(13, 10, 0)), FirstSeen: at(1, 10, 0)}
	askStart(st2, map[string]*ai.AutoTaskRecord{"a": {}}, at(5, 11, 0))
	if len(st2.Events) != 0 {
		t.Error("convidou a começar o que já está resolvendo")
	}
	_ = time.Now
}
