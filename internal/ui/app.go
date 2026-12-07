package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/cache"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

type screen int

const (
	screenLogin screen = iota
	screenSplash
	screenExpired
	screenMain
)

type tab int

const (
	tabHome tab = iota
	tabToday
	tabWeek
	tabAbsences
	tabGrades
	tabActivities
	tabProfile
	tabMessages
	tabSkip
	tabCount
)

var tabNames = [tabCount]string{"Início", "Hoje", "Semana", "Faltas", "Notas", "Atividades", "Perfil", "Msgs", "Faltar?"}

const maxContentWidth = 104

// ── Mensagens ─────────────────────────────────────────────────────────────────

type loginSuccessMsg struct{ access, refresh string }
type loginErrMsg struct{ err string }
type refreshMsg struct {
	snap *data.Snapshot
	err  error
}
type tickMsg time.Time

// ── Modelo ────────────────────────────────────────────────────────────────────

type App struct {
	screen        screen
	width, height int

	cfg *config.Config
	svc *data.Service

	snap       *data.Snapshot
	refreshing bool
	status     string // aviso curto no rodapé
	spinner    spinner.Model

	login           loginModel
	expiredRemember bool

	tab      tab
	roll     int // "outra frase" na aba Faltar?
	shiftSel int // troca de horário selecionada na aba Semana
	cursor   int // item selecionado em Atividades
	viewport viewport.Model
	ready    bool
}

func NewApp() *App {
	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = fg(cAccent)

	cfg, _ := config.Load()
	Zueira = !cfg.Serio
	a := &App{cfg: cfg, spinner: sp, login: newLoginModel()}
	a.svc = data.New(cfg)

	if cfg.AccessToken == "" && cfg.RefreshToken == "" && cfg.Senha == "" {
		a.screen = screenLogin
		return a
	}
	a.snap = a.svc.FromCache()
	if a.snap.Empty() {
		a.screen = screenSplash
	} else {
		a.screen = screenMain
	}
	a.refreshing = a.screen == screenSplash || a.svc.NeedsRefresh()
	return a
}

func (a *App) Init() tea.Cmd {
	cmds := []tea.Cmd{textinput.Blink, a.spinner.Tick, tick()}
	if a.refreshing {
		cmds = append(cmds, a.refreshCmd(false))
	}
	return tea.Batch(cmds...)
}

func tick() tea.Cmd {
	return tea.Tick(time.Minute, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (a *App) refreshCmd(force bool) tea.Cmd {
	svc := a.svc
	return func() tea.Msg {
		snap, err := svc.Refresh(force)
		return refreshMsg{snap, err}
	}
}

// ── Update ────────────────────────────────────────────────────────────────────

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		a.layout()
		return a, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		a.spinner, cmd = a.spinner.Update(msg)
		return a, cmd

	case tickMsg:
		// atualiza o "há X min" e renova sozinho o que venceu, sem incomodar
		cmds := []tea.Cmd{tick()}
		if a.screen == screenMain && !a.refreshing && a.svc.NeedsRefresh() {
			a.refreshing = true
			cmds = append(cmds, a.refreshCmd(false))
		}
		return a, tea.Batch(cmds...)

	case refreshMsg:
		return a.onRefresh(msg)

	case loginSuccessMsg:
		a.cfg.AccessToken, a.cfg.RefreshToken = msg.access, msg.refresh
		a.cfg.Matricula = a.login.Matricula()
		a.cfg.Senha = ""
		if a.login.LembrarSenha() {
			a.cfg.Senha = a.login.Password()
		}
		a.cfg.Save()
		a.svc = data.New(a.cfg)
		a.snap = a.svc.FromCache()
		a.screen = screenSplash
		a.refreshing = true
		return a, a.refreshCmd(false)

	case loginErrMsg:
		a.login.loading = false
		a.login.err = msg.err
		a.screen = screenLogin
		return a, nil

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return a, tea.Quit
		}
	}

	switch a.screen {
	case screenLogin:
		return a.updateLogin(msg)
	case screenExpired:
		return a.updateExpired(msg)
	case screenMain:
		return a.updateMain(msg)
	}
	if k, ok := msg.(tea.KeyMsg); ok && (k.String() == "q" || k.String() == "esc") && a.screen == screenSplash {
		return a, tea.Quit
	}
	return a, nil
}

