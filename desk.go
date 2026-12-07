package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

// `supaco desk` entrega os dados da janela em JSON (o janela.go usa as mesmas funções). Tudo que é
// regra continua aqui; a janela só mostra e pede. Nada de segredo sai por estes comandos.

// deskTask é o retrato completo de uma atividade para a prévia da janela.
type deskTask struct {
	watch.PubTask
	Professor string   `json:"professor,omitempty"`
	State     string   `json:"state"`           // pending, turned_in, returned
	Group     string   `json:"group"`           // ready, todo, late, archived, ignored, delivered
	Grade     *float64 `json:"grade,omitempty"` // nota lançada
	Handled   int64    `json:"handled,omitempty"`
	Created   int64    `json:"created,omitempty"`
	// Resolução: onde está, o que vai para o professor e o que ficou para trás.
	Dir       string     `json:"dir,omitempty"`
	Files     []string   `json:"files,omitempty"`
	Readme    string     `json:"readme,omitempty"`
	Decisoes  string     `json:"decisoes,omitempty"`
	Review    *ai.Review `json:"review,omitempty"`
	SubmitURL string     `json:"submitUrl,omitempty"`
	OwnRepo   bool       `json:"ownRepo,omitempty"`
}

type deskData struct {
	*watch.Public
	All        []deskTask `json:"all"`
	PromptPath string     `json:"promptPath"`
	Generated  int64      `json:"generated"`
}

func runDesk(args []string) {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "json", "":
		out, _ := json.Marshal(deskSnapshot())
		fmt.Println(string(out))
	case "prompt":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "uso: supaco desk prompt <id>")
			os.Exit(1)
		}
		it := watch.Load().Tasks[args[1]]
		if it == nil {
			fmt.Fprintln(os.Stderr, "atividade não encontrada")
			os.Exit(1)
		}
		repo, folder := ai.FindCourseRepo(it.Course, it.Title)
		fmt.Println(ai.BuildBackgroundPrompt(it.Task, repo, folder))
	case "config":
		out, _ := json.MarshalIndent(deskConfig(), "", "  ")
		fmt.Println(string(out))
	case "set":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "uso: supaco desk set <chave> <valor>")
			os.Exit(1)
		}
		if err := deskSet(args[1], strings.Join(args[2:], " ")); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		watch.Publish()
	case "revisoes":
		list := ai.ListReviewEntries()
		if list == nil {
			list = []*ai.ReviewEntry{}
		}
		out, _ := json.Marshal(list)
		fmt.Println(string(out))
	case "revisar":
		e, err := deskAdhocReview(args[1:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		out, _ := json.Marshal(e)
		fmt.Println(string(out))
	case "pagina":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "uso: supaco desk pagina <chave/id>")
			os.Exit(1)
		}
		e := ai.FindReviewEntry(args[1])
		if e == nil {
			fmt.Fprintln(os.Stderr, "parecer não encontrado")
			os.Exit(1)
		}
		path, err := ai.RenderReviewPage(e)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(path)
	default:
		fmt.Fprintln(os.Stderr, "uso: supaco desk [json|prompt <id>|config|set <chave> <valor>|revisoes|revisar|pagina <chave/id>]")
		os.Exit(1)
	}
}

// deskAdhocReview: supaco desk revisar [--titulo T] [--texto-arquivo F] [--enunciado-tarefa ID]
// [--enunciado-arquivo F] [caminhos...]. Texto e enunciado colados chegam por arquivo, não por
// argumento, para não esbarrar no limite da linha de comando.
func deskAdhocReview(args []string) (*ai.ReviewEntry, error) {
	var req ai.AdhocRequest
	next := func(i *int, flag string) (string, error) {
		*i++
		if *i >= len(args) {
			return "", fmt.Errorf("faltou o valor de %s", flag)
		}
		return args[*i], nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--titulo", "--texto-arquivo", "--enunciado-tarefa", "--enunciado-arquivo":
			v, err := next(&i, a)
			if err != nil {
				return nil, err
			}
			switch a {
			case "--titulo":
				req.Title = v
			case "--texto-arquivo":
				raw, err := os.ReadFile(v)
				if err != nil {
					return nil, fmt.Errorf("não li o texto: %v", err)
				}
				req.Text = string(raw)
			case "--enunciado-arquivo":
				raw, err := os.ReadFile(v)
				if err != nil {
					return nil, fmt.Errorf("não li o enunciado: %v", err)
				}
				req.Enunciado = string(raw)
			case "--enunciado-tarefa":
				req.EnunciadoTask = v
			}
		default:
			req.Paths = append(req.Paths, a)
		}
	}
	if id := req.EnunciadoTask; id != "" {
		var err error
		if req.Enunciado, req.Course, req.EnunciadoDir, err = enunciadoOf(id); err != nil {
			return nil, err
		}
	}
	return ai.RunAdhocReview(req)
}

