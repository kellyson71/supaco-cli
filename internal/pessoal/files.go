package pessoal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/config"
)

// Arquivos das atividades (entrega/ e trabalho/) para o visualizador da página.
// Só sobe o que mudou desde o último envio (hash guardado em pessoal-files.json).

const (
	maxFile     = 4 << 20  // limite do corpo de uma função da Vercel
	maxPerTask  = 60       // arquivos listados por atividade
	maxPerPush  = 40 << 20 // bytes enviados por rodada
	filesLedger = "pessoal-files.json"
)

type File struct {
	Path string `json:"path"` // "entrega/respostas.pdf"
	Size int64  `json:"size"`
	Type string `json:"type"`
	Big  bool   `json:"big,omitempty"` // grande demais para subir
	Mod  int64  `json:"mod"`           // modificado em (ms): a página usa para não ver versão velha
	Up   bool   `json:"up,omitempty"`  // já está na nuvem
}

var skipDirs = map[string]bool{".git": true, "node_modules": true, "__pycache__": true, ".venv": true, "venv": true,
	"target": true, "dist": true, "build": true, ".idea": true, ".vscode": true, ".next": true}

var textExt = map[string]bool{".md": true, ".txt": true, ".go": true, ".py": true, ".java": true, ".c": true, ".h": true,
	".cpp": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true, ".sql": true, ".json": true, ".yml": true, ".yaml": true,
	".html": true, ".css": true, ".sh": true, ".kt": true, ".rs": true, ".php": true, ".xml": true, ".csv": true, ".toml": true}

func typeOf(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if textExt[ext] {
		if ext == ".md" {
			return "text/markdown; charset=utf-8"
		}
		return "text/plain; charset=utf-8"
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

// listFiles percorre entrega/ e trabalho/ da atividade resolvida.
func listFiles(rec *ai.AutoTaskRecord) []File {
	if rec == nil || rec.RepoDir == "" || rec.Folder == "" {
		return nil
	}
	base := filepath.Join(rec.RepoDir, rec.Folder)
	var out []File
	for _, dir := range []string{ai.DeliverDir, ai.WorkDir} {
		_ = filepath.WalkDir(filepath.Join(base, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || len(out) >= maxPerTask {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if skipDirs[name] || (strings.HasPrefix(name, ".") && p != filepath.Join(base, dir)) {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(name, ".") || !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(base, p)
			out = append(out, File{Path: filepath.ToSlash(rel), Size: info.Size(), Type: typeOf(name), Big: info.Size() > maxFile, Mod: info.ModTime().UnixMilli()})
			return nil
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		// entrega primeiro, PDFs no topo
		a, b := out[i], out[j]
		if strings.HasPrefix(a.Path, ai.DeliverDir+"/") != strings.HasPrefix(b.Path, ai.DeliverDir+"/") {
			return strings.HasPrefix(a.Path, ai.DeliverDir+"/")
		}
		return a.Path < b.Path
	})
	return out
}

func ledgerPath() string { return filepath.Join(config.Dir(), filesLedger) }

// uploadFiles sobe os arquivos que mudaram e preenche o hash de cada um.
func uploadFiles(cfg *config.Config, token string, runs map[string]*ai.AutoTaskRecord, files map[string][]File) error {
	ledger := map[string]string{}
	if b, err := os.ReadFile(ledgerPath()); err == nil {
		_ = json.Unmarshal(b, &ledger)
	}
	var (
		sent     int64
		firstErr error
		down     bool // o painel caiu: não começa mais nenhum upload nesta rodada
		mu       sync.Mutex
		wg       sync.WaitGroup
		slots    = make(chan struct{}, 4) // quatro uploads ao mesmo tempo
	)
	stopped := func() bool { mu.Lock(); defer mu.Unlock(); return down }
	for task, list := range files {
		rec := runs[task]
		base := filepath.Join(rec.RepoDir, rec.Folder)
		for i := range list {
			f := &list[i]
			if f.Big {
				continue
			}
			if stopped() {
				break
			}
			local := filepath.Join(base, filepath.FromSlash(f.Path))
			key, sum := task+"/"+f.Path, fmt.Sprintf("%d:%d", f.Size, f.Mod)
			mu.Lock()
			done, full := ledger[key] == sum, sent+f.Size > maxPerPush
			if !done && !full {
				sent += f.Size
			}
			mu.Unlock()
			if done {
				f.Up = true
				continue
			}
			if full {
				continue // fica para a próxima rodada
			}
			slots <- struct{}{}
			if stopped() { // caiu enquanto esperava uma vaga
				<-slots
				break
			}
			wg.Add(1)
			go func(task, key, sum, local string, f *File) {
				defer wg.Done()
				defer func() { <-slots }()
				err := uploadOne(cfg, token, task, local, f)
				mu.Lock()
				defer mu.Unlock()
				if err == nil {
					ledger[key], f.Up = sum, true
					return
				}
				if serverDown(err) {
					// erro do painel (500, limite, sem rede): os outros falhariam igual
					if !down {
						firstErr = err
					}
					down = true
				} else if firstErr == nil {
					firstErr = err
				}
			}(task, key, sum, local, f)
		}
		if stopped() {
			break
		}
	}
	wg.Wait()
	if b, err := json.Marshal(ledger); err == nil {
		_ = config.WriteFileAtomic(ledgerPath(), b, 0600)
	}
	return firstErr
}

func uploadOne(cfg *config.Config, token, task, local string, f *File) error {
	data, err := os.ReadFile(local)
	if err != nil {
		return fmt.Errorf("arquivo não disponível para upload: %w", err)
	}
	u := URL(cfg) + "?op=file&task=" + url.QueryEscape(task) + "&path=" + url.QueryEscape(f.Path)
	req, _ := http.NewRequest("POST", u, bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", f.Type)
	resp, err := httpClient().Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return &httpError{Status: resp.StatusCode, What: fmt.Sprintf("upload de %s: %d", f.Path, resp.StatusCode)}
	}
	return nil
}
