package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/cache"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
	"github.com/kellyson71/supaco-cli/internal/notify"
	"github.com/kellyson71/supaco-cli/internal/ui"
)

var version = "dev"

var (
	errStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#F87171")).Bold(true)
	mutedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))
	okStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#34D399")).Bold(true)
	cmdStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#22D3EE")).Bold(true)
	cWatchBrand = lipgloss.Color("#7C3AED")
)

func boolStr(b bool) string {
	if b {
		return okStyle.Render("ativado")
	}
	return mutedStyle.Render("desativado")
}

func waitForKeypress(timeout time.Duration) bool {
	if !term.IsTerminal(os.Stdin.Fd()) {
		time.Sleep(timeout)
		return false
	}
	oldState, err := term.MakeRaw(os.Stdin.Fd())
	if err != nil {
		time.Sleep(timeout)
		return false
	}
	defer term.Restore(os.Stdin.Fd(), oldState)

	ch := make(chan struct{}, 1)
	go func() {
		var b [1]byte
		_, _ = os.Stdin.Read(b[:])
		ch <- struct{}{}
	}()

	select {
	case <-ch:
		return true
	case <-time.After(timeout):
		return false
	}
}

// o "posso faltar?" usa notas, avaliações, tarefas e o histórico de aulas lançadas
const (
	skipRes = data.ResDiaries | data.ResBoletim | data.ResStages | data.ResEvaluations | data.ResTasks | data.ResLessons
	absRes  = data.ResDiaries | data.ResBoletim | data.ResLessons
)

// comando → recursos que ele precisa (comandos rápidos só atualizam o que mostram)
var quickCmds = map[string]struct {
	canon string
	res   data.Res
}{
	"hoje": {"hoje", skipRes}, "today": {"hoje", skipRes},
	"semana": {"semana", skipRes}, "week": {"semana", skipRes},
	"faltar": {"faltar", skipRes}, "pode": {"faltar", skipRes}, "posso": {"faltar", skipRes},
	"faltas": {"faltas", absRes}, "freq": {"faltas", absRes}, "frequencia": {"faltas", absRes},
	"notas": {"notas", data.ResDiaries | data.ResBoletim | data.ResStages}, "grades": {"notas", data.ResDiaries | data.ResBoletim | data.ResStages},
	"atividades": {"atividades", data.ResEvaluations | data.ResTasks}, "tarefas": {"atividades", data.ResEvaluations | data.ResTasks}, "gsa": {"atividades", data.ResEvaluations | data.ResTasks},
	"status": {"status", data.ResAll &^ data.ResStages},
	"perfil": {"perfil", data.ResAcademic | data.ResCompletion}, "profile": {"perfil", data.ResAcademic | data.ResCompletion},
	"msgs": {"msgs", data.ResMessages}, "mensagens": {"msgs", data.ResMessages}, "messages": {"msgs", data.ResMessages},
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		runTUI()
		return
	}
	cmd := strings.ToLower(args[0])
	if q, ok := quickCmds[cmd]; ok {
		runQuick(q.canon, q.res, len(args) > 1 && (args[1] == "--atualizar" || args[1] == "-r"))
		return
	}
	switch cmd {
	case "resolver", "fazer", "ativ":
		runResolver(args[1:])
	case "vigiar", "watch", "auto", "monitor":
		runVigiar(args[1:])
	case "entregar", "submeter", "turnin":
		runEntregar(args[1:])
	case "notificar", "notify", "alerta":
		runNotify()
	case "google":
		runGoogle(args[1:])
	case "horario", "horário", "ajustes":
		runHorario(args[1:])
	case "modo":
		runMode(args[1:])
	case "logout", "sair":
		config.Clear()
		cache.Invalidate()
		fmt.Println(okStyle.Render("✓ ") + "Sessão e cache removidos.")
	case "limpar-cache", "clear-cache":
		cache.Invalidate()
		fmt.Println(okStyle.Render("✓ ") + "Cache removido.")
	case "version", "--version", "-v":
		fmt.Println("supaco", version)
	case "help", "--help", "-h":
		printHelp()
	default:
		fmt.Fprintf(os.Stderr, "Comando desconhecido: %s\n\nUse 'supaco help' para ver os comandos disponíveis.\n", args[0])
		os.Exit(1)
	}
}

// supaco horario [confirmar|ignorar|aplicar|hora] <n> [HH:MM]
func runHorario(args []string) {
	cfg, _ := config.Load()
	if cfg.AccessToken == "" && cfg.RefreshToken == "" && cfg.Senha == "" {
		fmt.Println(errStyle.Render("✗ Não autenticado.") + " Execute 'supaco' para fazer login.")
		os.Exit(1)
	}
	svc := data.New(cfg)
	if svc.NeedsRefreshOf(data.ResDiaries | data.ResLessons) {
		svc.RefreshOf(false, data.ResDiaries|data.ResLessons)
	}
	snap := svc.FromCache()
	if len(args) >= 2 {
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 1 || n > len(snap.Adjustments) {
			fmt.Println(errStyle.Render("✗ ") + "ajuste inexistente; veja a lista com 'supaco horario'")
			os.Exit(1)
		}
		ap := snap.Adjustments[n-1]
		var dec *api.ShiftDecision
		switch args[0] {
		case "confirmar":
			dec = &api.ShiftDecision{Status: "confirmed", Start: ap.EffStart}
		case "ignorar", "desfazer":
			dec = &api.ShiftDecision{Status: "ignored"}
		case "aplicar":
			dec = nil
		case "hora":
			if len(args) < 3 || len(args[2]) != 5 || args[2][2] != ':' {
				fmt.Println(errStyle.Render("✗ ") + "use: supaco horario hora <n> HH:MM")
				os.Exit(1)
			}
			dec = &api.ShiftDecision{Status: "confirmed", Start: args[2]}
		default:
			fmt.Println(errStyle.Render("✗ ") + "ação desconhecida: " + args[0])
			os.Exit(1)
		}
		if err := svc.DecideShift(ap.Key(), dec); err != nil {
			fmt.Println(errStyle.Render("✗ ") + err.Error())
			os.Exit(1)
		}
		snap = svc.FromCache()
	}
	fmt.Println(ui.QuickAdjustments(snap, termWidth()))
}

