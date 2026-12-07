package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

// A janela do supaco é uma página servida aqui mesmo, só em 127.0.0.1 e com um token por
// sessão, aberta no Chrome em modo app. As regras continuam no Go; a página só mostra e pede.

//go:embed web/janela
var janelaFS embed.FS

type janelaInfo struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

func janelaInfoPath() string { return filepath.Join(config.Dir(), "janela.json") }

// runJanela abre a janela. O servidor roda num processo próprio, solto do terminal, e acaba
// sozinho quando a última janela fecha.
func runJanela(args []string) {
	if len(args) > 0 && args[0] == "--servir" {
		serveJanela()
		return
	}
	if info := liveJanela(); info != nil {
		openJanelaWindow(info)
		return
	}
	self, _ := os.Executable()
	logf, _ := os.OpenFile(filepath.Join(config.Dir(), "janela.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	cmd := exec.Command(self, "janela", "--servir")
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		os.Exit(1)
	}
	fmt.Println(mutedStyle.Render("Abrindo a janela do supaco…"))
}

// liveJanela devolve o servidor que já está de pé, se houver.
func liveJanela() *janelaInfo {
	raw, err := os.ReadFile(janelaInfoPath())
	if err != nil {
		return nil
	}
	var info janelaInfo
	if json.Unmarshal(raw, &info) != nil || info.Port == 0 {
		return nil
	}
	c := http.Client{Timeout: 800 * time.Millisecond}
	req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/api/ping", info.Port), nil)
	req.Header.Set("X-Supaco-Token", info.Token)
	resp, err := c.Do(req)
	if err != nil {
		return nil
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil
	}
	return &info
}

func chromeBin() string {
	for _, b := range []string{"google-chrome-stable", "google-chrome", "chromium", "chromium-browser", "brave", "microsoft-edge-stable"} {
		if p, err := exec.LookPath(b); err == nil {
			return p
		}
	}
	return ""
}

func openJanelaWindow(info *janelaInfo) {
	// o caminho /supaco/ entra no app_id do Chrome no Wayland (chrome-127.0.0.1__supaco_-Default),
	// que é o que a regra do Hyprland usa; o --class só vale no X11
	url := fmt.Sprintf("http://127.0.0.1:%d/supaco/?t=%s", info.Port, info.Token)
	bin := chromeBin()
	if bin == "" {
		_ = exec.Command("xdg-open", url).Start()
		return
	}
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		if h, err := exec.LookPath("hyprctl"); err == nil {
			_ = exec.Command(h, "eval", `hl.window_rule({ match = { class = "^(supaco-janela|chrome-127\\.0\\.0\\.1__supaco_-.*)$" }, float = true, center = true, size = "(monitor_w*0.72) (monitor_h*0.84)" })`).Run()
		}
	}
	// perfil próprio: não mistura com o Chrome da escola e abre como app, com classe própria
	profile := filepath.Join(config.Dir(), "janela-chrome")
	cmd := exec.Command(bin, "--app="+url, "--user-data-dir="+profile, "--class=supaco-janela",
		"--no-first-run", "--no-default-browser-check", "--window-size=1280,860")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	_ = cmd.Start()
}

func serveJanela() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	info := &janelaInfo{Port: ln.Addr().(*net.TCPAddr).Port, Token: hex.EncodeToString(buf), PID: os.Getpid()}
	raw, _ := json.Marshal(info)
	_ = os.WriteFile(janelaInfoPath(), raw, 0600)
	defer os.Remove(janelaInfoPath())

	srv := &janelaServer{token: info.Token, lastPing: time.Now()}
	web, _ := fs.Sub(janelaFS, "web/janela")
	mux := http.NewServeMux()
	files := http.FileServer(http.FS(web))
	mux.Handle("/", files)
	mux.Handle("/supaco/", http.StripPrefix("/supaco", files))
	mux.HandleFunc("/api/", srv.api)

	go func() {
		// sem notícia da página por 25 s (todas as janelas fechadas), o servidor sai
		for range time.Tick(5 * time.Second) {
			srv.mu.Lock()
			idle := time.Since(srv.lastPing)
			busy := srv.busy
			srv.mu.Unlock()
			if idle > 25*time.Second && busy == 0 {
				os.Remove(janelaInfoPath())
				os.Exit(0)
			}
		}
	}()
	if os.Getenv("SUPACO_JANELA_SEM_JANELA") == "" {
		openJanelaWindow(info)
	}
	_ = http.Serve(ln, mux)
}