func (a *App) onRefresh(msg refreshMsg) (tea.Model, tea.Cmd) {
	a.refreshing = false
	if msg.err != nil {
		if msg.err == api.ErrSessionExpired {
			if a.snap != nil && !a.snap.Empty() {
				a.expiredRemember = a.cfg.Senha != ""
				a.screen = screenExpired
				return a, nil
			}
			a.login = newLoginModel()
			a.login.err = "Sessão expirada. Faça login novamente."
			a.screen = screenLogin
			return a, nil
		}
		if msg.snap != nil && !msg.snap.Empty() {
			a.snap = msg.snap
		}
		if a.snap == nil || a.snap.Empty() {
			a.status = "Falha ao carregar: " + msg.err.Error() + " — r para tentar de novo"
			a.screen = screenMain
			a.snap = &data.Snapshot{Matricula: a.cfg.Matricula}
		} else {
			a.status = msg.err.Error()
		}
		a.layout()
		return a, nil
	}
	a.snap = msg.snap
	a.status = msg.snap.Warning
	if a.screen == screenSplash {
		a.screen = screenMain
	}
	a.layout()
	return a, nil
}

func (a *App) updateLogin(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok && k.String() == "enter" {
		switch a.login.focused {
		case 2:
			if !a.login.IsReady() {
				a.login.err = "Preencha matrícula e senha"
				a.login.focused = 0
				a.login.inputs[0].Focus()
				return a, textinput.Blink
			}
			a.login.loading = true
			a.screen = screenSplash
			a.refreshing = true
			return a, a.doLogin(a.login.Matricula(), a.login.Password())
		case 1:
			if !a.login.IsReady() {
				a.login.err = "Preencha matrícula e senha"
				return a, nil
			}
			a.login.focused = 2
			a.login.inputs[1].Blur()
			return a, nil
		}
		a.login.focused = 1
		a.login.inputs[0].Blur()
		a.login.inputs[1].Focus()
		return a, textinput.Blink
	}
	var cmd tea.Cmd
	a.login, cmd = a.login.Update(msg)
	return a, cmd
}

func (a *App) doLogin(matricula, senha string) tea.Cmd {
	client := a.svc.Client
	return func() tea.Msg {
		tokens, err := client.Login(matricula, senha)
		if err != nil {
			return loginErrMsg{err: err.Error()}
		}
		return loginSuccessMsg{access: tokens.Access, refresh: tokens.Refresh}
	}
}

func (a *App) updateExpired(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case " ", "s", "S":
			a.expiredRemember = !a.expiredRemember
		case "enter":
			a.login = newLoginModel()
			a.login.lembrarSenha = a.expiredRemember
			a.screen = screenLogin
		case "c", "esc":
			a.screen = screenMain
			a.status = "Sessão expirada — mostrando dados salvos"
			a.layout()
		case "q":
			return a, tea.Quit
		}
	}
	return a, nil
}

type agentFinishedMsg struct{ err error }

