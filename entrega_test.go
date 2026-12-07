package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
)

func TestPreflight(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "vazio.pdf")
	fake := filepath.Join(dir, "falso.pdf")
	good := filepath.Join(dir, "ok.pdf")
	_ = os.WriteFile(empty, nil, 0600)
	_ = os.WriteFile(fake, []byte("não sou pdf"), 0600)
	_ = os.WriteFile(good, append([]byte("%PDF-1.7\n"), make([]byte, 4096)...), 0600)

	task := api.Task{Kind: api.KindDoc, Due: time.Now().Add(48 * time.Hour)}
	if bad := blocking(preflight(task, "", "", []string{good}, nil, false)); len(bad) != 0 {
		t.Errorf("PDF válido não pode bloquear: %v", bad)
	}
	if bad := blocking(preflight(task, "", "", []string{empty, fake}, nil, false)); len(bad) != 2 {
		t.Errorf("vazio e falso deveriam bloquear: %v", bad)
	}
	if bad := blocking(preflight(task, "", "", nil, nil, false)); len(bad) != 1 {
		t.Errorf("sem nada para anexar deveria bloquear: %v", bad)
	}
	late := api.Task{Kind: api.KindDoc, Due: time.Now().Add(-time.Hour)}
	issues := preflight(late, "", "", []string{good}, nil, false)
	if len(blocking(issues)) != 0 || len(issues) != 1 {
		t.Errorf("atrasada só avisa: %+v", issues)
	}
}
