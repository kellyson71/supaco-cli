package ai

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/kellyson71/supaco-cli/internal/api"
)

// Review é o parecer de quem corrige sem ter feito: não viu a conversa de quem resolveu, só o
// enunciado, a entrega e o histórico de commits, como o professor.
type Review struct {
	Approved  bool     `json:"aprovado"`
	Suspicion int      `json:"suspeita_ia"` // 0 (parece aluno) a 10 (escancarado)
	Problems  []string `json:"problemas"`
	Summary   string   `json:"resumo"`
	Rounds    int      `json:"rodadas,omitempty"`
	// O que fez o revisor desconfiar ou confiar, com a linha quando dá.
	AISigns    []string `json:"indicios_ia,omitempty"`
	HumanSigns []string `json:"indicios_humano,omitempty"`
	// Só na revisão avulsa com enunciado: nota estimada e o parecer por questão.
	Grade     *float64       `json:"nota_estimada,omitempty"`
	Questions []QuestionNote `json:"por_questao,omitempty"`
}

// QuestionNote é o parecer de uma questão do enunciado.
type QuestionNote struct {
	Q    interface{} `json:"q"` // número ou rótulo ("4a")
	OK   bool        `json:"ok"`
	Note string      `json:"obs"`
}

// MaxSuspicion: acima disso a entrega volta para ajuste mesmo aprovada no conteúdo.
const MaxSuspicion = 4

// OK diz se a entrega pode seguir.
func (r *Review) OK() bool {
	return r != nil && r.Approved && r.Suspicion <= MaxSuspicion && len(r.Problems) == 0
}

func reviewPrompt(t api.Task, repoDir, folder string) string {
	p := ActivityPaths(repoDir, folder)
	gitPath := folder
	if gitPath == "" {
		gitPath = "."
	}
	var sb strings.Builder
	sb.WriteString("Você é o professor da disciplina " + t.Course + " corrigindo a entrega de um aluno. Não foi você quem fez e você não conhece o aluno.\n\n")
	sb.WriteString("ENUNCIADO DA ATIVIDADE \"" + t.Title + "\":\n" + strings.TrimSpace(t.Description) + "\n\n")
	sb.WriteString("A ENTREGA é a pasta atual (" + p.Deliver + "), do jeito que o professor recebe. Ignore `" + HiddenDir + "/`, `" + WorkDir + "/` e `anexos/`: não fazem parte da entrega e você não deve ler nada deles.\n")
	sb.WriteString(fmt.Sprintf("O que conta é só o que o git versiona: liste com `git -C %s ls-files -- %s`. Arquivo ignorado pelo git (banco local, __pycache__, media/, tmp/) não chega ao professor e não é problema.\n", repoDir, gitPath))
	sb.WriteString(fmt.Sprintf("Veja também o histórico: `git -C %s log --format='%%h %%ad %%s' --date=format:%%H:%%M -- %s`. O horário dos commits entra só na nota de suspeita, nunca na lista de problemas (não há como corrigir sem falsificar datas).\n\n", repoDir, gitPath))
	sb.WriteString("Confira, um por um:\n")
	sb.WriteString("1. Cada item pedido foi feito? Cada pergunta foi respondida e está certa? Liste o que faltou ou está errado.\n")
	sb.WriteString("2. Se o enunciado manda como fazer os commits, os commits seguem isso (um por parte, com o nome pedido)? Se não manda, há mais de um commit e as mensagens parecem de aluno?\n")
	sb.WriteString("3. README: só pode existir se o enunciado pediu ou se há perguntas para responder num projeto de código. Nesse caso é texto puro, no máximo um `# Respostas`, sem subtítulos, listas, negrito ou blocos de código, e com respostas curtas. README explicando como rodar ou descrevendo o projeto é problema.\n")
	sb.WriteString("4. Há coisa que não foi pedida (suíte de testes, páginas ou recursos extras, scripts, arquivos de conferência, db.sqlite3, __pycache__)?\n")
	sb.WriteString("5. Há comentários no código, emojis, docstrings explicativas ou nomes que misturam o que o enunciado usa com outro padrão?\n")
	sb.WriteString("6. Quanto isto parece feito por IA? Pense em: texto formal demais ou perfeito demais, respostas longas e simétricas, conectivos como \"além disso\" e \"vale ressaltar\", código com tratamento de caso que ninguém pediu, histórico com um commit enorme, tudo feito de uma vez.\n\n")
	sb.WriteString("Não altere nenhum arquivo. Responda SOMENTE com um objeto JSON, sem texto antes ou depois:\n")
	sb.WriteString(`{"aprovado": true ou false, "suspeita_ia": 0 a 10, "problemas": ["cada problema concreto, com arquivo e o que corrigir"], "indicios_ia": ["arquivo:linha: o que parece de IA"], "indicios_humano": ["arquivo:linha: o que parece de aluno"], "resumo": "uma frase"}` + "\n")
	sb.WriteString("aprovado = true só se não faltar nada pedido e não houver problema. Seja exigente como um professor desconfiado.\n")
	return sb.String()
}