func (a *App) updateMain(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case agentFinishedMsg:
		if msg.err != nil {
			a.status = "Erro ao executar agente"
		} else {
			a.status = "Sessão com IA finalizada ✓"
		}
		a.render(false)
		return a, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "esc":
			return a, tea.Quit
		case "tab", "right", "l":
			return a.goTab((a.tab + 1) % tabCount), nil
		case "shift+tab", "left", "h":
			return a.goTab((a.tab + tabCount - 1) % tabCount), nil
		case "1", "2", "3", "4", "5", "6", "7", "8", "9":
			return a.goTab(tab(msg.String()[0] - '1')), nil
		case "r", "R":
			if a.refreshing {
				return a, nil
			}
			a.refreshing = true
			a.status = ""
			return a, a.refreshCmd(true)
		case "z":
			Zueira = !Zueira
			a.cfg.Serio = !Zueira
			a.cfg.Save()
			if Zueira {
				a.status = ""
			}
			a.render(false)
			return a, nil
		case "[", "]", "c", "x", "+", "=", "-", "_":
			if a.tab == tabWeek && len(a.snap.Adjustments) > 0 {
				return a.shiftKey(msg.String()), nil
			}
			if a.tab == tabActivities && (msg.String() == "c" || msg.String() == "x") {
				acts := activities(a.snap)
				if a.cursor < len(acts) && acts[a.cursor].task != nil {
					tool := ai.ToolClaude
					if msg.String() == "x" {
						tool = ai.ToolCodex
					}
					cmd, _, err := ai.BuildCmd(tool, *acts[a.cursor].task)
					if err == nil {
						cmd.Stdin = os.Stdin
						cmd.Stdout = os.Stdout
						cmd.Stderr = os.Stderr
						return a, tea.ExecProcess(cmd, func(err error) tea.Msg {
							return agentFinishedMsg{err}
						})
					}
				}
				return a, nil
			}
		case "m":
			if a.tab == tabSkip || a.tab == tabHome {
				RememberSeen(a.snap, a.roll)
				a.roll++
				a.render(false)
				return a, nil
			}
		case "g":
			a.viewport.GotoTop()
			return a, nil
		case "G":
			a.viewport.GotoBottom()
			return a, nil
		case "up", "k":
			if a.tab == tabActivities && a.moveCursor(-1) {
				return a, nil
			}
		case "down", "j":
			if a.tab == tabActivities && a.moveCursor(1) {
				return a, nil
			}
		case "d":
			if a.tab == tabActivities {
				ActivitiesByCourse = !ActivitiesByCourse
				a.cursor = 0
				a.render(true)
				return a, nil
			}
		case "A":
			if a.tab == tabActivities {
				ShowArchived = !ShowArchived
				if n := len(activities(a.snap)); a.cursor >= n {
					a.cursor = max(0, n-1)
				}
				a.render(false)
				return a, nil
			}
		case "i":
			if a.tab == tabActivities {
				acts := activities(a.snap)
				if a.cursor < len(acts) && acts[a.cursor].task != nil {
					t := acts[a.cursor].task
					if acts[a.cursor].group == groupArchived {
						// arquivada: "i" aqui é o contrário, mantém na lista principal
						if watch.SetIgnored(t.ID, false) {
							a.status = "De volta à lista: " + truncate(t.Title, 40)
						}
					} else if watch.SetIgnored(t.ID, true) {
						a.status = "Ignorada: " + truncate(t.Title, 40) + " (supaco vigiar restaurar " + t.ID + ")"
					} else {
						a.status = "O monitor ainda não conhece esta atividade: rode supaco vigiar sync"
					}
					a.render(false)
				}
				return a, nil
			}
		case "o":
			if a.tab == tabActivities {
				acts := activities(a.snap)
				if a.cursor < len(acts) && acts[a.cursor].link != "" {
					_ = ai.OpenClassroom(a.cfg, acts[a.cursor].link)
					a.status = "Abrindo no navegador…"
				}
				return a, nil
			}
		case "v":
			if a.tab == tabActivities {
				acts := activities(a.snap)
				if a.cursor < len(acts) && acts[a.cursor].task != nil {
					task := acts[a.cursor].task
					execPath, err := os.Executable()
					if err != nil {
						execPath = "supaco"
					}
					cmd := exec.Command(execPath, "vigiar", "worker", task.ID)
					cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
					if err := cmd.Start(); err != nil {
						a.status = "Erro ao iniciar worker: " + err.Error()
					} else {
						toolName := ToolLabel(a.cfg.WatchTool())
						a.status = fmt.Sprintf("Auto-resolução iniciada em 2º plano (%s) para '%s'!", toolName, truncate(task.Title, 25))
					}
					a.render(false)
					return a, nil
				}
			}
		case "V":
			if a.tab == tabActivities {
				execPath, err := os.Executable()
				if err != nil {
					execPath = "supaco"
				}
				cmd := exec.Command(execPath, "vigiar")
				cmd.Stdin = os.Stdin
				cmd.Stdout = os.Stdout
				cmd.Stderr = os.Stderr
				return a, tea.ExecProcess(cmd, func(err error) tea.Msg {
					a.render(false)
					return nil
				})
			}
		case "enter", "a":
			if a.tab == tabActivities {
				acts := activities(a.snap)
				if a.cursor < len(acts) && acts[a.cursor].task != nil {
					// a resolução entra no histórico com a sessão do Claude, para poder ser retomada
					cmd, done, err := ai.InteractiveCmd(ai.Tool(a.cfg.DefaultTool()), *acts[a.cursor].task)
					if err == nil {
						cmd.Stdin = os.Stdin
						cmd.Stdout = os.Stdout
						cmd.Stderr = os.Stderr
						return a, tea.ExecProcess(cmd, func(err error) tea.Msg {
							done(err)
							return agentFinishedMsg{err}
						})
					}
				}
				return a, nil
			}
		}
	}
	var cmd tea.Cmd
	a.viewport, cmd = a.viewport.Update(msg)
	return a, cmd
}

