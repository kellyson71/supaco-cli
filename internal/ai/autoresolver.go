package ai

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/notify"
)

// IsLimitError detecta se a saída indica exaustão de limites, cota, créditos ou faturamento
func IsLimitError(output string) bool {
	lower := strings.ToLower(output)
	indicators := []string{
		"spend limit",
		"monthly spend limit",
		"rate limit",
		"limit resets",
		"usage limit",
		"credit balance",
		"too low",
		"quota",
		"exceeded your current quota",
		"insufficient_quota",
		"429",
		"too many requests",
		"overloaded",
		"billing",
		"hit your monthly",
		"you've hit your",
	}
	for _, ind := range indicators {
		if strings.Contains(lower, ind) {
			return true
		}
	}
	return false
}

// BuildBackgroundPrompt constrói o prompt específico para execução autônoma em background
func BuildBackgroundPrompt(t api.Task, repoDir, nextFolder string, downloadResults ...[]DownloadResult) string {
	basePrompt := BuildPrompt(t, repoDir, nextFolder, downloadResults...)

	targetFolder := filepath.Join(repoDir, nextFolder)
	bgDirective := fmt.Sprintf(`══ MODO DE EXECUÇÃO: AUTÔNOMO EM SEGUNDO PLANO ══
Você foi invocado para resolver esta atividade 100%% de forma autônoma em segundo plano (background).
1. Analise cuidadosamente todos os enunciados, instruções e o conteúdo dos anexos transcritos acima.
2. Implemente a solução completa diretamente na pasta da atividade:
   Pasta: %s
   - Crie todos os arquivos de código, scripts (.sql, .py, .js, etc.), documentação ou relatórios necessários.
   - Deixe tudo organizado, limpo e testado, pronto para commit e push no Git.
3. NÃO faça perguntas interativas nem pause aguardando o usuário, pois não há terminal interativo anexado.
4. Assuma as decisões de implementação mais recomendadas e compatíveis com a grade curricular de TADS.`, targetFolder)

	// Substitui a seção interativa de perguntas e o fechamento pela diretriz autônoma
	const interSec = "══ INTERAÇÃO OBRIGATÓRIA: FAÇA PERGUNTAS INTERATIVAS COM OPÇÕES ══"
	if idx := strings.Index(basePrompt, interSec); idx != -1 {
		basePrompt = basePrompt[:idx] + bgDirective + "\n\n" + `══ DIRETRIZES DE ESTILO E QUALIDADE (MUITO IMPORTANTE) ══
• Código e documentação limpos e profissionais, compatíveis com um aluno de graduação em TADS.
• SEM comentários óbvios, redundantes ou condescendentes no código.
• SEM travessões estilizados ou prolixidade desnecessária.
• ZERO menções a inteligência artificial (NÃO diga 'gerado por IA', 'como assistente de IA', etc.).

Por favor, analise as instruções da atividade e os anexos transcritos acima e implemente agora a solução completa salvando os arquivos diretamente na pasta da atividade!`
	}

	return basePrompt
}

