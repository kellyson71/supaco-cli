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
	TaskID      string             `json:"task_id"`
	Title       string             `json:"title"`
	Course      string             `json:"course"`
	Description string             `json:"description,omitempty"`
	Due         time.Time          `json:"due,omitempty"`
	Link        string             `json:"link,omitempty"`
	Late        bool               `json:"late,omitempty"`
	Professor   string             `json:"professor,omitempty"`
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
	// SessionID é a conversa do Claude Code em que a atividade foi feita: dá para retomá-la.
	SessionID string `json:"session_id,omitempty"`
	// Interactive: resolvida num terminal, com a pessoa junto, e não pelo worker.
	Interactive bool `json:"interactive,omitempty"`
	// Phase e Step contam o que o worker faz agora (anexos, IA, passo do agente).
	Phase string `json:"phase,omitempty"`
	Step  string `json:"step,omitempty"`
	// Review é o parecer do revisor (o "professor" sem contexto) na última rodada.
	Review *Review `json:"review,omitempty"`
	// BgID é a sessão em segundo plano do Claude (`claude attach <id>` abre). Waiting: ela parou
	// esperando resposta da pessoa; Asked são as perguntas que fez.
	BgID    string          `json:"bg_id,omitempty"`
	Waiting bool            `json:"waiting,omitempty"`
	Asked   []AskedQuestion `json:"asked,omitempty"`
}

// Active diz se a resolução ainda está rodando (na IA principal ou no fallback).
func (r *AutoTaskRecord) Active() bool {
	return r != nil && (r.Status == StatusRunning || r.Status == StatusFallbackGemini) && r.FinishedAt.IsZero()
}

// Hook avisa quem publica o estado (ilha, monitor) a cada mudança de um registro.
// event: "" para progresso, ou "started", "fallback", "done", "failed".
var Hook func(event string, rec *AutoTaskRecord)

func fire(event string, rec *AutoTaskRecord) {
	if Hook != nil {
		Hook(event, rec)
	}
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

func saveAutoState(state *AutoState) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(autoStatePath(), data, 0644)
}

// SaveAutoRecord relê o arquivo sob trava antes de gravar: monitor e workers são processos separados.
func SaveAutoRecord(rec *AutoTaskRecord) error {
	autoMu.Lock()
	defer autoMu.Unlock()
	defer config.Lock("autotasks")()

	state := loadAutoState()
	state.Tasks[rec.TaskID] = rec
	return saveAutoState(state)
}

// ReapStale marca como falha as resoluções cujo processo morreu sem avisar (queda, reboot).
func ReapStale() (changed bool) {
	autoMu.Lock()
	defer autoMu.Unlock()
	defer config.Lock("autotasks")()

	state := loadAutoState()
	for _, rec := range state.Tasks {
		if !rec.Active() {
			continue
		}
		if rec.PID > 0 && syscall.Kill(rec.PID, 0) == nil {
			continue
		}
		// sem PID ainda: o worker acabou de ser criado e vai assumir o registro
		if rec.PID <= 0 && time.Since(rec.StartedAt) < 2*time.Minute {
			continue
		}
		rec.Status, rec.PID, rec.Phase, rec.Step = StatusFailed, 0, "", ""
		rec.Error = "o processo foi interrompido"
		rec.FinishedAt = time.Now()
		changed = true
	}
	if changed {
		_ = saveAutoState(state)
	}
	return changed
}

// DropBaseline remove os registros "baseline" de versões antigas (o monitor agora guarda isso no próprio estado).
func DropBaseline() {
	autoMu.Lock()
	defer autoMu.Unlock()
	defer config.Lock("autotasks")()

	state := loadAutoState()
	n := len(state.Tasks)
	for id, rec := range state.Tasks {
		if rec.ToolUsed == "baseline" {
			delete(state.Tasks, id)
		}
	}
	if len(state.Tasks) != n {
		_ = saveAutoState(state)
	}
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
	if !rec.Active() {
		return fmt.Errorf("atividade não está em andamento")
	}
	if rec.PID <= 0 {
		return fmt.Errorf("pid não registrado para esta atividade")
	}
	_, err := os.FindProcess(rec.PID)
	if err != nil {
		return fmt.Errorf("processo não encontrado: %v", err)
	}
	// a sessão do Claude em segundo plano não é filha do worker: para ela à parte
	StopBgSession(rec)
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
	rec.PID, rec.Phase, rec.Step = 0, "", ""
	rec.Waiting, rec.Asked = false, nil
	rec.FinishedAt = time.Now()
	_ = SaveAutoRecord(rec)
	fire("", rec)
	return nil
}

// ── Estatísticas ──────────────────────────────────────────────────────────────

type AutoStats struct {
	Total       int
	Completed   int
	Failed      int
	Running     int
	Fallback    int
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