type janelaServer struct {
	token    string
	mu       sync.Mutex
	lastPing time.Time
	busy     int // revisões em andamento: não desliga no meio
}

func (s *janelaServer) work(delta int) {
	s.mu.Lock()
	s.busy += delta
	s.lastPing = time.Now()
	s.mu.Unlock()
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (s *janelaServer) api(w http.ResponseWriter, r *http.Request) {
	tok := r.Header.Get("X-Supaco-Token")
	if tok == "" && r.URL.Path == "/api/file" && r.Method == "GET" {
		tok = r.URL.Query().Get("t") // o PDF e a imagem abrem num iframe, que não manda cabeçalho
	}
	if tok != s.token {
		writeErr(w, http.StatusForbidden, "token inválido")
		return
	}
	s.mu.Lock()
	s.lastPing = time.Now()
	s.mu.Unlock()

	path := strings.TrimPrefix(r.URL.Path, "/api/")
	switch {
	case path == "ping":
		writeJSON(w, map[string]bool{"ok": true})
	case path == "data":
		writeJSON(w, deskSnapshot())
	case path == "reviews":
		list := ai.ListReviewEntries()
		if list == nil {
			list = []*ai.ReviewEntry{}
		}
		writeJSON(w, list)
	case path == "config" && r.Method == "GET":
		writeJSON(w, deskConfig())
	case path == "config" && r.Method == "POST":
		var body struct{ Key, Value string }
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			writeErr(w, 400, "pedido inválido")
			return
		}
		if err := deskSet(body.Key, body.Value); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		watch.Publish()
		writeJSON(w, deskConfig())
	case path == "extra" && r.Method == "GET":
		raw, _ := os.ReadFile(ai.ExtraPromptPath())
		writeJSON(w, map[string]string{"text": string(raw), "path": ai.ExtraPromptPath()})
	case path == "extra" && r.Method == "POST":
		var body struct{ Text string }
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			writeErr(w, 400, "pedido inválido")
			return
		}
		if err := os.WriteFile(ai.ExtraPromptPath(), []byte(body.Text), 0644); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case strings.HasPrefix(path, "prompt/"):
		id := strings.TrimPrefix(path, "prompt/")
		it := watch.Load().Tasks[id]
		if it == nil {
			writeErr(w, 404, "atividade não encontrada")
			return
		}
		repo, folder := ai.FindCourseRepo(it.Course, it.Title)
		writeJSON(w, map[string]string{"text": ai.BuildBackgroundPrompt(it.Task, repo, folder)})
	case path == "close" && r.Method == "POST":
		writeJSON(w, map[string]bool{"ok": true})
		go func() {
			time.Sleep(150 * time.Millisecond)
			closeJanelaChrome()
		}()
	case path == "file" && r.Method == "GET":
		serveDeliverFile(w, r)
	case path == "file/open" && r.Method == "POST":
		var body struct{ Task, F string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		p, err := deliverFile(body.Task, body.F)
		if err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		_ = exec.Command("xdg-open", p).Start()
		writeJSON(w, map[string]string{"path": p})
	case path == "action" && r.Method == "POST":
		s.action(w, r)
	case path == "review/adhoc" && r.Method == "POST":
		s.adhoc(w, r)
	case path == "review/rerun" && r.Method == "POST":
		s.rerun(w, r)
	case path == "review/page" && r.Method == "POST":
		var body struct{ Ref string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		e := ai.FindReviewEntry(body.Ref)
		if e == nil {
			writeErr(w, 404, "parecer não encontrado")
			return
		}
		p, err := ai.RenderReviewPage(e)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		_ = exec.Command("xdg-open", p).Start()
		writeJSON(w, map[string]string{"path": p})
	case path == "review/folder" && r.Method == "POST":
		var body struct{ Ref string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		e := ai.FindReviewEntry(body.Ref)
		if e == nil {
			writeErr(w, 404, "parecer não encontrado")
			return
		}
		dir := e.Dir
		if dir == "" && len(e.Inputs.Paths) > 0 {
			dir = e.Inputs.Paths[0]
		}
		if dir == "" {
			writeErr(w, 404, "essa revisão não tem pasta")
			return
		}
		_ = exec.Command("xdg-open", dir).Start()
		writeJSON(w, map[string]string{"path": dir})
	default:
		writeErr(w, 404, "não existe: "+path)
	}
}

// ações permitidas: as mesmas que o supaco faz pelo terminal, nada de comando livre
var janelaActions = map[string]map[string]bool{
	"vigiar": {"sync": true, "agora": true, "live": true, "stop": true, "decidir": true, "retry": true, "classroom": true,
		"nemo": true, "abrir": true, "retomar": true, "restaurar": true, "ignorar": true, "service": true, "revisar": true,
		"responder": true},
	"entregar": nil,
	"google":   {"login": true},
}

func (s *janelaServer) action(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Args []string `json:"args"`
		Wait bool     `json:"wait"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Args) == 0 {
		writeErr(w, 400, "pedido inválido")
		return
	}
	subs, ok := janelaActions[body.Args[0]]
	if !ok || (subs != nil && (len(body.Args) < 2 || !subs[body.Args[1]])) {
		writeErr(w, 403, "ação não permitida")
		return
	}
	self, _ := os.Executable()
	cmd := exec.Command(self, body.Args...)
	if !body.Wait {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		go func() { _ = cmd.Wait() }()
		writeJSON(w, map[string]string{"output": ""})
		return
	}
	s.work(1)
	defer s.work(-1)
	out, err := cmd.CombinedOutput()
	text := stripANSI(strings.TrimSpace(string(out)))
	if err != nil {
		writeErr(w, 500, lastLines(text, 3))
		return
	}
	writeJSON(w, map[string]string{"output": lastLines(text, 3)})
}

// adhoc recebe os arquivos (soltos, de uma pasta ou .zip) e o texto pela página, guarda numa
// pasta temporária e chama o revisor. Leva de 1 a 3 minutos; a página espera.
func (s *janelaServer) adhoc(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeErr(w, 400, "upload inválido: "+err.Error())
		return
	}
	defer r.MultipartForm.RemoveAll()
	up, err := os.MkdirTemp("", "supaco-upload-")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	defer os.RemoveAll(up)

	req := ai.AdhocRequest{Title: r.FormValue("title"), Text: r.FormValue("text")}
	tops := map[string]bool{}
	files := r.MultipartForm.File["files"]
	rels := r.MultipartForm.Value["rel"]
	for i, fh := range files {
		rel := fh.Filename
		if i < len(rels) && rels[i] != "" {
			rel = rels[i]
		}
		rel = filepath.Clean("/" + filepath.FromSlash(rel))[1:] // sem .. nem caminho absoluto
		if rel == "" {
			continue
		}
		dst := filepath.Join(up, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		src, err := fh.Open()
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		out, err := os.Create(dst)
		if err == nil {
			_, err = io.Copy(out, src)
			out.Close()
		}
		src.Close()
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		top := strings.Split(filepath.ToSlash(rel), "/")[0]
		if !tops[top] {
			tops[top] = true
			req.Paths = append(req.Paths, filepath.Join(up, top))
			req.Shown = append(req.Shown, top)
		}
	}
	if id := r.FormValue("enunciado_task"); id != "" {
		req.EnunciadoTask = id
		if req.Enunciado, req.Course, req.EnunciadoDir, err = enunciadoOf(id); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	} else {
		req.Enunciado = r.FormValue("enunciado")
	}
	s.work(1)
	defer s.work(-1)
	e, err := ai.RunAdhocReview(req)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, e)
}

func (s *janelaServer) rerun(w http.ResponseWriter, r *http.Request) {
	var body struct{ Ref string }
	_ = json.NewDecoder(r.Body).Decode(&body)
	prev := ai.FindReviewEntry(body.Ref)
	if prev == nil {
		writeErr(w, 404, "parecer não encontrado")
		return
	}
	s.work(1)
	defer s.work(-1)
	if prev.Source == ai.SourceActivity {
		self, _ := os.Executable()
		out, err := exec.Command(self, "vigiar", "revisar", prev.Inputs.TaskID).CombinedOutput()
		if err != nil {
			writeErr(w, 500, lastLines(stripANSI(string(out)), 2))
			return
		}
		writeJSON(w, map[string]string{"output": lastLines(stripANSI(string(out)), 2)})
		return
	}
	var enun, dir string
	if id := prev.Inputs.EnunciadoTask; id != "" {
		enun, _, dir, _ = enunciadoOf(id)
	}
	e, err := ai.RerunAdhoc(prev, enun, dir)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, e)
}

func stripANSI(s string) string {
	var b strings.Builder
	esc := false
	for _, c := range s {
		switch {
		case esc:
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
				esc = false
			}
		case c == 0x1b:
			esc = true
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

func lastLines(s string, n int) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			keep = append(keep, strings.TrimSpace(l))
		}
	}
	if len(keep) > n {
		keep = keep[len(keep)-n:]
	}
	return strings.Join(keep, " · ")
}

// deliverFile acha um arquivo da entrega de uma atividade, sem sair da pasta dela.
func deliverFile(taskID, rel string) (string, error) {
	rec := ai.GetAutoRecord(taskID)
	if rec == nil || rec.RepoDir == "" {
		return "", fmt.Errorf("atividade sem pasta de trabalho")
	}
	root, err := filepath.EvalSymlinks(ai.ActivityPaths(rec.RepoDir, rec.Folder).Deliver)
	if err != nil {
		return "", fmt.Errorf("pasta da entrega não encontrada")
	}
	p, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return "", fmt.Errorf("arquivo não encontrado")
	}
	if r, err := filepath.Rel(root, p); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("fora da pasta da entrega")
	}
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
		return "", fmt.Errorf("não é um arquivo")
	}
	return p, nil
}

// serveDeliverFile entrega o arquivo como ele é (PDF e imagem abrem direto na janela) ou, com
// as=text, o conteúdo em texto para a página mostrar como código.
func serveDeliverFile(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p, err := deliverFile(q.Get("task"), q.Get("f"))
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	if q.Get("as") != "text" {
		w.Header().Set("Content-Disposition", "inline")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, p)
		return
	}
	const limit = 512 << 10
	f, err := os.Open(p)
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	defer f.Close()
	buf, _ := io.ReadAll(io.LimitReader(f, limit+1))
	truncated := len(buf) > limit
	if truncated {
		buf = buf[:limit]
	}
	head := buf
	if len(head) > 8000 {
		head = head[:8000]
	}
	binary := strings.ContainsRune(string(head), 0) || !utf8.Valid(trimPartialRune(head))
	out := map[string]interface{}{"binary": binary, "truncated": truncated}
	if !binary {
		out["text"] = string(buf)
	}
	writeJSON(w, out)
}

// trimPartialRune corta um caractere UTF-8 que ficou pela metade no fim do pedaço lido.
func trimPartialRune(b []byte) []byte {
	for i := 0; i < 3 && len(b) > 0; i++ {
		if utf8.Valid(b) {
			return b
		}
		b = b[:len(b)-1]
	}
	return b
}

// closeJanelaChrome encerra o Chrome da janela: só o processo principal do perfil próprio dela,
// que não é usado por mais nada. O servidor sai sozinho quando os pings param.
func closeJanelaChrome() {
	profile := "--user-data-dir=" + filepath.Join(config.Dir(), "janela-chrome")
	procs, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, f := range procs {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		main, mine := true, false
		for _, a := range args {
			if a == profile {
				mine = true
			}
			if strings.HasPrefix(a, "--type=") {
				main = false
			}
		}
		if mine && main {
			var pid int
			if _, err := fmt.Sscanf(filepath.Base(filepath.Dir(f)), "%d", &pid); err == nil && pid != os.Getpid() {
				_ = syscall.Kill(pid, syscall.SIGTERM)
			}
		}
	}
}
