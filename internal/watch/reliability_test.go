package watch

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
)

func TestOverdueReminderAndNoDuplicates(t *testing.T) {
	now := at(15, 12, 0)
	st := emptyState()
	st.Baselined = true
	st.Tasks["a"] = &Item{Task: task("a", now.Add(time.Hour))}
	remindAt(st, now)
	remindAt(st, now.Add(time.Hour))
	remindAt(st, now.Add(2*time.Hour))
	if len(st.Events) != 2 || st.Tasks["a"].Reminded != "overdue" {
		t.Fatalf("reminders: %+v", st)
	}
	st.Tasks["a"].State = api.StateTurnedIn
	remindAt(st, now.Add(3*time.Hour))
	if len(st.Events) != 2 {
		t.Fatal("delivered task reminded")
	}
}

func TestLocalRemindersSurviveDisconnectedGoogle(t *testing.T) {
	t.Setenv("SUPACO_DIR", t.TempDir())
	Mutate(func(st *State) {
		st.Baselined = true
		st.Auth = AuthExpired
		st.Tasks["a"] = &Item{Task: task("a", time.Now().Add(-time.Minute))}
	})
	e := &Engine{}
	e.CheckDeadlines()
	if st := Load(); st.Auth != AuthExpired || st.Tasks["a"].Reminded != "overdue" {
		t.Fatalf("offline deadlines: %+v", st)
	}
	// Even the early return without linked credentials must process deadlines.
	Mutate(func(st *State) { st.Tasks["a"].Reminded = "" })
	if err := e.Cycle(false); err != nil {
		t.Fatal(err)
	}
	if Load().Tasks["a"].Reminded != "overdue" {
		t.Fatal("unlinked cycle skipped deadlines")
	}
}

func TestLastCallAfterSnoozeAndDeadlineChange(t *testing.T) {
	t.Setenv("SUPACO_DIR", t.TempDir())
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "task", ai.DeliverDir), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "task", ai.DeliverDir, "main.py"), []byte("print('ok')"), 0600); err != nil {
		t.Fatal(err)
	}
	now := at(15, 23, 32) // já dentro dos 30 min, mas adiada por mais 10
	st := emptyState()
	st.Baselined = true
	it := &Item{Task: task("a", at(15, 23, 59)), Snooze: now.Add(10 * time.Minute)}
	st.Tasks["a"] = it
	runs := map[string]*ai.AutoTaskRecord{"a": {Status: ai.StatusCompleted, RepoDir: root, Folder: "task"}}
	cfg := &config.Config{}
	if ids := planDeliveryAt(st, runs, cfg, now); len(ids) != 0 {
		t.Fatal(ids)
	}
	if ids := planDeliveryAt(st, runs, cfg, now.Add(11*time.Minute)); len(ids) != 1 {
		t.Fatalf("snooze swallowed last call: %v", ids)
	}
	if ids := planDeliveryAt(st, runs, cfg, now.Add(12*time.Minute)); len(ids) != 0 {
		t.Fatalf("duplicate last call: %v", ids)
	}
	applyCourse(st, "c1", []api.Task{task("a", at(16, 23, 59))})
	if it.Asked != "" || !it.AutoOpened.IsZero() || !it.Snooze.IsZero() {
		t.Fatal("deadline change kept old delivery state")
	}
}

func TestSnoozeCannotHideDeadline(t *testing.T) {
	t.Setenv("SUPACO_DIR", t.TempDir())
	due := time.Now().Add(5 * time.Minute)
	Mutate(func(st *State) { st.Tasks["a"] = &Item{Task: task("a", due)} })
	Snooze("a", 30*time.Minute)
	if got := Load().Tasks["a"].Snooze; !got.Equal(due) {
		t.Fatalf("snooze %v past deadline %v", got, due)
	}
	Delivered("a", false, "not confirmed")
	if !Load().Tasks["a"].Snooze.IsZero() {
		t.Fatal("failed delivery still hidden")
	}
}

func TestNotificationRetriesWithoutRevivingResolvedAlerts(t *testing.T) {
	t.Setenv("SUPACO_DIR", t.TempDir())
	Mutate(func(st *State) {
		st.Tasks["a"] = &Item{Task: task("a", time.Now())}
		st.push(EvDueSoon, "a", "Prazo", "agora")
	})
	flushNotifications(func(string, string, string) error { return os.ErrNotExist })
	if len(Load().Notifications) != 1 {
		t.Fatal("failed alert lost")
	}
	sent := 0
	flushNotifications(func(string, string, string) error { sent++; return nil })
	flushNotifications(func(string, string, string) error { sent++; return nil })
	if sent != 1 || len(Load().Notifications) != 0 {
		t.Fatal("successful alert repeated")
	}
	Mutate(func(st *State) { st.push(EvDueSoon, "a", "Prazo", "agora"); st.Tasks["a"].State = api.StateTurnedIn })
	flushNotifications(func(string, string, string) error { t.Fatal("delivered task alerted"); return nil })
}
