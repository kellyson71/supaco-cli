package ai

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
)

// HiddenDir guarda, dentro da pasta da atividade, o que só serviu para chegar na resposta
// (rascunhos, respostas.md, anexos do professor, o parecer do revisor). O git ignora pelo
// .git/info/exclude, que é local: nada disso nem o nome da pasta aparece no repositório.
const HiddenDir = ".supaco"

// Paths diz onde fica cada parte de uma atividade.
type Paths struct {
	Root    string // pasta da atividade (ou o repositório inteiro, se ela tem repositório próprio)
	Deliver string // o que o professor recebe
	Work    string // rascunhos e respostas.md
	Anexos  string // material do professor
	Legacy  bool   // modelo antigo, com entrega/ e trabalho/ lado a lado
}

// ActivityPaths resolve as pastas da atividade. Atividade antiga (com entrega/) continua igual;
// as novas entregam a própria pasta.
func ActivityPaths(repoDir, folder string) Paths {
	root := filepath.Join(repoDir, folder)
	if info, err := os.Stat(filepath.Join(root, DeliverDir)); err == nil && info.IsDir() {
		return Paths{Root: root, Deliver: filepath.Join(root, DeliverDir), Work: filepath.Join(root, WorkDir), Anexos: filepath.Join(root, "anexos"), Legacy: true}
	}
	hidden := filepath.Join(root, HiddenDir)
	return Paths{Root: root, Deliver: root, Work: filepath.Join(hidden, WorkDir), Anexos: filepath.Join(hidden, "anexos")}
}

// skipInDelivery: pastas e arquivos que nunca são entrega, mesmo estando na pasta.
var skipInDelivery = map[string]bool{
	HiddenDir: true, ".git": true, "__pycache__": true, "node_modules": true, "venv": true, ".venv": true,
	"media": true, "db.sqlite3": true, ".DS_Store": true,
}

// EnsureHiddenIgnored põe .supaco/ no exclude local do repositório (não no .gitignore, que é público).
func EnsureHiddenIgnored(repoDir string) {
	out, err := exec.Command("git", "-C", repoDir, "rev-parse", "--git-path", "info/exclude").Output()
	if err != nil {
		return
	}
	path := strings.TrimSpace(string(out))
	if !filepath.IsAbs(path) {
		path = filepath.Join(repoDir, path)
	}
	raw, _ := os.ReadFile(path)
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == HiddenDir+"/" {
			return
		}
	}
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	text := string(raw)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	_ = os.WriteFile(path, []byte(text+HiddenDir+"/\n"), 0644)
}

// ── Repositório próprio ───────────────────────────────────────────────────────

// ownRepoEntry liga uma atividade ao repositório próprio dela.
type ownRepoEntry struct {
	Course string    `json:"course"`
	Title  string    `json:"title"`
	Dir    string    `json:"dir"`
	At     time.Time `json:"at"`
}

func ownReposPath() string { return filepath.Join(config.Dir(), "repos.json") }

