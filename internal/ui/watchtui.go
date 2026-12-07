package ui

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

// ── Painel interativo (supaco vigiar) ─────────────────────────────────────────
// Mostra o mesmo estado que a Dynamic Island: o painel não consulta o Classroom,
// só relê os arquivos do monitor quando eles mudam.

type watchTab int

const (
	wtPending watchTab = iota
	wtSolved
	wtIgnored
	wtGrades
	wtHistory
	wtCount
)

type watchTickMsg time.Time
type watchNoteMsg struct {
	text string
	tone Tone
}

// watchExecMsg pede para suspender o painel e entregar o terminal a um comando (o agente de IA).
type watchExecMsg struct {
	cmd  *exec.Cmd
	done func(error)
}

// action é uma linha do menu de ações; a mesma lista atende o menu e os atalhos diretos.
type action struct {
	key   string
	label string
	hint  string
	do    func() tea.Cmd
}

type WatchModel struct {
	cfg    *config.Config
	st     *watch.State
	runs   map[string]*ai.AutoTaskRecord
	solved []*ai.AutoTaskRecord
	alive  bool
	stamp  time.Time // última alteração vista nos arquivos do monitor
	tab    watchTab
	cursor int
	width  int
	height int
	tick   int

	note     string
	noteTone Tone
	noteAt   time.Time
	syncing  bool
	showLog  bool
	showHelp bool

	menu       []action // aberto quando não vazio
	menuCursor int
}

func NewWatchModel(cfg *config.Config) *WatchModel {
	m := &WatchModel{cfg: cfg, width: 100, height: 30}
	m.reload()
	return m
}

func (m *WatchModel) reload() {
	m.cfg, _ = config.Load()
	m.st = watch.Load()
	m.runs = map[string]*ai.AutoTaskRecord{}
	for _, rec := range ai.ListAutoRecords() {
		m.runs[rec.TaskID] = rec
	}
	m.solved = watch.Solved()
	m.alive = watch.Alive()
	m.stamp = filesStamp()
	if n := m.rowCount(); m.cursor >= n {
		m.cursor = max(0, n-1)
	}
}

// filesStamp é a alteração mais recente entre o retrato do monitor e as resoluções.
func filesStamp() time.Time {
	var newest time.Time
	for _, p := range []string{watch.IslandPath(), config.Dir() + "/autotasks.json"} {
		if info, err := os.Stat(p); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	return newest
}

func (m *WatchModel) Init() tea.Cmd { return watchTickCmd() }

func watchTickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return watchTickMsg(t) })
}

func (m *WatchModel) graded() []*watch.Item {
	var out []*watch.Item
	for _, it := range m.st.Tasks {
		if it.Grade != nil {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Handled.After(out[j].Handled) })
	return out
}

// items devolve as atividades da aba atual (resolvidas e histórico têm listas próprias).
func (m *WatchModel) items() []*watch.Item {
	switch m.tab {
	case wtPending:
		return m.st.Pending()
	case wtIgnored:
		return m.st.Ignored()
	case wtGrades:
		return m.graded()
	}
	return nil
}

func (m *WatchModel) rowCount() int {
	switch m.tab {
	case wtHistory:
		return len(m.st.Events)
	case wtSolved:
		return len(m.solved)
	}
	return len(m.items())
}

// current devolve a atividade e a resolução sob o cursor; qualquer uma pode faltar
// (pendente nunca resolvida, ou resolvida que já saiu do Classroom).
func (m *WatchModel) current() (*watch.Item, *ai.AutoTaskRecord) {
	if m.tab == wtSolved {
		if m.cursor < 0 || m.cursor >= len(m.solved) {
			return nil, nil
		}
		run := m.solved[m.cursor]
		return m.st.Tasks[run.TaskID], run
	}
	items := m.items()
	if m.cursor < 0 || m.cursor >= len(items) {
		return nil, nil
	}
	return items[m.cursor], m.runs[items[m.cursor].ID]
}

func (m *WatchModel) say(text string, tone Tone) {
	m.note, m.noteTone, m.noteAt = text, tone, time.Now()
}

