package ui

import (
	"fmt"
	"strings"
	"sync"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/cache"
	"github.com/kellyson71/supaco-cli/internal/config"
)

// ── Screens ───────────────────────────────────────────────────────────────────

type screen int

const (
	screenLogin screen = iota
	screenLoading
	screenSessionExpired
	screenMenu
	screenToday
	screenWeek
	screenAbsences
	screenGrades
	screenProfile
	screenNotifications
)

// ── Messages ──────────────────────────────────────────────────────────────────

type loginSuccessMsg struct{ access, refresh string }
type loginErrMsg struct{ err string }

type dataLoadedMsg struct {
	academic   *api.AcademicData
	diaries    []api.Diary
	completion *api.CompletionReqs
	messages   *api.MessagesResponse
	semestre   string
}

type dataErrMsg struct {
	err            string
	sessionExpired bool
}

type reloginSuccessMsg struct{}

// ── Menu Items ────────────────────────────────────────────────────────────────

type menuItem struct {
	icon   string
	label  string
	target screen
	badge  string
}

// ── App Model ─────────────────────────────────────────────────────────────────

type App struct {
	screen screen
	width  int
	height int

	// Login
	login loginModel

	// Session expired screen
	sessionExpiredLembrar bool

	// Loading
	spinner  spinner.Model
	loadMsg  string

	// Data
	client     *api.Client
	cfg        *config.Config
	academic   *api.AcademicData
	diaries    []api.Diary
	completion *api.CompletionReqs
	messages   *api.MessagesResponse
	semestre   string
	errMsg     string

	// Menu
	menuItems  []menuItem
	menuCursor int

	// Content viewport
	viewport  viewport.Model
	viewReady bool
}

func NewApp() *App {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(purple)

	app := &App{spinner: s}

	cfg, _ := config.Load()
	app.cfg = cfg
	app.login = newLoginModel()

	app.client = api.NewClient()
	app.client.OnRefresh = func(access, refresh string) {
		app.cfg.AccessToken = access
		app.cfg.RefreshToken = refresh
		app.cfg.Save()
	}

	if cfg.AccessToken != "" && cfg.RefreshToken != "" {
		app.client.AccessToken = cfg.AccessToken
		app.client.RefreshToken = cfg.RefreshToken
		app.screen = screenLoading
		app.loadMsg = "Carregando seus dados..."
	} else {
		app.screen = screenLogin
	}

	return app
}