func runMode(args []string) {
	cfg, _ := config.Load()
	if len(args) == 0 || (args[0] != "zueira" && args[0] != "serio" && args[0] != "sério") {
		mode := "zueira"
		if cfg.Serio {
			mode = "sério"
		}
		fmt.Println("Modo atual: " + cmdStyle.Render(mode) + mutedStyle.Render("   (supaco modo zueira | serio)"))
		return
	}
	cfg.Serio = args[0] != "zueira"
	cfg.Save()
	fmt.Println(okStyle.Render("✓ ") + "Modo " + args[0] + " ativado.")
}

func runTUI() {
	p := tea.NewProgram(ui.NewApp(), tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
		os.Exit(1)
	}
}

func termWidth() int {
	if w, _, err := term.GetSize(os.Stdout.Fd()); err == nil && w > 0 {
		return w
	}
	return 100
}

func isTTY() bool { return term.IsTerminal(os.Stderr.Fd()) }

func runQuick(cmd string, res data.Res, force bool) {
	cfg, _ := config.Load()
	if cfg.AccessToken == "" && cfg.RefreshToken == "" && cfg.Senha == "" {
		fmt.Println(errStyle.Render("✗ Não autenticado.") + " Execute 'supaco' para fazer login.")
		os.Exit(1)
	}
	ui.Zueira = !cfg.Serio
	svc := data.New(cfg)
	snap := svc.FromCache()

	// Servimos do cache na hora quando está fresco; senão atualiza só o que o comando mostra.
	if force || snap.Empty() || svc.NeedsRefreshOf(res) {
		if isTTY() {
			fmt.Fprint(os.Stderr, mutedStyle.Render("  atualizando…")+"\r")
		}
		fresh, err := svc.RefreshOf(force, res)
		if isTTY() {
			fmt.Fprint(os.Stderr, "\r\033[K")
		}
		switch {
		case err == api.ErrSessionExpired && snap.Empty():
			fmt.Println(errStyle.Render("✗ Sessão expirada.") + " Execute 'supaco' para entrar de novo.")
			os.Exit(1)
		case err == api.ErrSessionExpired:
			fmt.Println(mutedStyle.Render("  sessão expirada — mostrando dados salvos (rode 'supaco' para entrar de novo)"))
		case err != nil && fresh.Empty():
			fmt.Println(errStyle.Render("✗ ") + err.Error())
			os.Exit(1)
		case err != nil || fresh.Warning != "":
			fmt.Println(mutedStyle.Render("  sem conexão — mostrando dados salvos " + ago(fresh)))
		}
		if fresh != nil && !fresh.Empty() {
			snap = fresh
		}
	}
	fmt.Println(ui.Quick(cmd, snap, termWidth()))
	if cmd == "atividades" && len(snap.Tasks) > 0 && isTTY() {
		promptQuickResolver(snap, svc)
	}
}

func promptQuickResolver(snap *data.Snapshot, svc *data.Service) {
	fmt.Println()
	fmt.Print(cmdStyle.Render("  ▶ Resolver com IA?") + mutedStyle.Render(" Digite o número [1-"+strconv.Itoa(len(snap.Tasks))+"], Enter para abrir o seletor ou 'q' para sair: "))
	reader := bufio.NewReader(os.Stdin)
	line, _ := reader.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "q" || line == "esc" {
		return
	}

	googleToken := ""
	if svc != nil {
		googleToken = svc.GoogleToken()
	}

	cfg, _ := config.Load()
	defaultTool := ai.ToolAgy
	if cfg != nil && cfg.DefaultAI != "" {
		defaultTool = ai.Tool(cfg.DefaultAI)
	}

	var task api.Task
	var tool ai.Tool

	if line == "" || line == "s" || line == "sim" || line == "y" {
		res, err := ui.SelectTaskAndTool(snap.Tasks, defaultTool, snap.Diaries)
		if err != nil || res.Canceled {
			return
		}
		task = res.Task
		tool = res.Tool
	} else {
		n, err := strconv.Atoi(line)
		if err != nil || n < 1 || n > len(snap.Tasks) {
			return
		}
		task = snap.Tasks[n-1]
		if task.Professor == "" {
			task.Professor = ui.FindCourseProfessor(task.Course, snap.Diaries)
		}
		tool = selectAIToolInteractive()
		if tool == "" {
			return
		}
	}

	googleToken = ensureDriveAuth(task, cfg, svc)
	if err := ai.RunInteractive(tool, task, googleToken); err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
	}
}

func ensureDriveAuth(task api.Task, cfg *config.Config, svc *data.Service) string {
	tok := ""
	if svc != nil {
		tok = svc.GoogleToken()
	}

	hasDrive := false
	for _, m := range task.Materials {
		if ai.ExtractDriveID(m.URL) != "" {
			hasDrive = true
			break
		}
	}
	if !hasDrive {
		return tok
	}

	if api.HasDriveScope(tok) {
		return tok
	}

	if isTTY() {
		fmt.Println()
		fmt.Println(lipgloss.NewStyle().Foreground(lipgloss.Color("#F59E0B")).Bold(true).Render("  🔒 Esta atividade possui anexos no Google Drive."))
		fmt.Println(mutedStyle.Render("  Para baixá-los para a pasta da atividade, o Google exige autorização de leitura."))
		fmt.Print(cmdStyle.Render("  ▶ Deseja abrir o navegador e autorizar agora?") + mutedStyle.Render(" [S/n ou Enter]: "))
		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		line = strings.TrimSpace(strings.ToLower(line))
		if line == "" || line == "s" || line == "sim" || line == "y" {
			if err := runGoogleLogin(cfg); err == nil {
				svc = data.New(cfg)
				tok = svc.GoogleToken()
			}
		}
	}
	return tok
}

func selectAIToolInteractive() ai.Tool {
	fmt.Println()
	fmt.Println(lipgloss.NewStyle().Bold(true).Render("  Escolha o agente de IA:"))
	fmt.Println("    " + cmdStyle.Render("1") + "  Antigravity CLI " + mutedStyle.Render("(agy --dangerously-skip-permissions -i - padrão)"))
	fmt.Println("    " + cmdStyle.Render("2") + "  Claude Code " + mutedStyle.Render("(claude --dangerously-skip-permissions)"))
	fmt.Println("    " + cmdStyle.Render("3") + "  Codex CLI " + mutedStyle.Render("(codex --dangerously-bypass-approvals-and-sandbox)"))
	fmt.Print(mutedStyle.Render("  Opção [1-3, padrão 1]: "))
	reader := bufio.NewReader(os.Stdin)
	choice, _ := reader.ReadString('\n')
	choice = strings.TrimSpace(choice)
	switch choice {
	case "2", "claude":
		return ai.ToolClaude
	case "3", "codex":
		return ai.ToolCodex
	default:
		return ai.ToolAgy
	}
}

