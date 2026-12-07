package ai

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SplitRef separa a referência do começo de um item ("Linhas 497-527: texto" → "497–527", "texto").
// Sem referência curta com número, devolve o item inteiro.
func SplitRef(s string) (ref, text string) {
	i := strings.Index(s, ": ")
	if i <= 0 || i > 40 || !strings.ContainsAny(s[:i], "0123456789") {
		return "", s
	}
	ref = s[:i]
	for _, p := range []string{"Linhas ", "linhas ", "Linha ", "linha ", "L"} {
		if strings.HasPrefix(ref, p) && len(ref) > len(p) && ref[len(p)] >= '0' && ref[len(p)] <= '9' {
			ref = ref[len(p):]
			break
		}
	}
	return strings.ReplaceAll(ref, "-", "–"), strings.TrimSpace(s[i+2:])
}

type pageItem struct{ Ref, Text string }

type pageData struct {
	Title, Course, Source, When, Summary, GradeTxt string
	Suspicion                                      int
	Approved, OK, HasGrade                         bool
	Segments                                       []string
	Questions                                      []QuestionNote
	AI, Human, Problems                            []pageItem
	Limit                                          int
}

func items(list []string) []pageItem {
	out := make([]pageItem, 0, len(list))
	for _, s := range list {
		r, t := SplitRef(s)
		out = append(out, pageItem{r, t})
	}
	return out
}

// RenderReviewPage gera um HTML único (sem nada externo além das fontes) com o parecer, para
// mandar a alguém. Fica ao lado do JSON no histórico; devolve o caminho.
func RenderReviewPage(e *ReviewEntry) (string, error) {
	r := e.Review
	d := pageData{
		Title: e.Title, Course: e.Course, Summary: r.Summary, Suspicion: r.Suspicion,
		Approved: r.Approved, OK: r.OK(), Questions: r.Questions, Limit: MaxSuspicion,
		AI: items(r.AISigns), Human: items(r.HumanSigns), Problems: items(r.Problems),
		When: time.UnixMilli(e.When).Format("02/01/2006 15:04"),
	}
	if e.Source == SourceActivity {
		d.Source = "entrega da atividade"
	} else {
		d.Source = "revisão avulsa"
	}
	if r.Grade != nil {
		d.HasGrade = true
		d.GradeTxt = strings.Replace(fmt.Sprintf("%g", *r.Grade), ".", ",", 1)
	}
	for i := 1; i <= 10; i++ {
		switch {
		case i > r.Suspicion:
			d.Segments = append(d.Segments, "")
		case i <= MaxSuspicion:
			d.Segments = append(d.Segments, "ok")
		default:
			d.Segments = append(d.Segments, "hit")
		}
	}
	tpl, err := template.New("p").Funcs(template.FuncMap{
		"qlabel":   func(q interface{}) string { return fmt.Sprintf("Q%v", q) },
		"limitpct": func(n int) int { return n * 10 },
	}).Parse(pageTemplate)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(reviewsDir(), safeKey(e.Key))
	_ = os.MkdirAll(dir, 0755)
	path := filepath.Join(dir, e.ID+".html")
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := tpl.Execute(f, d); err != nil {
		return "", err
	}
	return path, nil
}

