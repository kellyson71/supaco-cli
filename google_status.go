package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

// runGoogleStatus: diagnóstico da conexão com o Google (token, escopos, rede e monitor).
func runGoogleStatus(cfg *config.Config) {
	row := func(ok bool, label, detail string) {
		mark := okStyle.Render("✓")
		if !ok {
			mark = errStyle.Render("✗")
		}
		fmt.Printf("  %s %-14s %s\n", mark, label, detail)
	}
	warn := func(label, detail string) {
		fmt.Printf("  %s %-14s %s\n", warnStyle.Render("!"), label, detail)
	}
	fmt.Println()
	fmt.Println("  " + cmdStyle.Render("Google Classroom"))

	id, _ := cfg.GoogleClient()
	if id == "" {
		row(false, "App OAuth", "sem client ID: rode supaco google config <id> <secret>")
		return
	}
	row(true, "App OAuth", id[:min(12, len(id))]+"…")
	if !cfg.GoogleLinked() {
		row(false, "Conta", "nenhuma conectada: rode supaco google login")
		return
	}

	cls := data.New(cfg).Classroom
	access, err := cls.AccessToken()
	switch {
	case errors.Is(err, api.ErrClassroomAuth):
		row(false, "Sessão", "o Google recusou o refresh token: rode supaco google login")
		hintTestMode(cfg)
		return
	case err != nil:
		row(false, "Sessão", err.Error())
		netLine()
		return
	}
	cur, _ := config.Load()
	row(true, "Sessão", "refresh token aceito · acesso válido até "+cur.GoogleExpiry.Format("15:04"))

	scopes, _, err := api.TokenInfo(access)
	if err != nil {
		warn("Escopos", err.Error())
	} else {
		need := map[string]string{
			"classroom.courses.readonly":                "turmas",
			"classroom.coursework.me.readonly":          "atividades e notas",
			"classroom.student-submissions.me.readonly": "atividades e notas",
			"drive.readonly":                            "anexos do Drive",
		}
		have := map[string]bool{}
		for _, s := range scopes {
			have[strings.TrimPrefix(s, "https://www.googleapis.com/auth/")] = true
		}
		var missing []string
		for scope, what := range need {
			if !have[scope] && !(scope == "classroom.coursework.me.readonly" && have["classroom.student-submissions.me.readonly"]) &&
				!(scope == "classroom.student-submissions.me.readonly" && have["classroom.coursework.me.readonly"]) {
				missing = append(missing, what)
			}
		}
		if len(missing) == 0 {
			row(true, "Escopos", fmt.Sprintf("%d autorizados (turmas, atividades, notas, anexos)", len(scopes)))
		} else {
			row(false, "Escopos", "faltam: "+strings.Join(missing, ", ")+" — rode supaco google login")
		}
	}
	if courses, err := cls.Courses(); err == nil {
		row(true, "Classroom", fmt.Sprintf("%d turmas ativas", len(courses)))
	} else {
		row(false, "Classroom", err.Error())
	}
	netLine()
	hintTestMode(cfg)

	st := watch.Load()
	switch {
	case st.DaemonPID == 0:
		warn("Monitor", "parado: supaco vigiar service install")
	case st.LastSync.IsZero():
		warn("Monitor", "rodando, ainda sem verificação")
	default:
		detail := "última verificação " + st.LastSync.Format("02/01 15:04")
		if st.LastError != "" {
			detail += " · erro: " + st.LastError
		}
		row(st.LastError == "", "Monitor", detail)
	}
	fmt.Println()
}

func netLine() {
	if api.ForcedTLS12() {
		warn := warnStyle.Render("!")
		fmt.Printf("  %s %-14s %s\n", warn, "Rede", "a rede derruba TLS 1.3 com o Google; usando TLS 1.2 (funciona normal)")
	} else {
		fmt.Printf("  %s %-14s %s\n", okStyle.Render("✓"), "Rede", "TLS normal")
	}
}

// hintTestMode lembra que app OAuth em modo "Teste" perde o refresh token 7 dias após o login.
func hintTestMode(cfg *config.Config) {
	if cfg.GoogleLinkedAt.IsZero() {
		fmt.Printf("  %s %-14s %s\n", warnStyle.Render("!"), "Validade", "data do último login desconhecida; se o app estiver em \"Teste\", a sessão cai 7 dias após o login")
		return
	}
	limit := cfg.GoogleLinkedAt.Add(7 * 24 * time.Hour)
	if time.Now().Before(limit) {
		fmt.Printf("  %s %-14s %s\n", warnStyle.Render("!"), "Validade", "se o app estiver em \"Teste\", a sessão cai em "+limit.Format("02/01 15:04")+" (publique como \"Em produção\" para não cair)")
	} else {
		fmt.Printf("  %s %-14s %s\n", okStyle.Render("✓"), "Validade", "passou de 7 dias desde o login: o app não está em modo Teste")
	}
}
