package ai

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kellyson71/supaco-cli/internal/config"
)

// Origem de um parecer guardado no histórico.
const (
	SourceActivity = "atividade" // a entrega de uma atividade resolvida aqui
	SourceAdhoc    = "avulsa"    // arquivo, pasta, zip ou texto mandado pela janela
)

// ReviewInputs diz o que foi revisado, para dar para revisar de novo.
type ReviewInputs struct {
	TaskID        string   `json:"task_id,omitempty"`        // atividade da entrega (origem atividade)
	Paths         []string `json:"paths,omitempty"`          // arquivos, pastas ou .zip originais
	Text          string   `json:"text,omitempty"`           // texto colado
	EnunciadoTask string   `json:"enunciado_task,omitempty"` // atividade cujo enunciado foi usado
	Enunciado     string   `json:"enunciado,omitempty"`      // enunciado colado
}

// ReviewEntry é um parecer no histórico: um arquivo por revisão em revisoes/<chave>/<id>.json.
type ReviewEntry struct {
	ID     string       `json:"id"`
	Key    string       `json:"key"` // id da atividade ou "avulsa-<título>": agrupa as revisões anteriores
	Title  string       `json:"title"`
	Course string       `json:"course,omitempty"`
	Source string       `json:"source"`
	When   int64        `json:"when"` // ms
	Model  string       `json:"model,omitempty"`
	Inputs ReviewInputs `json:"inputs"`
	Review *Review      `json:"review"`
	Dir    string       `json:"dir,omitempty"` // cópia do que foi revisado (só avulsa)
}

func reviewsDir() string { return filepath.Join(config.Dir(), "revisoes") }

func safeKey(k string) string {
	k = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == '.' || r < ' ' {
			return '-'
		}
		return r
	}, k)
	if k == "" {
		return "sem-chave"
	}
	return k
}

// SaveReviewEntry grava o parecer no histórico, preenchendo id, data e modelo.
func SaveReviewEntry(e *ReviewEntry) error {
	if e.Review == nil {
		return fmt.Errorf("parecer vazio")
	}
	now := time.Now()
	if e.ID == "" {
		e.ID = now.Format("20060102-150405")
	}
	if e.When == 0 {
		e.When = now.UnixMilli()
	}
	if e.Model == "" {
		e.Model = Model
	}
	dir := filepath.Join(reviewsDir(), safeKey(e.Key))
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, e.ID+".json"), raw, 0644)
}

// ListReviewEntries devolve todo o histórico, do mais novo para o mais antigo.
func ListReviewEntries() []*ReviewEntry {
	var out []*ReviewEntry
	files, _ := filepath.Glob(filepath.Join(reviewsDir(), "*", "*.json"))
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var e ReviewEntry
		if json.Unmarshal(raw, &e) == nil && e.Review != nil {
			out = append(out, &e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].When > out[j].When })
	return out
}

// FindReviewEntry acha um parecer pelo id (o id é a data, então pode repetir entre chaves:
// "chave/id" desambigua).
func FindReviewEntry(ref string) *ReviewEntry {
	key, id := "", ref
	if i := strings.LastIndex(ref, "/"); i >= 0 {
		key, id = ref[:i], ref[i+1:]
	}
	for _, e := range ListReviewEntries() {
		if e.ID == id && (key == "" || e.Key == key) {
			return e
		}
	}
	return nil
}

// AdhocRequest é uma revisão avulsa pedida pela janela.
type AdhocRequest struct {
	Title         string
	Paths         []string // arquivos, pastas ou .zip
	Text          string   // texto colado
	EnunciadoTask string   // id da atividade de onde veio o enunciado
	Enunciado     string   // texto do enunciado (da atividade ou colado)
	EnunciadoDir  string   // anexos da atividade (PDF do enunciado etc.), copiados para o revisor
	Course        string
	Shown         []string // nomes originais para o histórico, quando Paths são cópias (upload)
}

// limites da cópia: um trabalho de aluno, não um projeto inteiro com dependências
const (
	adhocMaxFiles = 3000
	adhocMaxBytes = 60 << 20
)

var adhocSkip = map[string]bool{".git": true, "node_modules": true, "__pycache__": true, ".venv": true, "venv": true, "target": true, ".idea": true, ".vscode": true}