// modelLabel deixa o nome do modelo legível: "claude-sonnet-5-5" vira "Sonnet 5.5".
func modelLabel(model string) string {
	parts := strings.Split(strings.TrimPrefix(model, "claude-"), "-")
	if len(parts) == 0 || parts[0] == "" {
		return model
	}
	name := strings.ToUpper(parts[0][:1]) + parts[0][1:]
	if len(parts) >= 3 {
		return name + " " + parts[1] + "." + parts[2]
	}
	return strings.TrimSpace(name + " " + strings.Join(parts[1:], "."))
}

// actions monta o que dá para fazer com o que está sob o cursor, do mais provável para o menos.
func (m *WatchModel) actions() []action {
	it, run := m.current()
	if it == nil && run == nil {
		return nil
	}
	title := ""
	if it != nil {
		title = it.Title
	} else {
		title = run.Title
	}
	note := func(text string, tone Tone) tea.Cmd {
		m.say(text, tone)
		m.reload()
		return nil
	}
	dir := ""
	if run != nil && run.RepoDir != "" {
		dir = run.RepoDir + "/" + run.Folder
	}
	claude := "Claude · " + modelLabel(m.cfg.Model())
	var out []action

	switch {
	case run.Active():
		out = append(out,
			action{"e", "Abrir a sessão ao vivo", "a conversa da IA em tela cheia: o que ela diz, roda e recebe", func() tea.Cmd {
				return m.openSession(run)
			}},
			action{"l", "Mostrar o fim do log aqui", "as últimas linhas, sem sair do painel", func() tea.Cmd {
				m.showLog = !m.showLog
				return nil
			}},
			action{"s", "Parar a resolução", "interrompe só esta atividade", func() tea.Cmd {
				if err := ai.StopAutoTask(run.TaskID); err != nil {
					return note(err.Error(), ToneBad)
				}
				return note("Interrompida: "+title, ToneWarn)
			}})
	case run != nil:
		hint := "continua a conversa em que a atividade foi feita"
		if run.SessionID == "" {
			hint = "esta resolução não deixou sessão: abre uma conversa nova na pasta dela"
		}
		out = append(out,
			action{"e", "Retomar a sessão no " + claude, hint, func() tea.Cmd {
				cmd, err := ai.ResumeCmd(run)
				if err != nil {
					return note(err.Error(), ToneBad)
				}
				return func() tea.Msg { return watchExecMsg{cmd: cmd} }
			}},
			action{"o", "Abrir o resultado", "PDF no navegador, pasta no GitHub ou no gerenciador de arquivos", func() tea.Cmd {
				text, _, err := ai.OpenSmartResult(run.RepoDir, run.Folder, run.Title)
				if err != nil {
					return note(err.Error(), ToneBad)
				}
				return note(text, ToneOK)
			}},
			action{"f", "Abrir a pasta", strings.Replace(dir, os.Getenv("HOME"), "~", 1), func() tea.Cmd {
				_ = ai.OpenNemo(dir)
				return nil
			}},
			action{"t", "Terminal na pasta", "", func() tea.Cmd {
				_ = ai.OpenTerminal(dir)
				return nil
			}},
			action{"v", "Ver a sessão inteira", "a transcrição do que a IA fez nesta resolução", func() tea.Cmd {
				return m.openSession(run)
			}},
			action{"l", "Mostrar o fim do log aqui", "as últimas linhas, sem sair do painel", func() tea.Cmd {
				m.showLog = !m.showLog
				return nil
			}},
			action{"r", "Refazer em segundo plano", "resolve de novo do zero, com " + ToolLabel(m.cfg.WatchTool()), func() tea.Cmd {
				if err := ai.RetryAutoTask(run.TaskID); err != nil {
					return note(err.Error(), ToneBad)
				}
				return note("Refazendo em segundo plano: "+title, ToneOK)
			}})
	case it != nil && it.Pending():
		out = append(out,
			action{"e", "Resolver aqui com " + claude, "abre o agente neste terminal, com você junto", func() tea.Cmd {
				m.say("Preparando a pasta e os anexos…", ToneInfo)
				task := it.Task
				return func() tea.Msg {
					cfg, _ := config.Load()
					cmd, done, err := ai.InteractiveCmd(ai.ToolClaude, task, data.New(cfg).GoogleToken())
					if err != nil {
						return watchNoteMsg{err.Error(), ToneBad}
					}
					return watchExecMsg{cmd, done}
				}
			}},
			action{"r", "Resolver em segundo plano", "a IA trabalha sozinha; a ilha e este painel mostram o andamento", func() tea.Cmd {
				if _, err := ai.StartResolution(it.Task, ai.Tool(m.cfg.WatchTool())); err != nil {
					return note(err.Error(), ToneBad)
				}
				return note("Resolvendo em segundo plano: "+title, ToneOK)
			}})
	}

	// O Classroom abre no perfil do Chrome da escola, que o próprio supaco sabe achar
	id := ""
	if it != nil && it.Link != "" {
		id = it.ID
	} else if run != nil && run.Link != "" {
		id = run.TaskID
	}
	if id != "" {
		if run != nil && !run.Active() && it != nil && it.Pending() {
			out = append(out, action{"c", "Entregar no Classroom", "publica a pasta, abre a atividade e anexa o link; o Entregar final é seu", func() tea.Cmd {
				m.supaco("entregar", id)
				return note("Publicando e abrindo o Classroom…", ToneInfo)
			}})
		} else {
			out = append(out, action{"c", "Abrir no Classroom", "", func() tea.Cmd {
				m.supaco("vigiar", "classroom", id)
				return note("Abrindo no Classroom", ToneInfo)
			}})
		}
	}
	if it != nil && it.Pending() && !run.Active() {
		label, done := "Ignorar esta atividade", "Ignorada: "
		if it.Ignored {
			label, done = "Restaurar para as pendentes", "Restaurada: "
		}
		out = append(out, action{"i", label, "some da lista, dos lembretes e do auto-resolver", func() tea.Cmd {
			watch.SetIgnored(it.ID, !it.Ignored)
			return note(done+title, ToneInfo)
		}})
	}
	return out
}