// enunciadoOf junta o enunciado de uma atividade: título e texto do Classroom, a matéria e a
// pasta de anexos guardados (onde costuma estar o PDF da prova).
func enunciadoOf(id string) (text, course, anexos string, err error) {
	it := watch.Load().Tasks[id]
	rec := ai.GetAutoRecord(id)
	switch {
	case it != nil:
		text, course = it.Title+"\n\n"+it.Description, it.Course
	case rec != nil:
		text, course = rec.Title+"\n\n"+rec.Description, rec.Course
	default:
		return "", "", "", fmt.Errorf("atividade do enunciado não encontrada")
	}
	if rec != nil && rec.RepoDir != "" {
		anexos = ai.ActivityPaths(rec.RepoDir, rec.Folder).Anexos
	}
	return text, course, anexos, nil
}

func msOf(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func readText(path string, limit int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(raw) > limit {
		raw = raw[:limit]
	}
	return string(raw)
}

func deskSnapshot() *deskData {
	pub := watch.Snapshot()
	st := watch.Load()
	runs := map[string]*ai.AutoTaskRecord{}
	for _, rec := range ai.ListAutoRecords() {
		runs[rec.TaskID] = rec
	}
	d := &deskData{Public: pub, PromptPath: ai.ExtraPromptPath(), Generated: time.Now().UnixMilli()}

	enrich := func(p watch.PubTask, group string) deskTask {
		t := deskTask{PubTask: p, Group: group, State: api.StatePending}
		if it := st.Tasks[p.ID]; it != nil {
			t.Professor, t.State, t.Grade = it.Professor, it.State, it.Grade
			t.Handled, t.Created = msOf(it.Handled), msOf(it.Created)
			if t.Professor == "" {
				if cs := st.Courses[it.CourseID]; cs != nil {
					t.Professor = cs.Teacher
				}
			}
		}
		if rec := runs[p.ID]; rec != nil && rec.RepoDir != "" {
			paths := ai.ActivityPaths(rec.RepoDir, rec.Folder)
			t.Dir, t.OwnRepo, t.Review = paths.Root, rec.Folder == "", rec.Review
			for _, f := range ai.Deliverables(rec.RepoDir, rec.Folder) {
				if rel, err := filepath.Rel(paths.Deliver, f); err == nil {
					t.Files = append(t.Files, rel)
				}
				if len(t.Files) == 200 {
					break
				}
			}
			for _, name := range []string{"README.md", "readme.md", "README.txt"} {
				if s := readText(filepath.Join(paths.Deliver, name), 64<<10); s != "" {
					t.Readme = s
					break
				}
			}
			t.Decisoes = readText(ai.DecisionsPath(rec.RepoDir, rec.Folder), 32<<10)
			if url, _, _, _ := ai.GetSubmissionURL(rec.Course, rec.Title, ""); url != "" {
				t.SubmitURL = url
			}
		}
		return t
	}
	now := time.Now()
	for _, p := range pub.Tasks {
		g := "todo"
		switch {
		case p.Ready: // resolvida e com algo para entregar
			g = "ready"
		case p.Due > 0 && p.Due <= now.UnixMilli():
			g = "late"
		}
		d.All = append(d.All, enrich(p, g))
	}
	for _, p := range pub.Archived {
		d.All = append(d.All, enrich(p, "archived"))
	}
	for _, p := range pub.Ignored {
		d.All = append(d.All, enrich(p, "ignored"))
	}
	// entregues: o que o Classroom já mostra como entregue ou devolvido, mais recente primeiro
	var done []*watch.Item
	for _, it := range st.Tasks {
		if it.State == api.StateTurnedIn || it.State == api.StateReturned {
			done = append(done, it)
		}
	}
	sort.Slice(done, func(i, j int) bool {
		a, b := done[i].Handled, done[j].Handled
		if a.Equal(b) {
			return done[i].Due.After(done[j].Due)
		}
		return a.After(b)
	})
	for _, it := range done {
		p := watch.PubTask{
			ID: it.ID, Title: it.Title, Course: it.Course, Description: it.Description, Materials: it.Materials,
			Kind: string(it.Kind), KindLabel: it.Kind.Label(), Due: msOf(it.Due), Link: it.Link, Points: it.MaxPoints,
			Seen: msOf(it.FirstSeen),
		}
		d.All = append(d.All, enrich(p, "delivered"))
	}
	return d
}

// deskConfig: só o que dá para mudar com segurança pela janela (nada de token ou senha).
func deskConfig() map[string]interface{} {
	c, _ := config.Load()
	return map[string]interface{}{
		"auto_resolve":      c.IsAutoResolve(),
		"notify":            c.VigiarNotify,
		"island":            c.VigiarIsland,
		"auto_send":         !c.EntregaNaoAbrir,
		"push":              !c.EntregaSemPush,
		"model":             c.Model(),
		"chrome_profile":    c.ChromeProfile,
		"interval":          c.VigiarInterval,
		"ignore_courses":    strings.Join(c.VigiarIgnoreCourses, ", "),
		"nome":              c.Nome,
		"pessoal_sync":      c.PessoalSync,
		"serio":             c.Serio,
		"chrome_detected":   detectedProfile(c),
		"fallback_hours":    int(ai.FallbackWindow.Hours()),
		"review_rounds":     ai.MaxReviewRounds,
		"extra_prompt_path": ai.ExtraPromptPath(),
	}
}

func detectedProfile(c *config.Config) string {
	_, dir := ai.ClassroomProfile(c)
	return dir
}

func deskSet(key, value string) error {
	b := func() (bool, error) {
		switch strings.ToLower(value) {
		case "1", "true", "on", "sim":
			return true, nil
		case "0", "false", "off", "nao", "não":
			return false, nil
		}
		return false, fmt.Errorf("valor booleano inválido: %q", value)
	}
	var apply func(c *config.Config)
	switch key {
	case "auto_resolve", "notify", "island", "auto_send", "push", "pessoal_sync", "serio":
		v, err := b()
		if err != nil {
			return err
		}
		apply = func(c *config.Config) {
			switch key {
			case "auto_resolve":
				c.VigiarAutoResolve = v
			case "notify":
				c.VigiarNotify = v
			case "island":
				c.VigiarIsland = v
			case "auto_send":
				c.EntregaNaoAbrir = !v
			case "push":
				c.EntregaSemPush = !v
			case "pessoal_sync":
				c.PessoalSync = v
			case "serio":
				c.Serio = v
			}
		}
	case "model":
		apply = func(c *config.Config) { c.ClaudeModel = strings.TrimSpace(value) }
	case "chrome_profile":
		apply = func(c *config.Config) { c.ChromeProfile = strings.TrimSpace(value) }
	case "nome":
		apply = func(c *config.Config) { c.Nome = strings.TrimSpace(value) }
	case "interval":
		if v := strings.TrimSpace(value); v != "" {
			if _, err := time.ParseDuration(v); err != nil {
				return fmt.Errorf("intervalo inválido (use 5m, 10m): %v", err)
			}
		}
		apply = func(c *config.Config) { c.VigiarInterval = strings.TrimSpace(value) }
	case "ignore_courses":
		var list []string
		for _, s := range strings.Split(value, ",") {
			if s = strings.TrimSpace(s); s != "" {
				list = append(list, s)
			}
		}
		apply = func(c *config.Config) { c.VigiarIgnoreCourses = list }
	default:
		return fmt.Errorf("chave desconhecida: %s", key)
	}
	_, err := config.Update(apply)
	return err
}
