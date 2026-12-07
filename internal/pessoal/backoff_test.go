package pessoal

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/config"
)

// O painel fora do ar (Blob suspenso) não pode receber um upload por arquivo a cada ciclo.
func TestUploadStopsWhenPanelIsDown(t *testing.T) {
	t.Setenv("SUPACO_DIR", t.TempDir())
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(20 * time.Millisecond)
		http.Error(w, "Internal Server Error", 500)
	}))
	defer srv.Close()
	t.Setenv("SUPACO_PESSOAL_URL", srv.URL)

	repo := t.TempDir()
	var list []File
	for i := 0; i < 30; i++ {
		p := fmt.Sprintf("%s/arquivo%02d.txt", ai.DeliverDir, i)
		local := filepath.Join(repo, "atv", filepath.FromSlash(p))
		_ = os.MkdirAll(filepath.Dir(local), 0o755)
		_ = os.WriteFile(local, []byte("x"), 0o644)
		list = append(list, File{Path: p, Size: 1, Mod: int64(i)})
	}
	runs := map[string]*ai.AutoTaskRecord{"t1": {RepoDir: repo, Folder: "atv"}}
	err := uploadFiles(&config.Config{}, "tok", runs, map[string][]File{"t1": list})
	if !serverDown(err) {
		t.Fatalf("esperava erro de painel fora do ar, veio %v", err)
	}
	if n := hits.Load(); n > 4 {
		t.Fatalf("tentou %d uploads com o painel fora do ar; no máximo os 4 que já estavam em andamento", n)
	}
}

func TestBackoffDoublesUntilOneHour(t *testing.T) {
	b := &backoff{delay: map[string]time.Duration{}, until: map[string]time.Time{}}
	if b.wait("x") != 0 {
		t.Fatal("sem falha não deveria esperar")
	}
	want := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute}
	for _, w := range want {
		if got := b.fail("x"); got != w {
			t.Fatalf("espera %s, esperava %s", got, w)
		}
	}
	for i := 0; i < 10; i++ {
		b.fail("x")
	}
	if got := b.fail("x"); got != time.Hour {
		t.Fatalf("teto deveria ser 1 h, veio %s", got)
	}
	if b.wait("x") == 0 {
		t.Fatal("deveria estar esperando")
	}
	b.ok("x")
	if b.wait("x") != 0 {
		t.Fatal("sucesso deveria zerar a espera")
	}
}

func TestFileProblemIsNotPanelDown(t *testing.T) {
	if serverDown(&httpError{Status: 413}) || serverDown(&httpError{Status: 400}) {
		t.Fatal("arquivo grande/inválido é problema do arquivo, não do painel")
	}
	if !serverDown(&httpError{Status: 500}) || !serverDown(&commandHTTPError{Status: 503}) || !serverDown(&httpError{Status: 429}) {
		t.Fatal("5xx e 429 são o painel fora do ar")
	}
}