// supaco roda um comando do próprio binário em segundo plano, sem tomar o terminal do painel.
func (m *WatchModel) supaco(args ...string) {
	exe, err := os.Executable()
	if err != nil {
		exe = "supaco"
	}
	cmd := exec.Command(exe, args...)
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

// openSession entrega o terminal à tela da sessão (`supaco vigiar live`) e volta ao painel ao sair.
func (m *WatchModel) openSession(run *ai.AutoTaskRecord) tea.Cmd {
	exe, err := os.Executable()
	if err != nil {
		exe = "supaco"
	}
	cmd := exec.Command(exe, "vigiar", "live", run.TaskID)
	return func() tea.Msg { return watchExecMsg{cmd: cmd} }
}

func (m *WatchModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height

	case watchTickMsg:
		m.tick++
		if filesStamp().After(m.stamp) {
			m.reload()
			m.syncing = false
		} else if m.tick%10 == 0 {
			m.alive = watch.Alive()
		}
		if m.note != "" && time.Since(m.noteAt) > 5*time.Second {
			m.note = ""
		}
		return m, watchTickCmd()

	case watchNoteMsg:
		m.syncing = false
		m.reload()
		if msg.text != "" {
			m.say(msg.text, msg.tone)
		}

	case watchExecMsg:
		msg.cmd.Stdin, msg.cmd.Stdout, msg.cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return m, tea.ExecProcess(msg.cmd, func(err error) tea.Msg {
			if msg.done != nil {
				msg.done(err)
			}
			return watchNoteMsg{"De volta ao painel", ToneInfo}
		})

	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *WatchModel) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if m.showHelp {
		m.showHelp = false
		return m, nil
	}
	if len(m.menu) > 0 {
		switch k {
		case "esc", "q", "left":
			m.menu = nil
		case "ctrl+c":
			return m, tea.Quit
		case "up", "k":
			m.menuCursor = (m.menuCursor + len(m.menu) - 1) % len(m.menu)
		case "down", "j":
			m.menuCursor = (m.menuCursor + 1) % len(m.menu)
		case "enter", " ":
			chosen := m.menu[m.menuCursor]
			m.menu = nil
			return m, chosen.do()
		default:
			for _, a := range m.menu {
				if a.key == k {
					m.menu = nil
					return m, a.do()
				}
			}
		}
		return m, nil
	}

	switch k {
	case "q", "esc", "ctrl+c":
		return m, tea.Quit
	case "?":
		m.showHelp = true
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < m.rowCount()-1 {
			m.cursor++
		}
	case "tab", "right":
		m.tab, m.cursor = (m.tab+1)%wtCount, 0
	case "shift+tab", "left":
		m.tab, m.cursor = (m.tab+wtCount-1)%wtCount, 0
	case "1", "2", "3", "4", "5":
		n, _ := strconv.Atoi(k)
		m.tab, m.cursor = watchTab(n-1), 0
	case "enter", " ":
		if acts := m.actions(); len(acts) > 0 && m.tab != wtHistory {
			m.menu, m.menuCursor = acts, 0
		}

	case "u":
		if m.syncing {
			break
		}
		m.syncing = true
		return m, func() tea.Msg {
			if err := watch.SyncNow(nil); err != nil {
				return watchNoteMsg{"Não consegui verificar: " + err.Error(), ToneBad}
			}
			if watch.Alive() {
				return nil // o monitor responde gravando os arquivos; o tick percebe
			}
			return watchNoteMsg{"Classroom verificado", ToneOK}
		}
	case "a":
		on := !m.cfg.IsAutoResolve()
		config.Update(func(c *config.Config) { c.VigiarAutoResolve = on })
		watch.Publish()
		m.reload()
		m.say("Auto-resolver "+map[bool]string{true: "ligado", false: "desligado"}[on], ToneInfo)
	case "m":
		if m.alive {
			m.say("O monitor já está rodando", ToneNeutral)
			break
		}
		return m, func() tea.Msg {
			if err := ai.InstallSystemdService(); err != nil {
				return watchNoteMsg{"Não consegui iniciar o serviço: " + err.Error(), ToneBad}
			}
			time.Sleep(time.Second)
			return watchNoteMsg{"Monitor iniciado", ToneOK}
		}

	default:
		// os atalhos diretos são as mesmas ações do menu
		if m.tab != wtHistory {
			for _, a := range m.actions() {
				if a.key == k {
					return m, a.do()
				}
			}
		}
	}
	return m, nil
}