// shiftKey trata as teclas da aba Semana sobre as trocas de horário.
func (a *App) shiftKey(k string) *App {
	n := len(a.snap.Adjustments)
	switch k {
	case "[":
		a.shiftSel = (a.shiftSel + n - 1) % n
	case "]":
		a.shiftSel = (a.shiftSel + 1) % n
	default:
		ap := a.snap.Adjustments[a.shiftSel]
		var dec *api.ShiftDecision
		switch k {
		case "c":
			dec = &api.ShiftDecision{Status: "confirmed", Start: ap.EffStart}
		case "x":
			if ap.Status != "ignored" {
				dec = &api.ShiftDecision{Status: "ignored"}
			} // desfeito + x = aplicar de novo (decisão removida)
		case "+", "=", "-", "_":
			if ap.Status == "ignored" {
				return a
			}
			d := 5
			if k == "-" || k == "_" {
				d = -5
			}
			dec = &api.ShiftDecision{Status: "confirmed", Start: api.AddMinutes(ap.EffStart, d)}
		}
		if err := a.svc.DecideShift(ap.Key(), dec); err != nil {
			a.status = "Não foi possível salvar: " + err.Error()
		} else {
			warn, updated := a.snap.Warning, a.snap.TasksErr
			a.snap = a.svc.FromCache()
			a.snap.Warning, a.snap.TasksErr = warn, updated
		}
	}
	a.render(false)
	return a
}

func (a *App) goTab(t tab) *App {
	a.tab = t
	a.status = ""
	a.render(true)
	return a
}

func (a *App) moveCursor(d int) bool {
	n := len(activities(a.snap))
	if n == 0 {
		return false
	}
	a.cursor = (a.cursor + d + n) % n
	a.render(false)
	return true
}

// ── Layout e conteúdo ─────────────────────────────────────────────────────────

func (a *App) contentWidth() int {
	w := a.width - 4
	if w > maxContentWidth {
		w = maxContentWidth
	}
	if w < 40 {
		w = 40
	}
	return w
}

func (a *App) bodyHeight() int {
	h := a.height - 4 // cabeçalho (2) + rodapé (2)
	if h < 3 {
		h = 3
	}
	return h
}