func runResolver(args []string) {
	cfg, _ := config.Load()
	if cfg.AccessToken == "" && cfg.RefreshToken == "" && cfg.Senha == "" {
		fmt.Println(errStyle.Render("✗ Não autenticado.") + " Execute 'supaco' para fazer login.")
		os.Exit(1)
	}
	svc := data.New(cfg)
	if svc.NeedsRefreshOf(data.ResTasks | data.ResDiaries) {
		svc.RefreshOf(false, data.ResTasks|data.ResDiaries)
	}
	snap := svc.FromCache()
	if len(snap.Tasks) == 0 {
		fmt.Println("Nenhuma atividade pendente do Classroom. 🎉")
		return
	}

	var taskIdx = -1
	var tool ai.Tool

	for _, a := range args {
		a = strings.TrimSpace(strings.ToLower(a))
		if n, err := strconv.Atoi(a); err == nil && n >= 1 && n <= len(snap.Tasks) {
			taskIdx = n - 1
		} else if a == "agy" || a == "antigravity" {
			tool = ai.ToolAgy
		} else if a == "claude" {
			tool = ai.ToolClaude
		} else if a == "codex" {
			tool = ai.ToolCodex
		}
	}

	defaultTool := ai.ToolAgy
	if cfg.DefaultAI != "" {
		defaultTool = ai.Tool(cfg.DefaultAI)
	}

	var task api.Task
	if taskIdx == -1 {
		// Abre o seletor interativo em Bubble Tea
		res, err := ui.SelectTaskAndTool(snap.Tasks, defaultTool, snap.Diaries)
		if err != nil {
			fmt.Println(errStyle.Render("✗ Erro no seletor: ") + err.Error())
			return
		}
		if res.Canceled {
			return
		}
		task = res.Task
		tool = res.Tool
	} else {
		task = snap.Tasks[taskIdx]
		if task.Professor == "" {
			task.Professor = ui.FindCourseProfessor(task.Course, snap.Diaries)
		}
		if tool == "" {
			tool = defaultTool
		}
	}

	googleToken := ensureDriveAuth(task, cfg, svc)
	if err := ai.RunInteractive(tool, task, googleToken); err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
	}
}

func runEntregar(args []string) {
	cfg, _ := config.Load()
	if cfg.AccessToken == "" && cfg.RefreshToken == "" && cfg.Senha == "" {
		fmt.Println(errStyle.Render("✗ Não autenticado.") + " Execute 'supaco' para fazer login.")
		os.Exit(1)
	}
	svc := data.New(cfg)
	if svc.NeedsRefreshOf(data.ResTasks | data.ResDiaries) {
		svc.RefreshOf(false, data.ResTasks|data.ResDiaries)
	}
	snap := svc.FromCache()
	if len(snap.Tasks) == 0 {
		fmt.Println("Nenhuma atividade pendente do Classroom. 🎉")
		return
	}

	var taskIdx = -1
	var customLink string

	for _, a := range args {
		a = strings.TrimSpace(a)
		if strings.HasPrefix(a, "http://") || strings.HasPrefix(a, "https://") {
			customLink = a
		} else if n, err := strconv.Atoi(a); err == nil && n >= 1 && n <= len(snap.Tasks) {
			taskIdx = n - 1
		}
	}

	if taskIdx == -1 {
		if len(snap.Tasks) == 1 {
			taskIdx = 0
		} else {
			fmt.Println()
			fmt.Println(lipgloss.NewStyle().Bold(true).Render("  Selecione a atividade para entregar:"))
			for i, t := range snap.Tasks {
				prof := t.Professor
				if prof == "" {
					prof = ui.FindCourseProfessor(t.Course, snap.Diaries)
				}
				fmt.Printf("    %s  %s %s\n", cmdStyle.Render(fmt.Sprintf("%d", i+1)), t.Title, mutedStyle.Render("("+t.Course+" · "+prof+")"))
			}
			fmt.Print(mutedStyle.Render(fmt.Sprintf("  Número [1-%d]: ", len(snap.Tasks))))
			reader := bufio.NewReader(os.Stdin)
			line, _ := reader.ReadString('\n')
			line = strings.TrimSpace(line)
			n, err := strconv.Atoi(line)
			if err != nil || n < 1 || n > len(snap.Tasks) {
				fmt.Println(errStyle.Render("✗ Opção inválida."))
				return
			}
			taskIdx = n - 1
		}
	}

	task := snap.Tasks[taskIdx]
	if task.Professor == "" {
		task.Professor = ui.FindCourseProfessor(task.Course, snap.Diaries)
	}

	subURL, repoDir, taskFolder, warnings := ai.GetSubmissionURL(task.Course, task.Title, customLink)

	fmt.Println()
	fmt.Println(lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA")).Bold(true).Render("📦 ENTREGA DE ATIVIDADE"))
	fmt.Printf("  • Atividade:  %s\n", lipgloss.NewStyle().Bold(true).Render(task.Title))
	fmt.Printf("  • Disciplina: %s\n", task.Course)
	if task.Professor != "" {
		fmt.Printf("  • Professor:  %s\n", task.Professor)
	}
	fmt.Printf("  • Pasta Git:  %s\n", filepath.Join(repoDir, taskFolder))
	fmt.Println()

	if err := clipboard.WriteAll(subURL); err == nil {
		fmt.Println(okStyle.Render("✓ Link copiado para a área de transferência!"))
		fmt.Println("  " + cmdStyle.Render(subURL))
	} else {
		fmt.Println("  Link de entrega: " + cmdStyle.Render(subURL))
	}

	for _, w := range warnings {
		fmt.Println(lipgloss.NewStyle().Foreground(lipgloss.Color("#F59E0B")).Render("  ⚠ " + w))
	}

	if task.Link != "" {
		fmt.Println()
		fmt.Println(mutedStyle.Render("🌐 Abrindo atividade no Google Classroom..."))
		fmt.Println(mutedStyle.Render("💡 No Classroom: clique em '+ Adicionar ou criar' → 'Link', cole (Ctrl+V) e clique em 'Entregar'!"))
		openBrowser(task.Link)
	} else {
		fmt.Println()
		fmt.Println(mutedStyle.Render("ℹ Esta atividade não possui link direto do Classroom (ou é avaliação interna do SUAP)."))
	}
}

func runNotify() {
	cfg, _ := config.Load()
	if cfg.AccessToken == "" && cfg.RefreshToken == "" && cfg.Senha == "" {
		fmt.Println(errStyle.Render("✗ Não autenticado.") + " Execute 'supaco' para fazer login.")
		os.Exit(1)
	}
	svc := data.New(cfg)
	if svc.NeedsRefreshOf(data.ResTasks | data.ResDiaries | data.ResEvaluations) {
		svc.RefreshOf(false, data.ResTasks|data.ResDiaries|data.ResEvaluations)
	}
	snap := svc.FromCache()
	count := ui.NotifyStatus(snap)
	if count > 0 {
		fmt.Println(okStyle.Render("✓ ") + fmt.Sprintf("%d notificação(ões) enviada(s) para o desktop.", count))
	} else {
		fmt.Println("Nenhum alerta crítico no momento (sem atividades atrasadas ou risco iminente de faltas). 🎉")
	}
}

func runVigiar(args []string) {
	cfg, _ := config.Load()
	if cfg.AccessToken == "" && cfg.RefreshToken == "" && cfg.Senha == "" {
		fmt.Println(errStyle.Render("✗ Não autenticado.") + " Execute 'supaco' para fazer login.")
		os.Exit(1)
	}

	sub := ""
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}

	switch sub {
	case "worker", "exec":
		runVigiarWorker(cfg, args[1:])

	case "agora", "check", "run":
		runVigiarAgora(cfg, args[1:])

	case "live", "tail":
		runVigiarLive(cfg, args[1:])

	case "stats":
		runVigiarStats(cfg)

	case "stop", "parar":
		runVigiarStop(cfg, args)

	case "retry", "refazer":
		runVigiarRetry(cfg, args)

	case "status", "lista", "list":
		runVigiarStatus(cfg)

	case "abrir", "open", "o":
		runVigiarAbrir(cfg, args[1:])

	case "terminal", "term", "t":
		runVigiarTerminal(cfg, args[1:])

	case "nemo", "n":
		runVigiarNemo(cfg, args[1:])

	case "config":
		runVigiarConfig(cfg, args[1:])

	case "help", "--help", "-h":
		fmt.Println(ui.RenderWatchHelp())

	case "logs", "log":
		runVigiarLogs(cfg, args)

	case "service", "servico", "serviço":
		runVigiarService(cfg, args[1:])

	default:
		// Sem subcomando → inicia o watcher
		daemon := false
		raw := false
		for _, a := range args {
			if a == "--daemon" || a == "-d" {
				daemon = true
			}
			if a == "--raw" || a == "--plain" {
				raw = true
			}
		}
		if daemon {
			_ = ai.StartWatcher(0, nil)
		} else if raw || !isTTY() {
			header := lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA")).Bold(true).Render("👁 SUPACO WATCHER · Monitor de Atividades em Segundo Plano")
			fmt.Println(header)
			fmt.Println(mutedStyle.Render(fmt.Sprintf("  Intervalo: %s · IA: %s · Auto-resolve: %s",
				cfg.WatchInterval(), ui.ToolLabel(cfg.WatchTool()), boolStr(cfg.IsAutoResolve()))))
			fmt.Println()
			_ = ai.StartWatcher(0, func(msg string) {
				fmt.Println("  " + msg)
			})
		} else {
			if err := ui.RunWatchTUI(cfg); err != nil {
				fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
			}
		}
	}
}

