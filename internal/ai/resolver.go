package ai

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
)

type Tool string

const (
	ToolAgy    Tool = "agy"
	ToolClaude Tool = "claude"
	ToolCodex  Tool = "codex"
)

type ToolInfo struct {
	ID        Tool
	Name      string
	Path      string
	Available bool
}

func AvailableTools() []ToolInfo {
	tools := []ToolInfo{
		{ID: ToolAgy, Name: "Antigravity CLI (agy)"},
		{ID: ToolClaude, Name: "Claude Code (claude)"},
		{ID: ToolCodex, Name: "Codex CLI (codex)"},
	}
	for i := range tools {
		if p, err := exec.LookPath(string(tools[i].ID)); err == nil {
			tools[i].Path = p
			tools[i].Available = true
		} else {
			// caminhos comuns no ambiente do usuário
			home, _ := os.UserHomeDir()
			candidates := []string{
				filepath.Join(home, ".local", "bin", string(tools[i].ID)),
				filepath.Join(home, ".npm-global", "bin", string(tools[i].ID)),
				filepath.Join("/usr", "local", "bin", string(tools[i].ID)),
			}
			for _, c := range candidates {
				if _, err := os.Stat(c); err == nil {
					tools[i].Path = c
					tools[i].Available = true
					break
				}
			}
		}
	}
	return tools
}

func GetToolPath(id Tool) string {
	for _, t := range AvailableTools() {
		if t.ID == id && t.Available {
			return t.Path
		}
	}
	return string(id)
}

func BaseGithubDir() string {
	home, _ := os.UserHomeDir()
	p := filepath.Join(home, "Documentos", "Github")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return filepath.Join(home, "Documentos", "Github")
}

func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch r {
		case 'á', 'à', 'ã', 'â', 'ä':
			b.WriteRune('a')
		case 'é', 'ê', 'ë':
			b.WriteRune('e')
		case 'í', 'ï':
			b.WriteRune('i')
		case 'ó', 'ô', 'õ', 'ö':
			b.WriteRune('o')
		case 'ú', 'ü':
			b.WriteRune('u')
		case 'ç':
			b.WriteRune('c')
		default:
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
			} else {
				b.WriteRune(' ')
			}
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func slugify(s string) string {
	clean := normalize(s)
	words := strings.Fields(clean)
	var titleWords []string
	for _, w := range words {
		if len(w) > 0 {
			titleWords = append(titleWords, strings.ToUpper(w[:1])+w[1:])
		}
	}
	if len(titleWords) == 0 {
		return "Atividade"
	}
	return strings.Join(titleWords, "-")
}

// knownCourses liga o nome da turma no Classroom ao repositório da matéria.
var knownCourses = map[string]string{
	"dsw":                                   "Desenvolvimento-de-Sistemas-Web",
	"desenvolvimento de sistemas web":       "Desenvolvimento-de-Sistemas-Web",
	"banco de dados":                        "banco-de-dados",
	"edl":                                   "EDL-estrutura-de-dados-lineares",
	"estrutura de dados lineares":           "EDL-estrutura-de-dados-lineares",
	"estrutura de dados":                    "EDL-estrutura-de-dados-lineares",
	"projeto integrador":                    "projeto-integrador",
	"analise e projeto orientado a objetos": "analise-e-projeto-orientado-a-objetos",
	"apoo":                                  "analise-e-projeto-orientado-a-objetos",
}

// containsWords diz se as palavras de needle aparecem em sequência, inteiras, em hay.
// "dsw" está em "projeto integrador dsw", mas "projeto integrador" não está em "dsw".
func containsWords(hay, needle string) bool {
	if needle == "" {
		return false
	}
	return strings.Contains(" "+hay+" ", " "+needle+" ")
}

// knownCourseDir escolhe o repositório pelo nome da turma de forma determinística: nome
// exato primeiro, senão a chave mais longa contida no nome. Iterar o map direto deixava a
// ordem ao acaso, e "Projeto Integrador - DSW" e "DSW" trocavam de repositório entre si.
func knownCourseDir(normCourse string) string {
	if dir, ok := knownCourses[normCourse]; ok {
		return dir
	}
	best := ""
	for k := range knownCourses {
		if containsWords(normCourse, k) && (len(k) > len(best) || (len(k) == len(best) && k < best)) {
			best = k
		}
	}
	return knownCourses[best]
}

// matchExistingRepo procura uma pasta em base cujo nome bata com a turma. Só aceita casamento
// de palavras inteiras e, havendo mais de um, fica com o nome mais longo.
func matchExistingRepo(base, normCourse string) string {
	entries, err := os.ReadDir(base)
	if err != nil || normCourse == "" {
		return ""
	}
	best, bestLen := "", 0
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		normEntry := normalize(e.Name())
		if normEntry == normCourse {
			return filepath.Join(base, e.Name())
		}
		if len(normEntry) >= 4 && containsWords(normCourse, normEntry) && len(normEntry) > bestLen {
			best, bestLen = e.Name(), len(normEntry)
		}
	}
	if best == "" {
		return ""
	}
	return filepath.Join(base, best)
}