func (a *App) layout() {
	if a.width == 0 {
		return
	}
	if !a.ready {
		a.viewport = viewport.New(a.width, a.bodyHeight())
		a.ready = true
	}
	a.viewport.Width = a.width
	a.viewport.Height = a.bodyHeight()
	a.render(false)
}

// render monta o conteúdo da aba atual dentro do viewport.
func (a *App) render(toTop bool) {
	if !a.ready || a.snap == nil {
		return
	}
	w := a.contentWidth()
	var body string
	cursorLine := -1
	switch a.tab {
	case tabHome:
		body = ViewHome(a.snap, w)
	case tabToday:
		body = ViewToday(a.snap, w)
	case tabWeek:
		body = ViewWeek(a.snap, w)
	case tabAbsences:
		body = ViewAbsences(a.snap, w)
	case tabGrades:
		body = ViewGrades(a.snap, w)
	case tabActivities:
		n := len(activities(a.snap))
		if a.cursor >= n {
			a.cursor = 0
		}
		body, cursorLine = ViewActivities(a.snap, w, a.cursor)
	case tabProfile:
		body = ViewProfile(a.snap, w)
	case tabMessages:
		body = ViewMessages(a.snap, w)
	case tabSkip:
		body = ViewCanSkip(a.snap, w, a.roll)
	}
	if a.tab == tabWeek {
		if a.shiftSel >= len(a.snap.Adjustments) {
			a.shiftSel = 0
		}
		sel := -1
		if len(a.snap.Adjustments) > 0 {
			sel = a.shiftSel
		}
		body = ViewWeekSel(a.snap, w, sel, false)
	}
	margin := (a.width - w) / 2
	if margin < 0 {
		margin = 0
	}
	off := a.viewport.YOffset
	a.viewport.SetContent(lipgloss.NewStyle().MarginLeft(margin).MarginTop(1).Render(clamp(body, w)))
	if toTop {
		a.viewport.GotoTop()
	} else {
		a.viewport.SetYOffset(off)
	}
	if cursorLine >= 0 {
		line := cursorLine + 1 // margem superior
		if line < a.viewport.YOffset+1 {
			a.viewport.SetYOffset(max(0, line-2))
		} else if line >= a.viewport.YOffset+a.viewport.Height-3 {
			a.viewport.SetYOffset(line - a.viewport.Height + 4)
		}
	}
}

// ── View ──────────────────────────────────────────────────────────────────────

func (a *App) View() string {
	if a.width == 0 {
		return ""
	}
	switch a.screen {
	case screenLogin:
		return a.login.View(a.width, a.height)
	case screenSplash:
		return a.viewSplash()
	case screenExpired:
		return a.viewExpired()
	}
	return a.viewMain()
}

func (a *App) viewSplash() string {
	msg := "Carregando seus dados…"
	if a.login.loading {
		msg = "Autenticando…"
	}
	content := lipgloss.JoinVertical(lipgloss.Center, logo(), sDim.Render("CLI do SUAP · IFRN"), "", "", a.spinner.View()+" "+sDim.Render(msg))
	return lipgloss.Place(a.width, a.height, lipgloss.Center, lipgloss.Center, content)
}

func (a *App) viewExpired() string {
	check := "[ ]"
	if a.expiredRemember {
		check = "[x]"
	}
	inner := lipgloss.JoinVertical(lipgloss.Left,
		sWarn.Render("Sessão expirada"),
		"",
		sDim.Render("Entre de novo para sincronizar. Você ainda pode"),
		sDim.Render("ver os dados salvos neste computador."),
		"",
		sDim.Render("Lembrar senha ")+sCyan.Bold(true).Render(check)+sFaint.Render("  espaço alterna"),
		"",
		pill("enter  Entrar com SUAP", ToneInfo),
		"",
		sDim.Render("c  continuar com dados salvos  ·  q sair"),
	)
	box := card(inner, 54, ToneWarn)
	return lipgloss.Place(a.width, a.height, lipgloss.Center, lipgloss.Center, lipgloss.JoinVertical(lipgloss.Center, logo(), "", box))
}