func (a *App) Init() tea.Cmd {
	cmds := []tea.Cmd{textinput.Blink, a.spinner.Tick}
	if a.screen == screenLoading {
		cmds = append(cmds, a.loadData(false))
	}
	return tea.Batch(cmds...)
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		if a.viewReady {
			a.viewport.Width = a.width - 4
			a.viewport.Height = a.height - 5
		}
		a.refreshViewport()

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return a, tea.Quit
		case "q":
			switch a.screen {
			case screenMenu:
				return a, tea.Quit
			case screenLogin, screenLoading:
				// do nothing
			default:
				a.screen = screenMenu
				a.refreshViewport()
				return a, nil
			}
		case "esc":
			switch a.screen {
			case screenLogin, screenLoading:
				// do nothing
			default:
				a.screen = screenMenu
				a.refreshViewport()
				return a, nil
			}
		}

	case spinner.TickMsg:
		var cmd tea.Cmd
		a.spinner, cmd = a.spinner.Update(msg)
		return a, cmd

	case loginSuccessMsg:
		a.cfg.AccessToken = msg.access
		a.cfg.RefreshToken = msg.refresh
		if a.login.LembrarSenha() {
			a.cfg.Senha = a.login.Password()
		} else {
			a.cfg.Senha = ""
		}
		a.cfg.Matricula = a.login.Matricula()
		a.cfg.Save()
		a.client.AccessToken = msg.access
		a.client.RefreshToken = msg.refresh
		a.screen = screenLoading
		a.loadMsg = "Buscando seus dados no SUAP..."
		cache.Invalidate()
		return a, a.loadData(false)

	case loginErrMsg:
		a.login.loading = false
		a.login.err = msg.err
		a.screen = screenLogin
		return a, nil

	case dataLoadedMsg:
		a.academic = msg.academic
		a.diaries = msg.diaries
		a.completion = msg.completion
		a.messages = msg.messages
		a.semestre = msg.semestre
		a.buildMenu()
		a.screen = screenMenu
		return a, nil

	case reloginSuccessMsg:
		a.loadMsg = "Carregando seus dados..."
		return a, a.loadData(false)

	case dataErrMsg:
		if msg.sessionExpired {
			// Auto-relogin silencioso se senha estiver salva
			if a.cfg.Senha != "" && a.cfg.Matricula != "" {
				a.loadMsg = "Renovando sessao..."
				return a, a.doSilentRelogin()
			}
			a.cfg.AccessToken = ""
			a.cfg.RefreshToken = ""
			a.cfg.Save()
			// Se há cache, mostra tela intermediária; caso contrário vai direto ao login
			if _, hasCache := cache.Load(); hasCache {
				a.sessionExpiredLembrar = true
				a.screen = screenSessionExpired
			} else {
				a.login = newLoginModel()
				a.login.err = "Sessao expirada. Faca login novamente."
				a.screen = screenLogin
			}
		} else {
			a.buildMenu()
			a.errMsg = msg.err
			a.screen = screenMenu
		}
		return a, nil
	}

	switch a.screen {
	case screenLogin:
		return a.updateLogin(msg)
	case screenSessionExpired:
		return a.updateSessionExpired(msg)
	case screenMenu:
		return a.updateMenu(msg)
	case screenToday, screenWeek, screenAbsences, screenGrades, screenProfile, screenNotifications:
		return a.updateContent(msg)
	}

	return a, nil
}

// ── Login Update ──────────────────────────────────────────────────────────────

func (a *App) updateLogin(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "enter":
			if a.login.focused == 2 {
				if !a.login.IsReady() {
					a.login.err = "Preencha matricula e senha"
					a.login.focused = 0
					a.login.inputs[0].Focus()
					return a, textinput.Blink
				}
				a.login.loading = true
				a.screen = screenLoading
				a.loadMsg = "Autenticando..."
				return a, a.doLogin(a.login.Matricula(), a.login.Password())
			}
			if a.login.focused == 1 {
				if !a.login.IsReady() {
					a.login.err = "Preencha matricula e senha"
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
	}

	a.login, cmd = a.login.Update(msg)
	return a, cmd
}

// ── Menu Update ───────────────────────────────────────────────────────────────

func (a *App) updateMenu(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "k":
			if a.menuCursor > 0 {
				a.menuCursor--
			}
		case "down", "j":
			if a.menuCursor < len(a.menuItems)-1 {
				a.menuCursor++
			}
		case "f":
			a.screen = screenAbsences
			a.refreshViewport()
			return a, nil
		case "n":
			a.screen = screenNotifications
			a.refreshViewport()
			return a, nil
		case "enter", " ":
			if len(a.menuItems) == 0 {
				return a, nil
			}
			item := a.menuItems[a.menuCursor]
			switch item.label {
			case "Sair":
				return a, tea.Quit
			case "Atualizar dados":
				a.screen = screenLoading
				a.loadMsg = "Atualizando dados..."
				cache.Invalidate()
				return a, a.loadData(false)
			default:
				a.screen = item.target
				a.refreshViewport()
			}
		case "r":
			a.screen = screenLoading
			a.loadMsg = "Atualizando dados..."
			cache.Invalidate()
			return a, a.loadData(false)
		}
	}
	return a, nil
}

// ── Content Update ────────────────────────────────────────────────────────────

func (a *App) updateContent(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	a.viewport, cmd = a.viewport.Update(msg)
	return a, cmd
}

// ── View ──────────────────────────────────────────────────────────────────────