// FindCourseRepo localiza ou cria o diretório da matéria em ~/Documentos/Github
// e calcula o nome da próxima pasta sequencial no padrão ATV-XXX-...
func FindCourseRepo(courseName, taskTitle string) (repoDir string, nextFolder string) {
	// atividade com repositório próprio: a raiz dele é a pasta da atividade
	if own := OwnRepoOf(courseName, taskTitle); own != "" {
		return own, ""
	}
	base := BaseGithubDir()
	_ = os.MkdirAll(base, 0755)

	normCourse := normalize(courseName)

	if dir := knownCourseDir(normCourse); dir != "" {
		target := filepath.Join(base, dir)
		if _, err := os.Stat(target); err == nil {
			repoDir = target
		}
	}

	// Se não achou mapeamento estático, busca diretórios existentes em ~/Documentos/Github
	if repoDir == "" {
		repoDir = matchExistingRepo(base, normCourse)
	}

	// Se ainda não existir, define o nome padrão do repositório
	if repoDir == "" {
		repoSlug := strings.ReplaceAll(normalize(courseName), " ", "-")
		if repoSlug == "" {
			repoSlug = "disciplina"
		}
		repoDir = filepath.Join(base, repoSlug)
		_ = os.MkdirAll(repoDir, 0755)
	}

	// Garante que o repositório possua inicialização do git
	if _, err := os.Stat(filepath.Join(repoDir, ".git")); os.IsNotExist(err) {
		_ = exec.Command("git", "-C", repoDir, "init").Run()
	}

	taskSlug := slugify(taskTitle)
	// Remove prefixos redundantes como "Atividade-" se slugify gerou
	taskSlug = strings.TrimPrefix(taskSlug, "Atividade-")
	if taskSlug == "" {
		taskSlug = "Tarefa"
	}

	entries, _ := os.ReadDir(repoDir)

	// 1. Se já existir uma pasta para esta mesma atividade, reaproveita (nome antigo ou curto)
	short := shortSlug(taskTitle, 4)
	reExact := regexp.MustCompile(fmt.Sprintf(`(?i)^(ATV-\d{3}-%s|atv\d+-%s)$`, regexp.QuoteMeta(taskSlug), regexp.QuoteMeta(short)))
	for _, e := range entries {
		if e.IsDir() && reExact.MatchString(e.Name()) {
			return repoDir, e.Name()
		}
	}

	// 2. Se não existir, a próxima numeração; o nome novo é curto, como um aluno escreveria
	re := regexp.MustCompile(`(?i)^atv-?(\d+)`)
	maxNum := 0
	for _, e := range entries {
		if e.IsDir() {
			if m := re.FindStringSubmatch(e.Name()); len(m) > 1 {
				if n, err := strconv.Atoi(m[1]); err == nil && n > maxNum {
					maxNum = n
				}
			}
		}
	}

	nextFolder = fmt.Sprintf("atv%02d-%s", maxNum+1, short)
	return repoDir, nextFolder
}

// Toda atividade separa o que vai para o professor do que só serviu para chegar lá.
const (
	DeliverDir = "entrega"  // só o que é entregue: PDF de respostas, código final, arquivos pedidos
	WorkDir    = "trabalho" // rascunhos, testes, respostas.md (a fonte do PDF)
)

// Deliverables lista o que o professor recebe: no modelo novo, a pasta toda fora de .supaco/
// (e de restos de ferramenta como __pycache__ e db.sqlite3); no antigo, o conteúdo de entrega/.
func Deliverables(repoDir, folder string) []string {
	var out []string
	p := ActivityPaths(repoDir, folder)
	_ = filepath.WalkDir(p.Deliver, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if path != p.Deliver && (skipInDelivery[name] || strings.HasPrefix(name, ".")) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		// pasta antiga sem entrega/: rascunho e anexos do professor nunca foram entrega
		if d.IsDir() && !p.Legacy && filepath.Dir(path) == p.Root && (name == WorkDir || name == "anexos") {
			return filepath.SkipDir
		}
		if !d.IsDir() && !strings.HasSuffix(name, ".pyc") {
			out = append(out, path)
		}
		return nil
	})
	return out
}

// docExts são os arquivos que se anexam no Classroom; o resto de entrega/ é código, que vai por link.
var docExts = map[string]bool{".pdf": true, ".docx": true, ".doc": true, ".odt": true, ".pptx": true, ".ppt": true, ".xlsx": true}

// DeliveryPlan lê a pasta de entrega e diz como entregar: os documentos a anexar e se há
// código (que só então vai para o GitHub). Atividade de responder questões tem só o PDF;
// projeto tem só código; algumas têm os dois.
func DeliveryPlan(repoDir, folder string) (docs []string, code bool) {
	for _, f := range Deliverables(repoDir, folder) {
		if docExts[strings.ToLower(filepath.Ext(f))] {
			docs = append(docs, f)
		} else {
			code = true
		}
	}
	return docs, code
}