func loadOwnRepos() map[string]ownRepoEntry {
	out := map[string]ownRepoEntry{}
	if raw, err := os.ReadFile(ownReposPath()); err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func ownRepoKey(course, title string) string { return normalize(course) + "|" + normalize(title) }

// OwnRepoOf devolve o repositório próprio já combinado para a atividade ("" se ela vai no da matéria).
func OwnRepoOf(course, title string) string {
	if e, ok := loadOwnRepos()[ownRepoKey(course, title)]; ok {
		return e.Dir
	}
	return ""
}

var (
	// "façam um commit a cada parte", "commits separados", "commit por etapa"
	reCommitRule = regexp.MustCompile(`(?i)commits?\b[^.\n]{0,60}\b(cada|por|separad|parte|etapa|nome)|(cada|por)\s+(parte|etapa)[^.\n]{0,40}\bcommit`)
	// "crie um repositório", "repositório novo/próprio/separado"
	reOwnRepo = regexp.MustCompile(`(?i)(cri(e|ar|em)\s+(um\s+)?(novo\s+)?reposit[oó]rio|reposit[oó]rio\s+(novo|pr[oó]prio|separado|espec[ií]fico))`)
	// continua a atividade anterior
	reContinues = regexp.MustCompile(`(?i)(atividade anterior|parte anterior|na parte 1|continua(ção|ndo)? (d[ao]|a atividade)|em cima d[ao] (projeto|atividade))`)
)

// DictatesCommits diz se o enunciado manda como fazer os commits.
func DictatesCommits(description string) bool { return reCommitRule.MatchString(description) }

// wantsOwnRepo: o enunciado pede commits do jeito dele ou um repositório novo. Aí a pasta
// dentro do repositório da matéria vira ruído no histórico, e um repositório só da atividade
// fica mais limpo.
func wantsOwnRepo(t api.Task) bool {
	return DictatesCommits(t.Description) || reOwnRepo.MatchString(t.Description)
}

// PlanRepo decide, antes de resolver, se a atividade ganha repositório próprio. Continuação de
// uma atividade que já tinha repositório próprio (parte 2 do mesmo projeto) segue nele.
// Devolve o diretório ("" = repositório da matéria).
func PlanRepo(t api.Task) string {
	repos := loadOwnRepos()
	key := ownRepoKey(t.Course, t.Title)
	if e, ok := repos[key]; ok {
		return e.Dir
	}
	dir := ""
	if reContinues.MatchString(t.Description) {
		var latest ownRepoEntry
		for _, e := range repos {
			if normalize(e.Course) == normalize(t.Course) && e.At.After(latest.At) {
				latest = e
			}
		}
		if latest.Dir != "" {
			if _, err := os.Stat(latest.Dir); err == nil {
				dir = latest.Dir
			}
		}
	}
	if dir == "" && wantsOwnRepo(t) {
		base := BaseGithubDir()
		name := shortSlug(t.Title, 4)
		dir = filepath.Join(base, name)
		for i := 2; ; i++ {
			if _, err := os.Stat(dir); os.IsNotExist(err) {
				break
			}
			dir = filepath.Join(base, name+"-"+itoa(i))
		}
		_ = os.MkdirAll(dir, 0755)
		_ = exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
	}
	if dir == "" {
		return ""
	}
	repos[key] = ownRepoEntry{Course: t.Course, Title: t.Title, Dir: dir, At: time.Now()}
	if raw, err := json.MarshalIndent(repos, "", "  "); err == nil {
		_ = config.WriteFileAtomic(ownReposPath(), raw, 0600)
	}
	return dir
}

// OwnReposOfCourse lista os repositórios próprios da matéria (para o prompt saber deles).
func OwnReposOfCourse(course string) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range loadOwnRepos() {
		if normalize(e.Course) == normalize(course) && !seen[e.Dir] {
			seen[e.Dir] = true
			out = append(out, e.Dir)
		}
	}
	sort.Strings(out)
	return out
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// ── Nome curto de pasta ───────────────────────────────────────────────────────

var slugStop = map[string]bool{
	"a": true, "o": true, "as": true, "os": true, "de": true, "da": true, "do": true, "das": true, "dos": true,
	"e": true, "em": true, "com": true, "para": true, "pra": true, "na": true, "no": true, "um": true, "uma": true,
	"atividade": true, "parte": false,
}

// shortSlug: minúsculas, sem palavras vazias, no máximo max palavras ("Conexão com banco de dados" → "conexao-banco-dados").
func shortSlug(title string, max int) string {
	var words []string
	for _, w := range strings.Fields(normalize(title)) {
		if slugStop[w] {
			continue
		}
		words = append(words, w)
		if len(words) == max {
			break
		}
	}
	if len(words) == 0 {
		return "atividade"
	}
	return strings.Join(words, "-")
}

// ── Próximas atividades da matéria ────────────────────────────────────────────

// CourseTasks devolve as outras atividades pendentes da matéria (o main liga ao monitor).
// Entram no prompt só como contexto: o projeto já nasce pensando na parte 2.
var CourseTasks func(course, exceptID string) []api.Task

// ExtraPromptPath é onde ficam as instruções do estudante que entram em todo prompt
// (editadas pela janela, aba Prompt).
func ExtraPromptPath() string { return filepath.Join(config.Dir(), "prompt-extra.md") }

func extraPrompt() string {
	raw, err := os.ReadFile(ExtraPromptPath())
	if err != nil || strings.TrimSpace(string(raw)) == "" {
		return ""
	}
	return "\n\n══ INSTRUÇÕES DO ESTUDANTE (VALEM ACIMA DAS REGRAS GERAIS) ══\n" + strings.TrimSpace(string(raw)) + "\n"
}
