package ai

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
)

func TestFindCourseRepo(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	// Cria estrutura simulada em ~/Documentos/Github
	githubDir := filepath.Join(tmp, "Documentos", "Github")
	dswDir := filepath.Join(githubDir, "Desenvolvimento-de-Sistemas-Web")
	_ = os.MkdirAll(filepath.Join(dswDir, "ATV-001-Revisao-Web"), 0755)
	_ = os.MkdirAll(filepath.Join(dswDir, "ATV-002-Revisao-Python"), 0755)

	repoDir, next := FindCourseRepo("DSW", "Atividade Introdução ao Django")
	if repoDir != dswDir {
		t.Errorf("repoDir = %s, esperado %s", repoDir, dswDir)
	}
	if !strings.HasPrefix(next, "ATV-003-") {
		t.Errorf("next = %s, esperado prefixo ATV-003-", next)
	}
}

func TestBuildPrompt(t *testing.T) {
	task := api.Task{
		Title:       "Atividade Introdução ao Django",
		Course:      "DSW",
		Description: "Criar app hello world em django",
		Due:         time.Now().Add(24 * time.Hour),
		Materials: []api.TaskMaterial{
			{Title: "Guia Django", URL: "https://example.com/guia"},
		},
	}
	prompt := BuildPrompt(task, "/home/kellyson/Documentos/Github/DSW", "ATV-004-Introducao-Django")

	if !strings.Contains(prompt, "Kellyson Raphael Medeiros da Silva") {
		t.Error("prompt não contém o nome do estudante")
	}
	if !strings.Contains(prompt, "20251094040030") {
		t.Error("prompt não contém a matrícula")
	}
	if !strings.Contains(prompt, "Atividade Introdução ao Django") {
		t.Error("prompt não contém o título da atividade")
	}
	if !strings.Contains(prompt, "Criar app hello world em django") {
		t.Error("prompt não contém a descrição")
	}
	if !strings.Contains(prompt, "https://example.com/guia") {
		t.Error("prompt não contém o anexo")
	}
	if !strings.Contains(prompt, "ATV-004-Introducao-Django") {
		t.Error("prompt não contém o nome da pasta sequencial")
	}
	if !strings.Contains(prompt, "FAÇA PERGUNTAS diretamente ao usuário") {
		t.Error("prompt não contém a instrução de fazer perguntas")
	}
	if !strings.Contains(prompt, "ANTI-PADRÕES DE IA") {
		t.Error("prompt não contém seção de anti-padrões de IA")
	}
	if !strings.Contains(prompt, "SEM preâmbulos artificiais de IA") {
		t.Error("prompt não contém instrução de proibição de preâmbulos de IA")
	}
	if !strings.Contains(prompt, "SEM conclusões genéricas") {
		t.Error("prompt não contém instrução de proibição de conclusões genéricas")
	}
	if !strings.Contains(prompt, "ELIMINAÇÃO TOTAL DE CLICHÊS") {
		t.Error("prompt não contém instrução de eliminação de clichês")
	}
	if !strings.Contains(prompt, "ZERO menções a inteligência artificial") {
		t.Error("prompt não contém regra de zero menções a IA")
	}
}

func TestFindCourseRepoReuse(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	githubDir := filepath.Join(tmp, "Documentos", "Github")
	dbDir := filepath.Join(githubDir, "banco-de-dados")
	_ = os.MkdirAll(filepath.Join(dbDir, "ATV-001-Fk-Insert-Select"), 0755)

	repoDir, folder := FindCourseRepo("banco de dados", "FK INSERT SELECT")
	if repoDir != dbDir {
		t.Errorf("repoDir = %s, esperado %s", repoDir, dbDir)
	}
	if folder != "ATV-001-Fk-Insert-Select" {
		t.Errorf("esperado reaproveitar ATV-001-Fk-Insert-Select, obteve %s", folder)
	}
}

func TestIsLimitError(t *testing.T) {
	cases := []struct {
		output   string
		expected bool
	}{
		{"You've hit your monthly spend limit · raise it at claude.ai", true},
		{"Rate limit exceeded: 429 Too Many Requests", true},
		{"credit balance is too low", true},
		{"quota exceeded for model", true},
		{"All tests passed successfully!", false},
		{"syntax error on line 42", false},
	}

	for _, c := range cases {
		got := IsLimitError(c.output)
		if got != c.expected {
			t.Errorf("IsLimitError(%q) = %v, esperado %v", c.output, got, c.expected)
		}
	}
}

func TestBuildBackgroundPrompt(t *testing.T) {
	task := api.Task{
		Title:  "Atividade SQL",
		Course: "Banco de Dados",
	}
	prompt := BuildBackgroundPrompt(task, "/fake/repo", "ATV-001-Sql")
	if !strings.Contains(prompt, "AUTÔNOMO EM SEGUNDO PLANO") {
		t.Error("prompt de background deve conter diretriz autônoma em segundo plano")
	}
	if !strings.Contains(prompt, "NÃO faça perguntas interativas") {
		t.Error("prompt de background deve instruir a não fazer perguntas interativas")
	}
	if !strings.Contains(prompt, "ANTI-PADRÕES DE IA") {
		t.Error("prompt de background deve conter seção de anti-padrões de IA")
	}
	if !strings.Contains(prompt, "FORMATAÇÃO NATURAL DE DOCUMENTOS") {
		t.Error("prompt de background deve conter diretrizes de formatação de documentos")
	}
}

func TestAutoState(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	if IsTaskDoneOrRunning("task-123") {
		t.Error("esperado task-123 não estar registrada inicialmente")
	}

	rec := &AutoTaskRecord{
		TaskID:    "task-123",
		Title:     "FK INSERT",
		Course:    "Banco de Dados",
		Status:    StatusRunning,
		ToolUsed:  "claude",
		StartedAt: time.Now(),
	}
	if err := SaveAutoRecord(rec); err != nil {
		t.Fatalf("SaveAutoRecord falhou: %v", err)
	}

	if !IsTaskDoneOrRunning("task-123") {
		t.Error("esperado task-123 estar como running")
	}

	loaded := GetAutoRecord("task-123")
	if loaded == nil || loaded.Title != "FK INSERT" {
		t.Errorf("registro carregado incorreto: %+v", loaded)
	}
}

