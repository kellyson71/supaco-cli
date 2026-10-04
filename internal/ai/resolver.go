package ai

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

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

// FindCourseRepo localiza ou cria o diretório da matéria em ~/Documentos/Github
// e calcula o nome da próxima pasta sequencial no padrão ATV-XXX-...
func FindCourseRepo(courseName, taskTitle string) (repoDir string, nextFolder string) {
	base := BaseGithubDir()
	_ = os.MkdirAll(base, 0755)

	normCourse := normalize(courseName)

	// Mapeamentos conhecidos específicos
	knownMap := map[string]string{
		"dsw":                                  "Desenvolvimento-de-Sistemas-Web",
		"desenvolvimento de sistemas web":      "Desenvolvimento-de-Sistemas-Web",
		"banco de dados":                       "banco-de-dados",
		"edl":                                  "EDL-estrutura-de-dados-lineares",
		"estrutura de dados lineares":          "EDL-estrutura-de-dados-lineares",
		"estrutura de dados":                   "EDL-estrutura-de-dados-lineares",
		"projeto integrador":                   "projeto-integrador",
		"projeto integrador dsw":               "projeto-integrador",
		"analise e projeto orientado a objetos": "analise-e-projeto-orientado-a-objetos",
		"apoo":                                 "analise-e-projeto-orientado-a-objetos",
	}

	for k, dir := range knownMap {
		if strings.Contains(normCourse, k) || strings.Contains(k, normCourse) {
			target := filepath.Join(base, dir)
			if _, err := os.Stat(target); err == nil {
				repoDir = target
				break
			}
		}
	}

	// Se não achou mapeamento estático, busca diretórios existentes em ~/Documentos/Github
	if repoDir == "" {
		entries, err := os.ReadDir(base)
		if err == nil {
			for _, e := range entries {
				if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				normEntry := normalize(e.Name())
				if strings.Contains(normCourse, normEntry) || strings.Contains(normEntry, normCourse) {
					repoDir = filepath.Join(base, e.Name())
					break
				}
			}
		}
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

	// 1. Se já existir uma pasta para esta mesma atividade, reaproveita
	reExact := regexp.MustCompile(fmt.Sprintf(`(?i)^ATV-\d{3}-%s$`, regexp.QuoteMeta(taskSlug)))
	for _, e := range entries {
		if e.IsDir() && reExact.MatchString(e.Name()) {
			return repoDir, e.Name()
		}
	}

	// 2. Se não existir, detecta a próxima numeração sequencial ATV-XXX
	re := regexp.MustCompile(`^ATV-(\d{3})`)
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

	nextFolder = fmt.Sprintf("ATV-%03d-%s", maxNum+1, taskSlug)
	return repoDir, nextFolder
}

// BuildPrompt gera o prompt enriquecido com todos os detalhes e diretrizes
func BuildPrompt(t api.Task, repoDir, nextFolder string, downloadResults ...[]DownloadResult) string {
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

	sb.WriteString("══ ORGANIZAÇÃO DO WORKSPACE E REPOSITÓRIOS GITHUB ══\n")
	sb.WriteString(fmt.Sprintf("1. Repositório da disciplina: `%s`\n", repoDir))
	sb.WriteString(fmt.Sprintf("2. Pasta da atividade a ser criada/utilizada: `%s`\n", nextFolder))
	sb.WriteString(fmt.Sprintf("   (Caminho completo: `%s`)\n", filepath.Join(repoDir, nextFolder)))
	sb.WriteString("3. Padrão do repositório: o estudante organiza cada atividade em pastas sequenciais `ATV-XXX-Nome-Da-Atividade`.\n")
	sb.WriteString("4. Caso a atividade envolva código, scripts ou relatórios:\n")
	sb.WriteString("   - Crie a pasta correspondente e implemente a solução nela.\n")
	sb.WriteString("   - Garanta que os arquivos estejam estruturados, limpos e prontos para commit/push no Git.\n\n")

	sb.WriteString("══ INTERAÇÃO OBRIGATÓRIA: FAÇA PERGUNTAS INTERATIVAS COM OPÇÕES ══\n")
	sb.WriteString("Antes de sair implementando ou tomando decisões sobre linguagem, arquitetura, formato de entrega ou requisitos não esclarecidos:\n")
	sb.WriteString("Você DEVE fazer perguntas interativas ao estudante apresentando alternativas claras e numeradas/selecionáveis para ele escolher e você prosseguir:\n")
	sb.WriteString("• No Antigravity CLI (agy / Gemini): Utilize a ferramenta `ask_question` para apresentar a pergunta e a lista de opções interativas diretamente na interface (estilo entrevista interativa /grill-me).\n")
	sb.WriteString("• No Claude Code (claude): Formule a pergunta com opções numeradas ([1] Opção A, [2] Opção B...) para o usuário responder de forma rápida e direta.\n")
	sb.WriteString("• No Codex CLI (codex): Apresente as alternativas com opções claras antes de avançar.\n\n")

	sb.WriteString(HumanStudentStyleDirectives())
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
	sb.WriteString("   • Formatação sóbria e limpa, compatível com um aluno entregando trabalho acadêmico real.\n")
	sb.WriteString("   • PROIBIDO o padrão manjado de IA de criar listas onde toda primeira palavra é em negrito (ex: evitar \"- **Definição:** ...\\n- **Importância:** ...\"). Use parágrafos normais e fluidos ou listas naturais sem forçar termos em negrito no início.\n")
	sb.WriteString("   • Ritmo de escrita humano e variado (burstiness): alterne frases curtas com frases mais explicativas. Evite parágrafos com frases todas do mesmo comprimento monótono de robô.\n")
	sb.WriteString("   • SEM floreios visuais: nada de emojis em documentos acadêmicos, sem bordas decorativas excessivas, sem separadores desnecessários.\n\n")

	sb.WriteString("4. CÓDIGO E SCRIPTS (.sql, .py, .js, .java, etc.):\n")
	sb.WriteString("   • Código funcional, limpo, bem indentado e direto.\n")
	sb.WriteString("   • SEM comentários óbvios em cada linha (ex: '// incrementa contador', '// seleciona registros do banco'). Estudantes reais não comentam a sintaxe óbvia da linguagem. Comente apenas lógicas de negócio não triviais.\n")
	sb.WriteString("   • SEM comentários condescendentes, travessões estilizados ou assinaturas de IA nos cabeçalhos.\n\n")

	sb.WriteString("5. IDENTIDADE E AUTORIA:\n")
	sb.WriteString("   • ZERO menções a inteligência artificial, ChatGPT, Claude, Gemini ou assistentes virtuais.\n")
	sb.WriteString("   • O trabalho deve ter a autoria e identidade do estudante Kellyson, como se tivesse sido 100% desenvolvido manualmente por ele.")
	return sb.String()
}

// BuildCmd constrói o comando para abrir o agente com bypass total de permissões
func BuildCmd(tool Tool, t api.Task, googleToken ...string) (*exec.Cmd, string, error) {
	tok := ""
	if len(googleToken) > 0 {
		tok = googleToken[0]
	}

	repoDir, nextFolder := FindCourseRepo(t.Course, t.Title)
	targetDir := filepath.Join(repoDir, nextFolder)
	_ = os.MkdirAll(targetDir, 0755)

	var downloads []DownloadResult
	if len(t.Materials) > 0 {
		downloads = DownloadTaskMaterials(t, targetDir, tok)
	}

	prompt := BuildPrompt(t, repoDir, nextFolder, downloads)

	var exe string
	for _, info := range AvailableTools() {
		if info.ID == tool && info.Available {
			exe = info.Path
			break
		}
	}
	if exe == "" {
		exe = string(tool)
	}

	var cmd *exec.Cmd
	switch tool {
	case ToolAgy:
		// Antigravity CLI com bypass total de permissões
		cmd = exec.Command(exe, "--dangerously-skip-permissions", "-i", prompt)
	case ToolClaude:
		// Claude Code com bypass total de permissões
		cmd = exec.Command(exe, "--dangerously-skip-permissions", prompt)
	case ToolCodex:
		// Codex CLI com bypass total de aprovações e sandbox
		cmd = exec.Command(exe, "--dangerously-bypass-approvals-and-sandbox", prompt)
	default:
		cmd = exec.Command(exe, "--dangerously-skip-permissions", "-i", prompt)
	}

	cmd.Dir = repoDir
	return cmd, repoDir, nil
}

// RunInteractive roda o agente conectado ao terminal interativo
func RunInteractive(tool Tool, t api.Task, googleToken ...string) error {
	tok := ""
	if len(googleToken) > 0 {
		tok = googleToken[0]
	}

	cmd, repoDir, err := BuildCmd(tool, t, tok)
	if err != nil {
		return err
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	_, nextFolder := FindCourseRepo(t.Course, t.Title)
	targetDir := filepath.Join(repoDir, nextFolder)

	fmt.Printf("\n📂 Repositório: %s\n", repoDir)
	fmt.Printf("📁 Pasta da atividade: %s\n", targetDir)
	fmt.Printf("🚀 Abrindo %s com permissão total...\n\n", tool)
	return cmd.Run()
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