// ── Desenho ───────────────────────────────────────────────────────────────────

func kindGlyph(k api.WorkKind) string {
	switch k {
	case api.KindCode:
		return "<>"
	case api.KindDoc:
		return "≡ "
	case api.KindSlides:
		return "▭ "
	case api.KindQuiz:
		return "☑ "
	case api.KindQuestion:
		return "? "
	case api.KindChoice:
		return "◉ "
	}
	return "• "
}

func dueTone(it *watch.Item) Tone {
	switch {
	case it.Due.IsZero():
		return ToneNeutral
	case it.Due.Before(time.Now()):
		return ToneBad
	case time.Until(it.Due) <= 24*time.Hour:
		return ToneWarn
	}
	return ToneNeutral
}

func gradeLabel(it *watch.Item) string {
	g := strconv.FormatFloat(*it.Grade, 'f', -1, 64)
	if it.MaxPoints > 0 {
		return g + "/" + strconv.FormatFloat(it.MaxPoints, 'f', -1, 64)
	}
	return g
}

func (m *WatchModel) header(w int) string {
	title := lipgloss.NewStyle().Bold(true).Foreground(cText).Background(cBrand).Padding(0, 1).Render("SUPACO · Atividades")

	var status string
	switch {
	case m.st.Auth == watch.AuthUnlinked:
		status = sBad.Render("● Classroom não conectado") + sDim.Render(" · rode supaco google login")
	case m.st.Auth == watch.AuthExpired:
		status = sBad.Render("● a sessão do Google caiu") + sDim.Render(" · rode supaco google login")
	case m.syncing:
		status = sCyan.Render(spinChar(m.tick) + " verificando o Classroom…")
	case !m.alive:
		status = sWarn.Render("● monitor parado") + sDim.Render(" · m inicia o serviço")
	default:
		status = sOK.Render("● monitor ativo") + sDim.Render(" · verificado "+ago(m.st.LastSync))
		if left := time.Until(m.st.NextCheck); left > 0 {
			status += sDim.Render(" · próxima em " + durStr(left.Round(time.Second)))
		}
	}
	auto := sDim.Render("auto-resolver ") + chip("OFF", ToneNeutral)
	if m.cfg.IsAutoResolve() {
		auto = sDim.Render("auto-resolver ") + chip("ON", ToneOK) + sDim.Render(" · "+ToolLabel(m.cfg.WatchTool()))
	}
	gap := w - lipgloss.Width(title) - lipgloss.Width(status) - lipgloss.Width(auto) - 4
	if gap < 1 {
		return title + "  " + status
	}
	return title + "  " + status + strings.Repeat(" ", gap) + auto
}