func runVigiarWorker(cfg *config.Config, args []string) {
	if len(args) < 1 {
		return
	}
	taskID := args[0]

	svc := data.New(cfg)
	snap := svc.FromCache()
	if len(snap.Tasks) == 0 {
		snap, _ = svc.RefreshOf(false, data.ResTasks)
	}
	var targetTask *api.Task
	for _, t := range snap.Tasks {
		if t.ID == taskID {
			targetTask = &t
			break
		}
	}
	if targetTask == nil {
		rec := ai.GetAutoRecord(taskID)
		if rec == nil {
			return
		}
		targetTask = &api.Task{
			ID:          rec.TaskID,
			Title:       rec.Title,
			Course:      rec.Course,
			Description: rec.Description,
			Due:         rec.Due,
			Link:        rec.Link,
			Late:        rec.Late,
			Professor:   rec.Professor,
			Materials:   rec.Materials,
		}
	}

	// Resolve a ferramenta preferida da config (ou override via --tool)
	preferredTool := ai.Tool(cfg.WatchTool())
	for i := 1; i < len(args); i++ {
		if args[i] == "--tool" && i+1 < len(args) {
			preferredTool = ai.Tool(args[i+1])
		}
	}
	if preferredTool == "" {
		preferredTool = ai.ToolClaude
	}

	if cfg.VigiarNotify {
		_ = notify.SendDesktop("SUPACO · Auto-Resolve Iniciado", targetTask.Title, "normal")
	}

	_, _ = ai.ResolveInBackground(*targetTask, svc.GoogleToken(), preferredTool, os.Getpid(), func(msg string) {
		fmt.Fprint(os.Stderr, "  "+msg+"\r\n")
	})
}

