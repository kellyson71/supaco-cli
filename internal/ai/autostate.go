package ai

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"syscall"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
)

type AutoTaskStatus string

const (
	StatusPending        AutoTaskStatus = "pending"
	StatusRunning        AutoTaskStatus = "running"
	StatusCompleted      AutoTaskStatus = "completed"
	StatusFallbackGemini AutoTaskStatus = "fallback_gemini"
	StatusFailed         AutoTaskStatus = "failed"
)

type AutoTaskRecord struct {
	TaskID     string             `json:"task_id"`
	Title      string             `json:"title"`
	Course     string             `json:"course"`
	Description string            `json:"description,omitempty"`
	Due         time.Time         `json:"due,omitempty"`
	Link        string            `json:"link,omitempty"`
	Late        bool              `json:"late,omitempty"`
	Professor   string            `json:"professor,omitempty"`
	Materials   []api.TaskMaterial `json:"materials,omitempty"`
	RepoDir     string             `json:"repo_dir"`
	Folder      string             `json:"folder"`
	StartedAt   time.Time          `json:"started_at"`
	FinishedAt  time.Time          `json:"finished_at,omitempty"`
	Status      AutoTaskStatus     `json:"status"`
	ToolUsed    string             `json:"tool_used"` // "claude", "agy", "codex"
	LogFile     string             `json:"log_file"`
	PID         int                `json:"pid,omitempty"`
	Error       string             `json:"error,omitempty"`
}

type AutoState struct {
	Tasks map[string]*AutoTaskRecord `json:"tasks"`
}

var autoMu sync.Mutex

func autoStatePath() string {
	return filepath.Join(config.Dir(), "autotasks.json")
}

func LoadAutoState() *AutoState {
	autoMu.Lock()
	defer autoMu.Unlock()
	return loadAutoState()
}

func loadAutoState() *AutoState {
	state := &AutoState{Tasks: make(map[string]*AutoTaskRecord)}
	data, err := os.ReadFile(autoStatePath())
	if err != nil {
		return state
	}
	_ = json.Unmarshal(data, state)
	if state.Tasks == nil {
		state.Tasks = make(map[string]*AutoTaskRecord)
	}
	return state
}

func SaveAutoRecord(rec *AutoTaskRecord) error {
	autoMu.Lock()
	defer autoMu.Unlock()

	state := loadAutoState()
	state.Tasks[rec.TaskID] = rec

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	_ = os.MkdirAll(config.Dir(), 0755)
	return os.WriteFile(autoStatePath(), data, 0644)
}

func GetAutoRecord(taskID string) *AutoTaskRecord {
	autoMu.Lock()
	defer autoMu.Unlock()
	state := loadAutoState()
	return state.Tasks[taskID]
}

func ListAutoRecords() []*AutoTaskRecord {
	autoMu.Lock()
	defer autoMu.Unlock()
	state := loadAutoState()
	var list []*AutoTaskRecord
	for _, rec := range state.Tasks {
		list = append(list, rec)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].StartedAt.After(list[j].StartedAt)
	})
	return list
}

func IsTaskDoneOrRunning(taskID string) bool {
	autoMu.Lock()
	defer autoMu.Unlock()
	state := loadAutoState()
	rec, ok := state.Tasks[taskID]
	if !ok {
		return false
	}
	return rec.Status == StatusRunning || rec.Status == StatusCompleted || rec.Status == StatusFallbackGemini
}

func ClearAutoRecords() error {
	autoMu.Lock()
	defer autoMu.Unlock()
	return os.Remove(autoStatePath())
}

func AutoStateExists() bool {
	_, err := os.Stat(autoStatePath())
	return err == nil
}

// ── Processo / Retry ─────────────────────────────────────────────────────────

