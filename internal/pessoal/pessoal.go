// Package pessoal envia o retrato das atividades para o painel pessoal no supaco-react
// (supaco.vercel.app/pessoal). Quem prova a identidade é o próprio token do SUAP: a função
// do site só aceita a matrícula do dono. Nada de caminhos locais, tokens ou logs vai junto.
package pessoal

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

const DefaultURL = "https://supaco.vercel.app/api/pessoal"

// Payload é o que o painel mostra. Horários em milissegundos (como no island.json).
type Payload struct {
	V         int               `json:"v"`
	Matricula string            `json:"matricula"`
	Generated int64             `json:"generated"`
	Pending   []watch.PubTask   `json:"pending"`
	Ignored   []watch.PubTask   `json:"ignored"`
	Solved    []watch.PubSolved `json:"solved"`
	Grades    []watch.PubGrade  `json:"grades"`
	Events    []watch.PubEvent  `json:"events"`
	Delivered []Delivered       `json:"delivered"`
	Files     map[string][]File `json:"files"` // por atividade: entrega/ e trabalho/
	Stats     Stats             `json:"stats"`
	Monitor   Monitor           `json:"monitor"`
}

// Delivered é uma atividade já entregue (ou devolvida), com a nota quando há.
type Delivered struct {
	ID     string        `json:"id"`
	Title  string        `json:"title"`
	Course string        `json:"course"`
	Link   string        `json:"link"`
	State  string        `json:"state"` // turned_in | returned
	Grade  *float64      `json:"grade,omitempty"`
	Max    float64       `json:"max,omitempty"`
	At     int64         `json:"at"`
	Due    int64         `json:"due,omitempty"`
	Late   bool          `json:"late,omitempty"` // entregue depois do prazo
	Run    *watch.PubRun `json:"run,omitempty"`
}

type Stats struct {
	Total       int     `json:"total"`
	Completed   int     `json:"completed"`
	Failed      int     `json:"failed"`
	SuccessRate float64 `json:"successRate"`
	AvgMinutes  float64 `json:"avgMinutes"`
	Streak      int     `json:"streak"`
}

type Monitor struct {
	Daemon    bool   `json:"daemon"`
	Auth      string `json:"auth"`
	LastSync  int64  `json:"lastSync"`
	Heartbeat int64  `json:"heartbeat"`
	NextCheck int64  `json:"nextCheck"`
	Error     string `json:"error,omitempty"`
}

// Build monta o retrato a partir do mesmo estado da Dynamic Island, sem dados locais sensíveis.
func Build(cfg *config.Config) *Payload {
	pub := watch.Snapshot()
	clean := func(r *watch.PubRun) *watch.PubRun {
		if r == nil {
			return nil
		}
		c := *r
		c.Dir, c.Log = "", ""
		return &c
	}
	for i := range pub.Tasks {
		pub.Tasks[i].Run = clean(pub.Tasks[i].Run)
	}
	for i := range pub.Ignored {
		pub.Ignored[i].Run = clean(pub.Ignored[i].Run)
	}
	for i := range pub.Solved {
		pub.Solved[i].Run = clean(pub.Solved[i].Run)
	}
	runs := map[string]*ai.AutoTaskRecord{}
	for _, rec := range ai.ListAutoRecords() {
		runs[rec.TaskID] = rec
	}
	ms := func(t time.Time) int64 {
		if t.IsZero() {
			return 0
		}
		return t.UnixMilli()
	}
	var delivered []Delivered
	for _, it := range watch.Load().Tasks {
		if it.Pending() {
			continue
		}
		d := Delivered{ID: it.ID, Title: it.Title, Course: it.Course, Link: it.Link, State: it.State,
			Grade: it.Grade, Max: it.MaxPoints, At: ms(it.Handled), Due: ms(it.Due)}
		d.Late = !it.Due.IsZero() && !it.Handled.IsZero() && it.Handled.After(it.Due)
		if rec := runs[it.ID]; rec != nil {
			r := watch.PubRun{Status: "done", Tool: rec.ToolUsed, Started: ms(rec.StartedAt), Finished: ms(rec.FinishedAt)}
			if rec.Status == ai.StatusFailed {
				r.Status = "failed"
			}
			d.Run = &r
		}
		delivered = append(delivered, d)
	}
	sort.Slice(delivered, func(i, j int) bool { return delivered[i].At > delivered[j].At })
	if len(delivered) > 40 {
		delivered = delivered[:40]
	}
	files := map[string][]File{}
	for id, rec := range runs {
		if rec.Status == ai.StatusCompleted || rec.Status == ai.StatusFailed {
			if list := listFiles(rec); len(list) > 0 {
				files[id] = list
			}
		}
	}

	st := ai.ComputeAutoStats()
	return &Payload{
		Delivered: delivered, Files: files,
		V: 1, Matricula: cfg.Matricula, Generated: time.Now().UnixMilli(),
		Pending: pub.Tasks, Ignored: pub.Ignored, Solved: pub.Solved, Grades: pub.Grades, Events: pub.Events,
		Stats: Stats{Total: st.Total, Completed: st.Completed, Failed: st.Failed, SuccessRate: st.SuccessRate,
			AvgMinutes: st.AvgDuration.Minutes(), Streak: st.Streak},
		Monitor: Monitor{Daemon: pub.Daemon, Auth: pub.Auth, LastSync: pub.LastSync, Heartbeat: pub.Heartbeat, NextCheck: pub.NextCheck, Error: pub.Error},
	}
}

