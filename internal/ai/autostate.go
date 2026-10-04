package ai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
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
	TaskID     string         `json:"task_id"`
	Title      string         `json:"title"`
	Course     string         `json:"course"`
	RepoDir    string         `json:"repo_dir"`
	Folder     string         `json:"folder"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt time.Time      `json:"finished_at,omitempty"`
	Status     AutoTaskStatus `json:"status"`
	ToolUsed   string         `json:"tool_used"` // "claude", "agy"
	LogFile    string         `json:"log_file"`
	Error      string         `json:"error,omitempty"`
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

