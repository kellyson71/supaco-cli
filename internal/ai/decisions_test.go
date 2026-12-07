package ai

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPendingDecisions(t *testing.T) {
	repo := t.TempDir()
	path := DecisionsPath(repo, "atv01-x")
	if filepath.Base(filepath.Dir(path)) != HiddenDir {
		t.Fatalf("decisões fora de .supaco/: %s", path)
	}
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	write := func(s string) { _ = os.WriteFile(path, []byte(s), 0644) }

	write("RESUMO\nfazer o crud\n\nSEGUI\n1. usei sqlite\n\nPERGUNTAS\n1. pode usar bootstrap? | opções: sim / não | fiz: não\n2. entrega por link ou zip? | opções: link / zip | fiz: link\n")
	if n := PendingDecisions(repo, "atv01-x"); n != 2 {
		t.Errorf("esperado 2 perguntas, veio %d", n)
	}
	write("RESUMO\nfazer o crud\n\nPERGUNTAS\nnenhuma\n")
	if n := PendingDecisions(repo, "atv01-x"); n != 0 {
		t.Errorf("respondidas: veio %d", n)
	}
	if n := PendingDecisions(repo, "outra"); n != 0 {
		t.Errorf("sem arquivo: veio %d", n)
	}
}