func URL(cfg *config.Config) string {
	if v := os.Getenv("SUPACO_PESSOAL_URL"); v != "" {
		return v
	}
	if cfg.PessoalURL != "" {
		return cfg.PessoalURL
	}
	return DefaultURL
}

func stampPath() string { return filepath.Join(config.Dir(), "pessoal.stamp") }

// Push envia o retrato. Sem force, só envia se mudou desde o último envio e se não falhou há pouco
// (depois de uma falha espera 1 min, 2, 4… até 1 h; o `supaco pessoal sync` usa force e tenta na hora).
func Push(cfg *config.Config, force bool) (sent bool, err error) {
	if !force && pause.wait("push") > 0 {
		return false, nil
	}
	unlock, ok := config.TryLock("pessoal-push")
	if !ok {
		return false, nil
	}
	defer unlock()
	sent, err = push(cfg, force)
	if err != nil {
		d := pause.fail("push")
		err = fmt.Errorf("%w (nova tentativa em %s)", err, d.Round(time.Second))
	} else {
		pause.ok("push")
	}
	return sent, err
}

func push(cfg *config.Config, force bool) (sent bool, err error) {
	p := Build(cfg)
	body, err := json.Marshal(p)
	if err != nil {
		return false, err
	}

	// o carimbo ignora a hora de geração: só conteúdo novo dispara envio
	gen := p.Generated
	p.Generated = 0
	same, _ := json.Marshal(p)
	p.Generated = gen
	sum := sha256.Sum256(same)
	stamp := hex.EncodeToString(sum[:])
	if old, _ := os.ReadFile(stampPath()); !force && strings.TrimSpace(string(old)) == stamp {
		return false, nil
	}

	token, err := data.New(cfg).Client.ValidToken()
	if err != nil {
		return false, fmt.Errorf("sem sessão do SUAP: %w", err)
	}
	// os arquivos sobem antes, para a página nunca listar um arquivo que ainda não está lá
	runs := map[string]*ai.AutoTaskRecord{}
	for _, rec := range ai.ListAutoRecords() {
		runs[rec.TaskID] = rec
	}
	upErr := uploadFiles(cfg, token, runs, p.Files)
	if serverDown(upErr) {
		return false, fmt.Errorf("o painel está fora do ar: %w", upErr) // o retrato falharia igual
	}
	if body, err = json.Marshal(p); err != nil {
		return false, err
	}
	req, _ := http.NewRequest("POST", URL(cfg), bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient().Do(req)
	if err != nil {
		return false, fmt.Errorf("sem conexão com o painel: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		switch resp.StatusCode {
		case 404:
			return false, fmt.Errorf("o painel recusou (404): confira SUPACO_PESSOAL_MATRICULA na Vercel e o deploy da rota /api/pessoal")
		case 401:
			return false, fmt.Errorf("o painel não aceitou o token do SUAP (401)")
		}
		return false, fmt.Errorf("o painel respondeu %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if upErr != nil {
		return true, fmt.Errorf("retrato enviado, mas um arquivo falhou: %w", upErr)
	}
	_ = config.WriteFileAtomic(stampPath(), []byte(stamp), 0600)
	return true, nil
}

var sharedClient = &http.Client{Timeout: 60 * time.Second, Transport: api.WithTLSFallback(http.DefaultTransport.(*http.Transport).Clone())}

func httpClient() *http.Client { return sharedClient }
