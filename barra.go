package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

// Saída para barras de status (waybar, polybar, tmux). Lê só o estado do monitor: não consulta
// a rede, então pode rodar a cada poucos segundos.

type barTask struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Course  string  `json:"course"`
	Due     string  `json:"due,omitempty"` // RFC 3339
	DueText string  `json:"due_text"`
	Late    bool    `json:"late"`
	Ready   bool    `json:"ready"` // resolvida, com algo para entregar
	Running bool    `json:"running"`
	Rec     string  `json:"recommended,omitempty"`
	Ask     string  `json:"ask,omitempty"` // rec | due | last
	Link    string  `json:"link,omitempty"`
	Points  float64 `json:"points,omitempty"`
}

func barTasks() []barTask {
	st := watch.Load()
	runs := map[string]*ai.AutoTaskRecord{}
	for _, rec := range ai.ListAutoRecords() {
		runs[rec.TaskID] = rec
	}
	now := time.Now()
	var out []barTask
	for _, it := range st.Pending() {
		b := barTask{ID: it.ID, Title: it.Title, Course: it.Course, DueText: watch.DueText(it.Due), Late: it.Late, Link: it.Link, Points: it.MaxPoints}
		if !it.Due.IsZero() {
			b.Due = it.Due.Format(time.RFC3339)
		}
		rec := runs[it.ID]
		b.Running = rec.Active()
		if rec != nil && rec.Status == ai.StatusCompleted {
			b.Ready = true
			if !it.Due.IsZero() {
				posted := it.Created
				if posted.IsZero() {
					posted = it.FirstSeen
				}
				r := watch.RecommendedAt(posted, it.Due, rec.FinishedAt)
				b.Rec = r.Format(time.RFC3339)
				if now.After(it.Snooze) {
					b.Ask = watch.AskAt(r, it.Due, now)
				}
			}
		}
		if it.Archived(now) {
			continue // atrasada há mais de uma semana: some da barra também
		}
		out = append(out, b)
	}
	return out
}

// runBar: `supaco barra` (formato da waybar), `--texto` (uma linha, para tmux/polybar) ou `--json`.
func runBar(args []string) {
	tasks := barTasks()
	mode := "waybar"
	for _, a := range args {
		switch a {
		case "--json":
			mode = "json"
		case "--texto", "--text", "--tmux":
			mode = "text"
		}
	}
	if mode == "json" {
		_ = json.NewEncoder(os.Stdout).Encode(tasks)
		return
	}

	var late, today, running int
	var ask, next *barTask
	for i := range tasks {
		t := &tasks[i]
		if t.Late {
			late++
		}
		if t.Due != "" && !t.Late {
			if d, err := time.Parse(time.RFC3339, t.Due); err == nil && time.Until(d) < 24*time.Hour {
				today++
			}
			if next == nil {
				next = t
			}
		}
		if t.Running {
			running++
		}
		if (t.Ask == watch.AskDue || t.Ask == watch.AskLast) && ask == nil {
			ask = t
		}
	}
	text, class := "", "ok"
	switch {
	case ask != nil:
		text, class = "➤ entregar "+short(ask.Title, 24), "deliver"
	case late > 0:
		text, class = fmt.Sprintf("%d atrasada%s", late, plural(late)), "late"
	case today > 0:
		text, class = fmt.Sprintf("%d vence%s em 24h", today, map[bool]string{true: "m", false: ""}[today > 1]), "soon"
	case next != nil:
		text = short(next.Title, 22) + " · " + next.DueText
	case len(tasks) == 0:
		text = "tudo entregue"
	}
	if running > 0 {
		text += fmt.Sprintf(" · ⚙ %d", running)
	}
	if mode == "text" {
		fmt.Println(text)
		return
	}
	var tip []string
	for i, t := range tasks {
		if i == 8 {
			tip = append(tip, fmt.Sprintf("+%d…", len(tasks)-8))
			break
		}
		mark := "•"
		switch {
		case t.Running:
			mark = "⚙"
		case t.Ready:
			mark = "✓"
		case t.Late:
			mark = "!"
		}
		tip = append(tip, fmt.Sprintf("%s %s — %s (%s)", mark, t.Title, t.Course, t.DueText))
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]interface{}{
		"text": text, "tooltip": strings.Join(tip, "\n"), "class": class, "alt": class,
		"percentage": min(100, late*25+today*10),
	})
}

func short(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
