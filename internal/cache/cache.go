package cache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
)

type Cache struct {
	Timestamp  time.Time              `json:"timestamp"`
	ExpiresAt  time.Time              `json:"expires_at"`
	Academic   *api.AcademicData      `json:"academic"`
	Diaries    []api.Diary            `json:"diaries"`
	// Boletim é armazenado separadamente porque Diary.Boletim tem json:"-"
	Boletim    []api.BoletimEntry     `json:"boletim"`
	Completion *api.CompletionReqs    `json:"completion"`
	Messages   *api.MessagesResponse  `json:"messages"`
	Semestre   string                 `json:"semestre"`
}

func cachePath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "supaco", "cache.json")
}

// midnightToday retorna o timestamp de meia-noite do dia atual
func midnightToday() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
}

func Load() (*Cache, bool) {
	data, err := os.ReadFile(cachePath())
	if err != nil {
		return nil, false
	}
	var c Cache
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, false
	}
	if time.Now().After(c.ExpiresAt) {
		return nil, false
	}
	// Re-mergear boletim nos diários (Diary.Boletim tem json:"-")
	if len(c.Boletim) > 0 {
		c.Diaries = api.MergeBoletim(c.Diaries, c.Boletim)
	}
	return &c, true
}

// ExtractBoletim coleta os BoletimEntry dos diários para persistência separada
func ExtractBoletim(diaries []api.Diary) []api.BoletimEntry {
	var entries []api.BoletimEntry
	for _, d := range diaries {
		if d.Boletim != nil {
			entries = append(entries, *d.Boletim)
		}
	}
	return entries
}

func Save(c *Cache) error {
	c.Timestamp = time.Now()
	c.ExpiresAt = midnightToday()
	// Extrai boletim dos diários para persistir separadamente
	if c.Boletim == nil {
		c.Boletim = ExtractBoletim(c.Diaries)
	}

	path := cachePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func Invalidate() {
	os.Remove(cachePath())
}