func (a *App) View() string {
	if a.width == 0 {
		return ""
	}
	switch a.screen {
	case screenLogin:
		return a.login.View(a.width, a.height)
	case screenLoading:
		return a.viewLoading()
	case screenSessionExpired:
		return a.viewSessionExpired()
	case screenMenu:
		return a.viewMenu()
	default:
		return a.viewContent()
	}
}

// ── Session Expired ───────────────────────────────────────────────────────────

func (a *App) updateSessionExpired(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case " ", "s", "S":
			a.sessionExpiredLembrar = !a.sessionExpiredLembrar
		case "enter":
			// Vai para tela de login carregando o toggle salvo
			login := newLoginModel()
			login.lembrarSenha = a.sessionExpiredLembrar
			a.login = login
			a.screen = screenLogin
		case "c", "esc":
			// Continua com dados do cache — tenta carregar do cache
			if c, ok := cache.Load(); ok {
				a.academic = c.Academic
				a.diaries = c.Diaries
				a.completion = c.Completion
				a.messages = c.Messages
				a.semestre = c.Semestre
				a.buildMenu()
				a.screen = screenMenu
			} else {
				a.login = newLoginModel()
				a.screen = screenLogin
			}
		}
	}
	return a, nil
}

func (a *App) viewSessionExpired() string {
	logo := lipgloss.NewStyle().Foreground(purple).Bold(true).Render(
		"  ____  _   _ ____   _    ____ ___\n" +
			" / ___|| | | |  _ \\ / \\  / ___/ _ \\\n" +
			" \\___ \\| | | | |_) / _ \\| |  | | | |\n" +
			"  ___) | |_| |  __/ ___ \\ |__| |_| |\n" +
			" |____/ \\___/|_| /_/   \\_\\____\\___/",
	)

	title := lipgloss.NewStyle().Foreground(yellow).Bold(true).Render("  Sessao Expirada")
	msg := MutedStyle.Render("  Para sincronizar novos dados, faca login novamente.\n  Voce pode continuar visualizando os dados em cache.")

	// Toggle lembrar de mim
	check := "[ ]"
	if a.sessionExpiredLembrar {
		check = "[x]"
	}
	toggleLine := MutedStyle.Render("  Lembrar senha? ") +
		lipgloss.NewStyle().Foreground(cyan).Bold(true).Render(check) +
		MutedStyle.Render("  espaco para alternar")

	// Botão principal
	btnLogin := lipgloss.NewStyle().
		Foreground(white).
		Background(purple).
		Bold(true).
		Padding(0, 3).
		Render("  Entrar com SUAP  →")

	// Opção de continuar com cache
	btnCache := MutedStyle.Render("  c  Continuar com dados em cache")

	help := MutedStyle.Render("  enter login  ·  c continuar com cache  ·  ctrl+c sair")

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(yellow).
		Padding(1, 2).
		Width(50).
		Render(lipgloss.JoinVertical(lipgloss.Left,
			title,
			"",
			msg,
			"",
			toggleLine,
			"",
			"  "+btnLogin,
			"",
			btnCache,
			"",
			help,
		))

	content := lipgloss.JoinVertical(lipgloss.Center, logo, "", box)
	return lipgloss.Place(a.width, a.height, lipgloss.Center, lipgloss.Center, content)
}

// ── Loading ───────────────────────────────────────────────────────────────────

func (a *App) viewLoading() string {
	logo := lipgloss.NewStyle().Foreground(purple).Bold(true).Render(
		"  ____  _   _ ____   _    ____ ___\n" +
			" / ___|| | | |  _ \\ / \\  / ___/ _ \\\n" +
			" \\___ \\| | | | |_) / _ \\| |  | | | |\n" +
			"  ___) | |_| |  __/ ___ \\ |__| |_| |\n" +
			" |____/ \\___/|_| /_/   \\_\\____\\___/",
	)
	sub := lipgloss.NewStyle().Foreground(violet).Render("         CLI do SUAP · IFRN")
	loading := a.spinner.View() + "  " + lipgloss.NewStyle().Foreground(muted).Render(a.loadMsg)

	content := lipgloss.JoinVertical(lipgloss.Center, logo, sub, "", "", loading)
	return lipgloss.Place(a.width, a.height, lipgloss.Center, lipgloss.Center, content)
}