// ResolveInBackground orquestra a resolução em segundo plano:
// 1. Tenta com a IA preferida (claude por padrão)
// 2. Se falhar por limite de gastos/créditos/quota, faz fallback automático para a outra IA
// 3. Ao finalizar, abre o resultado automaticamente (PDF, código no GitHub, ou pasta)
func ResolveInBackground(task api.Task, googleToken string, preferredTool Tool, pid int, onStatus func(string)) (*AutoTaskRecord, error) {
	if onStatus == nil {
		onStatus = func(string) {}
	}

	repoDir, nextFolder := FindCourseRepo(task.Course, task.Title)
	targetDir := filepath.Join(repoDir, nextFolder)
	_ = os.MkdirAll(targetDir, 0755)

	logDir := filepath.Join(config.Dir(), "logs")
	_ = os.MkdirAll(logDir, 0755)
	logFile := filepath.Join(logDir, fmt.Sprintf("%s.log", nextFolder))

	lf, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return nil, err
	}
	defer lf.Close()

	rec := &AutoTaskRecord{
		TaskID:      task.ID,
		Title:       task.Title,
		Course:      task.Course,
		Description: task.Description,
		Due:         task.Due,
		Link:        task.Link,
		Late:        task.Late,
		Professor:   task.Professor,
		Materials:   task.Materials,
		RepoDir:     repoDir,
		Folder:      nextFolder,
		StartedAt:   time.Now(),
		Status:      StatusRunning,
		ToolUsed:    string(preferredTool),
		LogFile:     logFile,
		PID:         pid,
	}
	_ = SaveAutoRecord(rec)

	toolName := toolDisplayName(preferredTool)
	msgStart := fmt.Sprintf("[%s] Iniciando resolução automática: %s (%s) · IA: %s\n",
		time.Now().Format("15:04:05"), task.Title, task.Course, toolName)
	_, _ = lf.WriteString(msgStart)
	onStatus(msgStart)

	_ = notify.Send("SUPACO · Nova Atividade 🚀",
		fmt.Sprintf("%s\n%s · Resolvendo em segundo plano com %s...", task.Title, task.Course, toolName), "normal")

	// 1. Baixar anexos
	var downloads []DownloadResult
	if len(task.Materials) > 0 {
		_, _ = lf.WriteString(fmt.Sprintf("[%s] Baixando materiais e anexos...\n", time.Now().Format("15:04:05")))
		downloads = DownloadTaskMaterials(task, targetDir, googleToken)
		for _, d := range downloads {
			if d.Success {
				_, _ = lf.WriteString(fmt.Sprintf("  ✓ Anexo baixado: %s\n", d.Title))
			} else {
				_, _ = lf.WriteString(fmt.Sprintf("  ⚠ Anexo com aviso: %s (%v)\n", d.Title, d.Error))
			}
		}
	}

	prompt := BuildBackgroundPrompt(task, repoDir, nextFolder, downloads)

	// 2. Executar a IA preferida
	primaryPath := GetToolPath(preferredTool)
	_, _ = lf.WriteString(fmt.Sprintf("\n[%s] Executando %s (%s)...\n", time.Now().Format("15:04:05"), toolName, primaryPath))

	var primaryBuf bytes.Buffer
	primaryWriter := io.MultiWriter(lf, &primaryBuf)

	cmd := exec.Command(primaryPath, "--dangerously-skip-permissions", "-p", prompt)
	cmd.Dir = repoDir
	cmd.Stdout = primaryWriter
	cmd.Stderr = primaryWriter

	primaryErr := cmd.Run()
	primaryOutput := primaryBuf.String()

	// Sucesso na IA preferida
	if primaryErr == nil && !IsLimitError(primaryOutput) {
		rec.Status = StatusCompleted
		rec.ToolUsed = string(preferredTool)
		rec.FinishedAt = time.Now()
		_ = SaveAutoRecord(rec)

		successMsg := fmt.Sprintf("[%s] Atividade resolvida com sucesso pelo %s!\n", time.Now().Format("15:04:05"), toolName)
		_, _ = lf.WriteString(successMsg)
		onStatus(successMsg)

		_ = notify.Send("SUPACO · Atividade Concluída 🎉",
			fmt.Sprintf("%s\nResolvida pelo %s!\nAberta em: %s", task.Title, toolName, filepath.Join(repoDir, nextFolder)), "normal")

		go openResultAfterResolution(repoDir, nextFolder, task.Title)
		return rec, nil
	}

	// 3. Fallback para a outra IA (Claude ↔ Gemini)
	fallbackTool := ToolAgy
	if preferredTool == ToolAgy {
		fallbackTool = ToolClaude
	}
	// Codex não tem fallback automático (não detecta limit de uso); só Claude↔Gemini
	if preferredTool == ToolCodex {
		fallbackTool = ToolAgy
	}

	isLimit := IsLimitError(primaryOutput) || primaryErr != nil
	reason := "erro na execução"
	if isLimit {
		reason = "limite de cota/gastos atingido"
	}

	fallbackName := toolDisplayName(fallbackTool)
	fallbackNotice := fmt.Sprintf("\n[%s] ⚠ %s indisponível (%s). Redirecionando automaticamente para %s...\n\n",
		time.Now().Format("15:04:05"), toolName, reason, fallbackName)
	_, _ = lf.WriteString(fallbackNotice)
	onStatus(fallbackNotice)

	rec.Status = StatusFallbackGemini
	rec.ToolUsed = string(fallbackTool)
	_ = SaveAutoRecord(rec)

	_ = notify.Send("SUPACO · Limite da IA Atingido ⚡",
		fmt.Sprintf("%s sem limite. Continuando resolução com %s...", toolName, fallbackName), "normal")

	fallbackPath := GetToolPath(fallbackTool)
	_, _ = lf.WriteString(fmt.Sprintf("[%s] Executando %s (%s)...\n", time.Now().Format("15:04:05"), fallbackName, fallbackPath))

	var fallbackBuf bytes.Buffer
	fallbackWriter := io.MultiWriter(lf, &fallbackBuf)

	cmdFallback := exec.Command(fallbackPath, "--dangerously-skip-permissions", "-p", prompt)
	cmdFallback.Dir = repoDir
	cmdFallback.Stdout = fallbackWriter
	cmdFallback.Stderr = fallbackWriter

	fallbackErr := cmdFallback.Run()

	rec.FinishedAt = time.Now()
	if fallbackErr == nil && !IsLimitError(fallbackBuf.String()) {
		rec.Status = StatusCompleted
		rec.ToolUsed = string(fallbackTool)
		_ = SaveAutoRecord(rec)

		doneMsg := fmt.Sprintf("[%s] Atividade resolvida com sucesso pelo %s!\n", time.Now().Format("15:04:05"), fallbackName)
		_, _ = lf.WriteString(doneMsg)
		onStatus(doneMsg)

		_ = notify.Send("SUPACO · Atividade Concluída 🎉",
			fmt.Sprintf("%s\nResolvida pelo %s!\nAberta em: %s", task.Title, fallbackName, filepath.Join(repoDir, nextFolder)), "normal")

		go openResultAfterResolution(repoDir, nextFolder, task.Title)
		return rec, nil
	}

	// Ambas as ferramentas falharam
	rec.Status = StatusFailed
	rec.Error = fmt.Sprintf("%s: %v | %s: %v", toolName, primaryErr, fallbackName, fallbackErr)
	_ = SaveAutoRecord(rec)

	failMsg := fmt.Sprintf("[%s] Falha na resolução da atividade. Veja os logs em %s\n", time.Now().Format("15:04:05"), logFile)
	_, _ = lf.WriteString(failMsg)
	onStatus(failMsg)

	_ = notify.Send("SUPACO · Falha na Resolução ✗",
		fmt.Sprintf("Não foi possível resolver '%s'. Verifique o log em %s", task.Title, logFile), "critical")

	return rec, fallbackErr
}