func (m *WatchModel) tabs() string {
	labels := []string{
		fmt.Sprintf("Pendentes %d", len(m.st.Pending())),
		fmt.Sprintf("Resolvidas %d", len(m.solved)),
		fmt.Sprintf("Ignoradas %d", len(m.st.Ignored())),
		fmt.Sprintf("Notas %d", len(m.graded())),
		"Histórico",
	}
	var parts []string
	for i, label := range labels {
		if watchTab(i) == m.tab {
			parts = append(parts, pill(label, ToneInfo))
		} else {
			parts = append(parts, sDim.Render(" "+label+" "))
		}
	}
	return strings.Join(parts, " ")
}

// window devolve o intervalo de linhas visíveis que mantém o cursor na tela.
func window(total, cursor, rows int) (from, to int) {
	if total <= rows {
		return 0, total
	}
	from = cursor - rows/2
	from = max(0, min(from, total-rows))
	return from, from + rows
}

func (m *WatchModel) list(w, rows int) []string {
	switch m.tab {
	case wtHistory:
		return m.history(w, rows)
	case wtSolved:
		return m.solvedList(w, rows)
	}
	items := m.items()
	if len(items) == 0 {
		empty := map[watchTab]string{
			wtPending: "Tudo entregue. Atividades novas do Classroom aparecem aqui.",
			wtIgnored: "Nenhuma atividade ignorada. Use i numa pendente que você não vai entregar.",
			wtGrades:  "Nenhuma nota lançada nos últimos 60 dias.",
		}[m.tab]
		return []string{"", "  " + sDim.Render(empty)}
	}

	courseW := 24
	dueW := 22
	titleW := max(16, w-courseW-dueW-18)
	from, to := window(len(items), m.cursor, rows)
	var lines []string
	for i := from; i < to; i++ {
		it := items[i]
		run := m.runs[it.ID]

		mark := "  "
		title := sText.Render(truncate(it.Title, titleW))
		if i == m.cursor {
			mark = sAccent.Render("❯ ")
			title = sBold.Render(truncate(it.Title, titleW))
		}
		tag := ""
		switch {
		case run.Active():
			tag = sCyan.Render(spinChar(m.tick) + " resolvendo")
		case run != nil && run.Status == ai.StatusFailed:
			tag = chip("falhou", ToneBad)
		case run != nil:
			tag = chip("pronta", ToneOK)
		case !it.Baseline && m.tab == wtPending:
			tag = chip("nova", ToneInfo)
		}
		right := fg(toneColor(dueTone(it))).Render(watch.DueText(it.Due))
		if dueTone(it) == ToneNeutral {
			right = sDim.Render(watch.DueText(it.Due))
		}
		if m.tab == wtGrades {
			right = sOK.Render(gradeLabel(it)) + sDim.Render("  "+ago(it.Handled))
		}
		line := mark + sFaint.Render(kindGlyph(it.Kind)) + " " + padRight(title, titleW) + " " +
			padRight(tag, 12) + " " + padRight(sDim.Render(truncate(it.Course, courseW)), courseW) + " " + right
		lines = append(lines, line)
	}
	if to < len(items) {
		lines = append(lines, sFaint.Render(fmt.Sprintf("    … mais %d", len(items)-to)))
	}
	return lines
}