// ── Menu ──────────────────────────────────────────────────────────────────────

func (a *App) viewMenu() string {
	// ── Header bar ──
	semStr := ""
	if a.semestre != "" {
		semStr = " · " + a.semestre
	}

	courseStr := ""
	if a.academic != nil {
		short := a.academic.CursoNome()
		if len(short) > 30 {
			short = short[:28] + "…"
		}
		courseStr = short
	}

	matStr := a.cfg.Matricula

	headerLeft := lipgloss.NewStyle().
		Foreground(white).Background(purple).Bold(true).
		Padding(0, 1).
		Render("SUPACO" + semStr)

	headerRight := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#DDD6FE")).Background(purple).
		Padding(0, 1).
		Render(matStr)

	headerMid := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#C4B5FD")).Background(purple).
		Render(courseStr)

	lw := lipgloss.Width(headerLeft)
	rw := lipgloss.Width(headerRight)
	mw := lipgloss.Width(headerMid)
	gap := a.width - lw - rw - mw - 2
	if gap < 1 {
		gap = 1
	}

	header := lipgloss.NewStyle().Background(purple).Width(a.width).Render(
		headerLeft + strings.Repeat(" ", gap/2) + headerMid + strings.Repeat(" ", gap-gap/2) + headerRight,
	)

	// ── Sidebar ──
	sideW := 32

	sideTitle := lipgloss.NewStyle().
		Foreground(white).Bold(true).
		Render(" SUPACO")
	sideSub := MutedStyle.Render(" CLI do SUAP · IFRN")
	sideSep := SepStyle.Render(" " + strings.Repeat("─", sideW-2))

	var menuLines []string
	for i, item := range a.menuItems {
		icon := "○ "
		label := item.label
		badge := ""
		if item.badge != "" {
			badge = " " + BadgeYellowStyle.Render(" "+item.badge+" ")
		}
		// Cor do badge de frequência
		if item.target == screenAbsences && item.badge != "" {
			critical, _ := countAbsenceAlerts(a.diaries)
			if critical > 0 {
				badge = " " + BadgeRedStyle.Render(" "+item.badge+" ")
			}
		}
		if i == a.menuCursor {
			line := MenuItemSelectedStyle.Width(sideW).Render("● " + label + badge)
			menuLines = append(menuLines, line)
		} else {
			line := MenuItemStyle.Width(sideW).Render(icon+label+badge)
			menuLines = append(menuLines, line)
		}
	}

	sideHelp := "\n" + lipgloss.NewStyle().Foreground(gray).Padding(0, 1).Render(
		"↑↓ navegar  enter selecionar\n f faltas  n msgs  r atualizar\n q sair",
	)

	sidebar := lipgloss.NewStyle().Width(sideW).Render(
		lipgloss.JoinVertical(lipgloss.Left,
			"",
			sideTitle,
			sideSub,
			"",
			sideSep,
			"",
			lipgloss.JoinVertical(lipgloss.Left, menuLines...),
			sideHelp,
		),
	)

	// ── Status panel ──
	mainW := a.width - sideW - 3
	statusPanel := lipgloss.NewStyle().Width(mainW).Padding(0, 2).Render(
		lipgloss.JoinVertical(lipgloss.Left, a.buildStatusPanel(mainW)...),
	)

	body := lipgloss.JoinHorizontal(lipgloss.Top,
		sidebar,
		SepStyle.Render(" │"),
		statusPanel,
	)

	return lipgloss.JoinVertical(lipgloss.Left, header, body)
}

func countAbsenceAlerts(diaries []api.Diary) (critical, atRisk int) {
	for _, d := range diaries {
		maxF := d.MaxFaltas()
		restante := d.PodeEFaltar()
		switch {
		case maxF == 0:
			// semestre iniciando, ignora
		case restante <= 0:
			critical++
		case restante <= int(float64(maxF)*0.3):
			atRisk++
		}
	}
	return
}