func runVigiarAgora(cfg *config.Config, args []string) {
	svc := data.New(cfg)

	specificIdx := -1
	forceAll := false
	for _, a := range args {
		if a == "--all" || a == "-a" {
			forceAll = true
		} else if n, err := strconv.Atoi(a); err == nil && n >= 1 {
			specificIdx = n - 1
		}
	}

	if specificIdx >= 0 {
		snap := svc.FromCache()
		if svc.NeedsRefreshOf(data.ResTasks) || len(snap.Tasks) == 0 {
			snap, _ = svc.RefreshOf(false, data.ResTasks)
		}
		if snap == nil || specificIdx >= len(snap.Tasks) {
			fmt.Println(errStyle.Render("✗ Atividade não encontrada."))
			return
		}
		task := snap.Tasks[specificIdx]
		if task.Professor == "" {
			task.Professor = ui.FindCourseProfessor(task.Course, snap.Diaries)
		}

		repoDir, nextFolder := ai.FindCourseRepo(task.Course, task.Title)

		execPath, _ := os.Executable()
		if execPath == "" {
			execPath = "supaco"
		}

		// Monta comando do worker
		cmdArgs := []string{"vigiar", "worker", task.ID, "--tool", cfg.WatchTool()}
		cmd := exec.Command(execPath, cmdArgs...)
		if runtime.GOOS == "linux" {
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		}
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			fmt.Println(errStyle.Render("✗ Erro ao iniciar processo: ") + err.Error())
			return
		}

		// Card visual: tarefa + pasta + IA
		shortPath := filepath.Join(repoDir, nextFolder)
		if home, _ := os.UserHomeDir(); home != "" {
			shortPath = strings.Replace(shortPath, home, "~", 1)
		}

		fmt.Println()
		fmt.Println(lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA")).Bold(true).Render("🚀 AUTO-RESOLUÇÃO DISPARADA"))
		fmt.Printf("  %s\n", lipgloss.NewStyle().Bold(true).Render(task.Title))
		fmt.Printf("  %s\n", mutedStyle.Render(task.Course))
		if task.Due.IsZero() {
			fmt.Printf("  %s\n", mutedStyle.Render("sem prazo"))
		} else {
			fmt.Printf("  %s\n", mutedStyle.Render("Prazo: " + task.Due.Format("02/01 15:04")))
		}
		fmt.Printf("  %s  %s\n", cmdStyle.Render("IA:"), ui.ToolLabel(cfg.WatchTool())+" (fallback automático)")
		fmt.Printf("  %s  %s\n", cmdStyle.Render("Pasta:"), mutedStyle.Render(shortPath))
		fmt.Println()
		fmt.Println(okStyle.Render("✓ ") + fmt.Sprintf("Processo em segundo plano (PID %d).", cmd.Process.Pid))
		fmt.Println(mutedStyle.Render("  Acompanhe em tempo real com: ") + cmdStyle.Render(fmt.Sprintf("supaco vigiar live %s", task.ID)))
		fmt.Println(mutedStyle.Render("  Ou veja o histórico: ") + cmdStyle.Render("supaco vigiar status"))
		return
	}

	// Sem número: roda CheckAndDispatch
	fmt.Println(cmdStyle.Render("🔍 Verificando novas atividades no Google Classroom..."))
	n, err := ai.CheckAndDispatch(cfg, svc, forceAll, func(msg string) {
		fmt.Println("  " + msg)
	})
	if err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		return
	}
	if n == 0 {
		fmt.Println(okStyle.Render("✓ ") + "Nenhuma atividade nova pendente no momento.")
		fmt.Println(mutedStyle.Render("  Dica: Para resolver uma atividade existente em 2º plano, use: ") + cmdStyle.Render("supaco vigiar agora <número>"))
	} else {
		fmt.Println(okStyle.Render("✓ ") + fmt.Sprintf("%d atividade(s) iniciada(s) em segundo plano! Acompanhe com: ", n) + cmdStyle.Render("supaco vigiar status"))
	}
}

func runVigiarStatus(cfg *config.Config) {
	records := ai.ListAutoRecords()
	tick := 0
	for {
		out := ui.RenderWatchStatus(records, termWidth(), tick)
		fmt.Print("\033[2J\033[H")
		fmt.Print(out)
		fmt.Print("\n  q sair\n")

		// Se não há nada rodando, só mostra uma vez
		hasRunning := false
		for _, r := range records {
			if r.Status == ai.StatusRunning {
				hasRunning = true
				break
			}
		}
		if !hasRunning {
			return
		}

		// Aguarda tecla ou 30s de timeout
		if !waitForKeypress(30 * time.Second) {
			tick++
			// Recarrega records para atualizar spinner
			records = ai.ListAutoRecords()
			continue
		}
		// Tecla pressionada: sai
		return
	}
}

func runVigiarLive(cfg *config.Config, args []string) {
	records := ai.ListAutoRecords()
	if len(records) == 0 {
		fmt.Println(mutedStyle.Render("Nenhuma atividade registrada."))
		fmt.Println(mutedStyle.Render("Dispare uma com: ") + cmdStyle.Render("supaco vigiar agora <número>"))
		return
	}

	// Seleciona a tarefa: por número, por ID, ou a primeira running
	var selected *ai.AutoTaskRecord
	if len(args) > 0 {
		// Tenta por número
		if n, err := strconv.Atoi(args[0]); err == nil && n >= 1 && n <= len(records) {
			selected = records[n-1]
		} else {
			// Tenta por ID
			for _, r := range records {
				if r.TaskID == args[0] {
					selected = r
					break
				}
			}
		}
	}
	if selected == nil {
		// Procura a primeira running
		for _, r := range records {
			if r.Status == ai.StatusRunning {
				selected = r
				break
			}
		}
	}
	if selected == nil {
		// Usa a mais recente
		selected = records[0]
	}

	if selected.Status != ai.StatusRunning && selected.Status != ai.StatusCompleted && selected.Status != ai.StatusFailed {
		if selected.Status == ai.StatusPending {
			// Mostra mensagem de espera
			fmt.Println(mutedStyle.Render("Esta atividade ainda não começou."))
			return
		}
	}

	// Salva estado do terminal
	oldState, err := term.MakeRaw(os.Stdin.Fd())
	if err != nil {
		// Fallback: modo não-raw, polling simples
		fmt.Println(lipgloss.NewStyle().Bold(true).Render("📄 " + selected.Title + " (" + selected.Folder + ")"))
		fmt.Println(mutedStyle.Render("  (live tail pressionando Ctrl+C para sair)"))
		fmt.Println()
		tick := 0
		for {
			content, _ := os.ReadFile(selected.LogFile)
			out := ui.RenderWatchLive(selected, string(content), tick, termWidth(), 24)
			fmt.Print("\033[2J\033[H")
			fmt.Print(out)
			tick++
			time.Sleep(500 * time.Millisecond)
			if selected.Status != ai.StatusRunning {
				break
			}
			selected = ai.GetAutoRecord(selected.TaskID)
		}
		return
	}
	defer term.Restore(os.Stdin.Fd(), oldState)

	// Goroutine para ler teclas
	quit := make(chan bool, 1)
	go func() {
		buf := make([]byte, 3)
		for {
			n, _ := os.Stdin.Read(buf)
			if n > 0 {
				if buf[0] == 'q' || buf[0] == 27 { // q ou ESC
					quit <- true
					return
				}
			}
		}
	}()

	tick := 0
	for {
		select {
		case <-quit:
			return
		default:
		}

		content, _ := os.ReadFile(selected.LogFile)
		w, h, _ := term.GetSize(os.Stderr.Fd())
		if w <= 0 {
			w = 100
		}
		if h <= 0 {
			h = 24
		}
		out := ui.RenderWatchLive(selected, string(content), tick, w, h)
		fmt.Print("\033[2J\033[H")
		fmt.Print(out)

		select {
		case <-quit:
			return
		case <-time.After(500 * time.Millisecond):
			tick++
			selected = ai.GetAutoRecord(selected.TaskID)
		}
	}
}