func (m *WatchModel) history(w, rows int) []string {
	events := m.st.Events
	if len(events) == 0 {
		return []string{"", "  " + sDim.Render("Nada aconteceu ainda. Eventos do monitor ficam registrados aqui.")}
	}
	labels := map[string]string{
		watch.EvNew: "nova", watch.EvUpdated: "alterada", watch.EvDueSoon: "prazo", watch.EvTurnedIn: "entregue",
		watch.EvGraded: "nota", watch.EvReturned: "devolvida", watch.EvStarted: "IA começou", watch.EvDone: "IA pronta",
		watch.EvFailed: "IA falhou", watch.EvAuth: "sessão caiu", watch.EvReconnect: "reconectado",
	}
	tones := map[string]Tone{
		watch.EvDueSoon: ToneWarn, watch.EvUpdated: ToneWarn, watch.EvFailed: ToneBad, watch.EvAuth: ToneBad,
		watch.EvTurnedIn: ToneOK, watch.EvGraded: ToneOK, watch.EvDone: ToneOK, watch.EvReconnect: ToneOK,
	}
	from, to := window(len(events), m.cursor, rows)
	var lines []string
	for i := from; i < to; i++ {
		ev := events[len(events)-1-i] // do mais novo para o mais antigo
		mark := "  "
		if i == m.cursor {
			mark = sAccent.Render("❯ ")
		}
		tone, ok := tones[ev.Kind]
		if !ok {
			tone = ToneInfo
		}
		lines = append(lines, mark+padRight(chip(labels[ev.Kind], tone), 12)+" "+
			padRight(sText.Render(truncate(ev.Title, 40)), 40)+" "+
			sDim.Render(truncate(ev.Subtitle, max(10, w-72)))+"  "+sFaint.Render(ago(ev.At)))
	}
	return lines
}

// tailFile lê só o fim do arquivo: logs de resolução podem ficar grandes.
func tailFile(path string, lines int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > 8192 {
		_, _ = f.Seek(-8192, io.SeekEnd)
	}
	data, _ := io.ReadAll(f)
	var out []string
	for _, l := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	if len(out) > lines {
		out = out[len(out)-lines:]
	}
	return out
}

// solvedList é o histórico de resoluções: inclui atividades que já foram entregues.
func (m *WatchModel) solvedList(w, rows int) []string {
	if len(m.solved) == 0 {
		return []string{"", "  " + sDim.Render("Nenhuma atividade resolvida ainda. As que a IA fizer, sozinha ou com você, ficam aqui.")}
	}
	courseW, toolW := 24, 22
	titleW := max(16, w-courseW-toolW-34)
	from, to := window(len(m.solved), m.cursor, rows)
	var lines []string
	for i := from; i < to; i++ {
		run := m.solved[i]
		mark, title := "  ", sText.Render(truncate(run.Title, titleW))
		if i == m.cursor {
			mark, title = sAccent.Render("❯ "), sBold.Render(truncate(run.Title, titleW))
		}
		state := chip("pronta", ToneOK)
		if run.Status == ai.StatusFailed {
			state = chip("falhou", ToneBad)
		}
		how := "sozinha"
		if run.Interactive {
			how = "com você"
		}
		session := sFaint.Render("  ")
		if run.SessionID != "" {
			session = sCyan.Render("↺ ")
		}
		when := run.FinishedAt
		if when.IsZero() {
			when = run.StartedAt
		}
		lines = append(lines, mark+session+padRight(title, titleW)+" "+padRight(state, 8)+" "+
			padRight(sDim.Render(truncate(run.Course, courseW)), courseW)+" "+
			padRight(sDim.Render(truncate(ToolLabel(run.ToolUsed)+" · "+how, toolW)), toolW)+" "+sFaint.Render(ago(when)))
	}
	if to < len(m.solved) {
		lines = append(lines, sFaint.Render(fmt.Sprintf("    … mais %d", len(m.solved)-to)))
	}
	return lines
}

