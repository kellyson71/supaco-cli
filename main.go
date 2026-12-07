package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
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
	"github.com/kellyson71/supaco-cli/internal/pessoal"
	"github.com/kellyson71/supaco-cli/internal/ui"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

var version = "dev"

var (
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#F87171")).Bold(true)
	mutedStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))
	okStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#34D399")).Bold(true)
	cmdStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#22D3EE")).Bold(true)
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
	if cfg, err := config.Load(); err == nil && cfg != nil {
		wireAI(cfg)
	}
	if len(args) == 0 {
		runTUI()
		return
	}
	cmd := strings.ToLower(args[0])
	if q, ok := quickCmds[cmd]; ok {
		// numa sessão gráfica, as atividades abrem na janela; --texto mantém a lista no terminal
		if q.canon == "atividades" && graphicalSession() && !hasFlag(args[1:], "--texto", "-t") {
			runJanela(nil)
			return
		}
		runQuick(q.canon, q.res, len(args) > 1 && (args[1] == "--atualizar" || args[1] == "-r"))
		return
	}
	switch cmd {
	case "resolver", "fazer", "ativ":
		runResolver(args[1:])
	case "vigiar", "watch", "auto", "monitor":
		runVigiar(args[1:])
	case "desk":
		runDesk(args[1:])
		return
	case "janela", "app", "gui":
		runJanela(args[1:])
		return
	case "entregar", "submeter", "turnin":
		runEntregar(args[1:])
	case "notificar", "notify", "alerta":
		runNotify()
	case "doc", "documento", "pdf":
		runDoc(args[1:])
	case "pessoal", "painel":
		runPessoal(args[1:])
		return
	case "barra", "bar", "waybar":
		runBar(args[1:])
		return
	case "ilha", "island":
		runIsland(args[1:])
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
	defaultTool := ai.Tool(cfg.DefaultTool())
	wireAI(cfg)

	var task api.Task
	var tool ai.Tool

	if line == "" || line == "s" || line == "sim" || line == "y" {
		// o seletor é o painel em tela cheia: pendentes, resolvidas e o menu de ações
		_ = defaultTool
		if err := ui.RunWatchTUI(cfg); err != nil {
			fmt.Println(errStyle.Render("✗ ") + err.Error())
		}
		return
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

// selectAIToolInteractive não pergunta mais: vale a IA padrão (Claude, salvo config).
func selectAIToolInteractive() ai.Tool {
	cfg, _ := config.Load()
	return ai.Tool(cfg.DefaultTool())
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

	defaultTool := ai.Tool(cfg.DefaultTool())
	wireAI(cfg)

	var task api.Task
	if taskIdx == -1 {
		// Sem número: abre o painel em tela cheia (pendentes, resolvidas e o menu de ações)
		if err := ui.RunWatchTUI(cfg); err != nil {
			fmt.Println(errStyle.Render("✗ ") + err.Error())
		}
		return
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

// classroomProfile acha o perfil do Chrome logado na conta da escola.
func classroomProfile(cfg *config.Config) (bin, dir string) { return ai.ClassroomProfile(cfg) }

// classroomOpener devolve a função que abre um endereço do Classroom nesse perfil.
func classroomOpener(cfg *config.Config) func(url string) {
	bin, dir := classroomProfile(cfg)
	return func(url string) { _ = ai.OpenInProfile(bin, dir, url) }
}

// errNoRemote: o repositório da matéria ainda não existe no GitHub.
var errNoRemote = errors.New("o repositório não tem remoto no GitHub")

// deliveryNote avisa de um problema na entrega no terminal e por notificação: quem aperta
// "Entregar" na ilha não tem terminal para ler. Fica também no logs/entrega.log, porque a
// notificação some e o terminal fecha antes de alguém ir atrás da causa.
func deliveryNote(title, body string) {
	fmt.Println(lipgloss.NewStyle().Foreground(lipgloss.Color("#F59E0B")).Render("  ⚠ " + title + ": " + body))
	_ = notify.Send("SUPACO · "+title, body, "critical")
	logPath := filepath.Join(config.Dir(), "logs", "entrega.log")
	_ = os.MkdirAll(filepath.Dir(logPath), 0755)
	if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
		fmt.Fprintf(f, "⚠ %s · %s: %s\n", time.Now().Format("02/01 15:04:05"), title, body)
		f.Close()
	}
}

// pushDelivery publica a atividade: os commits já foram feitos durante o trabalho, um por passo;
// aqui só entra, num commit "ajustes", o que sobrou sem commit na pasta. Só a pasta da atividade
// vai: .supaco/ (rascunhos, anexos do professor) fica no exclude local e outras pastas não entram.
// No modelo antigo, só entrega/. Sem repositório no GitHub, cria um público com o nome da pasta.
func pushDelivery(repoDir, folder, title string) error {
	git := func(args ...string) ([]byte, error) {
		return exec.Command("git", append([]string{"-C", repoDir}, args...)...).CombinedOutput()
	}
	ai.EnsureHiddenIgnored(repoDir)
	p := ai.ActivityPaths(repoDir, folder)
	target := folder
	if target == "" {
		target = "."
	}
	message := "ajustes"
	if p.Legacy {
		target = filepath.ToSlash(filepath.Join(folder, ai.DeliverDir))
		message = folder + ": " + title
		if parts := strings.SplitN(folder, "-", 3); len(parts) == 3 {
			message = parts[0] + "-" + parts[1] + ": " + title
		}
	}
	paths := []string{"--", target}

	if out, err := git(append([]string{"add"}, paths...)...); err != nil {
		return fmt.Errorf("git add: %s", strings.TrimSpace(string(out)))
	}
	if out, _ := git("diff", "--cached", "--name-only"); len(strings.TrimSpace(string(out))) > 0 {
		if out, err := git(append([]string{"commit", "-m", message}, paths...)...); err != nil {
			return fmt.Errorf("git commit: %s", strings.TrimSpace(string(out)))
		}
	}

	if out, err := git("remote", "get-url", "origin"); err != nil || strings.TrimSpace(string(out)) == "" {
		gh, lookErr := exec.LookPath("gh")
		if lookErr != nil {
			return errNoRemote
		}
		create := exec.Command(gh, "repo", "create", filepath.Base(repoDir), "--public", "--source", repoDir, "--remote", "origin")
		if out, err := create.CombinedOutput(); err != nil {
			return fmt.Errorf("%w (gh repo create: %s)", errNoRemote, strings.TrimSpace(string(out)))
		}
		fmt.Println(okStyle.Render("✓ ") + "Repositório criado no GitHub: " + filepath.Base(repoDir))
	}
	// -u: o primeiro push de um repositório novo ainda não tem para onde ir
	if out, err := git("push", "-u", "origin", "HEAD"); err != nil {
		return fmt.Errorf("git push: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// serveUserscript entrega o script do Classroom por HTTP local: é assim que o Tampermonkey
// oferece a tela de instalação. O servidor some sozinho depois de alguns minutos.
func serveUserscript(cfg *config.Config, open func(url string)) error {
	if _, dir := classroomProfile(cfg); dir != "" && !ai.HasUserscriptManager(dir) {
		fmt.Println(errStyle.Render("✗ ") + "O perfil do Chrome da escola (" + dir + ") ainda não tem o Tampermonkey.")
		fmt.Println(mutedStyle.Render("  Extensão é por perfil: a de outro perfil não vale. Abrindo a página de instalação nesse perfil."))
		fmt.Println(mutedStyle.Render("  Depois de instalar, ligue \"Permitir scripts do usuário\" nos detalhes da extensão e rode este comando de novo."))
		open(ai.TampermonkeyURL)
		return nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	const name = "/supaco-classroom.user.js"
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(classroomScript)
	})}
	go srv.Serve(ln)
	url := fmt.Sprintf("http://%s%s", ln.Addr(), name)
	fmt.Println(okStyle.Render("✓ ") + "Abrindo a instalação do script no perfil da escola:")
	fmt.Println("  " + cmdStyle.Render(url))
	fmt.Println(mutedStyle.Render("  Precisa do Tampermonkey nesse perfil, com \"Permitir scripts do usuário\" ligado nos detalhes da extensão."))
	fmt.Println(mutedStyle.Render("  Clique em Instalar na aba que abriu. Este comando fica 3 minutos servindo o arquivo (Ctrl+C encerra)."))
	open(url)
	time.Sleep(3 * time.Minute)
	return srv.Close()
}

func runEntregar(args []string) {
	cfg, _ := config.Load()
	if cfg.AccessToken == "" && cfg.RefreshToken == "" && cfg.Senha == "" {
		fmt.Println(errStyle.Render("✗ Não autenticado.") + " Execute 'supaco' para fazer login.")
		os.Exit(1)
	}
	open := classroomOpener(cfg)

	target, customLink := "", ""
	// --enviar: o script também clica em Entregar (botão "Enviar" da ilha).
	// --auto: aberto pelo monitor no fim do prazo; nada de perguntas no terminal.
	submit, auto := false, false
	for _, a := range args {
		a = strings.TrimSpace(a)
		switch {
		case a == "--enviar" || a == "--submit":
			submit = true
		case a == "--auto":
			auto = true
		case a == "script" || a == "instalar":
			if err := serveUserscript(cfg, open); err != nil {
				fmt.Println(errStyle.Render("✗ ") + err.Error())
				os.Exit(1)
			}
			return
		case strings.HasPrefix(a, "http://") || strings.HasPrefix(a, "https://"):
			customLink = a
		case !strings.HasPrefix(a, "-"):
			target = a
		}
	}

	if len(watch.Load().Tasks) == 0 {
		_ = watch.SyncNow(nil)
	}
	pending := watch.Load().Pending()
	if target == "" {
		switch {
		case len(pending) == 0:
			fmt.Println("Nenhuma atividade pendente do Classroom. 🎉")
			return
		case len(pending) == 1:
			target = pending[0].ID
		case !isTTY() || auto:
			fmt.Println(errStyle.Render("✗ Uso: supaco entregar <número|id>"))
			os.Exit(1)
		default:
			fmt.Println()
			fmt.Println(lipgloss.NewStyle().Bold(true).Render("  Selecione a atividade para entregar:"))
			for i, it := range pending {
				fmt.Printf("    %s  %s %s\n", cmdStyle.Render(fmt.Sprintf("%d", i+1)), it.Title, mutedStyle.Render("("+it.Course+")"))
			}
			fmt.Print(mutedStyle.Render(fmt.Sprintf("  Número [1-%d]: ", len(pending))))
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			target = strings.TrimSpace(line)
		}
	}
	it := pickPending(target)
	if it == nil {
		fmt.Println(errStyle.Render("✗ Atividade não encontrada entre as pendentes."))
		os.Exit(1)
	}
	if !auto {
		if rec := ai.GetAutoRecord(it.ID); rec != nil && rec.RepoDir != "" && ai.PendingDecisions(rec.RepoDir, rec.Folder) > 0 {
			n := ai.PendingDecisions(rec.RepoDir, rec.Folder)
			deliveryNote("Antes de enviar", fmt.Sprintf("%d pergunta(s) que só você responde. Abri a conversa; depois é só enviar de novo.", n))
			openSession([]string{it.ID}, true)
			return
		}
	}
	unlockDelivery, available := config.TryLock("delivery-browser")
	if !available {
		watch.Delivered(it.ID, false, "outra entrega está usando o navegador; tente novamente")
		os.Exit(1)
	}
	defer unlockDelivery()
	task := it.Task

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

	// O conteúdo de entrega/ decide o caminho: documento é anexado, código vai por link do GitHub.
	// Atividade antiga, sem pasta de entrega, segue como código (o link da pasta inteira).
	docs, code := ai.DeliveryPlan(repoDir, taskFolder)
	if len(docs) == 0 && !code && customLink == "" {
		// Atividade do formato antigo (ou ainda não resolvida): não há o que foi separado para o
		// professor, então nada é publicado nem anexado por conta própria.
		deliveryNote("Nada para entregar", "A pasta "+filepath.Join(repoDir, taskFolder)+" está vazia. Resolva a atividade ou anexe à mão.")
		if task.Link != "" {
			open(task.Link)
		}
		_ = ai.OpenNemo(filepath.Join(repoDir, taskFolder))
		return
	}

	links := []string{} // vazio, e não nulo: o script espera uma lista
	if customLink != "" {
		links = []string{subURL}
	} else if code {
		if cfg.EntregaSemPush {
			links = []string{subURL}
		} else if err := pushDelivery(repoDir, taskFolder, task.Title); err == nil {
			fmt.Println(okStyle.Render("✓ ") + "Pasta publicada no GitHub.")
			links, warnings = []string{subURL}, nil
		} else {
			// sem publicar, nada de anexar link quebrado
			deliveryNote("Entrega sem link", "Não consegui publicar no GitHub: "+err.Error())
		}
	} else {
		warnings = nil // só documento: o GitHub não entra
	}

	if len(links) > 0 {
		if err := clipboard.WriteAll(links[0]); err == nil {
			fmt.Println(okStyle.Render("✓ Link copiado para a área de transferência!"))
		}
		fmt.Println("  " + cmdStyle.Render(links[0]))
	}
	for _, w := range warnings {
		fmt.Println(lipgloss.NewStyle().Foreground(lipgloss.Color("#F59E0B")).Render("  ⚠ " + w))
	}
	if len(docs) > 0 {
		fmt.Println(lipgloss.NewStyle().Bold(true).Render("  Para anexar:"))
		for _, f := range docs {
			fmt.Println("    " + cmdStyle.Render(filepath.Base(f)))
		}
	}

	if task.Link == "" {
		fmt.Println()
		fmt.Println(mutedStyle.Render("ℹ Esta atividade não possui link direto do Classroom."))
		return
	}
	if _, dir := classroomProfile(cfg); dir != "" && !ai.HasUserscriptManager(dir) {
		deliveryNote("Script de entrega ausente", "O perfil do Chrome da escola não tem o Tampermonkey. Rode: supaco entregar script")
	}

	// Um servidor local, só nesta máquina e por alguns minutos, conversa com o script do Classroom:
	// serve os documentos que ele entrega ao seletor de arquivos do Google e recebe o registro do
	// que ele encontrou na página (logs/entrega.log), que é como se conserta o script quando o
	// Classroom muda.
	type jobFile struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	var (
		files   = []jobFile{}
		logAddr = ""
		lastHit atomic.Int64
	)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		deliveryNote("Entrega sem anexo automático", err.Error())
	} else {
		mux := http.NewServeMux()
		for i, path := range docs {
			path := path
			mux.HandleFunc(fmt.Sprintf("/%d/", i), func(w http.ResponseWriter, r *http.Request) {
				lastHit.Store(time.Now().Unix())
				http.ServeFile(w, r, path)
			})
			files = append(files, jobFile{Name: filepath.Base(path), URL: fmt.Sprintf("http://%s/%d/%s", ln.Addr(), i, url.PathEscape(filepath.Base(path)))})
		}
		logPath := filepath.Join(config.Dir(), "logs", "entrega.log")
		_ = os.MkdirAll(filepath.Dir(logPath), 0755)
		mux.HandleFunc("/log", func(w http.ResponseWriter, r *http.Request) {
			lastHit.Store(time.Now().Unix())
			body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
			if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
				fmt.Fprintf(f, "%s\n", strings.TrimSpace(string(body)))
				f.Close()
			}
		})
		logAddr = fmt.Sprintf("http://%s/log", ln.Addr())
		if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
			fmt.Fprintf(f, "\n=== %s · %s · %d arquivo(s), %d link(s)\n", time.Now().Format("02/01 15:04:05"), task.Title, len(files), len(links))
			f.Close()
		}
		go http.Serve(ln, mux)
	}
	if len(docs) > 0 {
		// o caminho manual fica à mão: se o script não conseguir, é só arrastar o arquivo
		_ = ai.OpenNemo(ai.ActivityPaths(repoDir, taskFolder).Deliver)
	}

	// O pedido viaja no próprio endereço: o userscript lê, anexa e para antes de Entregar
	work := ""
	if i := strings.Index(task.Link, "/a/"); i >= 0 {
		work, _, _ = strings.Cut(task.Link[i+3:], "/")
	}
	fmt.Println()
	if len(links) == 0 && len(files) == 0 {
		fmt.Println(mutedStyle.Render("🌐 Abrindo a atividade no Classroom, sem nada para anexar sozinho."))
		open(task.Link)
		return
	}
	// Conferência antes de entregar: no modo "Enviar", qualquer problema sério vira revisão
	issues := preflight(task, repoDir, taskFolder, docs, links, code)
	printIssues(issues)
	if submit {
		if bad := blocking(issues); len(bad) > 0 {
			submit = false
			watch.Delivered(task.ID, false, "não enviei sozinho: "+strings.Join(bad, "; ")+" — revise e entregue")
			deliveryNote("Envio automático cancelado", strings.Join(bad, "; "))
		}
	}

	job, _ := json.Marshal(map[string]interface{}{"links": links, "files": files, "work": work, "title": task.Title, "log": logAddr, "submit": submit})
	if submit {
		fmt.Println(mutedStyle.Render("🌐 Abrindo a atividade no Classroom: o script anexa e clica em Entregar."))
	} else {
		fmt.Println(mutedStyle.Render("🌐 Abrindo a atividade no Classroom. Com o script instalado, os anexos entram sozinhos;"))
		fmt.Println(mutedStyle.Render("   confira e clique em Entregar."))
	}
	open(task.Link + "#supaco=" + base64.RawURLEncoding.EncodeToString(job))

	// Fica de pé enquanto o script conversa (sai 3 min depois do último pedido, ou em 12 no total)
	// e, ao mesmo tempo, confere no Classroom se a entrega saiu.
	fmt.Println(mutedStyle.Render("   Atendendo o navegador e conferindo a entrega por alguns minutos (Ctrl+C encerra)."))
	idle := func() bool {
		hit := lastHit.Load()
		return ln == nil || (hit > 0 && time.Now().Unix()-hit > 180)
	}
	limit := 12 * time.Minute
	if submit {
		limit = 6 * time.Minute
	}
	if confirmDelivery(cfg, task, limit, func() bool { return !submit && idle() }) {
		fmt.Println(okStyle.Render("✓ ") + "Entrega confirmada no Classroom.")
	} else if submit {
		watch.Delivered(task.ID, false, "não consegui confirmar o envio: confira no Classroom")
		deliveryNote("Entrega não confirmada", "O Classroom ainda não mostra a atividade como entregue.")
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

// wireAI liga as resoluções ao monitor: toda mudança vira retrato novo para a ilha e para o
// painel. Com a ilha ativa, ela mostra os eventos e as notificações de desktop ficam caladas.
func wireAI(cfg *config.Config) {
	ai.Hook = watch.OnRecord
	ai.DesktopNotify = cfg.VigiarNotify && !cfg.VigiarIsland
	ai.AutoOpen = !cfg.VigiarIsland
	ai.Model = cfg.Model()
	ai.CourseTasks = func(course, exceptID string) []api.Task {
		var out []api.Task
		for _, it := range watch.Load().Pending() {
			if it.ID != exceptID && strings.EqualFold(it.Course, course) {
				out = append(out, it.Task)
			}
		}
		return out
	}
}

// runVigiarRetomar reabre a conversa do Claude em que a atividade foi feita: neste terminal,
// se há um; numa janela nova, quando o pedido vem da ilha.
func runVigiarRetomar(args []string) { openSession(args, false) }

// openSession reabre a conversa da resolução; com decide, ela já começa pelas perguntas que
// ficaram para a pessoa e pelo parecer do revisor (o passo antes de enviar).
func openSession(args []string, decide bool) {
	rec := selectAutoRecordByArg(args)
	if rec == nil {
		fmt.Println(errStyle.Render("✗ Atividade não encontrada no histórico."))
		os.Exit(1)
	}
	open := ai.ResumeCmd
	if decide {
		open = ai.DecideCmd
	}
	cmd, err := open(rec)
	if err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		os.Exit(1)
	}
	if !isTTY() {
		if err := ai.OpenTerminalWith(cmd.Dir, cmd.Args); err != nil {
			fmt.Println(errStyle.Render("✗ ") + err.Error())
			os.Exit(1)
		}
		return
	}
	if rec.SessionID == "" {
		fmt.Println(mutedStyle.Render("  Esta resolução não deixou sessão registrada: abrindo uma conversa nova na pasta dela."))
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	_ = cmd.Run()
}

func runVigiar(args []string) {
	cfg, _ := config.Load()
	if cfg.AccessToken == "" && cfg.RefreshToken == "" && cfg.Senha == "" {
		fmt.Println(errStyle.Render("✗ Não autenticado.") + " Execute 'supaco' para fazer login.")
		os.Exit(1)
	}

	// Toda mudança de uma resolução vira retrato novo para a ilha; com a ilha ativa,
	// ela mostra os eventos e as notificações de desktop ficam caladas.
	wireAI(cfg)

	sub := ""
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}

	switch sub {
	case "worker", "exec":
		runVigiarWorker(cfg, args[1:])

	case "adiar", "snooze":
		// "Depois" na ilha: o pedido de entrega some por um tempo (padrão 30 min)
		if len(args) < 2 {
			fmt.Println(errStyle.Render("✗ Uso: supaco vigiar adiar <número|id> [30m|1h|2h]"))
			os.Exit(1)
		}
		d := 30 * time.Minute
		if len(args) > 2 {
			if v, err := time.ParseDuration(args[2]); err == nil && v > 0 {
				d = v
			}
		}
		id := args[1]
		if it := pickPending(id); it != nil {
			id = it.ID
		}
		if !watch.Snooze(id, d) {
			fmt.Println(errStyle.Render("✗ Atividade não encontrada."))
			os.Exit(1)
		}
		fmt.Println(okStyle.Render("✓ ") + "Pedido de entrega adiado por " + d.String() + ".")

	case "ignorar", "ignore", "restaurar", "restore":
		ignore := sub == "ignorar" || sub == "ignore"
		if len(args) < 2 {
			fmt.Println(errStyle.Render("✗ Uso: supaco vigiar " + sub + " <número|id>"))
			os.Exit(1)
		}
		id := args[1]
		if it := pickPending(id); it != nil && ignore {
			id = it.ID
		}
		if !watch.SetIgnored(id, ignore) {
			fmt.Println(errStyle.Render("✗ Atividade não encontrada."))
			os.Exit(1)
		}
		if ignore {
			fmt.Println(okStyle.Render("✓ ") + "Ignorada. Para voltar: " + cmdStyle.Render("supaco vigiar restaurar "+id))
		} else {
			fmt.Println(okStyle.Render("✓ ") + "Restaurada.")
		}

	case "retomar", "resume", "continuar":
		runVigiarRetomar(args[1:])

	case "decidir", "perguntas", "decide":
		openSession(args[1:], true)

	case "revisar", "review", "corrigir":
		// o revisor sem contexto lê a entrega como o professor; não muda nada
		rec := selectAutoRecordByArg(args[1:])
		if rec == nil || rec.RepoDir == "" {
			fmt.Println(errStyle.Render("✗ Atividade sem resolução registrada."))
			os.Exit(1)
		}
		fmt.Println(mutedStyle.Render("Revisando " + rec.Title + " como o professor (sessão nova do Claude, só leitura)…"))
		r, err := ai.RunReview(rec.Task(), rec.RepoDir, rec.Folder, nil)
		if err != nil {
			fmt.Println(errStyle.Render("✗ ") + err.Error())
			os.Exit(1)
		}
		mark := okStyle.Render("✓ aprovada")
		if !r.OK() {
			mark = errStyle.Render("✗ precisa de ajuste")
		}
		fmt.Printf("%s · suspeita de IA %d/10 · %s\n", mark, r.Suspicion, r.Summary)
		for _, pr := range r.Problems {
			fmt.Println("  • " + pr)
		}
		rec.Review = r
		_ = ai.SaveAutoRecord(rec)

	case "classroom", "abrir-classroom":
		link := ""
		if len(args) > 1 {
			if it := watch.Load().Tasks[args[1]]; it != nil {
				link = it.Link
			} else if rec := ai.GetAutoRecord(args[1]); rec != nil {
				link = rec.Link
			} else if strings.HasPrefix(args[1], "https://") {
				link = args[1]
			}
		}
		if link == "" {
			fmt.Println(errStyle.Render("✗ Atividade sem link do Classroom."))
			os.Exit(1)
		}
		classroomOpener(cfg)(link)

	case "sync", "sincronizar":
		if err := watch.SyncNow(nil); err != nil {
			fmt.Println(errStyle.Render("✗ ") + err.Error())
			os.Exit(1)
		}

	case "json":
		out, _ := json.MarshalIndent(watch.Snapshot(), "", "  ")
		fmt.Println(string(out))

	case "agora", "check", "run":
		runVigiarAgora(cfg, args[1:])

	case "responder", "answer":
		rec := selectAutoRecordByArg(args[1:])
		if err := ai.OpenAskWindow(rec); err != nil {
			fmt.Println(errStyle.Render("✗ ") + err.Error())
			os.Exit(1)
		}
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
		watch.Publish()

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
			// painel pessoal: envia o retrato quando ele muda (o carimbo evita envios repetidos)
			// Com o painel fora do ar, espera cada vez mais entre tentativas (1 min até 30 min) e só
			// registra no log quando o erro muda: antes eram milhares de linhas iguais por dia.
			var (
				pushWait    time.Duration
				pushNext    time.Time
				pushLastErr string
			)
			watch.AfterCycle = func(logf func(string, ...interface{})) {
				c, _ := config.Load()
				if !c.PessoalSync || time.Now().Before(pushNext) {
					return
				}
				sent, err := pessoal.Push(c, false)
				if err != nil {
					pushWait = min(max(pushWait*2, time.Minute), 30*time.Minute)
					pushNext = time.Now().Add(pushWait)
					if msg := err.Error(); msg != pushLastErr {
						logf("Painel pessoal: %v (tento de novo em até %s)", err, pushWait)
						pushLastErr = msg
					}
					return
				}
				if pushLastErr != "" {
					logf("Painel pessoal voltou a responder")
				}
				pushWait, pushNext, pushLastErr = 0, time.Time{}, ""
				if sent {
					logf("Painel pessoal atualizado")
				}
			}
			// pedidos de entrega feitos na página: conferidos a cada 30 s (chamada leve)
			go func() {
				logf := func(format string, a ...interface{}) {
					fmt.Printf("[%s] %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(format, a...))
				}
				last := ""
				for range time.Tick(30 * time.Second) {
					if c, _ := config.Load(); c.PessoalSync {
						_, err := pessoal.Poll(c, logf)
						// offline a cada 30 s encheria o log: só registra quando o erro muda
						if msg := fmt.Sprint(err); err != nil && msg != last {
							logf("Painel pessoal (pedidos): %v", err)
						}
						last = fmt.Sprint(err)
					}
				}
			}()
			if err := watch.Run(func(msg string) { fmt.Println(msg) }); err != nil {
				fmt.Fprintln(os.Stderr, err)
				if !errors.Is(err, watch.ErrAlreadyRunning) {
					os.Exit(1)
				}
			}
		} else if raw || !isTTY() {
			header := lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA")).Bold(true).Render("👁 SUPACO WATCHER · Monitor de Atividades em Segundo Plano")
			fmt.Println(header)
			fmt.Println(mutedStyle.Render(fmt.Sprintf("  Intervalo: %s · IA: %s · Auto-resolve: %s",
				cfg.WatchInterval(), ui.ToolLabel(cfg.WatchTool()), boolStr(cfg.IsAutoResolve()))))
			fmt.Println()
			if err := watch.Run(func(msg string) { fmt.Println("  " + msg) }); err != nil {
				fmt.Println(errStyle.Render("✗ ") + err.Error())
			}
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

	// O registro criado por quem pediu a resolução já traz a atividade inteira;
	// sem ele, vale o que o monitor conhece.
	var task api.Task
	if rec := ai.GetAutoRecord(taskID); rec != nil {
		task = rec.Task()
	} else if it := watch.Load().Tasks[taskID]; it != nil {
		task = it.Task
	} else {
		return
	}

	preferredTool := ai.Tool(cfg.WatchTool())
	for i := 1; i < len(args); i++ {
		if args[i] == "--tool" && i+1 < len(args) {
			preferredTool = ai.Tool(args[i+1])
		}
	}
	if preferredTool == "" {
		preferredTool = ai.ToolClaude
	}

	_, _ = ai.ResolveInBackground(task, data.New(cfg).GoogleToken(), preferredTool, os.Getpid(), func(msg string) {
		fmt.Fprint(os.Stderr, "  "+msg+"\r\n")
	})
}

// pickPending acha uma atividade pendente pelo ID do Classroom ou pela posição na lista.
func pickPending(arg string) *watch.Item {
	st := watch.Load()
	if it := st.Tasks[arg]; it != nil {
		return it
	}
	pending := st.Pending()
	if n, err := strconv.Atoi(arg); err == nil && n >= 1 && n <= len(pending) {
		return pending[n-1]
	}
	return nil
}

func runVigiarAgora(cfg *config.Config, args []string) {
	target := ""
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			target = a
		}
	}

	if target == "" {
		fmt.Println(cmdStyle.Render("🔍 Verificando o Google Classroom..."))
		if err := watch.SyncNow(func(msg string) { fmt.Println("  " + msg) }); err != nil {
			fmt.Println(errStyle.Render("✗ ") + err.Error())
			return
		}
		pending := watch.Load().Pending()
		fmt.Println(okStyle.Render("✓ ") + fmt.Sprintf("%d atividade(s) por entregar.", len(pending)))
		for i, it := range pending {
			fmt.Printf("  %s %s %s\n", cmdStyle.Render(fmt.Sprintf("%2d", i+1)), it.Title,
				mutedStyle.Render("· "+it.Course+" · "+watch.DueText(it.Due)))
		}
		if len(pending) > 0 {
			fmt.Println(mutedStyle.Render("  Resolver uma em 2º plano: ") + cmdStyle.Render("supaco vigiar agora <número>"))
		}
		return
	}

	if len(watch.Load().Tasks) == 0 {
		_ = watch.SyncNow(nil)
	}
	it := pickPending(target)
	if it == nil {
		fmt.Println(errStyle.Render("✗ Atividade não encontrada."))
		os.Exit(1)
	}
	task := it.Task
	rec, err := ai.StartResolution(task, ai.Tool(cfg.WatchTool()))
	if err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		os.Exit(1)
	}

	fmt.Println()
	fmt.Println(lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA")).Bold(true).Render("🚀 RESOLUÇÃO EM SEGUNDO PLANO"))
	fmt.Printf("  %s\n", lipgloss.NewStyle().Bold(true).Render(task.Title))
	fmt.Printf("  %s\n", mutedStyle.Render(task.Course+" · "+task.Kind.Label()+" · "+watch.DueText(task.Due)))
	fmt.Printf("  %s  %s\n", cmdStyle.Render("IA:"), ui.ToolLabel(cfg.WatchTool())+" (fallback automático)")
	fmt.Println()
	fmt.Println(okStyle.Render("✓ ") + fmt.Sprintf("Worker iniciado (PID %d).", rec.PID))
	fmt.Println(mutedStyle.Render("  Acompanhe com: ") + cmdStyle.Render("supaco vigiar live "+task.ID))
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
			if r.Active() {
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

// runVigiarLive abre a sessão de uma resolução para acompanhar a IA trabalhando: neste terminal,
// se há um; numa janela nova, quando o pedido vem da ilha. Sem argumento, pega a que está rodando.
func runVigiarLive(cfg *config.Config, args []string) {
	var selected *ai.AutoTaskRecord
	if len(args) > 0 {
		selected = selectAutoRecordByArg(args)
	} else {
		records := ai.ListAutoRecords()
		for _, r := range records {
			if r.Active() {
				selected = r
				break
			}
		}
		if selected == nil && len(records) > 0 {
			selected = records[0]
		}
	}
	if selected == nil {
		fmt.Println(mutedStyle.Render("Nenhuma resolução para acompanhar."))
		fmt.Println(mutedStyle.Render("Dispare uma com: ") + cmdStyle.Render("supaco vigiar agora <número>"))
		os.Exit(1)
	}

	// resolvida numa sessão em segundo plano: abre a sessão de verdade do Claude
	if selected.BgID != "" {
		argv := ai.AttachArgs(selected)
		dir := selected.RepoDir
		if dir == "" {
			dir, _ = os.UserHomeDir()
		}
		if isTTY() {
			if bin, err := exec.LookPath(argv[0]); err == nil {
				_ = os.Chdir(dir)
				_ = syscall.Exec(bin, argv, os.Environ())
			}
		}
		if err := ai.OpenTerminalWith(dir, argv); err != nil {
			fmt.Println(errStyle.Render("✗ ") + err.Error())
			os.Exit(1)
		}
		return
	}

	if !isTTY() {
		exe, err := os.Executable()
		if err != nil {
			exe = "supaco"
		}
		home, _ := os.UserHomeDir()
		if err := ai.OpenTerminalWith(home, []string{exe, "vigiar", "live", selected.TaskID}); err != nil {
			fmt.Println(errStyle.Render("✗ ") + err.Error())
			os.Exit(1)
		}
		return
	}
	if err := ui.RunSessionView(selected); err != nil {
		fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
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
		return nil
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
		fmt.Println(errStyle.Render("✗ Uso: supaco vigiar stop <número|id>"))
		return
	}
	rec := selectAutoRecordByArg(args[1:])
	if rec == nil {
		fmt.Println(errStyle.Render("✗ Atividade não encontrada."))
		return
	}
	if err := ai.StopAutoTask(rec.TaskID); err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		return
	}
	fmt.Println(okStyle.Render("✓ ") + "Interrompida: " + rec.Title)
}

func runVigiarRetry(cfg *config.Config, args []string) {
	if len(args) < 2 {
		fmt.Println(errStyle.Render("✗ Uso: supaco vigiar retry <número|id>"))
		return
	}
	rec := selectAutoRecordByArg(args[1:])
	if rec == nil {
		fmt.Println(errStyle.Render("✗ Atividade não encontrada."))
		return
	}
	if err := ai.RetryAutoTask(rec.TaskID); err != nil {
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
	cfg.GoogleAccess, cfg.GoogleRefresh, cfg.GoogleExpiry, cfg.GoogleLinkedAt = tok.Access, tok.Refresh, tok.Expiry, time.Now()
	config.Update(func(c *config.Config) {
		c.GoogleAccess, c.GoogleRefresh, c.GoogleExpiry, c.GoogleLinkedAt = tok.Access, tok.Refresh, tok.Expiry, cfg.GoogleLinkedAt
	})
	cache.Update(cfg.Matricula, func(c *cache.Cache) { c.Tasks = nil })
	if !watch.Poke() {
		watch.Publish()
	}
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
	case "status", "estado":
		runGoogleStatus(cfg)
	default:
		fmt.Println("uso: supaco google [login|logout|config|status]")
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
		{"atividades", "Abre a janela das atividades (--texto: lista no terminal)"},
		{"resolver", "Resolve atividade do Classroom com IA (agy, claude, codex)"},
		{"vigiar", "Monitora Classroom e resolve atividades novas em 2º plano (Claude/Gemini)"},
		{"entregar", "Copia link GitHub da atividade e abre no Classroom"},
		{"vigiar revisar", "Um revisor sem contexto corrige a entrega como o professor"},
		{"vigiar decidir", "Reabre a conversa com as perguntas que ficaram para você"},
		{"janela", "Abre a janela com atividades, prévias, histórico, prompt e ajustes"},
		{"notificar", "Envia alertas de prazos e limites de faltas no desktop"},
		{"status", "Resumo geral"},
		{"perfil", "Perfil acadêmico e progresso do curso"},
		{"msgs", "Mensagens não lidas"},
		{"pessoal", "Painel pessoal no supaco-react: on | off | sync | status"},
		{"barra", "Resumo para waybar/tmux (--texto, --json); lê só o estado local"},
		{"google login", "Conecta o Google Classroom (também: status, logout, config)"},
		{"limpar-cache", "Apaga os dados salvos"},
		{"logout", "Remove sessão e cache"},
	}
	for _, r := range rows {
		fmt.Printf("  %s  %s\n", cmdStyle.Render(fmt.Sprintf("%-13s", r[0])), r[1])
	}
	fmt.Println(mutedStyle.Render("\n  Qualquer comando aceita -r para forçar a atualização. Dados em ~/.config/supaco"))
}

func graphicalSession() bool {
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != ""
}

func hasFlag(args []string, names ...string) bool {
	for _, a := range args {
		for _, n := range names {
			if a == n {
				return true
			}
		}
	}
	return false
}
