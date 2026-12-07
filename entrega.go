package main

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

var warnStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#F59E0B"))

// issue é um problema achado na conferência antes de entregar.
type issue struct {
	text  string
	block bool // impede o envio automático (no modo revisão só avisa)
}

// preflight confere a entrega antes de abrir o Classroom: arquivo vazio ou que não é PDF,
// link do GitHub que o professor não consegue abrir, tipo de entrega diferente do pedido.
func preflight(task api.Task, repoDir, folder string, docs []string, links []string, code bool) []issue {
	out := contentChecks(task, repoDir, folder, docs, code)
	for _, f := range docs {
		info, err := os.Stat(f)
		switch {
		case err != nil:
			out = append(out, issue{filepath.Base(f) + " sumiu da pasta de entrega", true})
			continue
		case info.Size() == 0:
			out = append(out, issue{filepath.Base(f) + " está vazio", true})
			continue
		}
		if strings.EqualFold(filepath.Ext(f), ".pdf") {
			head := make([]byte, 5)
			if fh, err := os.Open(f); err == nil {
				_, _ = fh.Read(head)
				fh.Close()
			}
			if !bytes.Equal(head, []byte("%PDF-")) {
				out = append(out, issue{filepath.Base(f) + " não é um PDF válido", true})
			} else if info.Size() < 2048 {
				out = append(out, issue{filepath.Base(f) + " tem só " + fmt.Sprint(info.Size()) + " bytes: confira se não saiu em branco", false})
			}
		}
	}
	for _, l := range links {
		if !strings.Contains(l, "github.com/") {
			continue
		}
		// sem login, como o professor vai abrir
		req, _ := http.NewRequest("GET", l, nil)
		resp, err := (&http.Client{Timeout: 10 * time.Second, Transport: api.WithTLSFallback(http.DefaultTransport.(*http.Transport).Clone())}).Do(req)
		switch {
		case err != nil:
			out = append(out, issue{"não consegui conferir o link do GitHub (sem rede?)", false})
		case resp.StatusCode == 404:
			out = append(out, issue{"o link do GitHub dá 404 sem login: repositório privado ou pasta não publicada", true})
		case resp.StatusCode >= 400:
			out = append(out, issue{fmt.Sprintf("o link do GitHub respondeu %d", resp.StatusCode), true})
		}
		if resp != nil {
			resp.Body.Close()
		}
	}
	if len(docs) == 0 && len(links) == 0 {
		out = append(out, issue{"não há nada para anexar", true})
	}
	switch {
	case task.Kind == api.KindDoc && len(docs) == 0 && code:
		out = append(out, issue{"a atividade pede documento, mas a entrega é só um link de código", false})
	case task.Kind == api.KindCode && len(links) == 0 && len(docs) > 0:
		out = append(out, issue{"a atividade parece de código, mas a entrega é só documento", false})
	}
	if !task.Due.IsZero() && time.Now().After(task.Due) {
		out = append(out, issue{"o prazo já passou: vai como atrasada", false})
	}
	return out
}

func blocking(issues []issue) []string {
	var out []string
	for _, i := range issues {
		if i.block {
			out = append(out, i.text)
		}
	}
	return out
}

func printIssues(issues []issue) {
	if len(issues) == 0 {
		fmt.Println(okStyle.Render("✓ ") + "Conferência: tudo certo para entregar.")
		return
	}
	fmt.Println(lipgloss.NewStyle().Bold(true).Render("  Conferência antes de entregar:"))
	for _, i := range issues {
		mark := "  ⚠ "
		if i.block {
			mark = "  ✗ "
		}
		fmt.Println(warnStyle.Render(mark + i.text))
	}
}

// confirmDelivery acompanha a entrega pelo Classroom até ela aparecer como entregue.
// Devolve true assim que confirmar; para no fim do tempo, ou antes se `stop` disser.
func confirmDelivery(cfg *config.Config, task api.Task, limit time.Duration, stop func() bool) bool {
	cls := data.New(cfg).Classroom
	if cls == nil || task.CourseID == "" {
		return false
	}
	start := time.Now()
	for time.Since(start) < limit {
		time.Sleep(15 * time.Second)
		if state, _, err := cls.SubmissionState(task.CourseID, task.ID); err == nil && state == api.StateTurnedIn {
			watch.Mutate(func(st *watch.State) {
				if it := st.Tasks[task.ID]; it != nil {
					it.State = api.StateTurnedIn
				}
			})
			watch.Delivered(task.ID, true, "")
			return true
		}
		if stop != nil && stop() {
			return false
		}
	}
	return false
}