func (m *WatchModel) detail(w int) []string {
	it, run := m.current()
	if it == nil && run == nil {
		return nil
	}
	course, desc := "", ""
	var facts []string
	if it != nil {
		course, desc = it.Course, it.Description
		facts = append(facts, it.Kind.Label())
		if it.MaxPoints > 0 {
			facts = append(facts, strconv.FormatFloat(it.MaxPoints, 'f', -1, 64)+" pontos")
		}
		if n := len(it.Materials); n > 0 {
			facts = append(facts, fmt.Sprintf("%d anexo(s)", n))
		}
		switch {
		case !it.Pending():
			facts = append(facts, "já entregue")
		case !it.Kind.Auto():
			facts = append(facts, "a IA só prepara um rascunho")
		}
	} else {
		course, desc = run.Course, run.Description
		facts = append(facts, "já saiu do Classroom")
	}
	lines := []string{section("Detalhe", course, w), "  " + sDim.Render(strings.Join(facts, " · "))}
	if desc = strings.Join(strings.Fields(desc), " "); desc != "" {
		lines = append(lines, "  "+sText.Render(truncate(desc, 2*(w-4))))
	}

	if run != nil {
		var state string
		switch {
		case run.Active():
			step := run.Step
			if step == "" {
				step = run.Phase
			}
			state = sCyan.Render(spinChar(m.tick)+" "+ToolLabel(run.ToolUsed)) + sDim.Render(" · "+step+" · "+durStr(time.Since(run.StartedAt)))
		case run.Status == ai.StatusFailed:
			state = sBad.Render("✗ falhou") + sDim.Render(" · "+truncate(run.Error, w-20))
		default:
			state = sOK.Render("✓ resolvida") + sDim.Render(" por "+ToolLabel(run.ToolUsed)+" em "+durStr(run.FinishedAt.Sub(run.StartedAt)))
			if run.RepoDir != "" {
				state += sDim.Render(" · " + strings.Replace(run.RepoDir+"/"+run.Folder, os.Getenv("HOME"), "~", 1))
			}
		}
		lines = append(lines, "  "+state)
		if !run.Active() {
			if run.SessionID != "" {
				lines = append(lines, "  "+sCyan.Render("↺ sessão do Claude guardada")+sDim.Render(" · e retoma de onde parou"))
			} else {
				lines = append(lines, "  "+sDim.Render("sem sessão guardada · e abre uma conversa nova na pasta"))
			}
		}
		if (m.showLog || run.Active()) && run.LogFile != "" {
			for _, l := range tailFile(run.LogFile, 6) {
				lines = append(lines, "  "+sFaint.Render("│ ")+sDim.Render(truncate(l, w-6)))
			}
		}
	}
	return lines
}

func (m *WatchModel) footer() string {
	key := func(k, label string) string { return sCyan.Bold(true).Render(k) + sDim.Render(" "+label) }
	keys := []string{key("enter", "ações"), key("tab", "abas")}
	if m.tab != wtHistory {
		short := map[string]string{"e": "resolver aqui", "r": "2º plano", "s": "parar", "o": "resultado",
			"f": "pasta", "t": "terminal", "l": "log", "v": "sessão", "c": "Classroom", "i": "ignorar"}
		for _, a := range m.actions() {
			label := short[a.key]
			if a.key == "e" && strings.HasPrefix(a.label, "Retomar") {
				label = "retomar sessão"
			}
			if a.key == "e" && strings.HasPrefix(a.label, "Abrir a sessão") {
				label = "ver ao vivo"
			}
			if len(keys) < 7 {
				keys = append(keys, key(a.key, label))
			}
		}
	}
	keys = append(keys, key("a", "auto"), key("u", "verificar"), key("?", "ajuda"), key("q", "sair"))
	return strings.Join(keys, sFaint.Render(" · "))
}