func (a *App) header() string {
	brand := lipgloss.NewStyle().Foreground(cText).Background(cBrand).Bold(true).Padding(0, 1).Render("SUPACO")
	badges := map[tab]string{}
	if a.snap != nil {
		if b, w := riskCounts(a.snap.Diaries); b+w > 0 {
			badges[tabAbsences] = fmt.Sprint(b + w)
		}
		if a.snap.Messages != nil && a.snap.Messages.Count > 0 {
			badges[tabMessages] = fmt.Sprint(a.snap.Messages.Count)
		}
		if n := urgentActivities(a.snap); n > 0 {
			badges[tabActivities] = fmt.Sprint(n)
		}
	}
	// versão completa; se não couber, só a aba ativa fica com nome
	build := func(compact bool) string {
		var parts []string
		for i := tab(0); i < tabCount; i++ {
			label := tabNames[i]
			if compact && i != a.tab {
				label = fmt.Sprint(int(i) + 1)
			} else if !compact {
				label = fmt.Sprintf("%d %s", int(i)+1, label)
			}
			if b := badges[i]; b != "" {
				label += " " + fg(cWarn).Bold(true).Render(b)
			}
			if i == a.tab {
				parts = append(parts, lipgloss.NewStyle().Foreground(cText).Bold(true).Underline(true).Render(label))
			} else {
				parts = append(parts, sDim.Render(label))
			}
		}
		return strings.Join(parts, "   ")
	}
	tabs := build(false)
	if lipgloss.Width(brand)+2+lipgloss.Width(tabs) > a.width {
		tabs = build(true)
	}
	line := brand + "  " + tabs
	rule := fg(cLine).Render(strings.Repeat("─", a.width))
	return line + "\n" + rule
}

// urgentActivities conta o que vence em até 2 dias (ou já atrasou).
func urgentActivities(s *data.Snapshot) int {
	n := 0
	limit := time.Now().Add(48 * time.Hour)
	for _, ac := range activities(s) {
		if ac.kind == kindTask && ac.group != groupArchived && !ac.due.IsZero() && ac.due.Before(limit) {
			n++
		}
	}
	return n
}

func (a *App) footer() string {
	hints := "←→ abas · ↑↓ rolar · r atualizar · z zueira · q sair"
	switch a.tab {
	case tabActivities:
		hints = "←→ abas · ↑↓ sel · enter resolver · v 2º plano · V vigiar · o Classroom · d estado/disciplina · i ignorar · A arquivadas · q sair"
	case tabWeek:
		if a.snap != nil && len(a.snap.Adjustments) > 0 {
			hints = "←→ abas · [ ] escolher ajuste · c está certo · +/− hora · x desfazer · q sair"
		}
	case tabSkip:
		hints = "←→ abas · ↑↓ rolar · m outra frase · z zueira on/off · r atualizar · q sair"
	}
	left := sFaint.Render(truncate(hints, max(10, a.width-3)))

	var right string
	switch {
	case a.refreshing:
		right = a.spinner.View() + " " + sDim.Render("atualizando…")
	case a.status != "":
		right = sWarn.Render("⚠ " + truncate(a.status, a.width/2))
	case a.snap != nil && !a.snap.UpdatedAt.IsZero():
		right = sFaint.Render("● " + "atualizado " + ago(a.snap.UpdatedAt))
	}
	gap := a.width - lipgloss.Width(left) - lipgloss.Width(right) - 2
	if gap < 1 {
		right, gap = "", 1
	}
	rule := fg(cLine).Render(strings.Repeat("─", a.width))
	return rule + "\n " + left + strings.Repeat(" ", gap) + right
}

func (a *App) viewMain() string {
	return lipgloss.JoinVertical(lipgloss.Left, a.header(), a.viewport.View(), a.footer())
}

var _ = cache.Invalidate
