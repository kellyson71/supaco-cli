package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
	"github.com/kellyson71/supaco-cli/internal/doc"
	"github.com/kellyson71/supaco-cli/internal/ui"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

// activityRoot acha a pasta da atividade a partir do arquivo de respostas
// (que mora em trabalho/, ou direto na pasta).
func activityRoot(mdPath string) string {
	dir := filepath.Dir(mdPath)
	if filepath.Base(dir) == ai.WorkDir {
		dir = filepath.Dir(dir)
	}
	if filepath.Base(dir) == ai.HiddenDir { // modelo novo: .supaco/trabalho/respostas.md
		dir = filepath.Dir(dir)
	}
	return dir
}

// docMeta completa o cabeçalho com o que o supaco já sabe: a atividade dona da pasta,
// o professor da turma e o nome salvo no config.
func docMeta(meta doc.Meta, root string, cfg *config.Config) doc.Meta {
	for _, rec := range ai.ListAutoRecords() {
		if rec.RepoDir == "" || filepath.Join(rec.RepoDir, rec.Folder) != root {
			continue
		}
		if meta.Title == "" {
			meta.Title = rec.Title
		}
		if meta.Course == "" {
			meta.Course = rec.Course
		}
		if meta.Professor == "" {
			meta.Professor = rec.Professor
		}
	}
	// professor: o da turma no Classroom; se faltar, o do diário do SUAP
	if meta.Professor == "" && meta.Course != "" {
		for _, cs := range watch.Load().Courses {
			if strings.EqualFold(cs.Name, meta.Course) {
				meta.Professor = cs.Teacher
			}
		}
	}
	if meta.Professor == "" && meta.Course != "" {
		meta.Professor = ui.FindCourseProfessor(meta.Course, data.New(cfg).FromCache().Diaries)
	}
	if meta.Student == "" {
		meta.Student = cfg.Nome
	}
	if meta.Title == "" {
		meta.Title = strings.TrimSuffix(filepath.Base(root), filepath.Ext(root))
	}
	return meta
}

func runDoc(args []string) {
	cfg, _ := config.Load()

	if len(args) >= 2 && (args[0] == "nome" || args[0] == "aluno") {
		name := strings.Join(args[1:], " ")
		config.Update(func(c *config.Config) { c.Nome = name })
		fmt.Println(okStyle.Render("✓ ") + "Nome no cabeçalho dos documentos: " + cmdStyle.Render(name))
		return
	}

	src, out, keepHTML := "", "", false
	for _, a := range args {
		switch {
		case a == "--html":
			keepHTML = true
		case strings.HasSuffix(strings.ToLower(a), ".pdf"):
			out = a
		case !strings.HasPrefix(a, "-"):
			src = a
		}
	}
	if src == "" {
		for _, guess := range []string{filepath.Join(ai.HiddenDir, ai.WorkDir, "respostas.md"), filepath.Join(ai.WorkDir, "respostas.md"), "respostas.md"} {
			if _, err := os.Stat(guess); err == nil {
				src = guess
				break
			}
		}
	}
	if src == "" {
		fmt.Println("uso: supaco doc <respostas.md> [saida.pdf]")
		fmt.Println(mutedStyle.Render("  Gera o PDF de respostas no modelo padrão, na pasta da atividade (entrega/ nas atividades antigas)."))
		fmt.Println(mutedStyle.Render("  supaco doc nome \"Seu Nome\"   define o nome do cabeçalho"))
		os.Exit(1)
	}
	src, _ = filepath.Abs(src)
	raw, err := os.ReadFile(src)
	if err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		os.Exit(1)
	}

	root := activityRoot(src)
	meta, blocks := doc.Parse(string(raw))
	meta = docMeta(meta, root, cfg)
	if css, err := os.ReadFile(filepath.Join(config.Dir(), "documento.css")); err == nil {
		doc.ExtraCSS = string(css)
	}
	page := doc.Render(meta, blocks, filepath.Dir(src), doc.Logo(config.Dir()))

	if out == "" {
		name := meta.Title
		if meta.Student != "" {
			name += " - " + meta.Student
		}
		name = strings.NewReplacer("/", "-", "\\", "-", ":", " -").Replace(name)
		out = filepath.Join(ai.ActivityPaths(root, "").Deliver, name+".pdf")
	}
	out, _ = filepath.Abs(out)
	if keepHTML {
		_ = os.WriteFile(strings.TrimSuffix(out, ".pdf")+".html", []byte(page), 0644)
	}
	if err := doc.ToPDF(page, out); err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		os.Exit(1)
	}
	fmt.Println(okStyle.Render("✓ ") + "PDF gerado: " + cmdStyle.Render(out))
	watch.Publish()
}