func (a *App) buildStatusPanel(w int) []string {
	var lines []string

	// ── Alertas de frequência (topo, só se houver) ──
	critical, atRisk := countAbsenceAlerts(a.diaries)
	if critical > 0 || atRisk > 0 {
		lines = append(lines, "")
		lines = append(lines, SubtitleStyle.Render("Alertas de Frequencia"))
		for _, d := range a.diaries {
			maxF := d.MaxFaltas()
			restante := d.PodeEFaltar()
			nome := d.Nome()
			if len(nome) > 30 {
				nome = nome[:28] + "…"
			}
			switch {
			case maxF == 0:
				// ignora
			case restante <= 0:
				lines = append(lines, "  "+BadgeRedStyle.Render(" REPROVADO ")+"  "+DangerStyle.Render(nome))
			case restante <= int(float64(maxF)*0.3):
				lines = append(lines, "  "+BadgeYellowStyle.Render(fmt.Sprintf(" %dx rest. ", restante))+"  "+WarningStyle.Render(nome))
			}
		}
		lines = append(lines, "")
		lines = append(lines, SepStyle.Render(strings.Repeat("─", w-6)))
	}

	// ── Hoje ──
	lines = append(lines, "")
	lines = append(lines, SubtitleStyle.Render("Hoje")+"  "+MutedStyle.Render(todayStr()))

	todayIdx := todayWeekdayIdx()
	type classEntry struct {
		start string
		end   string
		nome  string
	}
	var todayClasses []classEntry
	for _, d := range a.diaries {
		for dia, b := range d.DayBlocks() {
			if ptWeekdays[dia] == todayIdx {
				todayClasses = append(todayClasses, classEntry{b.Start, b.End, d.Nome()})
			}
		}
	}
	// ordenar por horário
	for i := 1; i < len(todayClasses); i++ {
		for j := i; j > 0 && todayClasses[j].start < todayClasses[j-1].start; j-- {
			todayClasses[j], todayClasses[j-1] = todayClasses[j-1], todayClasses[j]
		}
	}

	if len(todayClasses) == 0 {
		lines = append(lines, "  "+SuccessStyle.Render("Sem aulas hoje!"))
	} else {
		for _, c := range todayClasses {
			timeStr := lipgloss.NewStyle().Foreground(cyan).Bold(true).Width(14).Render(c.start + "–" + c.end)
			nome := c.nome
			if len(nome) > w-20 {
				nome = nome[:w-22] + "…"
			}
			lines = append(lines, "  "+timeStr+"  "+BoldStyle.Render(nome))
		}
	}

	// ── Frequência (separador) ──
	if critical == 0 && atRisk == 0 && len(a.diaries) > 0 {
		lines = append(lines, "")
		lines = append(lines, "  "+BadgeGreenStyle.Render(" Frequencia ok em tudo! "))
	}

	// ── IRA + dados do aluno ──
	if a.academic != nil {
		lines = append(lines, "")
		lines = append(lines, SepStyle.Render(strings.Repeat("─", w-6)))
		lines = append(lines, "")
		ira := a.academic.IRAFloat()
		iraColor := green
		if ira < 6 {
			iraColor = red
		} else if ira < 8 {
			iraColor = yellow
		}
		iraStr := lipgloss.NewStyle().Foreground(iraColor).Bold(true).Render(fmt.Sprintf("IRA %.2f", ira))
		situStr := MutedStyle.Render("  ·  " + a.academic.Situacao + "  ·  " + a.academic.Ingresso)
		lines = append(lines, "  "+iraStr+situStr)
	}

	// ── Mensagens ──
	if a.messages != nil && a.messages.Count > 0 {
		lines = append(lines, "  "+BadgeYellowStyle.Render(fmt.Sprintf(" %d mensagem(ns) nao lida(s) ", a.messages.Count)))
	}

	// ── Erro ──
	if a.errMsg != "" {
		lines = append(lines, "")
		lines = append(lines, DangerStyle.Render("  Aviso: "+a.errMsg))
	}

	return lines
}