// menuView é o menu de ações em tela cheia: um cartão centralizado com a atividade e o que fazer com ela.
func (m *WatchModel) menuView(w, h int) string {
	it, run := m.current()
	title, sub := "", ""
	if it != nil {
		title, sub = it.Title, it.Course+" · "+watch.DueText(it.Due)
	} else if run != nil {
		title, sub = run.Title, run.Course
	}
	cw := min(w-4, 76)
	lines := []string{sBold.Render(truncate(title, cw-6)), sDim.Render(truncate(sub, cw-6)), ""}
	for i, a := range m.menu {
		mark, label := "  ", sText.Render(a.label)
		if i == m.menuCursor {
			mark, label = sAccent.Render("❯ "), sBold.Render(a.label)
		}
		lines = append(lines, mark+padRight(label, cw-14)+" "+sFaint.Render(a.key))
		if i == m.menuCursor && a.hint != "" {
			lines = append(lines, "    "+sDim.Render(truncate(a.hint, cw-10)))
		}
	}
	lines = append(lines, "", sFaint.Render("↑ ↓ escolhe · enter confirma · esc volta"))
	box := card(strings.Join(lines, "\n"), cw, ToneInfo)
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
}

func (m *WatchModel) help(w int) string {
	rows := [][2]string{
		{"↑ ↓ / j k", "escolhe a atividade"},
		{"tab / 1-5", "troca de aba: pendentes, resolvidas, ignoradas, notas, histórico"},
		{"enter", "abre o menu de ações da atividade"},
		{"e", "resolve aqui com o Claude; abre a sessão ao vivo da que está rodando; retoma a de uma resolvida"},
		{"v", "relê a sessão inteira de uma atividade já resolvida"},
		{"r", "resolve (ou refaz) em segundo plano"},
		{"s", "interrompe a resolução em andamento"},
		{"o / f / t", "abre o resultado, a pasta ou um terminal na pasta"},
		{"c", "abre a atividade no Classroom (para ler ou entregar)"},
		{"i", "ignora a atividade (ou restaura, na aba das ignoradas)"},
		{"l", "mostra ou esconde o fim do log da resolução"},
		{"a", "liga ou desliga o auto-resolver de atividades novas"},
		{"u", "verifica o Classroom agora"},
		{"m", "instala e inicia o monitor como serviço"},
	}
	lines := []string{section("Teclas", "", w), ""}
	for _, r := range rows {
		lines = append(lines, "  "+padRight(sCyan.Bold(true).Render(r[0]), 12)+" "+sDim.Render(r[1]))
	}
	lines = append(lines, "", "  "+sFaint.Render("qualquer tecla volta"))
	return strings.Join(lines, "\n")
}

// View ocupa a tela inteira: cabeçalho e abas em cima, lista e detalhe no meio, teclas no rodapé.
func (m *WatchModel) View() string {
	w, h := max(m.width-2, 60), max(m.height-2, 12)
	frame := lipgloss.NewStyle().Margin(1, 1)
	if m.showHelp {
		return frame.Render(m.header(w) + "\n\n" + m.help(w))
	}
	if len(m.menu) > 0 {
		return frame.Render(m.header(w) + "\n" + m.menuView(w, h-1))
	}

	detail := m.detail(w)
	// cabeçalho, abas, rodapé e respiros ocupam 6 linhas
	rows := max(3, h-6-len(detail)-1)

	out := []string{m.header(w), "", m.tabs(), ""}
	out = append(out, m.list(w, rows)...)
	if len(detail) > 0 {
		out = append(out, "")
		out = append(out, detail...)
	}
	// empurra o rodapé para a última linha
	for len(out) < h-1 {
		out = append(out, "")
	}
	if m.note != "" {
		out = append(out, "  "+chip(m.note, m.noteTone))
	} else {
		out = append(out, m.footer())
	}
	return frame.Render(strings.Join(out, "\n"))
}

// RunWatchTUI inicia o painel interativo.
func RunWatchTUI(cfg *config.Config) error {
	_, err := tea.NewProgram(NewWatchModel(cfg), tea.WithAltScreen()).Run()
	return err
}