func toolDisplayName(t Tool) string {
	switch t {
	case ToolAgy:
		return "Gemini (Antigravity)"
	case ToolClaude:
		return "Claude Code"
	case ToolCodex:
		return "Codex CLI"
	}
	return string(t)
}

// ── Auto-open do resultado ─────────────────────────────────────────────────────
// Após a resolução, abre o resultado apropriado:
//   - PDF → abre com visualizador padrão
//   - Código + GitHub → abre a URL no navegador
//   - Demais → abre a pasta no gerenciador de arquivos

func openResultAfterResolution(repoDir, folder, title string) {
	targetDir := filepath.Join(repoDir, folder)
	// Pequena pausa para os arquivos aparecerem
	time.Sleep(2 * time.Second)

	files, err := os.ReadDir(targetDir)
	if err != nil {
		return
	}

	// 1. Busca um PDF
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(f.Name()))
		if ext == ".pdf" {
			openURL(targetDir + "/" + f.Name())
			notify.Send("SUPACO · Resultado pronto 📄", fmt.Sprintf("%s\nPDF aberto: %s", title, f.Name()), "normal")
			return
		}
	}

	// 2. Se é código + remote git → abre no GitHub
	codeExts := map[string]bool{".py": true, ".js": true, ".ts": true, ".c": true, ".cpp": true, ".java": true, ".sql": true, ".html": true, ".css": true, ".rs": true, ".go": true}
	hasCode := false
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		if codeExts[strings.ToLower(filepath.Ext(f.Name()))] {
			hasCode = true
			break
		}
	}

	if hasCode {
		remote, err := exec.Command("git", "-C", repoDir, "remote", "get-url", "origin").Output()
		if err == nil && strings.TrimSpace(string(remote)) != "" {
			baseURL := gitRemoteToURL(strings.TrimSpace(string(remote)))
			branchOut, _ := exec.Command("git", "-C", repoDir, "rev-parse", "--abbrev-ref", "HEAD").Output()
			branch := strings.TrimSpace(string(branchOut))
			if branch == "" || branch == "HEAD" {
				branch = "main"
			}
			url := fmt.Sprintf("%s/tree/%s/%s", baseURL, branch, folder)
			openURL(url)
			notify.Send("SUPACO · Resultado pronto 💻", fmt.Sprintf("%s\nCódigo no GitHub: %s", title, folder), "normal")
			return
		}
	}

	// 3. Fallback: abre a pasta
	openURL(targetDir)
	notify.Send("SUPACO · Resultado pronto 📁", fmt.Sprintf("%s\nPasta: %s", title, filepath.Join(repoDir, folder)), "normal")
}

func gitRemoteToURL(remote string) string {
	r := strings.TrimSuffix(remote, ".git")
	if strings.HasPrefix(r, "git@github.com:") {
		return "https://github.com/" + strings.TrimPrefix(r, "git@github.com:")
	}
	if strings.HasPrefix(r, "https://") {
		if idx := strings.Index(r, "@github.com/"); idx != -1 {
			return "https://github.com/" + r[idx+len("@github.com/"):]
		}
		return r
	}
	return r
}

func openURL(urlOrPath string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", urlOrPath)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", urlOrPath)
	default:
		cmd = exec.Command("xdg-open", urlOrPath)
	}
	_ = cmd.Start()
}