// RunReview chama o revisor numa sessão nova do Claude, só com leitura.
func RunReview(t api.Task, repoDir, folder string, lf io.Writer) (*Review, error) {
	p := ActivityPaths(repoDir, folder)
	r, err := callReviewer(reviewPrompt(t, repoDir, folder), p.Deliver,
		"Read,Glob,Grep,Bash(git log:*),Bash(git show:*),Bash(git ls-files:*),Bash(git -C:*),Bash(ls:*)")
	if err != nil {
		return nil, err
	}
	if lf != nil {
		fmt.Fprintf(lf, "Parecer do revisor: aprovado=%v suspeita=%d/10 · %s\n", r.Approved, r.Suspicion, r.Summary)
		for _, pr := range r.Problems {
			fmt.Fprintf(lf, "  - %s\n", pr)
		}
	}
	saveReview(p, r)
	_ = SaveReviewEntry(&ReviewEntry{
		Key: t.ID, Title: t.Title, Course: t.Course, Source: SourceActivity,
		Inputs: ReviewInputs{TaskID: t.ID, Paths: []string{p.Deliver}}, Review: r,
	})
	return r, nil
}

// callReviewer roda o revisor numa sessão nova do Claude, só com as ferramentas de leitura
// dadas, na pasta dir, e lê o JSON do parecer.
func callReviewer(prompt, dir, tools string) (*Review, error) {
	args := []string{"-p", prompt, "--output-format", "json", "--allowedTools", tools}
	if Model != "" {
		args = append(args, "--model", Model)
	}
	cmd := exec.Command(GetToolPath(ToolClaude), args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("revisor: %v", err)
	}
	var env struct {
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
	}
	text := string(out)
	if json.Unmarshal(out, &env) == nil && env.Result != "" {
		text = env.Result
	}
	if env.IsError || IsLimitError(text) {
		return nil, fmt.Errorf("revisor indisponível: %s", strings.TrimSpace(firstLine(text)))
	}
	i, j := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if i < 0 || j <= i {
		return nil, fmt.Errorf("revisor não devolveu JSON: %s", firstLine(text))
	}
	var r Review
	if err := json.Unmarshal([]byte(text[i:j+1]), &r); err != nil {
		return nil, fmt.Errorf("parecer ilegível: %v", err)
	}
	return &r, nil
}

// saveReview guarda o parecer junto do rascunho (fora da entrega), para consulta.
func saveReview(p Paths, r *Review) {
	if !p.Legacy {
		EnsureHiddenIgnored(p.Root)
	}
	dir := filepath.Dir(p.Work)
	if p.Legacy {
		dir = p.Work
	}
	_ = os.MkdirAll(dir, 0755)
	var sb strings.Builder
	fmt.Fprintf(&sb, "aprovado: %v\nsuspeita de IA: %d/10\n%s\n\n", r.Approved, r.Suspicion, r.Summary)
	for _, pr := range r.Problems {
		sb.WriteString("- " + pr + "\n")
	}
	_ = os.WriteFile(filepath.Join(dir, "revisao.md"), []byte(sb.String()), 0644)
}

// fixPrompt devolve o parecer para quem resolveu, na mesma conversa.
func fixPrompt(r *Review) string {
	var sb strings.Builder
	sb.WriteString("Um professor corrigiu a entrega sem saber como foi feita. Parecer:\n")
	fmt.Fprintf(&sb, "aprovado: %v · suspeita de IA: %d/10 · %s\n", r.Approved, r.Suspicion, r.Summary)
	for _, pr := range r.Problems {
		sb.WriteString("- " + pr + "\n")
	}
	sb.WriteString("\nCorrija tudo isso agora, seguindo as mesmas regras do início (só o pedido, README em texto puro quando couber, sem comentários).\n")
	sb.WriteString("Para o histórico ficar natural: o que faltava de uma parte vira um commit novo e curto (\"ajeitando o upload\", \"faltou a pergunta c\"). Se o enunciado dita os commits e o problema é justamente eles estarem errados, refaça esses commits desta atividade com `git rebase`/`git reset` local (ainda não foi feito push). Nunca altere a data de um commit. Não faça push.\n")
	return sb.String()
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}
