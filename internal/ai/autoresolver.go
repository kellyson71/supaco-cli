package ai

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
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
   - Crie só o que o enunciado pede. Teste o que fizer, mas os testes e scripts de conferência ficam no rascunho, fora da entrega.
   - Faça os commits durante o trabalho, como descrito acima. Não faça push.
3. Decida sozinho tudo o que dá para decidir lendo o enunciado, o material e o que já existe nas pastas. Pergunte ao estudante só o que só ele sabe e que muda a entrega (o papel dele num evento, de qual palestra participou, uma experiência pessoal, um dado dele que não está em nenhum arquivo). Nesse caso, use a ferramenta AskUserQuestion, com todas essas perguntas de uma vez e opções curtas, e espere a resposta. Se a ferramenta não existir ou falhar, siga a opção mais provável e registre a dúvida nas PERGUNTAS.
4. Assuma as decisões de implementação mais recomendadas e compatíveis com a grade curricular de TADS.`, targetFolder)

	// Substitui a seção interativa de perguntas e o fechamento pela diretriz autônoma
	const interSec = "══ INTERAÇÃO OBRIGATÓRIA: FAÇA PERGUNTAS INTERATIVAS COM OPÇÕES ══"
	if idx := strings.Index(basePrompt, interSec); idx != -1 {
		basePrompt = basePrompt[:idx] + bgDirective + "\n\n" + HumanStudentStyleDirectives() + extraPrompt() + "\n\n" + decisionsDirective(repoDir, nextFolder) + "\n" + `Por favor, analise as instruções da atividade e os anexos transcritos acima e implemente agora a solução completa salvando os arquivos diretamente na pasta da atividade!`
	}

	return basePrompt
}

// BgSessions: o Claude resolve numa sessão em segundo plano (claude --bg) em vez do -p.
var BgSessions = true

// DesktopNotify liga as notificações de desktop do worker; com a ilha ativa elas ficam caladas.
var DesktopNotify = true

// Model é o modelo passado ao Claude Code (main preenche a partir da config).
var Model = "claude-sonnet-5-5"

// newSessionID gera um UUID v4: com ele escolhido por nós, a conversa do Claude pode ser retomada depois.
func newSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// claudeFlags são as opções comuns a toda chamada do Claude Code.
func claudeFlags(sessionFlag, sessionID string) []string {
	args := []string{"--dangerously-skip-permissions"}
	if Model != "" {
		args = append(args, "--model", Model)
	}
	if sessionID != "" {
		args = append(args, sessionFlag, sessionID)
	}
	return args
}

// ResumeCmd monta o comando que reabre a conversa em que a atividade foi feita. Sem sessão
// registrada (resolvida por outra IA ou por uma versão antiga), abre uma conversa nova na pasta dela.
func ResumeCmd(rec *AutoTaskRecord) (*exec.Cmd, error) {
	if rec == nil || rec.RepoDir == "" {
		return nil, fmt.Errorf("esta atividade ainda não tem pasta de trabalho")
	}
	cmd := exec.Command(GetToolPath(ToolClaude), claudeFlags("--resume", rec.SessionID)...)
	cmd.Dir = rec.RepoDir
	if rec.SessionID == "" {
		cmd.Dir = filepath.Join(rec.RepoDir, rec.Folder)
	}
	if _, err := os.Stat(cmd.Dir); err != nil {
		return nil, fmt.Errorf("pasta não encontrada: %s", cmd.Dir)
	}
	return cmd, nil
}

// AutoOpen abre o resultado (PDF, GitHub ou pasta) assim que a resolução termina.
var AutoOpen = true

func tell(title, msg, urgency string) {
	if DesktopNotify {
		_ = notify.Send(title, msg, urgency)
	}
}

// Task reconstrói a atividade a partir do registro salvo (o worker e o retry partem dele).
func (r *AutoTaskRecord) Task() api.Task {
	return api.Task{
		ID: r.TaskID, Title: r.Title, Course: r.Course, Description: r.Description,
		Due: r.Due, Link: r.Link, Late: r.Late, Professor: r.Professor, Materials: r.Materials,
	}
}

// SpawnWorker sobe `supaco vigiar worker` num grupo de processos próprio: parar uma
// resolução mata só ela, e o worker sobrevive ao reinício do monitor.
func SpawnWorker(taskID string, tool Tool) (int, error) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = "supaco"
	} else if _, statErr := os.Stat(exe); statErr != nil {
		// binário trocado durante uma atualização
		if p, lookErr := exec.LookPath("supaco"); lookErr == nil {
			exe = p
		}
	}
	args := []string{"vigiar", "worker", taskID}
	if tool != "" {
		args = append(args, "--tool", string(tool))
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	go cmd.Wait()
	return cmd.Process.Pid, nil
}

// StartResolution registra a atividade como em andamento e entrega o trabalho a um worker.
func StartResolution(t api.Task, tool Tool) (*AutoTaskRecord, error) {
	if prev := GetAutoRecord(t.ID); prev.Active() {
		return prev, fmt.Errorf("atividade já está em andamento")
	}
	if tool == "" {
		tool = ToolClaude
	}
	rec := &AutoTaskRecord{
		TaskID: t.ID, Title: t.Title, Course: t.Course, Description: t.Description,
		Due: t.Due, Link: t.Link, Late: t.Late, Professor: t.Professor, Materials: t.Materials,
		StartedAt: time.Now(), Status: StatusRunning, ToolUsed: string(tool), Phase: "Iniciando",
	}
	if err := SaveAutoRecord(rec); err != nil {
		return nil, err
	}
	pid, err := SpawnWorker(t.ID, tool)
	if err != nil {
		rec.Status, rec.Phase, rec.Error, rec.FinishedAt = StatusFailed, "", err.Error(), time.Now()
		_ = SaveAutoRecord(rec)
		fire("failed", rec)
		return rec, err
	}
	rec.PID = pid
	fire("", rec)
	return rec, nil
}

// RetryAutoTask refaz uma resolução que falhou ou foi interrompida, com a mesma IA.
func RetryAutoTask(taskID string) error {
	rec := GetAutoRecord(taskID)
	if rec == nil {
		return fmt.Errorf("atividade não encontrada")
	}
	_, err := StartResolution(rec.Task(), Tool(rec.ToolUsed))
	return err
}

// describeStep resume uma chamada de ferramenta do agente numa frase curta para a ilha.
func describeStep(name string, input map[string]interface{}, wide bool) string {
	str := func(key string) string {
		v, _ := input[key].(string)
		return strings.TrimSpace(v)
	}
	short := func(s string, n int) string {
		s = strings.Join(strings.Fields(s), " ")
		if r := []rune(s); len(r) > n {
			return string(r[:n-1]) + "…"
		}
		return s
	}
	file := func() string {
		for _, k := range []string{"file_path", "notebook_path", "path"} {
			if v := str(k); v != "" {
				if wide {
					// na transcrição, o caminho a partir da pasta da atividade diz mais que só o nome
					parts := strings.Split(filepath.ToSlash(v), "/")
					return strings.Join(parts[max(0, len(parts)-3):], "/")
				}
				return filepath.Base(v)
			}
		}
		return ""
	}
	cmdLen, patLen := 42, 36
	if wide {
		cmdLen, patLen = 220, 120
	}
	switch name {
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		return "Escrevendo " + file()
	case "Read":
		return "Lendo " + file()
	case "Bash":
		return "Rodando " + short(str("command"), cmdLen)
	case "Grep", "Glob":
		return "Procurando " + short(str("pattern"), patLen)
	case "WebFetch", "WebSearch":
		return "Pesquisando na web"
	case "TodoWrite":
		return "Planejando os passos"
	case "Task", "Agent":
		return "Delegando uma parte"
	case "AskUserQuestion":
		return "Perguntando a você"
	}
	return name
}

// resultPreview resume a saída de uma ferramenta em poucas linhas, no estilo "⎿" do Claude Code.
func resultPreview(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		var parts []struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &parts) != nil {
			return ""
		}
		for _, p := range parts {
			text += p.Text + "\n"
		}
	}
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimRight(l, " \t\r"))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	const keep = 4
	var sb strings.Builder
	for i, l := range lines {
		if i == keep {
			fmt.Fprintf(&sb, "  ⎿ … mais %d linha(s)", len(lines)-keep)
			break
		}
		if r := []rune(l); len(r) > 200 {
			l = string(r[:199]) + "…"
		}
		sb.WriteString("  ⎿ " + l)
		if i < len(lines)-1 {
			sb.WriteString("\n")
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

// runTool executa a IA na pasta da matéria, grava um log legível e devolve o texto que
// importa para detectar limite de uso. Com o Claude, lê o fluxo de eventos para contar
// à ilha o passo atual do agente.
func runTool(tool Tool, prompt, dir string, lf io.Writer, rec *AutoTaskRecord) (verdict string, err error) {
	return runToolSession(tool, prompt, dir, lf, rec, false)
}

// runToolSession roda a IA; com resume (só Claude), continua a conversa de rec.SessionID, que
// já tem todo o contexto da resolução: é por ela que o parecer do revisor volta para correção.
func runToolSession(tool Tool, prompt, dir string, lf io.Writer, rec *AutoTaskRecord, resume bool) (verdict string, err error) {
	// Com o Claude, a vez roda como sessão em segundo plano: dá para assistir e responder.
	// A correção só continua por ela se a resolução começou assim; senão segue no -p.
	if tool == ToolClaude && BgSessions && (!resume || rec.BgID != "") {
		out, err := runClaudeBg(prompt, dir, lf, rec, resume)
		if !errors.Is(err, errBgUnavailable) {
			return out, err
		}
		fmt.Fprintf(lf, "  (%v; seguindo sem sessão visível)\n", err)
		rec.BgID = ""
	}
	args := []string{"--dangerously-skip-permissions", "-p", prompt}
	stream := tool == ToolClaude
	if stream && resume && rec.SessionID != "" {
		args = append(claudeFlags("--resume", rec.SessionID), "-p", prompt, "--output-format", "stream-json", "--verbose")
	} else if stream {
		rec.SessionID = newSessionID()
		args = append(claudeFlags("--session-id", rec.SessionID), "-p", prompt, "--output-format", "stream-json", "--verbose")
	} else {
		rec.SessionID = ""
	}
	cmd := exec.Command(GetToolPath(tool), args...)
	cmd.Dir = dir

	var (
		mu      sync.Mutex
		summary strings.Builder
	)
	note := func(s string) {
		mu.Lock()
		if summary.Len() < 1<<20 {
			summary.WriteString(s)
		}
		mu.Unlock()
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			fmt.Fprintln(lf, sc.Text())
			note(sc.Text() + "\n")
		}
	}()

	failed := false
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64<<10), 8<<20)
		lastSave := time.Time{}
		for sc.Scan() {
			line := sc.Text()
			if !stream {
				fmt.Fprintln(lf, line)
				note(line + "\n")
				continue
			}
			var ev struct {
				Type    string `json:"type"`
				IsError bool   `json:"is_error"`
				Result  string `json:"result"`
				Message struct {
					Content []struct {
						Type    string                 `json:"type"`
						Text    string                 `json:"text"`
						Name    string                 `json:"name"`
						Input   map[string]interface{} `json:"input"`
						Content json.RawMessage        `json:"content"` // saída de uma ferramenta
					} `json:"content"`
				} `json:"message"`
			}
			if json.Unmarshal([]byte(line), &ev) != nil {
				fmt.Fprintln(lf, line)
				note(line + "\n")
				continue
			}
			switch ev.Type {
			case "assistant":
				for _, c := range ev.Message.Content {
					switch c.Type {
					case "text":
						if strings.TrimSpace(c.Text) != "" {
							fmt.Fprintln(lf, c.Text)
						}
					case "tool_use":
						step := describeStep(c.Name, c.Input, false)
						fmt.Fprintf(lf, "→ %s\n", describeStep(c.Name, c.Input, true))
						rec.Step = step
						// a ilha relê o estado a cada gravação: no máximo uma a cada 2 s
						if time.Since(lastSave) > 2*time.Second {
							lastSave = time.Now()
							_ = SaveAutoRecord(rec)
							fire("", rec)
						}
					}
				}
			case "user":
				// o retorno das ferramentas: é o que deixa a transcrição parecida com a sessão de verdade
				for _, c := range ev.Message.Content {
					if c.Type == "tool_result" {
						if preview := resultPreview(c.Content); preview != "" {
							fmt.Fprintln(lf, preview)
						}
					}
				}
			case "result":
				if ev.IsError {
					failed = true
					fmt.Fprintln(lf, ev.Result)
					note(ev.Result + "\n")
				}
			}
		}
	}()
	wg.Wait()
	err = cmd.Wait()
	if err == nil && failed {
		err = fmt.Errorf("a IA terminou com erro")
	}
	return summary.String(), err
}

// ResolveInBackground orquestra a resolução em segundo plano:
// 1. Tenta com a IA preferida (claude por padrão)
// 2. Se falhar por limite de gastos/créditos/quota, faz fallback automático para a outra IA
// 3. Ao finalizar, deixa o resultado pronto para abrir (PDF, código no GitHub, ou pasta)
func ResolveInBackground(task api.Task, googleToken string, preferredTool Tool, pid int, onStatus func(string)) (*AutoTaskRecord, error) {
	if onStatus == nil {
		onStatus = func(string) {}
	}

	PlanRepo(task) // enunciado que dita commits ganha repositório próprio
	repoDir, nextFolder := FindCourseRepo(task.Course, task.Title)
	EnsureHiddenIgnored(repoDir)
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

	stamp := func() string { return time.Now().Format("15:04:05") }
	// Só o Claude resolve. Gemini e Codex ficam de reserva para quando o prazo está em cima e o
	// Claude não responde: fora disso, falhar e tentar de novo depois sai melhor que outra IA.
	nearDue := !task.Due.IsZero() && time.Until(task.Due) < FallbackWindow
	if preferredTool != ToolClaude && !nearDue {
		preferredTool = ToolClaude
	}
	toolName := toolDisplayName(preferredTool)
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
		Phase:       "Preparando",
	}
	phase := func(p string) {
		rec.Phase, rec.Step = p, ""
		_ = SaveAutoRecord(rec)
		fire("", rec)
	}
	finish := func(status AutoTaskStatus, tool Tool, errText string) {
		// a sessão do Claude não precisa ficar rodando: `claude attach` reabre a conversa parada
		StopBgSession(rec)
		rec.Waiting, rec.Asked = false, nil
		rec.Status, rec.ToolUsed, rec.Error = status, string(tool), errText
		rec.Phase, rec.Step, rec.PID = "", "", 0
		rec.FinishedAt = time.Now()
		_ = SaveAutoRecord(rec)
	}
	_ = SaveAutoRecord(rec)
	fire("started", rec)

	msgStart := fmt.Sprintf("[%s] Iniciando resolução automática: %s (%s) · IA: %s\n", stamp(), task.Title, task.Course, toolName)
	_, _ = lf.WriteString(msgStart)
	onStatus(msgStart)
	tell("SUPACO · Nova Atividade 🚀",
		fmt.Sprintf("%s\n%s · Resolvendo em segundo plano com %s...", task.Title, task.Course, toolName), "normal")

	// 1. Baixar anexos
	var downloads []DownloadResult
	if len(task.Materials) > 0 {
		phase("Baixando anexos")
		fmt.Fprintf(lf, "[%s] Baixando materiais e anexos...\n", stamp())
		downloads = DownloadTaskMaterials(task, targetDir, googleToken)
		for _, d := range downloads {
			name := d.Title
			if name == "" {
				name = d.FileName // anexos do Drive nem sempre trazem título
			}
			if d.Success {
				fmt.Fprintf(lf, "  ✓ Anexo baixado: %s\n", name)
			} else {
				fmt.Fprintf(lf, "  ⚠ Anexo com aviso: %s (%v)\n", name, d.Error)
			}
		}
	}

	prompt := BuildBackgroundPrompt(task, repoDir, nextFolder, downloads)
	done := func(tool Tool) (*AutoTaskRecord, error) {
		name := toolDisplayName(tool)
		finish(StatusCompleted, tool, "")
		msg := fmt.Sprintf("[%s] Atividade resolvida com sucesso pelo %s!\n", stamp(), name)
		_, _ = lf.WriteString(msg)
		onStatus(msg)
		fire("done", rec)
		tell("SUPACO · Atividade Concluída 🎉",
			fmt.Sprintf("%s\nResolvida pelo %s!\nPasta: %s", task.Title, name, targetDir), "normal")
		if AutoOpen {
			openResultAfterResolution(repoDir, nextFolder, task.Title)
		}
		return rec, nil
	}

	// 2. Executar a IA preferida
	phase("Resolvendo com " + toolName)
	fmt.Fprintf(lf, "\n[%s] Executando %s...\n", stamp(), toolName)
	primaryOut, primaryErr := runTool(preferredTool, prompt, repoDir, lf, rec)
	if primaryErr == nil && !IsLimitError(primaryOut) {
		if preferredTool == ToolClaude {
			reviewLoop(task, repoDir, nextFolder, lf, rec, phase)
		}
		return done(preferredTool)
	}
	if !nearDue {
		reason := fmt.Sprintf("%s falhou: %v", toolName, primaryErr)
		if IsLimitError(primaryOut) {
			reason = toolName + " sem limite de uso no momento"
		}
		reason += ". Outra IA só entra perto do prazo; tente de novo mais tarde (Refazer)."
		finish(StatusFailed, preferredTool, reason)
		fmt.Fprintf(lf, "[%s] %s\n", stamp(), reason)
		onStatus(reason)
		fire("failed", rec)
		tell("SUPACO · Resolução adiada", task.Title+"\n"+reason, "normal")
		return rec, fmt.Errorf("%s", reason)
	}

	// 3. Fallback para a outra IA (Claude ↔ Gemini; o Codex cai no Gemini)
	fallbackTool := ToolAgy
	if preferredTool == ToolAgy {
		fallbackTool = ToolClaude
	}
	reason := "erro na execução"
	if IsLimitError(primaryOut) {
		reason = "limite de cota/gastos atingido"
	}
	fallbackName := toolDisplayName(fallbackTool)
	notice := fmt.Sprintf("\n[%s] ⚠ %s indisponível (%s). Redirecionando automaticamente para %s...\n\n", stamp(), toolName, reason, fallbackName)
	_, _ = lf.WriteString(notice)
	onStatus(notice)

	rec.Status, rec.ToolUsed = StatusFallbackGemini, string(fallbackTool)
	phase("Resolvendo com " + fallbackName)
	fire("fallback", rec)
	tell("SUPACO · Limite da IA Atingido ⚡",
		fmt.Sprintf("%s sem limite. Continuando resolução com %s...", toolName, fallbackName), "normal")

	fmt.Fprintf(lf, "[%s] Executando %s...\n", stamp(), fallbackName)
	fallbackOut, fallbackErr := runTool(fallbackTool, prompt, repoDir, lf, rec)
	if fallbackErr == nil && !IsLimitError(fallbackOut) {
		return done(fallbackTool)
	}

	// Ambas as ferramentas falharam
	if fallbackErr == nil {
		fallbackErr = fmt.Errorf("limite de uso atingido")
	}
	finish(StatusFailed, fallbackTool, fmt.Sprintf("%s: %v | %s: %v", toolName, primaryErr, fallbackName, fallbackErr))
	failMsg := fmt.Sprintf("[%s] Falha na resolução da atividade. Veja os logs em %s\n", stamp(), logFile)
	_, _ = lf.WriteString(failMsg)
	onStatus(failMsg)
	fire("failed", rec)
	tell("SUPACO · Falha na Resolução ✗",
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

// openResultAfterResolution abre o resultado apropriado: PDF no navegador, pasta no
// GitHub quando há remoto, ou a pasta no gerenciador de arquivos.
func openResultAfterResolution(repoDir, folder, title string) {
	// Pequena pausa para os arquivos aparecerem
	time.Sleep(2 * time.Second)
	_, _, _ = OpenSmartResult(repoDir, folder, title)
}

// FallbackWindow: só com o prazo a menos disso outra IA substitui o Claude.
const FallbackWindow = 12 * time.Hour

// MaxReviewRounds limita as voltas entre revisor e quem resolveu.
const MaxReviewRounds = 2

// reviewLoop passa a entrega pelo revisor; reprovada, devolve o parecer para a mesma conversa
// corrigir e revisa de novo, até aprovar ou acabar as rodadas. Falha do revisor não bloqueia:
// a conferência antes de entregar ainda barra o que é grave.
func reviewLoop(task api.Task, repoDir, folder string, lf io.Writer, rec *AutoTaskRecord, phase func(string)) {
	for round := 1; ; round++ {
		phase("Revisando como professor")
		fmt.Fprintf(lf, "\n[%s] Revisão %d: um revisor sem contexto corrige a entrega...\n", time.Now().Format("15:04:05"), round)
		r, err := RunReview(task, repoDir, folder, lf)
		if err != nil {
			fmt.Fprintf(lf, "  ⚠ %v\n", err)
			return
		}
		r.Rounds = round
		rec.Review = r
		_ = SaveAutoRecord(rec)
		if r.OK() || round > MaxReviewRounds {
			if !r.OK() {
				fmt.Fprintf(lf, "  ⚠ ainda com problemas depois de %d correções: revise antes de entregar\n", MaxReviewRounds)
			}
			return
		}
		phase("Corrigindo o que o revisor apontou")
		if _, err := runToolSession(ToolClaude, fixPrompt(r), repoDir, lf, rec, true); err != nil {
			fmt.Fprintf(lf, "  ⚠ correção falhou: %v\n", err)
			return
		}
	}
}