// previousActivities lista as outras pastas ATV da matéria, para a IA saber o que já foi feito.
func previousActivities(repoDir, current string) []string {
	entries, _ := os.ReadDir(repoDir)
	var out []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(strings.ToLower(e.Name()), "atv") && e.Name() != current {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// BuildPrompt gera o prompt enriquecido com todos os detalhes e diretrizes
func BuildPrompt(t api.Task, repoDir, nextFolder string, downloadResults ...[]DownloadResult) string {
	work := workRel(repoDir, nextFolder)
	var dueStr string
	if t.Due.IsZero() {
		dueStr = "Sem data de entrega definida pelo professor"
	} else {
		dueStr = t.Due.Format("02/01/2006 às 15:04")
		if t.Late {
			dueStr += " (atrasada)"
		}
	}

	var sb strings.Builder
	sb.WriteString("[CONTEXTO DA ATIVIDADE ACADÊMICA - IFRN / GOOGLE CLASSROOM]\n\n")
	sb.WriteString("Você foi invocado para auxiliar o estudante Kellyson na resolução de uma atividade acadêmica do Google Classroom / SUAP. Todas as informações a seguir são contexto real da tarefa a ser executada.\n\n")

	sb.WriteString("══ DADOS DO ESTUDANTE ══\n")
	sb.WriteString("• Nome: Kellyson Raphael Medeiros da Silva\n")
	sb.WriteString("• Matrícula: 20251094040030 · Campus Pau dos Ferros (CAMPUS PAU DOS FERROS)\n")
	sb.WriteString("• Curso: 09404 - Tecnologia em Análise e Desenvolvimento de Sistemas (2012) - TADS\n")
	sb.WriteString("• Período: 4º período de 7 (Ingresso 2025/1)\n")
	sb.WriteString("• IRA: 79,3\n\n")

	sb.WriteString("══ DADOS DA ATIVIDADE ══\n")
	sb.WriteString(fmt.Sprintf("• Disciplina: %s\n", t.Course))
	if t.Professor != "" {
		sb.WriteString(fmt.Sprintf("• Professor(a): %s\n", t.Professor))
	}
	sb.WriteString(fmt.Sprintf("• Título: %s\n", t.Title))
	sb.WriteString(fmt.Sprintf("• Prazo: %s\n", dueStr))
	if t.Link != "" {
		sb.WriteString(fmt.Sprintf("• Link no Classroom: %s\n", t.Link))
	}
	if strings.TrimSpace(t.Description) != "" {
		sb.WriteString(fmt.Sprintf("• Descrição / Instruções do Professor:\n%s\n", strings.TrimSpace(t.Description)))
	} else {
		sb.WriteString("• Descrição: (Sem descrição textual detalhada no Classroom; verifique o título e eventuais anexos)\n")
	}
	sb.WriteString("\n")

	var downloads []DownloadResult
	if len(downloadResults) > 0 {
		downloads = downloadResults[0]
	}

	if len(downloads) > 0 {
		sb.WriteString("══ ANEXOS E MATERIAIS BAIXADOS LOCALMENTE ══\n")
		for _, d := range downloads {
			if d.Success {
				sb.WriteString(fmt.Sprintf("  ✓ [BAIXADO] %s -> caminho local: `%s`\n", d.Title, d.Path))
			} else {
				sb.WriteString(fmt.Sprintf("  ⚠ [LINK] %s: %s (download automático: %v)\n", d.Title, d.Path, d.Error))
			}
		}
		sb.WriteString("\n")

		hasText := false
		for _, d := range downloads {
			if d.Success && d.ExtractedText != "" {
				if !hasText {
					sb.WriteString("══ CONTEÚDO EXTRAÍDO DOS ANEXOS (ENUNCIADO E INSTRUÇÕES) ══\n")
					hasText = true
				}
				sb.WriteString(fmt.Sprintf("\n--- Início do anexo: %s ---\n", d.FileName))
				sb.WriteString(d.ExtractedText)
				sb.WriteString(fmt.Sprintf("\n--- Fim do anexo: %s ---\n", d.FileName))
			}
		}
		if hasText {
			sb.WriteString("\n")
		}
	} else if len(t.Materials) > 0 {
		sb.WriteString("══ MATERIAIS E ANEXOS FORNECIDOS ══\n")
		for _, m := range t.Materials {
			sb.WriteString(fmt.Sprintf("  - %s: %s\n", m.Title, m.URL))
		}
		sb.WriteString("\n")
	}

	sb.WriteString(workspaceSection(t, repoDir, nextFolder))

	sb.WriteString("══ DOCUMENTOS ESCRITOS: MODELO PADRÃO (OBRIGATÓRIO) ══\n")
	sb.WriteString("Todo documento escrito da atividade (respostas de lista ou questionário, relatório, descrição, resumo, documentação) sai do mesmo modelo:\n")
	sb.WriteString("Vale para atividade só de escrever (lista, questionário, relatório). Perguntas dentro de um projeto de código vão no README, como explicado acima, e não viram PDF.\n")
	sb.WriteString("• Escreva o conteúdo em Markdown dentro de `" + work + "/` (`respostas.md`, `relatorio.md`...) e gere o PDF com `supaco doc " + work + "/<arquivo>.md`, rodado dentro da pasta da atividade. O comando aplica o modelo (logo à esquerda, título, disciplina, professor e aluno ao lado, texto corrido) e grava o PDF na pasta da atividade.\n")
	sb.WriteString("• PROIBIDO gerar .docx, .odt ou .pdf por conta própria (python-docx, LibreOffice, LaTeX, HTML, reportlab) e PROIBIDO editar ou preencher o arquivo do professor. O documento é sempre novo e sempre sai do `supaco doc`.\n")
	sb.WriteString("• CÓDIGO DENTRO DE DOCUMENTO É SEMPRE PRINT: coloque o código num bloco cercado com a linguagem (```sql, ```python, ```java...). O comando transforma cada bloco numa imagem com cara de captura do editor. Nunca cole código como texto solto, nem tire ou monte capturas por conta própria.\n")
	sb.WriteString("• Não coloque cabeçalho, nome, professor ou data no arquivo: o comando preenche. Um `# Título` na primeira linha troca o título, se o da atividade não servir.\n")
	sb.WriteString("• Formatação mínima: sem negrito, sem itálico, sem listas enfeitadas, sem introdução, sem conclusão.\n")
	sb.WriteString("Quando o documento é de RESPOSTAS (lista de exercícios, questionário, prática com comandos):\n")
	sb.WriteString("• NÃO copie o enunciado. Use só a numeração dele: `1.`, `2.`, `a)`, `b)`. Seções do enunciado viram `## Nome da seção`.\n")
	sb.WriteString("• Resposta seca, de aluno com preguiça: `a) resposta`. Só explique se a questão mandar explicar. Só justifique se pedir justificativa. Se pede um comando, a resposta é o comando e mais nada.\n")
	sb.WriteString("• Formato do arquivo:\n")
	sb.WriteString("    ## Chave estrangeira\n\n    1.\n    ```sql\n    ALTER TABLE fornecedor\n        ADD COLUMN nome VARCHAR(100) NOT NULL;\n    ```\n\n    2. Fica opcional porque nem todo produto tem fornecedor.\n    ```sql\n    ALTER TABLE produto ADD COLUMN fornecedor_id INT;\n    ```\n\n    3.\n    a) Sim.\n    b) 12 linhas.\n\n")

	sb.WriteString("══ INTERAÇÃO OBRIGATÓRIA: FAÇA PERGUNTAS INTERATIVAS COM OPÇÕES ══\n")
	sb.WriteString("Antes de sair implementando ou tomando decisões sobre linguagem, arquitetura, formato de entrega ou requisitos não esclarecidos:\n")
	sb.WriteString("Você DEVE fazer perguntas interativas ao estudante apresentando alternativas claras e numeradas/selecionáveis para ele escolher e você prosseguir:\n")
	sb.WriteString("• No Antigravity CLI (agy / Gemini): Utilize a ferramenta `ask_question` para apresentar a pergunta e a lista de opções interativas diretamente na interface (estilo entrevista interativa /grill-me).\n")
	sb.WriteString("• No Claude Code (claude): Formule a pergunta com opções numeradas ([1] Opção A, [2] Opção B...) para o usuário responder de forma rápida e direta.\n")
	sb.WriteString("• No Codex CLI (codex): Apresente as alternativas com opções claras antes de avançar.\n\n")

	sb.WriteString(HumanStudentStyleDirectives())
	sb.WriteString(extraPrompt())
	sb.WriteString("\n\n• Se a atividade não especificar algo importante (como linguagem ou framework a utilizar, banco de dados ou detalhes de escopo), **FAÇA PERGUNTAS diretamente ao usuário** com opções antes de tomar decisões precipitadas.\n\n")

	sb.WriteString("Por favor, analise as instruções da atividade e os anexos transcritos acima, esclareça quaisquer dúvidas pendentes com o estudante apresentando opções e inicie a resolução!")
	return sb.String()
}

// HumanStudentStyleDirectives retorna as diretrizes completas de estilo natural, tom de estudante e anti-padrões de IA
func HumanStudentStyleDirectives() string {
	var sb strings.Builder
	sb.WriteString("══ DIRETRIZES DE ESTILO, ESCRITA NATURAL E ANTI-PADRÕES DE IA (HUMANIZAÇÃO OBRIGATÓRIA) ══\n")
	sb.WriteString("Você deve agir e redigir como um estudante universitário autêntico de graduação em TADS (IFRN), mantendo um tom natural, simples, direto e sem qualquer traço característico de texto gerado por IA:\n\n")

	sb.WriteString("1. TOM DO ESTUDANTE (SIMPLES, DIRETO E PRAGMÁTICO):\n")
	sb.WriteString("   • Responda exatamente o que foi solicitado pelo professor, sem enrolação ou 'encher linguiça'.\n")
	sb.WriteString("   • Se a questão pede uma explicação, seja conciso e direto ao ponto. Não transforme uma resposta simples em uma redação prolixa de vários parágrafos.\n")
	sb.WriteString("   • SEM preâmbulos artificiais de IA: NUNCA inicie respostas com frases como \"Neste trabalho iremos analisar...\", \"Com certeza! Abaixo está a resolução...\", \"Com base nos dados fornecidos...\", \"Vamos resolver a questão...\". Comece respondendo o conteúdo diretamente.\n")
	sb.WriteString("   • SEM conclusões genéricas que apenas resumem o que já foi dito (elimine parágrafos vazios do tipo \"Em suma, podemos concluir que...\", \"Dessa forma, conclui-se que...\", \"Em conclusão...\"). Termine a resposta assim que o conteúdo pedido for entregue.\n\n")

	sb.WriteString("2. ELIMINAÇÃO TOTAL DE CLICHÊS E CONECTIVOS DE IA:\n")
	sb.WriteString("   • PROIBIDO o uso mecânico e repetitivo de conectivos e palavras típicas de ChatGPT: \"Além disso\", \"Portanto\", \"Dessa forma\", \"É crucial destacar\", \"Vale ressaltar\", \"No cenário atual\", \"Mergulhar em\", \"Ecossistema robusto\", \"Fundamental\", \"Em suma\".\n")
	sb.WriteString("   • Conecte as ideias pela lógica do argumento ou pontuação simples, e não por conectivos de transição engessados em cada início de frase.\n")
	sb.WriteString("   • Evite a fórmula batida de contraste de IA: \"Não se trata apenas de X, mas sim de Y\".\n\n")

	sb.WriteString("3. FORMATAÇÃO NATURAL DE DOCUMENTOS (DOCX, MD, RELATÓRIOS E RESPOSTAS TEÓRICAS):\n")
	sb.WriteString("   • Respostas de questionário e lista de exercícios seguem o MODELO PADRÃO descrito acima (respostas.md + `supaco doc`). O que vem abaixo vale para o texto em si.\n")
	sb.WriteString("   • Formatação sóbria e limpa, compatível com um aluno entregando trabalho acadêmico real.\n")
	sb.WriteString("   • PROIBIDO o padrão manjado de IA de criar listas onde toda primeira palavra é em negrito (ex: evitar \"- **Definição:** ...\\n- **Importância:** ...\"). Use parágrafos normais e fluidos ou listas naturais sem forçar termos em negrito no início.\n")
	sb.WriteString("   • Ritmo de escrita humano e variado (burstiness): alterne frases curtas com frases mais explicativas. Evite parágrafos com frases todas do mesmo comprimento monótono de robô.\n")
	sb.WriteString("   • SEM floreios visuais: nada de emojis em documentos acadêmicos, sem bordas decorativas excessivas, sem separadores desnecessários.\n\n")

	sb.WriteString("   • README só se o enunciado pedir ou se houver perguntas para responder num projeto de código. Aí é bloco de notas: no máximo `# Respostas` no topo e o resto texto puro e curto. Um README que parece documentação de produto denuncia a IA na hora.\n\n")

	sb.WriteString("4. CÓDIGO E SCRIPTS (.sql, .py, .js, .java, etc.):\n")
	sb.WriteString("   • Código funcional, limpo, bem indentado e direto.\n")
	sb.WriteString("   • Mensagens de erro e de validação curtas e secas, do jeito que um aluno escreve: \"Título muito curto.\", \"O ISBN precisa ter 13 dígitos.\", \"Capa maior que 1 MB.\". Nada de frase didática ou de atendimento (\"Confira o ano...\", \"Escolha uma imagem menor.\", \"Escreva o título completo\"), e só onde o enunciado pede validação; o resto fica com a mensagem padrão do framework.\n")
	sb.WriteString("   • Sem tratamento de caso que ninguém pediu (normalizar maiúsculas, aparar espaços, checagens defensivas extras): faça o pedido e pare.\n")
	sb.WriteString("   • SEM comentários no código. Nem óbvios ('// incrementa contador') nem explicando decisões ('# redireciona pra nao duplicar'). Só comente se o enunciado pedir código comentado.\n")
	sb.WriteString("   • SEM comentários condescendentes, travessões estilizados ou assinaturas de IA nos cabeçalhos.\n\n")

	sb.WriteString("5. IDENTIDADE E AUTORIA:\n")
	sb.WriteString("   • ZERO menções a inteligência artificial, ChatGPT, Claude, Gemini ou assistentes virtuais.\n")
	sb.WriteString("   • O trabalho deve ter a autoria e identidade do estudante Kellyson, como se tivesse sido 100% desenvolvido manualmente por ele.")
	return sb.String()
}

// BuildCmd constrói o comando para abrir o agente com bypass total de permissões
func BuildCmd(tool Tool, t api.Task, googleToken ...string) (*exec.Cmd, string, error) {
	cmd, rec, err := buildInteractive(tool, t, googleToken...)
	if err != nil {
		return nil, "", err
	}
	return cmd, rec.RepoDir, nil
}

// buildInteractive prepara a pasta, baixa os anexos e monta o comando do agente no terminal.
// Devolve também o registro da resolução, já com a sessão do Claude quando é ele quem roda.
func buildInteractive(tool Tool, t api.Task, googleToken ...string) (*exec.Cmd, *AutoTaskRecord, error) {
	tok := ""
	if len(googleToken) > 0 {
		tok = googleToken[0]
	}

	PlanRepo(t) // enunciado que dita commits ganha repositório próprio
	repoDir, nextFolder := FindCourseRepo(t.Course, t.Title)
	EnsureHiddenIgnored(repoDir)
	targetDir := filepath.Join(repoDir, nextFolder)
	_ = os.MkdirAll(targetDir, 0755)

	var downloads []DownloadResult
	if len(t.Materials) > 0 {
		downloads = DownloadTaskMaterials(t, targetDir, tok)
	}

	prompt := BuildPrompt(t, repoDir, nextFolder, downloads)
	exe := GetToolPath(tool)
	rec := &AutoTaskRecord{
		TaskID: t.ID, Title: t.Title, Course: t.Course, Description: t.Description,
		Due: t.Due, Link: t.Link, Late: t.Late, Professor: t.Professor, Materials: t.Materials,
		RepoDir: repoDir, Folder: nextFolder, StartedAt: time.Now(), Status: StatusRunning,
		ToolUsed: string(tool), PID: os.Getpid(), Interactive: true, Phase: "No terminal",
	}

	var cmd *exec.Cmd
	switch tool {
	case ToolClaude:
		// Claude Code com bypass total de permissões, no modelo configurado e com sessão retomável
		rec.SessionID = newSessionID()
		cmd = exec.Command(exe, append(claudeFlags("--session-id", rec.SessionID), prompt)...)
	case ToolCodex:
		// Codex CLI com bypass total de aprovações e sandbox
		cmd = exec.Command(exe, "--dangerously-bypass-approvals-and-sandbox", prompt)
	default:
		// Antigravity CLI com bypass total de permissões
		cmd = exec.Command(exe, "--dangerously-skip-permissions", "-i", prompt)
	}
	cmd.Dir = repoDir
	return cmd, rec, nil
}

// InteractiveCmd devolve o comando do agente e a função que fecha o registro quando ele termina.
// Serve para quem controla o terminal por conta própria (o painel suspende a tela e roda o comando).
func InteractiveCmd(tool Tool, t api.Task, googleToken ...string) (*exec.Cmd, func(error), error) {
	if prev := GetAutoRecord(t.ID); prev.Active() {
		return nil, nil, fmt.Errorf("atividade já está em andamento")
	}
	cmd, rec, err := buildInteractive(tool, t, googleToken...)
	if err != nil {
		return nil, nil, err
	}
	_ = SaveAutoRecord(rec)
	fire("started", rec)
	done := func(runErr error) {
		rec.Status, rec.Phase, rec.Step, rec.PID = StatusCompleted, "", "", 0
		rec.FinishedAt = time.Now()
		_ = SaveAutoRecord(rec)
		fire("done", rec)
	}
	return cmd, done, nil
}

// RunInteractive roda o agente conectado ao terminal interativo
func RunInteractive(tool Tool, t api.Task, googleToken ...string) error {
	cmd, done, err := InteractiveCmd(tool, t, googleToken...)
	if err != nil {
		return err
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	fmt.Printf("\n📂 Repositório: %s\n", cmd.Dir)
	fmt.Printf("🚀 Abrindo %s com permissão total...\n\n", tool)
	runErr := cmd.Run()
	done(runErr)
	return runErr
}

// GetSubmissionURL detecta a URL de entrega da atividade no GitHub
func GetSubmissionURL(courseName, taskTitle, customLink string) (string, string, string, []string) {
	repoDir, taskFolder := FindCourseRepo(courseName, taskTitle)
	var warnings []string

	if customLink != "" && (strings.HasPrefix(customLink, "http://") || strings.HasPrefix(customLink, "https://")) {
		return customLink, repoDir, taskFolder, warnings
	}

	// Tenta obter remote do repositório
	out, err := exec.Command("git", "-C", repoDir, "remote", "get-url", "origin").Output()
	rawRemote := strings.TrimSpace(string(out))

	var baseURL string
	if err == nil && rawRemote != "" {
		// Converte git@github.com:user/repo.git ou https://user@github.com/user/repo.git
		r := rawRemote
		r = strings.TrimSuffix(r, ".git")
		if strings.HasPrefix(r, "git@github.com:") {
			baseURL = "https://github.com/" + strings.TrimPrefix(r, "git@github.com:")
		} else if strings.HasPrefix(r, "https://") {
			if idx := strings.Index(r, "@github.com/"); idx != -1 {
				baseURL = "https://github.com/" + r[idx+len("@github.com/"):]
			} else {
				baseURL = r
			}
		} else {
			baseURL = r
		}
	} else {
		// Repositório local sem remote ou não inicializado: infere o padrão do usuário (kellyson71)
		repoBase := filepath.Base(repoDir)
		baseURL = fmt.Sprintf("https://github.com/kellyson71/%s", repoBase)
		warnings = append(warnings, "Repositório local ainda não possui 'git remote origin' configurado.")
	}

	// Detecta branch atual
	branchOut, branchErr := exec.Command("git", "-C", repoDir, "rev-parse", "--abbrev-ref", "HEAD").Output()
	branch := strings.TrimSpace(string(branchOut))
	if branchErr != nil || branch == "" || branch == "HEAD" {
		branch = "main"
	}

	submissionURL := fmt.Sprintf("%s/tree/%s/%s", baseURL, branch, taskFolder)
	switch {
	case taskFolder == "" && (branch == "main" || branch == "master"):
		submissionURL = baseURL // repositório próprio: o link é o repositório
	case taskFolder == "":
		submissionURL = fmt.Sprintf("%s/tree/%s", baseURL, branch)
	case ActivityPaths(repoDir, taskFolder).Legacy:
		submissionURL += "/" + DeliverDir // modelo antigo: o professor recebe só entrega/
	}

	// Verifica se há alterações não commitadas ou branch desatualizada
	statusOut, _ := exec.Command("git", "-C", repoDir, "status", "--porcelain").Output()
	if len(strings.TrimSpace(string(statusOut))) > 0 {
		warnings = append(warnings, "Existem arquivos modificados ou não commitados no repositório.")
	}

	aheadOut, _ := exec.Command("git", "-C", repoDir, "status", "-sb").Output()
	if strings.Contains(string(aheadOut), "[ahead") {
		warnings = append(warnings, "Existem commits locais pendentes de push para o GitHub ('git push').")
	}

	return submissionURL, repoDir, taskFolder, warnings
}

// workRel é o caminho do rascunho relativo à pasta da atividade (o agente roda de dentro dela ou
// do repositório; o prompt sempre mostra os dois).
func workRel(repoDir, folder string) string {
	p := ActivityPaths(repoDir, folder)
	if rel, err := filepath.Rel(p.Root, p.Work); err == nil {
		return filepath.ToSlash(rel)
	}
	return HiddenDir + "/" + WorkDir
}

// workspaceSection explica onde fica cada coisa, como versionar e o que entra na entrega.
func workspaceSection(t api.Task, repoDir, folder string) string {
	p := ActivityPaths(repoDir, folder)
	work := workRel(repoDir, folder)
	gitPath := folder
	if gitPath == "" {
		gitPath = "."
	}
	var sb strings.Builder
	sb.WriteString("══ ONDE FICA CADA COISA ══\n")
	if folder == "" {
		sb.WriteString(fmt.Sprintf("1. Esta atividade tem repositório próprio: `%s`. A raiz dele é a entrega, e o professor recebe o link do repositório.\n", repoDir))
		if entries, _ := os.ReadDir(repoDir); len(entries) > 1 {
			sb.WriteString("   O repositório já tem o projeto de uma atividade anterior: continue em cima dele, no mesmo histórico, sem recomeçar.\n")
		} else {
			sb.WriteString("   Se a atividade continua uma anterior, o primeiro commit é a cópia do projeto anterior (sem banco, sem README, sem restos), com uma mensagem como \"projeto da atividade anterior\".\n")
		}
	} else {
		sb.WriteString(fmt.Sprintf("1. Repositório da disciplina: `%s`. Pasta desta atividade: `%s` (caminho completo `%s`).\n", repoDir, folder, p.Root))
		sb.WriteString("   O professor recebe o link da pasta. O nome dela já está definido: não renomeie.\n")
	}
	if p.Legacy {
		sb.WriteString("2. Esta atividade é do modelo antigo: o que é entregue fica em `" + DeliverDir + "/` e o rascunho em `" + WorkDir + "/`. Mantenha assim.\n")
	} else {
		sb.WriteString("2. A pasta da atividade É a entrega: só o que o professor vai receber (o código pedido, o PDF, o README quando couber).\n")
		sb.WriteString("   Rascunho, respostas.md, scripts de teste, dados de exemplo e conversões ficam em `" + work + "/`. O material do professor já baixado está em `" + filepath.ToSlash(filepath.Join(HiddenDir, "anexos")) + "/`: não altere.\n")
		sb.WriteString("   `" + HiddenDir + "/` é ignorado só nesta máquina e nunca vai para o GitHub. Nunca cite essa pasta, o supaco ou o rascunho em arquivo nenhum da entrega.\n")
	}
	sb.WriteString("3. Nada além do pedido: sem suíte de testes (deixe o tests.py padrão), sem página, rota, validação ou recurso extra, sem script de conferência na entrega. Banco local (db.sqlite3), media/ e __pycache__ vão no .gitignore.\n")
	sb.WriteString("4. Nomes: quando o enunciado cita um nome explícito (model `Livro`, `LivroModelForm`, campo `titulo`, template, rota), use exatamente esse nome, mesmo que a atividade anterior use outro: renomeie o que for preciso, com migração. No que o enunciado não nomeia, mantenha o padrão do projeto anterior. Nunca misture inglês e português no mesmo conjunto (model, campos, forms, rotas, templates).\n\n")

	sb.WriteString("══ COMMITS ══\n")
	sb.WriteString("Commite durante o trabalho, como o aluno faria, um commit por passo concluído, sempre só desta atividade:\n")
	sb.WriteString(fmt.Sprintf("    git -C %s add -- %s && git -C %s commit -m \"mensagem\"\n", repoDir, gitPath, repoDir))
	sb.WriteString("Nunca `git add -A` ou `git add .` na raiz do repositório da matéria (há outras pastas lá). Não faça push: a entrega publica.\n")
	if DictatesCommits(t.Description) {
		sb.WriteString("ESTE ENUNCIADO DITA OS COMMITS. Faça exatamente um commit para cada parte pedida, na ordem, com a mensagem no formato do exemplo do enunciado (ex.: \"Parte 1: validadores\", \"Parte 2: upload da capa\"). Nenhum commit com mais de uma parte.\n")
	} else {
		sb.WriteString("Mensagens curtas e minúsculas, sem prefixo de número de atividade e sem copiar o título: \"model e admin\", \"form de cadastro\", \"listagem com filtro\". Nunca um commit único com tudo.\n")
	}
	sb.WriteString("Se o enunciado pedir uma branch com nome definido, trabalhe nela.\n\n")

	sb.WriteString("══ PERGUNTAS E README ══\n")
	sb.WriteString("• Projeto de código com perguntas no enunciado: as respostas vão no README.md da pasta da atividade, num commit próprio no fim (\"respostas das perguntas\").\n")
	sb.WriteString("  O README é um bloco de notas: no máximo `# Respostas` na primeira linha e o resto texto puro. Sem subtítulos, sem listas com `-`, sem negrito, sem tabelas, sem emojis, sem bloco de código.\n")
	sb.WriteString("  Use só a numeração do enunciado (\"1.2\", \"a)\") e responda curto, do jeito que se fala: \"a) Porque modularizando a gente evita repetir código e fica mais fácil de mexer depois.\" Uma ou duas frases por item; mais só se a questão pedir para explicar ou descrever.\n")
	sb.WriteString("  Pergunta que manda reproduzir algo: reproduza de verdade (no rascunho) e escreva o que aconteceu.\n")
	sb.WriteString("• Sem perguntas e sem o enunciado pedir README: NÃO crie README, nem para explicar como rodar.\n")
	sb.WriteString("• O enunciado pediu README com algo específico: coloque só aquilo, em texto puro.\n")
	sb.WriteString("• Atividade só de escrever (lista, questionário, relatório, sem código): o PDF do modelo padrão, descrito abaixo, e nada vai para o GitHub.\n\n")

	if prev := previousActivities(repoDir, folder); len(prev) > 0 || len(OwnReposOfCourse(t.Course)) > 0 {
		sb.WriteString("══ ATIVIDADES ANTERIORES DESTA DISCIPLINA ══\n")
		if len(prev) > 0 {
			sb.WriteString("Pastas no repositório da matéria: " + strings.Join(prev, ", ") + "\n")
		}
		if own := OwnReposOfCourse(t.Course); len(own) > 0 {
			sb.WriteString("Repositórios próprios de atividades desta matéria: " + strings.Join(own, ", ") + "\n")
		}
		sb.WriteString("ANTES de começar, veja se esta atividade continua uma anterior (\"com base na atividade anterior\", mesmo projeto, mesmas tabelas, mesmo tema). Se continua, parta do que já foi feito e mantenha nomes e decisões; se não, ignore as anteriores.\n\n")
	}
	if CourseTasks != nil {
		if next := CourseTasks(t.Course, t.ID); len(next) > 0 {
			sb.WriteString("══ PRÓXIMAS ATIVIDADES DA MATÉRIA (SÓ CONTEXTO) ══\n")
			sb.WriteString("Outras atividades já publicadas nesta matéria. Se alguma continua o mesmo projeto (uma parte 2), faça esta já deixando o caminho pronto para ela: nomes, estrutura e modelagem que não precisem ser refeitos. NÃO implemente nada delas e nunca as mencione em código, commit ou README.\n")
			for _, n := range next {
				desc := strings.Join(strings.Fields(n.Description), " ")
				if r := []rune(desc); len(r) > 400 {
					desc = string(r[:400]) + "…"
				}
				sb.WriteString(fmt.Sprintf("• %s: %s\n", n.Title, desc))
			}
			sb.WriteString("\n")
		}
	}
	return sb.String()
}