// StopAutoTask envia SIGTERM ao processo da tarefa em andamento.
func StopAutoTask(taskID string) error {
	rec := GetAutoRecord(taskID)
	if rec == nil {
		return fmt.Errorf("atividade não encontrada")
	}
	if rec.Status != StatusRunning {
		return fmt.Errorf("atividade não está em andamento")
	}
	if rec.PID <= 0 {
		return fmt.Errorf("pid não registrado para esta atividade")
	}
	_, err := os.FindProcess(rec.PID)
	if err != nil {
		return fmt.Errorf("processo não encontrado: %v", err)
	}
	// Mata o processo inteiro (grupo de processos do worker)
	pid := rec.PID
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	time.Sleep(200 * time.Millisecond)
	// Se ainda vivo, força
	err = syscall.Kill(-pid, 0)
	if err == nil {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	rec.Status = StatusFailed
	rec.Error = "interrompida pelo usuário"
	rec.PID = 0
	_ = SaveAutoRecord(rec)
	return nil
}

// RetryAutoTask reinicia uma tarefa que falhou (ou foi interrompida).
func RetryAutoTask(taskID, googleToken string, onStatus func(string)) error {
	rec := GetAutoRecord(taskID)
	if rec == nil {
		return fmt.Errorf("atividade não encontrada")
	}
	if rec.Status == StatusRunning {
		return fmt.Errorf("atividade já está em andamento")
	}
	// Reconstrói a api.Task a partir do record salvo
	task := api.Task{
		ID:          rec.TaskID,
		Title:       rec.Title,
		Course:      rec.Course,
		Description: rec.Description,
		Due:         rec.Due,
		Link:        rec.Link,
		Late:        rec.Late,
		Professor:   rec.Professor,
		Materials:   rec.Materials,
	}
	rec.Status = StatusRunning
	rec.FinishedAt = time.Time{}
	rec.Error = ""
	rec.StartedAt = time.Now()
	_ = SaveAutoRecord(rec)

	go func() {
		tool := ToolClaude
		if rec.ToolUsed != "" {
			tool = Tool(rec.ToolUsed)
		}
		_, _ = ResolveInBackground(task, googleToken, tool, os.Getpid(), onStatus)
	}()
	return nil
}

// ── Estatísticas ──────────────────────────────────────────────────────────────

type AutoStats struct {
	Total      int
	Completed  int
	Failed     int
	Running    int
	Fallback   int
	SuccessRate float64
	ClaudeCount int
	AgyCount    int
	CodexCount  int
	AvgDuration time.Duration
	Streak      int
}

// ComputeAutoStats agrega os registros para o dashboard.
func ComputeAutoStats() *AutoStats {
	records := ListAutoRecords()
	s := &AutoStats{}

	var durations []time.Duration
	completedByDate := map[string]bool{}

	for _, r := range records {
		s.Total++
		switch r.Status {
		case StatusCompleted:
			s.Completed++
		case StatusFailed:
			s.Failed++
		case StatusRunning:
			s.Running++
		case StatusFallbackGemini:
			s.Fallback++
		}

		switch r.ToolUsed {
		case string(ToolClaude):
			s.ClaudeCount++
		case string(ToolAgy):
			s.AgyCount++
		case string(ToolCodex):
			s.CodexCount++
		}

		if !r.FinishedAt.IsZero() && r.Status == StatusCompleted {
			d := r.FinishedAt.Sub(r.StartedAt)
			if d > 0 {
				durations = append(durations, d)
			}
			completedByDate[r.FinishedAt.Format("2006-01-02")] = true
		}
	}

	if s.Total > 0 {
		s.SuccessRate = float64(s.Completed) / float64(s.Total) * 100
	}
	if len(durations) > 0 {
		var sum time.Duration
		for _, d := range durations {
			sum += d
		}
		s.AvgDuration = sum / time.Duration(len(durations))
	}

	// Streak: dias consecutivos com pelo menos 1 complete
	today := time.Now()
	for d := today; ; d = d.AddDate(0, 0, -1) {
		dateStr := d.Format("2006-01-02")
		if completedByDate[dateStr] {
			s.Streak++
		} else {
			break
		}
		if s.Streak > 365 {
			break
		}
	}

	return s
}

func MarkBaseline(tasks []api.Task) error {
	autoMu.Lock()
	defer autoMu.Unlock()

	state := loadAutoState()
	for _, t := range tasks {
		if _, ok := state.Tasks[t.ID]; !ok {
			state.Tasks[t.ID] = &AutoTaskRecord{
				TaskID:    t.ID,
				Title:     t.Title,
				Course:    t.Course,
				Status:    StatusCompleted,
				ToolUsed:  "baseline",
				StartedAt: time.Now(),
			}
		}
	}

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	_ = os.MkdirAll(config.Dir(), 0755)
	return os.WriteFile(autoStatePath(), data, 0644)
}

