package main

import (
	"fmt"
	"os"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/cache"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/ui"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		runTUI()
		return
	}

	switch strings.ToLower(args[0]) {
	case "hoje", "today":
		runQuick("hoje")
	case "semana", "week":
		runQuick("semana")
	case "faltas", "freq", "frequencia":
		runQuick("faltas")
	case "notas", "grades":
		runQuick("notas")
	case "status":
		runQuick("status")
	case "perfil", "profile":
		runQuick("perfil")
	case "msgs", "mensagens", "messages":
		runQuick("msgs")
	case "help", "--help", "-h":
		printHelp()
	default:
		fmt.Fprintf(os.Stderr, "Comando desconhecido: %s\n\nUse 'supaco help' para ver os comandos disponíveis.\n", args[0])
		os.Exit(1)
	}
}

func runTUI() {
	p := tea.NewProgram(ui.NewApp(), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
		os.Exit(1)
	}
}

func runQuick(cmd string) {
	cfg, _ := config.Load()
	errorStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#EF4444")).Bold(true)
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))

	if cfg.AccessToken == "" && cfg.Senha == "" {
		fmt.Println(errorStyle.Render("x Nao autenticado. Execute 'supaco' para fazer login."))
		os.Exit(1)
	}

	// Tenta servir do cache primeiro
	if c, ok := cache.Load(); ok {
		renderQuick(cmd, c.Diaries, c.Academic, c.Messages, c.Completion, c.Semestre, cfg.Matricula)
		return
	}

	// Cache miss — busca da API
	client := api.NewClient()
	client.AccessToken = cfg.AccessToken
	client.RefreshToken = cfg.RefreshToken
	client.OnRefresh = func(access, refresh string) {
		cfg.AccessToken = access
		cfg.RefreshToken = refresh
		cfg.Save()
	}

	tryRelogin := func() bool {
		if cfg.Matricula == "" || cfg.Senha == "" {
			return false
		}
		fmt.Println(mutedStyle.Render("  Renovando sessao..."))
		tokens, err := client.Login(cfg.Matricula, cfg.Senha)
		if err != nil {
			fmt.Println(errorStyle.Render("x Falha ao renovar sessao: "+err.Error()))
			return false
		}
		cfg.AccessToken = tokens.Access
		cfg.RefreshToken = tokens.Refresh
		cfg.Save()
		client.AccessToken = tokens.Access
		client.RefreshToken = tokens.Refresh
		return true
	}

	// Fase 1: paralela — academic, periods, completion, messages
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		academic *api.AcademicData
		periods  []api.Period
		completion *api.CompletionReqs
		messages *api.MessagesResponse
		fetchErr error
	)

	wg.Add(4)
	go func() {
		defer wg.Done()
		a, err := client.GetAcademicData()
		mu.Lock()
		academic = a
		if err != nil && fetchErr == nil {
			fetchErr = err
		}
		mu.Unlock()
	}()
	go func() {
		defer wg.Done()
		p, err := client.GetPeriods()
		mu.Lock()
		periods = p
		if err != nil && fetchErr == nil {
			fetchErr = err
		}
		mu.Unlock()
	}()
	go func() {
		defer wg.Done()
		cr, _ := client.GetCompletionReqs()
		mu.Lock()
		completion = cr
		mu.Unlock()
	}()
	go func() {
		defer wg.Done()
		msgs, _ := client.GetUnreadMessages()
		mu.Lock()
		messages = msgs
		mu.Unlock()
	}()
	wg.Wait()

	if fetchErr != nil {
		if !tryRelogin() {
			fmt.Println(errorStyle.Render("x Sessao expirada. Execute 'supaco' para fazer login."))
			os.Exit(1)
		}
		// Retry após relogin
		academic, _ = client.GetAcademicData()
		periods, _ = client.GetPeriods()
	}

	semestre := api.LatestSemester(periods)
	latest := api.LatestPeriod(periods)

	// Fase 2: diários + boletim em paralelo
	var diaries []api.Diary
	if semestre != "" && latest != nil {
		var wg2 sync.WaitGroup
		var diariesResult []api.Diary
		var boletimResult []api.BoletimEntry
		wg2.Add(2)
		go func() {
			defer wg2.Done()
			d, _ := client.GetDiaries(semestre)
			mu.Lock()
			diariesResult = d
			mu.Unlock()
		}()
		go func() {
			defer wg2.Done()
			b, _ := client.GetBoletim(latest.AnoLetivo, latest.PeriodoLetivo)
			mu.Lock()
			boletimResult = b
			mu.Unlock()
		}()
		wg2.Wait()
		diaries = api.MergeBoletim(diariesResult, boletimResult)
	} else if semestre != "" {
		diaries, _ = client.GetDiaries(semestre)
	}

	// Salva cache para próxima execução
	cache.Save(&cache.Cache{
		Academic:   academic,
		Diaries:    diaries,
		Completion: completion,
		Messages:   messages,
		Semestre:   semestre,
	})

	renderQuick(cmd, diaries, academic, messages, completion, semestre, cfg.Matricula)
}

