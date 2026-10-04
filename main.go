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
	"github.com/kellyson71/supaco-cli/internal/ui"
)

var version = "dev"

var (
	errStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#F87171")).Bold(true)
	mutedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))
	okStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#34D399")).Bold(true)
	cmdStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#22D3EE")).Bold(true)
)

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