// RunAdhocReview copia o que foi mandado para revisoes/<chave>/<id>/, chama o revisor e grava
// o parecer no histórico. O revisor só lê; nada do original é tocado.
func RunAdhocReview(req AdhocRequest) (*ReviewEntry, error) {
	if len(req.Paths) == 0 && strings.TrimSpace(req.Text) == "" {
		return nil, fmt.Errorf("nada para revisar: escolha um arquivo ou cole um texto")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" && len(req.Paths) > 0 {
		title = strings.TrimSuffix(filepath.Base(req.Paths[0]), filepath.Ext(req.Paths[0]))
	}
	if title == "" {
		title = "Texto colado"
	}
	e := &ReviewEntry{
		ID: time.Now().Format("20060102-150405"), Key: "avulsa-" + shortSlug(title, 5), Title: title,
		Course: req.Course, Source: SourceAdhoc,
		Inputs: ReviewInputs{Paths: req.Paths, Text: req.Text, EnunciadoTask: req.EnunciadoTask},
	}
	if len(req.Shown) > 0 {
		e.Inputs.Paths = req.Shown
	}
	if req.EnunciadoTask == "" {
		e.Inputs.Enunciado = req.Enunciado
	}
	work := filepath.Join(reviewsDir(), safeKey(e.Key), e.ID)
	deliver := filepath.Join(work, "entrega")
	if err := os.MkdirAll(deliver, 0755); err != nil {
		return nil, err
	}
	e.Dir = work
	budget := &copyBudget{files: adhocMaxFiles, bytes: adhocMaxBytes}
	for _, p := range req.Paths {
		if err := importInput(p, deliver, budget); err != nil {
			return nil, err
		}
	}
	if t := strings.TrimSpace(req.Text); t != "" {
		if err := os.WriteFile(filepath.Join(deliver, "texto.txt"), []byte(t+"\n"), 0644); err != nil {
			return nil, err
		}
	}
	hasEnun := strings.TrimSpace(req.Enunciado) != ""
	if req.EnunciadoDir != "" {
		if info, err := os.Stat(req.EnunciadoDir); err == nil && info.IsDir() {
			dst := filepath.Join(work, "enunciado")
			if copyTree(req.EnunciadoDir, dst, &copyBudget{files: 50, bytes: 40 << 20}) == nil {
				hasEnun = true
			}
		}
	}
	if strings.TrimSpace(req.Enunciado) != "" {
		_ = os.MkdirAll(filepath.Join(work, "enunciado"), 0755)
		_ = os.WriteFile(filepath.Join(work, "enunciado", "enunciado.txt"), []byte(req.Enunciado), 0644)
	}
	r, err := callReviewer(adhocPrompt(title, req.Course, hasEnun), work, "Read,Glob,Grep,Bash(ls:*)")
	if err != nil {
		return nil, err
	}
	e.Review = r
	if err := SaveReviewEntry(e); err != nil {
		return nil, err
	}
	return e, nil
}

// RerunAdhoc revisa de novo o que ficou guardado de uma revisão avulsa, com o mesmo enunciado.
// O resultado entra no mesmo grupo do histórico.
func RerunAdhoc(prev *ReviewEntry, enunciado, enunciadoDir string) (*ReviewEntry, error) {
	if prev.Dir == "" {
		return nil, fmt.Errorf("essa revisão não guardou cópia do que foi revisado")
	}
	items, err := os.ReadDir(filepath.Join(prev.Dir, "entrega"))
	if err != nil {
		return nil, fmt.Errorf("a cópia guardada sumiu: %v", err)
	}
	req := AdhocRequest{Title: prev.Title, Course: prev.Course, EnunciadoTask: prev.Inputs.EnunciadoTask, Shown: prev.Inputs.Paths}
	for _, it := range items {
		req.Paths = append(req.Paths, filepath.Join(prev.Dir, "entrega", it.Name()))
	}
	req.Enunciado, req.EnunciadoDir = enunciado, enunciadoDir
	if req.Enunciado == "" {
		req.Enunciado = prev.Inputs.Enunciado
	}
	return RunAdhocReview(req)
}

