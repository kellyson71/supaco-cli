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

	// Detecta a próxima pasta ATV-XXX
	re := regexp.MustCompile(`^ATV-(\d{3})`)
	maxNum := 0
	entries, _ := os.ReadDir(repoDir)
	for _, e := range entries {
		if e.IsDir() {
			if m := re.FindStringSubmatch(e.Name()); len(m) > 1 {
				if n, err := strconv.Atoi(m[1]); err == nil && n > maxNum {
					maxNum = n
				}
			}
		}
	}

	taskSlug := slugify(taskTitle)
	// Remove prefixos redundantes como "Atividade-" se slugify gerou
	taskSlug = strings.TrimPrefix(taskSlug, "Atividade-")
	if taskSlug == "" {
		taskSlug = "Tarefa"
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
		sb.WriteString("Os anexos da atividade foram baixados na pasta `anexos/` da atividade para seu acesso direto:\n")
		for _, d := range downloads {
			if d.Success {
				sb.WriteString(fmt.Sprintf("  ✓ [BAIXADO] %s -> caminho local: `%s`\n", d.Title, d.Path))
			} else {
				sb.WriteString(fmt.Sprintf("  ⚠ [LINK] %s: %s (download automático: %v)\n", d.Title, d.Path, d.Error))
			}
		}
		sb.WriteString("\n")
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

	sb.WriteString("══ DIRETRIZES DE ESTILO E QUALIDADE (MUITO IMPORTANTE) ══\n")
	sb.WriteString("• Código e documentação limpos e profissionais, compatíveis com um aluno de graduação em TADS.\n")
	sb.WriteString("• SEM comentários óbvios, redundantes ou condescendentes no código.\n")
	sb.WriteString("• SEM travessões estilizados ou prolixidade desnecessária.\n")
	sb.WriteString("• ZERO menções a inteligência artificial (NÃO diga 'gerado por IA', 'como assistente de IA', etc.).\n")
	sb.WriteString("• Se a atividade não especificar algo importante (como linguagem ou framework a utilizar, banco de dados ou detalhes de escopo), **FAÇA PERGUNTAS diretamente ao usuário** antes de tomar decisões precipitadas.\n\n")

	sb.WriteString("Por favor, analise as instruções da atividade, confirme o entendimento com o usuário e inicie a resolução!")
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

	repoDir, nextFolder := FindCourseRepo(t.Course, t.Title)
	targetDir := filepath.Join(repoDir, nextFolder)
	_ = os.MkdirAll(targetDir, 0755)

	var downloads []DownloadResult
	if len(t.Materials) > 0 {
		fmt.Println("\n📥 Baixando anexos da atividade...")
		downloads = DownloadTaskMaterials(t, targetDir, tok)
		for _, d := range downloads {
			if d.Success {
				fmt.Printf("   ✓ Salvo: %s\n     (%s)\n", d.FileName, d.Path)
			} else {
				fmt.Printf("   ⚠ Falha ao baixar %s: %v\n", d.Title, d.Error)
			}
		}
	}

	cmd, _, err := BuildCmd(tool, t, tok)
	if err != nil {
		return err
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	fmt.Printf("\n📂 Repositório: %s\n", repoDir)
	fmt.Printf("📁 Pasta criada: %s\n", targetDir)
	fmt.Printf("🚀 Abrindo %s com permissão total (--dangerously-skip-permissions)...\n\n", tool)
	return cmd.Run()
}
