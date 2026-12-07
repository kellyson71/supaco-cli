package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kellyson71/supaco-cli/internal/api"
)

func TestContentChecks(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	write := func(rel, body string) {
		full := filepath.Join(repo, rel)
		_ = os.MkdirAll(filepath.Dir(full), 0755)
		_ = os.WriteFile(full, []byte(body), 0644)
	}
	run("init", "-q")
	task := api.Task{Description: "Façam um commit a cada parte concluída (ex.: \"Parte 1: validadores\").\n1.2 Perguntas\na) O form mudou?\nb) Por quê?"}

	write("atv01-x/app/views.py", "# lista os livros\ndef f():\n    return 1\n")
	write("atv01-x/README.md", "## Como rodar\n\npip install django\n")
	run("add", "atv01-x")
	run("commit", "-qm", "tudo")
	got := contentChecks(task, repo, "atv01-x", nil, true)
	text := ""
	for _, i := range got {
		text += i.text + "\n"
	}
	for _, want := range []string{"comentário", "formatação", "como rodar", "commit por parte"} {
		if !strings.Contains(text, want) {
			t.Errorf("faltou acusar %q; achou:\n%s", want, text)
		}
	}

	// do jeito certo: README de respostas em texto puro, sem comentário, um commit por parte
	write("atv01-x/app/views.py", "def f():\n    return 1\n")
	write("atv01-x/README.md", "# Respostas\n\na) Mudou só pra incluir os campos.\nb) Porque o model já valida.\n")
	run("add", "atv01-x")
	run("commit", "-qm", "Parte 2: upload")
	if got := contentChecks(task, repo, "atv01-x", nil, true); len(got) != 0 {
		t.Errorf("entrega certa não deveria ter problema: %+v", got)
	}

	// sem perguntas no enunciado, README não tem razão de existir
	if got := contentChecks(api.Task{Description: "Faça a listagem de livros."}, repo, "atv01-x", nil, true); len(blocking(got)) == 0 {
		t.Error("README sem perguntas nem pedido deveria bloquear")
	}
}