func selectAutoRecordByArg(args []string) *ai.AutoTaskRecord {
	records := ai.ListAutoRecords()
	if len(records) == 0 {
		return nil
	}
	if len(args) > 0 {
		if n, err := strconv.Atoi(args[0]); err == nil && n >= 1 && n <= len(records) {
			return records[n-1]
		}
		for _, r := range records {
			if r.TaskID == args[0] || strings.EqualFold(r.Title, args[0]) {
				return r
			}
		}
	}
	return records[0]
}

func runVigiarAbrir(cfg *config.Config, args []string) {
	rec := selectAutoRecordByArg(args)
	if rec == nil {
		fmt.Println(errStyle.Render("✗ Nenhuma atividade registrada."))
		return
	}
	msg, _, err := ai.OpenSmartResult(rec.RepoDir, rec.Folder, rec.Title)
	if err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		return
	}
	fmt.Println(okStyle.Render("✓ ") + msg)
}

func runVigiarTerminal(cfg *config.Config, args []string) {
	rec := selectAutoRecordByArg(args)
	if rec == nil {
		fmt.Println(errStyle.Render("✗ Nenhuma atividade registrada."))
		return
	}
	targetDir := filepath.Join(rec.RepoDir, rec.Folder)
	if err := ai.OpenTerminal(targetDir); err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		return
	}
	fmt.Println(okStyle.Render("✓ ") + "Terminal aberto em: " + cmdStyle.Render(targetDir))
}

func runVigiarNemo(cfg *config.Config, args []string) {
	rec := selectAutoRecordByArg(args)
	if rec == nil {
		fmt.Println(errStyle.Render("✗ Nenhuma atividade registrada."))
		return
	}
	targetDir := filepath.Join(rec.RepoDir, rec.Folder)
	if err := ai.OpenNemo(targetDir); err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		return
	}
	fmt.Println(okStyle.Render("✓ ") + "Pasta aberta no Nemo: " + cmdStyle.Render(targetDir))
}

func runVigiarStats(cfg *config.Config) {
	stats := ai.ComputeAutoStats()
	w := termWidth()
	if w > 120 {
		w = 120
	}
	fmt.Println()
	fmt.Print(ui.RenderWatchStats(stats, w))
	fmt.Println()
}

func runVigiarStop(cfg *config.Config, args []string) {
	if len(args) < 2 {
		fmt.Println(errStyle.Render("✗ Uso: supaco vigiar stop <número>") + "\n" + mutedStyle.Render("  Ex: supaco vigiar stop 2"))
		return
	}
	records := ai.ListAutoRecords()
	idx, err := strconv.Atoi(args[1])
	if err != nil || idx < 1 || idx > len(records) {
		fmt.Println(errStyle.Render("✗ Número inválido."))
		return
	}
	rec := records[idx-1]
	if err := ai.StopAutoTask(rec.TaskID); err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		return
	}
	fmt.Println(okStyle.Render("✓ ") + "Interrompida: " + rec.Title)
}

func runVigiarRetry(cfg *config.Config, args []string) {
	if len(args) < 2 {
		fmt.Println(errStyle.Render("✗ Uso: supaco vigiar retry <número>") + "\n" + mutedStyle.Render("  Ex: supaco vigiar retry 3"))
		return
	}
	records := ai.ListAutoRecords()
	idx, err := strconv.Atoi(args[1])
	if err != nil || idx < 1 || idx > len(records) {
		fmt.Println(errStyle.Render("✗ Número inválido."))
		return
	}
	rec := records[idx-1]
	if rec.Status == ai.StatusRunning {
		fmt.Println(errStyle.Render("✗ Atividade já está em andamento."))
		return
	}
	svc := data.New(cfg)
	tool := ai.Tool(cfg.WatchTool())
	if tool == "" {
		tool = ai.ToolClaude
	}
	if err := ai.RetryAutoTask(rec.TaskID, svc.GoogleToken(), func(msg string) {
		fmt.Println("  " + msg)
	}); err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		return
	}
	fmt.Println(okStyle.Render("✓ ") + "Reiniciando: " + rec.Title)
	fmt.Println(mutedStyle.Render("  Acompanhe com: ") + cmdStyle.Render(fmt.Sprintf("supaco vigiar live %s", rec.TaskID)))
}

func runVigiarLogs(cfg *config.Config, args []string) {
	records := ai.ListAutoRecords()
	if len(records) == 0 {
		fmt.Println("Nenhum log disponível.")
		return
	}
	idx := 0
	if len(args) > 1 {
		if n, err := strconv.Atoi(args[1]); err == nil && n >= 1 && n <= len(records) {
			idx = n - 1
		}
	}
	r := records[idx]
	content, err := os.ReadFile(r.LogFile)
	if err != nil {
		fmt.Printf("Não foi possível ler o log (%s): %v\n", r.LogFile, err)
		return
	}
	header := lipgloss.NewStyle().Bold(true).Foreground(cWatchBrand).Render("📄 LOG — " + r.Title + " (" + r.Folder + ")")
	fmt.Println()
	fmt.Println(header)
	fmt.Println(string(content))
}

