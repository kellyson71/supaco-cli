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
	if next != "atv03-introducao-ao-django" {
		t.Errorf("next = %s, esperado atv03-introducao-ao-django (nome curto, numeração seguida)", next)
	}
}

// Com os dois repositórios presentes, "DSW" e "Projeto Integrador - DSW" não podem trocar de
// lugar. A ordem do map é sorteada a cada iteração, então repete para pegar o acaso.
func TestFindCourseRepoDSWvsProjetoIntegrador(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	githubDir := filepath.Join(tmp, "Documentos", "Github")
	dsw := filepath.Join(githubDir, "Desenvolvimento-de-Sistemas-Web")
	pi := filepath.Join(githubDir, "projeto-integrador")
	_ = os.MkdirAll(dsw, 0755)
	_ = os.MkdirAll(pi, 0755)

	casos := map[string]string{
		"DSW":                             dsw,
		"Desenvolvimento de Sistemas Web": dsw,
		"Projeto Integrador - DSW":        pi,
		"Projeto Integrador":              pi,
	}
	for i := 0; i < 200; i++ {
		for curso, want := range casos {
			if got, _ := FindCourseRepo(curso, "Formularios - Parte 2"); got != want {
				t.Fatalf("FindCourseRepo(%q) = %s, esperado %s", curso, got, want)
			}
		}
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
	if !strings.Contains(prompt, "Pergunte ao estudante só o que só ele sabe") || !strings.Contains(prompt, "AskUserQuestion") {
		t.Error("prompt de background deve limitar as perguntas ao que só o estudante sabe, pela AskUserQuestion")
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
	t.Setenv("SUPACO_DIR", tmp)

	if GetAutoRecord("task-123") != nil {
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

	if !GetAutoRecord("task-123").Active() {
		t.Error("esperado task-123 estar como running")
	}

	loaded := GetAutoRecord("task-123")
	if loaded == nil || loaded.Title != "FK INSERT" {
		t.Errorf("registro carregado incorreto: %+v", loaded)
	}
}

// Retomar usa a sessão registrada; sem ela, abre uma conversa nova na pasta da atividade.
func TestResumeCmd(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "ATV-001-Teste"), 0755); err != nil {
		t.Fatal(err)
	}
	Model = "claude-sonnet-5-5"

	cmd, err := ResumeCmd(&AutoTaskRecord{RepoDir: repo, Folder: "ATV-001-Teste", SessionID: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(cmd.Args[1:], " ")
	if args != "--dangerously-skip-permissions --model claude-sonnet-5-5 --resume abc" || cmd.Dir != repo {
		t.Errorf("com sessão: args=%q dir=%q", args, cmd.Dir)
	}

	cmd, err = ResumeCmd(&AutoTaskRecord{RepoDir: repo, Folder: "ATV-001-Teste"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(cmd.Args, " "), "--resume") || cmd.Dir != filepath.Join(repo, "ATV-001-Teste") {
		t.Errorf("sem sessão: args=%q dir=%q", cmd.Args, cmd.Dir)
	}

	if _, err := ResumeCmd(&AutoTaskRecord{}); err == nil {
		t.Error("registro sem pasta deveria dar erro")
	}
	if id := newSessionID(); len(id) != 36 || id[14] != '4' {
		t.Errorf("sessão não é um UUID v4: %q", id)
	}
}

// A transcrição mostra só o começo do que cada ferramenta devolve.
func TestResultPreview(t *testing.T) {
	if got := resultPreview([]byte(`"ok"`)); got != "  ⎿ ok" {
		t.Errorf("texto simples: %q", got)
	}
	long := resultPreview([]byte(`[{"type":"text","text":"a\nb\n\nc\nd\ne\nf"}]`))
	if want := "  ⎿ a\n  ⎿ b\n  ⎿ c\n  ⎿ d\n  ⎿ … mais 2 linha(s)"; long != want {
		t.Errorf("saída longa:\n%q\nesperado:\n%q", long, want)
	}
	if got := resultPreview([]byte(`[{"type":"image"}]`)); got != "" {
		t.Errorf("sem texto deveria ficar vazio: %q", got)
	}
	if step := describeStep("Bash", map[string]interface{}{"command": strings.Repeat("x", 100)}, false); len([]rune(step)) > 50 {
		t.Errorf("passo da ilha passou do tamanho: %d", len([]rune(step)))
	}
}

// O conteúdo de entrega/ decide o caminho: documento é anexado, código vai por link.
func TestDeliveryPlan(t *testing.T) {
	repo := t.TempDir()
	write := func(path string) {
		full := filepath.Join(repo, path)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("ATV-001-Doc/entrega/Respostas.pdf")
	write("ATV-001-Doc/trabalho/teste.sql")
	write("ATV-002-Projeto/entrega/app/main.py")
	write("ATV-003-Ambos/entrega/Relatorio.PDF")
	write("ATV-003-Ambos/entrega/src/index.js")
	write("ATV-004-Antiga/solucao.sql")
	write("atv05-novo/README.md")
	write("atv05-novo/app/views.py")
	write("atv05-novo/app/__pycache__/views.cpython-313.pyc")
	write("atv05-novo/db.sqlite3")
	write("atv05-novo/.supaco/trabalho/respostas.md")
	write("atv05-novo/.supaco/anexos/enunciado.pdf")
	write("atv06-lista/Lista - Aluno.pdf")
	write("atv06-lista/.supaco/trabalho/respostas.md")

	cases := []struct {
		folder string
		docs   int
		code   bool
	}{
		{"ATV-001-Doc", 1, false},    // só o PDF: nada de GitHub
		{"ATV-002-Projeto", 0, true}, // só código: link
		{"ATV-003-Ambos", 1, true},   // PDF anexado e link
		{"ATV-004-Antiga", 0, true},  // sem entrega/: a pasta é a entrega
		{"atv05-novo", 0, true},      // código e README; .supaco/, cache e banco ficam fora
		{"atv06-lista", 1, false},    // só o PDF; o rascunho em .supaco/ não conta
	}
	for _, c := range cases {
		docs, code := DeliveryPlan(repo, c.folder)
		if len(docs) != c.docs || code != c.code {
			t.Errorf("%s: docs=%d code=%v, esperado docs=%d code=%v", c.folder, len(docs), code, c.docs, c.code)
		}
	}

	prev := previousActivities(repo, "ATV-003-Ambos")
	if strings.Join(prev, ",") != "ATV-001-Doc,ATV-002-Projeto,ATV-004-Antiga,atv05-novo,atv06-lista" {
		t.Errorf("atividades anteriores: %v", prev)
	}
	if got := Deliverables(repo, "atv05-novo"); len(got) != 2 {
		t.Errorf("entregáveis do modelo novo: %v (esperado README.md e app/views.py)", got)
	}
	prompt := BuildPrompt(api.Task{Title: "Ambos", Course: "X"}, repo, "ATV-003-Ambos")
	if !strings.Contains(prompt, "ATIVIDADES ANTERIORES DESTA DISCIPLINA") || !strings.Contains(prompt, "ATV-001-Doc, ATV-002-Projeto") {
		t.Error("o prompt deve listar as atividades anteriores da matéria")
	}
}

func TestPickChromeProfile(t *testing.T) {
	info := map[string]chromeProfileInfo{
		"Default":   {Name: "Pessoal", UserName: "aluno@gmail.com", HostedDomain: "NO_HOSTED_DOMAIN"},
		"Profile 6": {Name: "Trabalho"},
		"Profile 7": {Name: "escolar.ifrn.edu.br", UserName: "aluno.m@escolar.ifrn.edu.br", HostedDomain: "escolar.ifrn.edu.br"},
	}
	cases := []struct{ hint, email, want string }{
		{"", "aluno.m@academico.ifrn.edu.br", "Profile 7"}, // domínio irmão da escola
		{"", "", "Profile 7"},                              // sem cache do SUAP: a única conta institucional
		{"Trabalho", "aluno.m@academico.ifrn.edu.br", "Profile 6"},
		{"aluno@gmail.com", "", "Default"},
	}
	for _, c := range cases {
		if got := pickChromeProfile(info, c.hint, c.email); got != c.want {
			t.Errorf("pickChromeProfile(%q, %q) = %q, quer %q", c.hint, c.email, got, c.want)
		}
	}
	info["Profile 8"] = chromeProfileInfo{UserName: "x@empresa.com.br", HostedDomain: "empresa.com.br"}
	if got := pickChromeProfile(info, "", ""); got != "" {
		t.Errorf("com duas contas institucionais não deveria chutar, deu %q", got)
	}
}
