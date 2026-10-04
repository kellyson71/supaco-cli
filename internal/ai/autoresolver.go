package ai

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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
// 1. Tenta com Claude Code por padrão
// 2. Se Claude falhar por limite de gastos / créditos / quota, faz fallback automático para Gemini (agy)
func ResolveInBackground(task api.Task, googleToken string, onStatus func(string)) (*AutoTaskRecord, error) {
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
		TaskID:    task.ID,
		Title:     task.Title,
		Course:    task.Course,
		RepoDir:   repoDir,
		Folder:    nextFolder,
		StartedAt: time.Now(),
		Status:    StatusRunning,
		ToolUsed:  string(ToolClaude),
		LogFile:   logFile,
	}
	_ = SaveAutoRecord(rec)

	msgStart := fmt.Sprintf("[%s] Iniciando resolução automática em segundo plano para: %s (%s)\n",
		time.Now().Format("15:04:05"), task.Title, task.Course)
	_, _ = lf.WriteString(msgStart)
	onStatus(msgStart)

	_ = notify.Send("SUPACO · Nova Atividade 🚀",
		fmt.Sprintf("%s\n%s · Resolvendo em segundo plano com Claude...", task.Title, task.Course), "normal")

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

	// 2. Executar Claude Code por padrão
	claudePath := GetToolPath(ToolClaude)
	_, _ = lf.WriteString(fmt.Sprintf("\n[%s] Executando Claude Code (%s)...\n", time.Now().Format("15:04:05"), claudePath))

	var claudeBuf bytes.Buffer
	claudeWriter := io.MultiWriter(lf, &claudeBuf)

	cmdClaude := exec.Command(claudePath, "--dangerously-skip-permissions", "-p", prompt)
	cmdClaude.Dir = repoDir
	cmdClaude.Stdout = claudeWriter
	cmdClaude.Stderr = claudeWriter

	claudeErr := cmdClaude.Run()
	claudeOutput := claudeBuf.String()

	// Verifica se Claude teve sucesso
	if claudeErr == nil && !IsLimitError(claudeOutput) {
		rec.Status = StatusCompleted
		rec.ToolUsed = string(ToolClaude)
		rec.FinishedAt = time.Now()
		_ = SaveAutoRecord(rec)

		successMsg := fmt.Sprintf("[%s] Atividade resolvida com sucesso pelo Claude Code!\n", time.Now().Format("15:04:05"))
		_, _ = lf.WriteString(successMsg)
		onStatus(successMsg)

		_ = notify.Send("SUPACO · Atividade Concluída 🎉",
			fmt.Sprintf("%s\nResolvida com sucesso pelo Claude!\nPasta: %s", task.Title, nextFolder), "normal")
		return rec, nil
	}

	// 3. Fallback para Gemini (Antigravity CLI) caso Claude esteja sem limite ou falhe
	isLimit := IsLimitError(claudeOutput) || claudeErr != nil
	reason := "erro na execução"
	if isLimit {
		reason = "limite de cota/gastos atingido"
	}

	fallbackNotice := fmt.Sprintf("\n[%s] ⚠ Claude indisponível (%s). Redirecionando automaticamente para Gemini (Antigravity CLI)...\n\n",
		time.Now().Format("15:04:05"), reason)
	_, _ = lf.WriteString(fallbackNotice)
	onStatus(fallbackNotice)

	rec.Status = StatusFallbackGemini
	rec.ToolUsed = string(ToolAgy)
	_ = SaveAutoRecord(rec)

	_ = notify.Send("SUPACO · Limite do Claude Atingido ⚡",
		fmt.Sprintf("Claude sem limite. Continuando resolução de '%s' com Gemini...", task.Title), "normal")

	agyPath := GetToolPath(ToolAgy)
	_, _ = lf.WriteString(fmt.Sprintf("[%s] Executando Gemini / Antigravity CLI (%s)...\n", time.Now().Format("15:04:05"), agyPath))

	var agyBuf bytes.Buffer
	agyWriter := io.MultiWriter(lf, &agyBuf)

	cmdAgy := exec.Command(agyPath, "--dangerously-skip-permissions", "-p", prompt)
	cmdAgy.Dir = repoDir
	cmdAgy.Stdout = agyWriter
	cmdAgy.Stderr = agyWriter

	agyErr := cmdAgy.Run()

	rec.FinishedAt = time.Now()
	if agyErr == nil {
		rec.Status = StatusCompleted
		rec.ToolUsed = string(ToolAgy)
		_ = SaveAutoRecord(rec)

		doneMsg := fmt.Sprintf("[%s] Atividade resolvida com sucesso pelo Gemini (Antigravity)!\n", time.Now().Format("15:04:05"))
		_, _ = lf.WriteString(doneMsg)
		onStatus(doneMsg)

		_ = notify.Send("SUPACO · Atividade Concluída 🎉",
			fmt.Sprintf("%s\nResolvida com sucesso pelo Gemini!\nPasta: %s", task.Title, nextFolder), "normal")
		return rec, nil
	}

	// Ambas as ferramentas falharam
	rec.Status = StatusFailed
	rec.Error = fmt.Sprintf("Claude: %v | Gemini: %v", claudeErr, agyErr)
	_ = SaveAutoRecord(rec)

	failMsg := fmt.Sprintf("[%s] Falha na resolução da atividade. Veja os logs em %s\n", time.Now().Format("15:04:05"), logFile)
	_, _ = lf.WriteString(failMsg)
	onStatus(failMsg)

	_ = notify.Send("SUPACO · Falha na Resolução ✗",
		fmt.Sprintf("Não foi possível resolver '%s'. Verifique o log em %s", task.Title, logFile), "critical")

	return rec, agyErr
}