func runVigiarService(cfg *config.Config, args []string) {
	action := "status"
	if len(args) > 0 {
		action = strings.ToLower(args[0])
	}
	switch action {
	case "install", "instalar", "i":
		if err := ai.InstallSystemdService(); err != nil {
			fmt.Println(errStyle.Render("✗ Erro ao instalar serviço: ") + err.Error())
		} else {
			fmt.Println(okStyle.Render("✓ ") + "Serviço systemd instalado e iniciado com sucesso!")
			fmt.Println(mutedStyle.Render(fmt.Sprintf("  Monitorando a cada %s. Logs em ~/.config/supaco/logs/watcher.log", cfg.WatchInterval())))
		}
	case "stop", "parar":
		_ = ai.StopService()
		fmt.Println(okStyle.Render("✓ ") + "Serviço parado.")
	case "start", "iniciar":
		_ = ai.StartService()
		fmt.Println(okStyle.Render("✓ ") + "Serviço iniciado.")
	case "uninstall", "remover":
		_ = ai.UninstallService()
		fmt.Println(okStyle.Render("✓ ") + "Serviço removido.")
	case "status":
		out, _ := ai.ServiceStatus()
		fmt.Println(out)
	default:
		fmt.Println("Uso: supaco vigiar service [install|status|start|stop|uninstall]")
	}
}

