package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
)

// Os testes nunca podem ler nem gravar os dados reais em ~/.config/supaco.
func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "supaco-ui-test")
	os.Setenv("SUPACO_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func sample(t *testing.T) *data.Snapshot {
	t.Helper()
	now := time.Now()
	day := []string{"Domingo", "Segunda", "Terça", "Quarta", "Quinta", "Sexta", "Sábado"}[now.Weekday()]
	boletim := `{"codigo_diario":"1","disciplina":"TEC.0017 - Arquitetura de Computadores (NCT)","carga_horaria":60,"carga_horaria_cumprida":30,
	 "numero_faltas":11,"percentual_carga_horaria_frequentada":"81,5","situacao":"Cursando","quantidade_avaliacoes":2,
	 "nota_etapa_1":{"nota":"58,0","faltas":3},"nota_etapa_2":{"nota":null,"faltas":0},"media_disciplina":null,"media_final_disciplina":null}`
	var b api.BoletimEntry
	if err := json.Unmarshal([]byte(boletim), &b); err != nil {
		t.Fatal(err)
	}
	mk := func(id int, name string, start, end string) api.Diary {
		return api.Diary{
			ID:          id,
			Disciplina:  api.DiaryDisciplina{Descricao: name, Sigla: "TEC.0017", CHTotal: 60},
			Professores: []api.Professor{{Nome: "Breno Mauricio de Freitas Viana"}},
			Horarios:    []api.DiaryHorario{{Dia: day, Horario: start + " - " + end}, {Dia: "Quarta", Horario: "08:00 - 09:30"}},
			Local:       &api.DiaryLocal{Sala: "Chave 117 - Sala de Aula 16 (Piso 02) - Bloco 10"},
		}
	}
	d1 := mk(1, "Arquitetura de Computadores", now.Add(-time.Hour).Format("15:04"), now.Add(time.Hour).Format("15:04"))
	d1.Boletim = &b
	d1.Parciais = []api.Partial{{Etapa: 2, Sigla: "A1", Nota: ptr(70)}, {Etapa: 2, Sigla: "A2"}}
	d2 := mk(2, "Banco de Dados com um nome bem comprido para testar truncamento", "20:00", "21:30")
	adj := []api.AppliedShift{
		{Shift: api.Shift{DiaryID: 1, From: 1, To: 2, Missed: 4, Held: 4, Start: "13:00", End: "14:30"}, Name: "Análise e Projeto Orientado a Objetos", Status: "auto", EffStart: "13:00", EffEnd: "14:30"},
		{Shift: api.Shift{DiaryID: 2, From: 3, To: 5, Start: "08:00", End: "09:30"}, Name: "Redes", Status: "confirmed", EffStart: "08:30", EffEnd: "10:00"},
		{Shift: api.Shift{DiaryID: 3, From: 4, To: 1}, Name: "Banco de Dados", Status: "ignored"},
	}
	return &data.Snapshot{
		Adjustments: adj,
		Matricula:   "2024100100001", Semestre: "2025.1", TasksLinked: true,
		Academic:   &api.AcademicData{Curso: "09404 - Tecnologia em ADS (2012) - Campus X", IRA: "81,05", Situacao: "Matriculado", Ingresso: "2024/1"},
		Completion: &api.CompletionReqs{PercentualCumprida: "20.97"},
		Messages:   &api.MessagesResponse{Count: 1, Results: []api.Message{{Assunto: "Aviso", Remetente: "Fulano", Data: "01/10"}}},
		Diaries:    []api.Diary{d1, d2},
		Tasks: []api.Task{
			{Title: "Lista de exercícios 3", Course: "Banco de Dados", Due: now.Add(5 * time.Hour)},
			{Title: "Relatório", Course: "Arquitetura", Due: now.Add(-50 * time.Hour), Late: true},
			{Title: "Projeto final", Course: "Eng. Software", Due: now.AddDate(0, 0, 12)},
		},
		Evaluations: []api.Evaluation{{Tipo: "Prova", Sigla: "A2", Data: now.AddDate(0, 0, 3).Format("2006-01-02"), Diario: "TEC.0017 - Arquitetura de Computadores"}},
		UpdatedAt:   now.Add(-3 * time.Minute),
	}
}

func ptr(v float64) *float64 { return &v }

func TestScreensFitWidth(t *testing.T) {
	s := sample(t)
	views := map[string]func(*data.Snapshot, int) string{
		"status": ViewHome, "hoje": ViewToday, "semana": ViewWeek, "horario": func(s *data.Snapshot, w int) string { return ViewAdjustments(s, w, 0, true) }, "faltas": ViewAbsences, "notas": ViewGrades,
		"atividades": func(s *data.Snapshot, w int) string { o, _ := ViewActivities(s, w, 0); return o },
		"perfil":     ViewProfile, "msgs": ViewMessages,
		"faltar": func(s *data.Snapshot, w int) string { return ViewCanSkip(s, w, 0) },
	}
	for _, w := range []int{60, 80, 100, 120} {
		for cmd, view := range views {
			out := view(s, w)
			for i, line := range strings.Split(out, "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("%s @%d: linha %d com %d colunas: %q", cmd, w, i, lw, line)
				}
			}
		}
	}
}

// go test ./internal/ui -run Demo -v -args -demo  → imprime as telas para conferência visual
func TestDemo(t *testing.T) {
	w := os.Getenv("DEMO_WIDTH")
	if w == "" {
		t.Skip("defina DEMO_WIDTH para ver as telas")
	}
	var width int
	fmt.Sscan(w, &width)
	s := sample(t)
	for _, cmd := range []string{"status", "hoje", "semana", "faltar"} {
		fmt.Println(Quick(cmd, s, width))
	}
}

func TestOutlook(t *testing.T) {
	s := sample(t)
	o := s.Diaries[0].Outlook()
	// N1=58, N2 em aberto com parcial 70 → estimada, mas ainda há etapa "preenchida" por estimativa
	if o.Kind != api.OutlookSecured && o.Kind != api.OutlookNeeds && o.Kind != api.OutlookFinal && o.Kind != api.OutlookPassed {
		t.Fatalf("outlook inesperado: %+v", o)
	}
}

func TestAppNavigation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := &App{screen: screenMain, snap: sample(t), cfg: &config.Config{}}
	a.spinner = spinner.New()
	var m tea.Model = a
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	keys := []string{"2", "3", "4", "5", "6", "down", "down", "up", "o", "7", "8", "9", "m", "z", "z", "1", "right", "left", "G", "g"}
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		if k == "o" {
			continue // abriria o navegador
		}
		m, _ = m.Update(msg)
		view := m.View()
		lines := strings.Split(view, "\n")
		if len(lines) > 30 {
			t.Fatalf("tecla %q: view com %d linhas (altura 30)", k, len(lines))
		}
		for _, l := range lines {
			if lipgloss.Width(l) > 110 {
				t.Fatalf("tecla %q: linha com %d colunas", k, lipgloss.Width(l))
			}
		}
	}
	// terminal pequeno e estreito não pode dar pânico
	m, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 8})
	_ = m.View()
}