func adhocPrompt(title, course string, hasEnun bool) string {
	var sb strings.Builder
	disc := course
	if disc == "" {
		disc = "da turma"
	}
	sb.WriteString("Você é o professor da disciplina " + disc + " corrigindo o trabalho \"" + title + "\" de um aluno. Não foi você quem fez e você não conhece o aluno.\n\n")
	sb.WriteString("A ENTREGA está em `entrega/`, do jeito que o professor recebe. Leia tudo que estiver lá (use Glob e Read).\n")
	if hasEnun {
		sb.WriteString("O ENUNCIADO está em `enunciado/` (texto e/ou PDF). Leia antes de corrigir; ele não faz parte da entrega.\n\n")
	} else {
		sb.WriteString("Não há enunciado: deduza o que foi pedido pelo próprio trabalho e diga isso no resumo.\n\n")
	}
	sb.WriteString("Confira, um por um:\n")
	sb.WriteString("1. O que foi pedido foi feito e está certo? Se houver questões numeradas, dê um parecer por questão.\n")
	sb.WriteString("2. Há coisa que não foi pedida (menus, interface, recursos extras)? O que o enunciado pede (casos especiais, mensagens de erro, explicações) não é extra.\n")
	sb.WriteString("3. Há comentários no código, emojis, docstrings explicativas ou nomes que misturam padrões?\n")
	sb.WriteString("4. Quanto isto parece feito por IA? Pense em: texto formal ou perfeito demais, respostas longas e simétricas, conectivos como \"além disso\" e \"vale ressaltar\", código com tratamento de caso que ninguém pediu, consistência suspeita, vocabulário acima do nível de aluno. Aponte também os sinais de que foi feito por gente.\n\n")
	sb.WriteString("Sempre que der, comece cada item com o arquivo e a linha (\"respostas.py:497-527: ...\" ou \"Linha 12: ...\").\n")
	sb.WriteString("Não altere nenhum arquivo. Responda SOMENTE com um objeto JSON, sem texto antes ou depois:\n")
	grade := ""
	if hasEnun {
		grade = `"nota_estimada": 0 a 10, `
	}
	sb.WriteString(`{"aprovado": true ou false, ` + grade + `"suspeita_ia": 0 a 10, "por_questao": [{"q": 1, "ok": true, "obs": "..."}], "problemas": ["..."], "indicios_ia": ["..."], "indicios_humano": ["..."], "resumo": "uma ou duas frases"}` + "\n")
	sb.WriteString("Se não houver questões numeradas, devolva por_questao vazio. Seja exigente como um professor desconfiado.\n")
	return sb.String()
}

type copyBudget struct{ files, bytes int64 }

func (b *copyBudget) take(size int64) error {
	b.files--
	b.bytes -= size
	if b.files < 0 || b.bytes < 0 {
		return fmt.Errorf("grande demais para revisar (até %d arquivos e %d MB)", adhocMaxFiles, adhocMaxBytes>>20)
	}
	return nil
}

// importInput traz um arquivo, uma pasta ou o conteúdo de um .zip para dst.
func importInput(src, dst string, b *copyBudget) error {
	info, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("não achei %s", src)
	}
	switch {
	case info.IsDir():
		return copyTree(src, filepath.Join(dst, filepath.Base(src)), b)
	case strings.EqualFold(filepath.Ext(src), ".zip"):
		return unzipTo(src, dst, b)
	default:
		return copyFile(src, filepath.Join(dst, filepath.Base(src)), info.Size(), b)
	}
}

func copyTree(src, dst string, b *copyBudget) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if adhocSkip[info.Name()] && p != src {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		return copyFile(p, target, info.Size(), b)
	})
}

func copyFile(src, dst string, size int64, b *copyBudget) error {
	if err := b.take(size); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// unzipTo extrai o zip em dst sem deixar caminho escapar da pasta.
func unzipTo(src, dst string, b *copyBudget) error {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return fmt.Errorf("zip ilegível: %v", err)
	}
	defer zr.Close()
	root := filepath.Clean(dst) + string(os.PathSeparator)
	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		skip := false
		for _, part := range strings.Split(name, string(os.PathSeparator)) {
			if adhocSkip[part] || part == "__MACOSX" {
				skip = true
			}
		}
		if skip {
			continue
		}
		target := filepath.Join(dst, name)
		if !strings.HasPrefix(target, root) {
			continue
		}
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(target, 0755)
			continue
		}
		if !f.Mode().IsRegular() {
			continue
		}
		if err := b.take(int64(f.UncompressedSize64)); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, io.LimitReader(rc, int64(f.UncompressedSize64)+1))
		out.Close()
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