// ── Content view ──────────────────────────────────────────────────────────────

func (a *App) viewContent() string {
	if !a.viewReady {
		a.viewport = viewport.New(a.width-4, a.height-5)
		a.viewport.Style = lipgloss.NewStyle().Padding(0, 1)
		a.viewReady = true
		a.refreshViewport()
	}

	header := a.buildContentHeader()
	help := HelpStyle.Render(" ↑↓ rolar  ·  esc/q voltar  ·  ctrl+c sair")

	return lipgloss.JoinVertical(lipgloss.Left, header, a.viewport.View(), help)
}

func (a *App) buildContentHeader() string {
	names := map[screen]string{
		screenToday:         " Aulas de Hoje",
		screenWeek:          " Grade da Semana",
		screenAbsences:      " Frequencia e Faltas",
		screenGrades:        " Notas",
		screenProfile:       " Meu Perfil",
		screenNotifications: " Notificacoes",
	}
	screenName := names[a.screen]
	title := lipgloss.NewStyle().Foreground(white).Bold(true).Background(purple).Padding(0, 2).Render("SUPACO" + screenName)
	back := lipgloss.NewStyle().Foreground(lipgloss.Color("#DDD6FE")).Background(purple).Render("esc voltar ")

	gap := a.width - lipgloss.Width(title) - lipgloss.Width(back)
	if gap < 0 {
		gap = 0
	}
	return lipgloss.NewStyle().Background(purple).Width(a.width).Render(
		title + strings.Repeat(" ", gap) + back,
	)
}

func (a *App) refreshViewport() {
	if !a.viewReady {
		return
	}
	a.viewport.Width = a.width - 4
	a.viewport.Height = a.height - 5

	var content string
	switch a.screen {
	case screenToday:
		content = RenderToday(a.diaries, a.width)
	case screenWeek:
		content = RenderWeek(a.diaries, a.width)
	case screenAbsences:
		content = RenderAbsences(a.diaries, a.width)
	case screenGrades:
		content = RenderGrades(a.diaries, a.academic, a.width)
	case screenProfile:
		content = RenderProfile(a.academic, a.completion, a.cfg.Matricula, a.width)
	case screenNotifications:
		content = RenderNotifications(a.messages, a.width)
	}

	a.viewport.SetContent(content)
	a.viewport.GotoTop()
}

func (a *App) buildMenu() {
	critical, atRisk := countAbsenceAlerts(a.diaries)
	var absenceBadge string
	if critical > 0 {
		absenceBadge = fmt.Sprintf("%d reprov.", critical)
	} else if atRisk > 0 {
		absenceBadge = fmt.Sprintf("%d risco", atRisk)
	}

	msgsBadge := ""
	if a.messages != nil && a.messages.Count > 0 {
		msgsBadge = fmt.Sprintf("%d", a.messages.Count)
	}

	a.menuItems = []menuItem{
		{"▸", "Aulas de Hoje", screenToday, ""},
		{"▸", "Grade da Semana", screenWeek, ""},
		{"▸", "Frequencia e Faltas", screenAbsences, absenceBadge},
		{"▸", "Notas do Semestre", screenGrades, ""},
		{"▸", "Meu Perfil", screenProfile, ""},
		{"▸", "Notificacoes", screenNotifications, msgsBadge},
		{"↺", "Atualizar dados", 0, ""},
		{"⏎", "Sair", 0, ""},
	}
}

// ── Commands ──────────────────────────────────────────────────────────────────

func (a *App) doLogin(matricula, senha string) tea.Cmd {
	a.cfg.Matricula = matricula
	return func() tea.Msg {
		tokens, err := a.client.Login(matricula, senha)
		if err != nil {
			return loginErrMsg{err: err.Error()}
		}
		return loginSuccessMsg{access: tokens.Access, refresh: tokens.Refresh}
	}
}