var (
	// itens de pergunta: "a) ...", "b) ...", ou um bloco "Perguntas"
	reQuestions = regexp.MustCompile(`(?mi)(^\s*[a-h]\)\s+\S|\bperguntas?\b)`)
	reEmoji     = regexp.MustCompile(`[\x{1F300}-\x{1FAFF}\x{2600}-\x{27BF}]`)
	reMarkdown  = regexp.MustCompile(`(?m)^(#{2,}\s|\s*[-*+]\s|\s*\d+\.\s+\*\*|\|.*\||` + "```" + `)|\*\*[^*]+\*\*`)
	codeExts    = map[string]string{".py": "#", ".js": "//", ".ts": "//", ".java": "//", ".c": "//", ".cpp": "//", ".go": "//", ".php": "//", ".cs": "//", ".kt": "//"}
	// arquivos gerados pela ferramenta: os comentários são dela, não do aluno
	generated = regexp.MustCompile(`(^|/)(migrations/|manage\.py$|settings\.py$|asgi\.py$|wsgi\.py$)`)
)

// contentChecks olha a entrega como o professor: README que ninguém pediu ou com cara de
// documentação, perguntas sem resposta, commits fora do que o enunciado manda, comentários,
// emojis e testes que não foram pedidos.
func contentChecks(task api.Task, repoDir, folder string, docs []string, code bool) []issue {
	var out []issue
	desc := task.Description
	asksReadme := strings.Contains(strings.ToLower(desc), "readme")
	hasQuestions := reQuestions.MatchString(desc)
	p := ai.ActivityPaths(repoDir, folder)

	readme := ""
	for _, f := range ai.Deliverables(repoDir, folder) {
		rel, _ := filepath.Rel(p.Deliver, f)
		rel = filepath.ToSlash(rel)
		lower := strings.ToLower(rel)
		raw, _ := os.ReadFile(f)
		switch {
		case !strings.Contains(rel, "/") && strings.HasPrefix(lower, "readme"):
			readme = string(raw)
		case reEmoji.Match(raw):
			out = append(out, issue{"emoji em " + rel, false})
		}
		if mark, ok := codeExts[strings.ToLower(filepath.Ext(f))]; ok && !generated.MatchString(rel) {
			n := 0
			for _, line := range strings.Split(string(raw), "\n") {
				t := strings.TrimSpace(line)
				if strings.HasPrefix(t, mark) && !strings.HasPrefix(t, "#!") && !strings.HasPrefix(t, "# -*-") {
					n++
				}
			}
			if n > 0 {
				out = append(out, issue{fmt.Sprintf("%d comentário(s) em %s", n, rel), false})
			}
		}
		base := strings.ToLower(filepath.Base(f))
		if (base == "tests.py" || strings.HasPrefix(base, "test_")) && !strings.Contains(strings.ToLower(desc), "teste") {
			if lines := strings.Count(string(raw), "\n"); lines > 30 {
				out = append(out, issue{fmt.Sprintf("%s tem %d linhas de teste que o enunciado não pediu", rel, lines), false})
			}
		}
	}

	switch {
	case readme != "" && !asksReadme && !(hasQuestions && code):
		out = append(out, issue{"README que o enunciado não pediu (só vale para responder perguntas num projeto de código)", true})
	case readme != "":
		if reMarkdown.MatchString(readme) || strings.Count(readme, "\n# ") > 0 {
			out = append(out, issue{"README com formatação: só um # Respostas no topo e o resto texto puro", true})
		}
		low := strings.ToLower(readme)
		for _, w := range []string{"pip install", "runserver", "como rodar", "para rodar", "instalação", "npm install"} {
			if strings.Contains(low, w) {
				out = append(out, issue{"README explicando como rodar (\"" + w + "\")", true})
				break
			}
		}
		if words := len(strings.Fields(readme)); words > 900 {
			out = append(out, issue{fmt.Sprintf("README com %d palavras: respostas longas demais", words), false})
		}
	}
	if hasQuestions && code && readme == "" && len(docs) == 0 {
		out = append(out, issue{"o enunciado tem perguntas e a entrega não tem as respostas", true})
	}

	if code && ai.DictatesCommits(desc) {
		path := folder
		if path == "" {
			path = "."
		}
		if p.Legacy {
			path = filepath.Join(folder, ai.DeliverDir)
		}
		log, _ := exec.Command("git", "-C", repoDir, "log", "--format=%s", "--", path).Output()
		n := 0
		if strings.TrimSpace(string(log)) != "" {
			n = len(strings.Split(strings.TrimSpace(string(log)), "\n"))
		}
		if n < 2 {
			out = append(out, issue{"o enunciado pede um commit por parte e a atividade tem " + countWord(n, "commit", "commits"), true})
		}
	}
	return out
}

func countWord(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