func runVigiarConfig(cfg *config.Config, args []string) {
	if len(args) == 0 {
		// Mostra config atual
		fmt.Println()
		fmt.Println(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#A78BFA")).Render("⚙ SUPACO WATCH — CONFIGURAÇÕES"))
		fmt.Println()
		fmt.Printf("  %-22s %s\n", cmdStyle.Render("interval"), cfg.WatchInterval())
		fmt.Printf("  %-22s %s\n", cmdStyle.Render("auto"), boolStr(cfg.IsAutoResolve()))
		fmt.Printf("  %-22s %s\n", cmdStyle.Render("tool"), cfg.WatchTool())
		fmt.Printf("  %-22s %s\n", cmdStyle.Render("notify"), boolStr(cfg.VigiarNotify))
		if len(cfg.VigiarIgnoreCourses) > 0 {
			fmt.Printf("  %-22s %s\n", cmdStyle.Render("ignore-courses"), strings.Join(cfg.VigiarIgnoreCourses, ", "))
		} else {
			fmt.Printf("  %-22s %s\n", cmdStyle.Render("ignore-courses"), mutedStyle.Render("(nenhuma)"))
		}
		fmt.Println()
		fmt.Println(mutedStyle.Render("  Comandos:"))
		fmt.Println(mutedStyle.Render("    supaco vigiar config interval <duracao>   (ex: 10m, 2h, 30s)"))
		fmt.Println(mutedStyle.Render("    supaco vigiar config auto <on|off>"))
		fmt.Println(mutedStyle.Render("    supaco vigiar config tool <claude|agy|codex>"))
		fmt.Println(mutedStyle.Render("    supaco vigiar config notify <on|off>"))
		fmt.Println(mutedStyle.Render("    supaco vigiar config ignore add <curso>"))
		fmt.Println(mutedStyle.Render("    supaco vigiar config ignore rm <curso>"))
		return
	}

	key := strings.ToLower(args[0])
	switch key {
	case "interval", "intervalo":
		if len(args) < 2 {
			fmt.Println(mutedStyle.Render(fmt.Sprintf("  intervalo atual: %s", cfg.WatchInterval())))
			return
		}
		d, err := time.ParseDuration(args[1])
		if err != nil || d < 10*time.Second {
			fmt.Println(errStyle.Render("✗ Duração inválida. Use: 30s, 5m, 10m, 1h, etc."))
			os.Exit(1)
		}
		cfg.VigiarInterval = args[1]
		cfg.Save()
		fmt.Println(okStyle.Render("✓ ") + "Intervalo definido para " + cmdStyle.Render(args[1]))

	case "auto", "autoresolver":
		if len(args) < 2 {
			fmt.Println(mutedStyle.Render(fmt.Sprintf("  auto-resolve: %s", boolStr(cfg.IsAutoResolve()))))
			return
		}
		val := strings.ToLower(args[1])
		cfg.VigiarAutoResolve = (val == "on" || val == "true" || val == "s" || val == "sim")
		cfg.Save()
		fmt.Println(okStyle.Render("✓ ") + "Auto-resolve " + boolStr(cfg.VigiarAutoResolve))

	case "tool", "ia":
		if len(args) < 2 {
			fmt.Println(mutedStyle.Render(fmt.Sprintf("  tool atual: %s", cfg.WatchTool())))
			return
		}
		tool := strings.ToLower(args[1])
		if tool != "claude" && tool != "agy" && tool != "codex" {
			fmt.Println(errStyle.Render("✗ Tool inválida. Use: claude | agy | codex"))
			os.Exit(1)
		}
		cfg.VigiarTool = tool
		cfg.Save()
		fmt.Println(okStyle.Render("✓ ") + "IA preferida: " + cmdStyle.Render(ui.ToolLabel(tool)))

	case "notify", "notificacao":
		if len(args) < 2 {
			fmt.Println(mutedStyle.Render(fmt.Sprintf("  notificações: %s", boolStr(cfg.VigiarNotify))))
			return
		}
		val := strings.ToLower(args[1])
		cfg.VigiarNotify = (val == "on" || val == "true" || val == "s" || val == "sim")
		cfg.Save()
		fmt.Println(okStyle.Render("✓ ") + "Notificações " + boolStr(cfg.VigiarNotify))

	case "ignore", "ignorar":
		handleIgnoreConfig(cfg, args[1:])

	default:
		fmt.Println(errStyle.Render("✗ Opção desconhecida: ") + key)
		fmt.Println(mutedStyle.Render("  Opções: interval, auto, tool, notify, ignore"))
	}
}

func handleIgnoreConfig(cfg *config.Config, args []string) {
	if len(args) == 0 {
		if len(cfg.VigiarIgnoreCourses) > 0 {
			for _, c := range cfg.VigiarIgnoreCourses {
				fmt.Println("  " + mutedStyle.Render("✕ ") + c)
			}
		} else {
			fmt.Println(mutedStyle.Render("  Nenhuma disciplina ignorada."))
		}
		return
	}
	action := strings.ToLower(args[0])
	switch action {
	case "add", "adicionar":
		if len(args) < 2 {
			fmt.Println(errStyle.Render("✗ Uso: supaco vigiar config ignore add <curso>"))
			os.Exit(1)
		}
		course := strings.Join(args[1:], " ")
		for _, c := range cfg.VigiarIgnoreCourses {
			if strings.EqualFold(c, course) {
				fmt.Println(errStyle.Render("✗ Curso já na lista de ignore."))
				return
			}
		}
		cfg.VigiarIgnoreCourses = append(cfg.VigiarIgnoreCourses, course)
		cfg.Save()
		fmt.Println(okStyle.Render("✓ ") + "Adicionado: " + cmdStyle.Render(course))

	case "rm", "remove", "remover":
		if len(args) < 2 {
			fmt.Println(errStyle.Render("✗ Uso: supaco vigiar config ignore rm <curso>"))
			os.Exit(1)
		}
		course := strings.Join(args[1:], " ")
		idx := -1
		for i, c := range cfg.VigiarIgnoreCourses {
			if strings.EqualFold(c, course) {
				idx = i
				break
			}
		}
		if idx == -1 {
			fmt.Println(errStyle.Render("✗ Curso não encontrado na lista de ignore."))
			return
		}
		cfg.VigiarIgnoreCourses = append(cfg.VigiarIgnoreCourses[:idx], cfg.VigiarIgnoreCourses[idx+1:]...)
		cfg.Save()
		fmt.Println(okStyle.Render("✓ ") + "Removido: " + cmdStyle.Render(course))

	default:
		fmt.Println(errStyle.Render("✗ Uso: supaco vigiar config ignore <add|rm> <curso>"))
	}
}



func ago(s *data.Snapshot) string {
	if s.UpdatedAt.IsZero() {
		return ""
	}
	return "de " + s.UpdatedAt.Format("02/01 15:04")
}

// ── Google Classroom ──────────────────────────────────────────────────────────

func runGoogleLogin(cfg *config.Config) error {
	id, secret := cfg.GoogleClient()
	if id == "" {
		printGoogleSetup()
		return fmt.Errorf("faltam credenciais do Google")
	}
	authURL, wait, err := api.GoogleLogin(api.GoogleCreds{ClientID: id, ClientSecret: secret})
	if err != nil {
		return err
	}
	fmt.Println(mutedStyle.Render("Abrindo o navegador para autorizar o acesso (Classroom e leitura de anexos do Drive)…"))
	fmt.Println(mutedStyle.Render("Se não abrir, acesse:\n") + authURL + "\n")
	openBrowser(authURL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	tok, err := wait(ctx)
	if err != nil {
		return err
	}
	cfg.GoogleAccess, cfg.GoogleRefresh, cfg.GoogleExpiry = tok.Access, tok.Refresh, tok.Expiry
	cfg.Save()
	cache.Update(cfg.Matricula, func(c *cache.Cache) { c.Tasks = nil })
	fmt.Println(okStyle.Render("✓ ") + "Google Classroom e Drive conectados com sucesso!\n")
	return nil
}

func runGoogle(args []string) {
	cfg, _ := config.Load()
	sub := "login"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "logout":
		cfg.GoogleAccess, cfg.GoogleRefresh, cfg.GoogleExpiry = "", "", time.Time{}
		cfg.Save()
		fmt.Println(okStyle.Render("✓ ") + "Google Classroom desconectado.")
	case "config":
		if len(args) < 2 {
			fmt.Println("uso: supaco google config <client_id> [client_secret]")
			os.Exit(1)
		}
		cfg.GoogleClientID = args[1]
		if len(args) > 2 {
			cfg.GoogleClientSecret = args[2]
		}
		cfg.Save()
		fmt.Println(okStyle.Render("✓ ") + "Credenciais salvas. Agora rode: " + cmdStyle.Render("supaco google login"))
	case "login":
		if err := runGoogleLogin(cfg); err != nil {
			fmt.Println(errStyle.Render("✗ ") + err.Error())
			os.Exit(1)
		}
	default:
		fmt.Println("uso: supaco google [login|logout|config]")
		os.Exit(1)
	}
}

func printGoogleSetup() {
	fmt.Println(errStyle.Render("✗ Falta o client ID do Google."))
	fmt.Println(mutedStyle.Render(`
O Google não permite ler o Classroom sem um app OAuth registrado. É um passo único:

  1. console.cloud.google.com → crie um projeto e ative a "Google Classroom API"
  2. Tela de consentimento OAuth: tipo "Externo", adicione seu e-mail como usuário de teste
  3. Credenciais → Criar → ID do cliente OAuth → tipo "App para computador"
  4. Rode:`) + "\n     " + cmdStyle.Render("supaco google config <client_id> <client_secret>") + "\n     " + cmdStyle.Render("supaco google login") + "\n")
}

func openBrowser(u string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	_ = cmd.Start()
}

func printHelp() {
	fmt.Println(`
  ` + lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA")).Bold(true).Render("SUPACO") + mutedStyle.Render("  ·  CLI do SUAP / IFRN"))
	fmt.Println()
	fmt.Println(lipgloss.NewStyle().Bold(true).Render("Uso:") + "  supaco " + mutedStyle.Render("[comando]") + "\n")
	rows := [][2]string{
		{"", "Painel interativo (abas, atualização em segundo plano)"},
		{"hoje", "Aulas de hoje, com a aula em andamento"},
		{"semana", "Grade da semana"},
		{"faltar", "Posso faltar? Veredito (com memes) para as próximas aulas"},
		{"faltas", "Frequência e quantas faltas ainda pode ter"},
		{"horario", "Ajustes de horário (aulas que mudaram de dia): confirmar | ignorar | aplicar | hora"},
		{"modo", "modo zueira | serio (liga/desliga frases e memes)"},
		{"notas", "Notas, médias e quanto precisa para passar"},
		{"atividades", "Tarefas do Google Classroom + avaliações do SUAP"},
		{"resolver", "Resolve atividade do Classroom com IA (agy, claude, codex)"},
		{"vigiar", "Monitora Classroom e resolve atividades novas em 2º plano (Claude/Gemini)"},
		{"entregar", "Copia link GitHub da atividade e abre no Classroom"},
		{"notificar", "Envia alertas de prazos e limites de faltas no desktop"},
		{"status", "Resumo geral"},
		{"perfil", "Perfil acadêmico e progresso do curso"},
		{"msgs", "Mensagens não lidas"},
		{"google login", "Conecta o Google Classroom (também: logout, config)"},
		{"limpar-cache", "Apaga os dados salvos"},
		{"logout", "Remove sessão e cache"},
	}
	for _, r := range rows {
		fmt.Printf("  %s  %s\n", cmdStyle.Render(fmt.Sprintf("%-13s", r[0])), r[1])
	}
	fmt.Println(mutedStyle.Render("\n  Qualquer comando aceita -r para forçar a atualização. Dados em ~/.config/supaco"))
}