func renderQuick(cmd string, diaries []api.Diary, academic *api.AcademicData, messages *api.MessagesResponse, completion *api.CompletionReqs, semestre, matricula string) {
	switch cmd {
	case "hoje":
		fmt.Println(ui.QuickToday(diaries, semestre))
	case "semana":
		fmt.Println(ui.QuickWeek(diaries, semestre))
	case "faltas":
		fmt.Println(ui.QuickFaltas(diaries, semestre))
	case "notas":
		fmt.Println(ui.QuickNotas(diaries, academic, semestre))
	case "status":
		fmt.Println(ui.QuickStatus(diaries, academic, messages, semestre, matricula))
	case "perfil":
		fmt.Println(ui.QuickPerfil(academic, completion, matricula, semestre))
	case "msgs":
		fmt.Println(ui.QuickMsgs(messages, semestre))
	}
}

func printHelp() {
	purple := lipgloss.Color("#7C3AED")
	cyan := lipgloss.Color("#06B6D4")
	white := lipgloss.Color("#F8FAFC")
	muted := lipgloss.Color("#94A3B8")

	logo := lipgloss.NewStyle().Foreground(purple).Bold(true).Render(
		"  ____  _   _ ____   _    ____ ___\n" +
			" / ___|| | | |  _ \\/ \\  / ___/ _ \\\n" +
			" \\___ \\| | | | |_) / _ \\| |  | | | |\n" +
			"  ___) | |_| |  __/ ___ \\ |__| |_| |\n" +
			" |____/ \\___/|_| /_/   \\_\\____\\___/",
	)
	sub := lipgloss.NewStyle().Foreground(lipgloss.Color("#8B5CF6")).Render("         CLI do SUAP · IFRN")

	cmdStyle := lipgloss.NewStyle().Foreground(cyan).Bold(true)
	descStyle := lipgloss.NewStyle().Foreground(white)
	mutedStyle := lipgloss.NewStyle().Foreground(muted)

	fmt.Println(logo)
	fmt.Println(sub)
	fmt.Println()
	fmt.Println(lipgloss.NewStyle().Foreground(white).Bold(true).Render("Uso:"))
	fmt.Printf("  %s %s\n\n", cmdStyle.Render("supaco"), mutedStyle.Render("[comando]"))
	fmt.Println(lipgloss.NewStyle().Foreground(white).Bold(true).Render("Comandos:"))
	cmds := [][]string{
		{"          ", "Abre o painel interativo (TUI)"},
		{"hoje      ", "Aulas de hoje"},
		{"semana    ", "Grade da semana"},
		{"faltas    ", "Frequencia e limite de faltas"},
		{"notas     ", "Notas e medias do semestre"},
		{"status    ", "Resumo rapido (IRA, hoje, alertas)"},
		{"perfil    ", "Perfil academico e progresso do curso"},
		{"msgs      ", "Mensagens nao lidas"},
	}
	for _, c := range cmds {
		fmt.Printf("  %s  %s\n", cmdStyle.Render(c[0]), descStyle.Render(c[1]))
	}
	fmt.Println()
	fmt.Println(mutedStyle.Render("  Sem comando, abre o painel completo. Credenciais salvas em ~/.config/supaco/config.json"))
}