const pageTemplate = `<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}} · revisor</title>
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Space+Grotesk:wght@500;700&family=Inter:wght@400;500;600&family=JetBrains+Mono:wght@400;600&display=swap">
<style>
:root{--bg:#f6f7f9;--surface:#fff;--fg:#1b2230;--muted:#5c6576;--line:#e1e4ea;--accent:#2f4fd8;--bad:#c43a2f;--bad-bg:#fbecea;--warn:#a8660a;--warn-bg:#fbf2e2;--good:#2b7a4b;--good-bg:#e7f4ec;--code:#eef0f4;
--fd:"Space Grotesk","Segoe UI",system-ui,sans-serif;--fb:"Inter","Segoe UI",system-ui,sans-serif;--fm:"JetBrains Mono",ui-monospace,Menlo,monospace}
@media (prefers-color-scheme:dark){:root{--bg:#12151c;--surface:#1a1e27;--fg:#e5e8ee;--muted:#9aa3b3;--line:#2b313d;--accent:#8ea3ff;--bad:#ff8a7f;--bad-bg:#3a1f1d;--warn:#f0b45a;--warn-bg:#352a17;--good:#6fd39a;--good-bg:#173226;--code:#232835;color-scheme:dark}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.6 var(--fb);padding:40px max(16px,env(safe-area-inset-left)) 64px}
main{max-width:760px;margin:0 auto;display:flex;flex-direction:column;gap:32px}
h1,h2{font-family:var(--fd);margin:0;text-wrap:balance}h1{font-size:2rem;line-height:1.15}h2{font-size:1.15rem}
.eyebrow{font-family:var(--fm);font-size:.75rem;letter-spacing:.08em;text-transform:uppercase;color:var(--accent)}
header{display:flex;flex-direction:column;gap:8px}.sub{color:var(--muted);font-size:.9rem}
.card{background:var(--surface);border:1px solid var(--line);border-radius:12px;padding:22px;display:flex;flex-direction:column;gap:16px}
.nums{display:flex;gap:32px;flex-wrap:wrap}.lbl{font-size:.72rem;letter-spacing:.06em;text-transform:uppercase;color:var(--muted)}
.big{font-family:var(--fd);font-size:3.2rem;font-weight:700;line-height:1}.big small{font-size:1.1rem;color:var(--muted);font-weight:500}
.g{color:var(--good)}.b{color:var(--bad)}
.pill{align-self:flex-start;font-size:.78rem;font-weight:600;padding:3px 10px;border-radius:99px}.pill.ok{background:var(--good-bg);color:var(--good)}.pill.no{background:var(--bad-bg);color:var(--bad)}
.meter{position:relative;padding-top:20px}.track{display:grid;grid-template-columns:repeat(10,1fr);gap:3px;height:12px}
.track span{background:var(--line);border-radius:2px}.track .ok{background:var(--good);opacity:.55}.track .hit{background:var(--bad)}
.limit{position:absolute;top:0;bottom:18px;border-left:2px dashed var(--fg)}.limit b{position:absolute;top:0;left:6px;font:600 .7rem var(--fm);white-space:nowrap}
.ends{display:flex;justify-content:space-between;font-size:.78rem;color:var(--muted);margin-top:2px}
section{display:flex;flex-direction:column;gap:12px}
.qs{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:10px}
.q{background:var(--surface);border:1px solid var(--line);border-radius:8px;padding:14px;display:flex;flex-direction:column;gap:6px;min-width:0}
.q b{font-family:var(--fd)}.q p{margin:0;font-size:.88rem;color:var(--muted)}
.tag{font-size:.72rem;font-weight:600;padding:2px 8px;border-radius:99px;margin-left:8px}.tag.ok{background:var(--good-bg);color:var(--good)}.tag.part{background:var(--warn-bg);color:var(--warn)}
ul{list-style:none;margin:0;padding:0;display:flex;flex-direction:column;gap:8px}
li{display:grid;grid-template-columns:88px 1fr;gap:12px;padding:12px 14px;background:var(--surface);border:1px solid var(--line);border-radius:8px}
li>div{min-width:0;overflow-wrap:anywhere}
.ln{font:.75rem var(--fm);padding:2px 6px;border-radius:4px;text-align:center;align-self:start}
.ai .ln{background:var(--bad-bg);color:var(--bad)}.hu .ln{background:var(--good-bg);color:var(--good)}.pr .ln{background:var(--warn-bg);color:var(--warn)}
.note{font-size:.85rem;color:var(--muted);border-top:1px solid var(--line);padding-top:16px}
@media (max-width:480px){h1{font-size:1.6rem}li{grid-template-columns:1fr;gap:6px}.ln{justify-self:start}}
</style></head><body><main>
<header><span class="eyebrow">supaco · revisor de atividade</span><h1>{{.Title}}</h1>
<span class="sub">{{if .Course}}{{.Course}} · {{end}}{{.Source}} · {{.When}}</span></header>
<div class="card">
 <div class="nums">
  {{if .HasGrade}}<div><div class="lbl">Nota estimada</div><div class="big g">{{.GradeTxt}}<small>/10</small></div></div>{{end}}
  <div><div class="lbl">Suspeita de IA</div><div class="big {{if gt .Suspicion .Limit}}b{{else}}g{{end}}">{{.Suspicion}}<small>/10</small></div></div>
 </div>
 <span class="pill {{if .OK}}ok{{else}}no{{end}}">{{if .OK}}Pode entregar{{else}}Voltaria para ajuste{{end}}</span>
 {{if .Summary}}<p style="margin:0">{{.Summary}}</p>{{end}}
 <div class="meter"><div class="track">{{range .Segments}}<span class="{{.}}"></span>{{end}}</div>
 <div class="limit" style="left:{{limitpct .Limit}}%"><b>limite {{.Limit}}</b></div>
 <div class="ends"><span>parece aluno</span><span>IA escancarada</span></div></div>
</div>
{{if .Questions}}<section><h2>Questão por questão</h2><div class="qs">{{range .Questions}}
<div class="q"><div><b>{{qlabel .Q}}</b><span class="tag {{if .OK}}ok{{else}}part{{end}}">{{if .OK}}certa{{else}}desconto{{end}}</span></div><p>{{.Note}}</p></div>{{end}}
</div></section>{{end}}
{{if .AI}}<section class="ai"><h2>O que denuncia IA</h2><ul>{{range .AI}}<li><span class="ln">{{if .Ref}}{{.Ref}}{{else}}—{{end}}</span><div>{{.Text}}</div></li>{{end}}</ul></section>{{end}}
{{if .Human}}<section class="hu"><h2>O que parece de gente</h2><ul>{{range .Human}}<li><span class="ln">{{if .Ref}}{{.Ref}}{{else}}—{{end}}</span><div>{{.Text}}</div></li>{{end}}</ul></section>{{end}}
{{if .Problems}}<section class="pr"><h2>Problemas que o professor anotaria</h2><ul>{{range .Problems}}<li><span class="ln">{{if .Ref}}{{.Ref}}{{else}}—{{end}}</span><div>{{.Text}}</div></li>{{end}}</ul></section>{{end}}
<p class="note">A suspeita vai de 0 (parece aluno) a 10 (IA escancarada) e é uma estimativa, não uma prova.</p>
</main></body></html>
`