func (a *App) doSilentRelogin() tea.Cmd {
	return func() tea.Msg {
		tokens, err := a.client.Login(a.cfg.Matricula, a.cfg.Senha)
		if err != nil {
			// relogin falhou — limpa e vai para login
			return dataErrMsg{err: err.Error(), sessionExpired: true}
		}
		a.cfg.AccessToken = tokens.Access
		a.cfg.RefreshToken = tokens.Refresh
		a.cfg.Save()
		a.client.AccessToken = tokens.Access
		a.client.RefreshToken = tokens.Refresh
		return reloginSuccessMsg{}
	}
}

func (a *App) loadData(forceRefresh bool) tea.Cmd {
	return func() tea.Msg {
		// Tenta usar cache (exceto se forceRefresh)
		if !forceRefresh {
			if c, ok := cache.Load(); ok {
				return dataLoadedMsg{
					academic:   c.Academic,
					diaries:    c.Diaries,
					completion: c.Completion,
					messages:   c.Messages,
					semestre:   c.Semestre,
				}
			}
		}

		// Fase 1: chamadas paralelas independentes
		type phase1Result struct {
			academic   *api.AcademicData
			periods    []api.Period
			completion *api.CompletionReqs
			messages   *api.MessagesResponse
			err        error
		}

		var (
			wg  sync.WaitGroup
			mu  sync.Mutex
			r1  phase1Result
		)

		wg.Add(4)

		go func() {
			defer wg.Done()
			academic, err := a.client.GetAcademicData()
			mu.Lock()
			if err != nil && r1.err == nil {
				r1.err = err
			}
			r1.academic = academic
			mu.Unlock()
		}()

		go func() {
			defer wg.Done()
			periods, err := a.client.GetPeriods()
			mu.Lock()
			if err != nil && r1.err == nil {
				r1.err = err
			}
			r1.periods = periods
			mu.Unlock()
		}()

		go func() {
			defer wg.Done()
			completion, _ := a.client.GetCompletionReqs()
			mu.Lock()
			r1.completion = completion
			mu.Unlock()
		}()

		go func() {
			defer wg.Done()
			messages, _ := a.client.GetUnreadMessages()
			mu.Lock()
			r1.messages = messages
			mu.Unlock()
		}()

		wg.Wait()

		if r1.err != nil {
			if r1.err.Error() == "sessao expirada, faca login novamente" {
				return dataErrMsg{err: r1.err.Error(), sessionExpired: true}
			}
			return dataErrMsg{err: "Falha ao carregar dados: " + r1.err.Error()}
		}

		semestre := api.LatestSemester(r1.periods)
		latest := api.LatestPeriod(r1.periods)

		// Fase 2: diários + boletim (dependem dos períodos)
		var diaries []api.Diary
		if semestre != "" && latest != nil {
			var wg2 sync.WaitGroup
			var diariesResult []api.Diary
			var boletimResult []api.BoletimEntry
			wg2.Add(2)

			go func() {
				defer wg2.Done()
				d, _ := a.client.GetDiaries(semestre)
				mu.Lock()
				diariesResult = d
				mu.Unlock()
			}()

			go func() {
				defer wg2.Done()
				b, _ := a.client.GetBoletim(latest.AnoLetivo, latest.PeriodoLetivo)
				mu.Lock()
				boletimResult = b
				mu.Unlock()
			}()

			wg2.Wait()
			diaries = api.MergeBoletim(diariesResult, boletimResult)
		} else if semestre != "" {
			diaries, _ = a.client.GetDiaries(semestre)
		}

		// Salva cache
		cache.Save(&cache.Cache{
			Academic:   r1.academic,
			Diaries:    diaries,
			Completion: r1.completion,
			Messages:   r1.messages,
			Semestre:   semestre,
		})

		return dataLoadedMsg{
			academic:   r1.academic,
			diaries:    diaries,
			completion: r1.completion,
			messages:   r1.messages,
			semestre:   semestre,
		}
	}
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
