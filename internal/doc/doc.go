// Package doc gera o documento de respostas no modelo padrão.
//
// A IA (ou a pessoa) escreve só o conteúdo num Markdown simples; a aparência é sempre a
// mesma e mora aqui: cabeçalho com a logo, respostas numeradas e código numa caixa alinhada
// à esquerda. Nada de cada atividade inventar o próprio gerador de .docx.
package doc

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed assets/ifrn.png
var defaultLogo []byte

// Meta é o que aparece no cabeçalho.
type Meta struct {
	Title     string
	Course    string
	Professor string
	Student   string
}

type kind int

const (
	kHeading kind = iota
	kPara
	kCode
	kList
	kTable
	kImage
	kAnswer
)

// Block é um pedaço do documento (título, parágrafo, código, resposta...).
type Block = block

type block struct {
	kind     kind
	level    int      // título: 1 a 3
	text     string   // parágrafo, título, código, rótulo da resposta
	lang     string   // linguagem do bloco de código
	items    []string // lista
	rows     [][]string
	children []block // corpo de uma resposta
}

var (
	// rótulos de resposta: "1.", "2)", "a)", "1.2", "3.a)"
	reAnswer  = regexp.MustCompile(`^(\d{1,2}(?:\.\d{1,2})?[.)]|\d{1,2}\.[a-zA-Z]\)|[a-zA-Z]\))(?:\s+(.*))?$`)
	reHeading = regexp.MustCompile(`^(#{1,3})\s+(.+)$`)
	reList    = regexp.MustCompile(`^[-*]\s+(.+)$`)
	reImage   = regexp.MustCompile(`^!\[([^\]]*)\]\(([^)]+)\)$`)
	reCode    = regexp.MustCompile("`([^`]+)`")
	reBold    = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reItalic  = regexp.MustCompile(`\*([^*\s][^*]*)\*`)
)

// Parse separa o cabeçalho opcional ("--- chave: valor ---") e quebra o texto em blocos.
func Parse(src string) (Meta, []block) {
	var meta Meta
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")

	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		end := 1
		for end < len(lines) && strings.TrimSpace(lines[end]) != "---" {
			if k, v, ok := strings.Cut(lines[end], ":"); ok {
				v = strings.Trim(strings.TrimSpace(v), `"'`)
				switch strings.ToLower(strings.TrimSpace(k)) {
				case "titulo", "título", "title":
					meta.Title = v
				case "disciplina", "course":
					meta.Course = v
				case "professor", "professora":
					meta.Professor = v
				case "aluno", "aluna", "discente", "student":
					meta.Student = v
				}
			}
			end++
		}
		lines = lines[min(end+1, len(lines)):]
	}

	var (
		top    []block
		answer *block // resposta aberta: os blocos seguintes são o corpo dela
		para   []string
	)
	add := func(b block) {
		if answer != nil {
			answer.children = append(answer.children, b)
		} else {
			top = append(top, b)
		}
	}
	flush := func() {
		if len(para) > 0 {
			add(block{kind: kPara, text: strings.Join(para, " ")})
			para = nil
		}
	}
	closeAnswer := func() {
		flush()
		if answer != nil {
			top = append(top, *answer)
			answer = nil
		}
	}
	// lista e tabela crescem linha a linha: junta com o último bloco do mesmo tipo
	last := func(k kind) *block {
		list := &top
		if answer != nil {
			list = &answer.children
		}
		if n := len(*list); n > 0 && (*list)[n-1].kind == k {
			return &(*list)[n-1]
		}
		return nil
	}

	for i := 0; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], " \t")
		trim := strings.TrimSpace(line)

		if strings.HasPrefix(trim, "```") {
			flush()
			lang := strings.TrimSpace(strings.TrimPrefix(trim, "```"))
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, strings.TrimRight(lines[i], " \t\r"))
			}
			add(block{kind: kCode, lang: lang, text: strings.Join(code, "\n")})
			continue
		}
		switch {
		case trim == "":
			flush()
		case reHeading.MatchString(trim):
			m := reHeading.FindStringSubmatch(trim)
			closeAnswer()
			if len(m[1]) == 1 && meta.Title == "" {
				meta.Title = m[2]
				continue
			}
			top = append(top, block{kind: kHeading, level: len(m[1]), text: m[2]})
		case reAnswer.MatchString(trim):
			m := reAnswer.FindStringSubmatch(trim)
			closeAnswer()
			answer = &block{kind: kAnswer, text: m[1]}
			if m[2] != "" {
				para = append(para, m[2])
			}
		case reImage.MatchString(trim):
			m := reImage.FindStringSubmatch(trim)
			flush()
			add(block{kind: kImage, text: m[2], lang: m[1]})
		case reList.MatchString(trim):
			flush()
			item := reList.FindStringSubmatch(trim)[1]
			if b := last(kList); b != nil {
				b.items = append(b.items, item)
			} else {
				add(block{kind: kList, items: []string{item}})
			}
		case strings.HasPrefix(trim, "|"):
			flush()
			cells := strings.Split(strings.Trim(trim, "|"), "|")
			for j := range cells {
				cells[j] = strings.TrimSpace(cells[j])
			}
			if strings.Trim(strings.Join(cells, ""), "-: ") == "" {
				continue // linha separadora do cabeçalho
			}
			if b := last(kTable); b != nil {
				b.rows = append(b.rows, cells)
			} else {
				add(block{kind: kTable, rows: [][]string{cells}})
			}
		default:
			para = append(para, trim)
		}
	}
	closeAnswer()
	return meta, top
}

func inline(s string) string {
	s = html.EscapeString(s)
	s = reCode.ReplaceAllString(s, "<code>$1</code>")
	s = reBold.ReplaceAllString(s, "<strong>$1</strong>")
	return reItalic.ReplaceAllString(s, "<em>$1</em>")
}

func dataURI(data []byte, name string) string {
	mime := "image/png"
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		mime = "image/jpeg"
	case ".svg":
		mime = "image/svg+xml"
	case ".webp":
		mime = "image/webp"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// renderer escreve os blocos e vai gastando os prints de código na ordem em que aparecem.
type renderer struct {
	sb      strings.Builder
	baseDir string
	shots   []Shot
	next    int
}

// collectCode junta os blocos de código na ordem do documento (é a ordem dos prints).
func collectCode(blocks []block, out *[][2]string) {
	for _, b := range blocks {
		switch b.kind {
		case kCode:
			*out = append(*out, [2]string{b.text, b.lang})
		case kAnswer:
			collectCode(b.children, out)
		}
	}
}

func (r *renderer) code(b block) {
	if r.next < len(r.shots) && r.shots[r.next].URI != "" {
		shot := r.shots[r.next]
		// o print entra como figura, reduzido como quando se cola uma captura no documento
		fmt.Fprintf(&r.sb, `<img class="shot" src="%s" style="width:%dpx" alt="">`+"\n", shot.URI, shot.Width*68/100)
	} else {
		fmt.Fprintf(&r.sb, "<pre>%s</pre>\n", html.EscapeString(b.text))
	}
	r.next++
}

func (r *renderer) blocks(blocks []block) {
	for _, b := range blocks {
		switch b.kind {
		case kHeading:
			fmt.Fprintf(&r.sb, "<h%d>%s</h%d>\n", b.level, inline(b.text), b.level)
		case kPara:
			fmt.Fprintf(&r.sb, "<p>%s</p>\n", inline(b.text))
		case kCode:
			r.code(b)
		case kList:
			r.sb.WriteString("<ul>\n")
			for _, it := range b.items {
				fmt.Fprintf(&r.sb, "<li>%s</li>\n", inline(it))
			}
			r.sb.WriteString("</ul>\n")
		case kTable:
			r.sb.WriteString("<table>\n")
			for _, row := range b.rows {
				r.sb.WriteString("<tr>")
				for _, c := range row {
					fmt.Fprintf(&r.sb, "<td>%s</td>", inline(c))
				}
				r.sb.WriteString("</tr>\n")
			}
			r.sb.WriteString("</table>\n")
		case kImage:
			path := b.text
			if !filepath.IsAbs(path) {
				path = filepath.Join(r.baseDir, path)
			}
			if data, err := os.ReadFile(path); err == nil {
				fmt.Fprintf(&r.sb, `<img src="%s" alt="%s">`+"\n", dataURI(data, path), html.EscapeString(b.lang))
			}
		case kAnswer:
			// como alguém digitaria: "1. resposta" na mesma linha; letras recuadas sob a questão
			class := "ans"
			if c := b.text[0]; (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
				class = "ans sub"
			}
			fmt.Fprintf(&r.sb, `<div class="%s">`+"\n", class)
			rest := b.children
			if len(rest) > 0 && rest[0].kind == kPara {
				fmt.Fprintf(&r.sb, "<p>%s %s</p>\n", html.EscapeString(b.text), inline(rest[0].text))
				rest = rest[1:]
			} else {
				fmt.Fprintf(&r.sb, "<p>%s</p>\n", html.EscapeString(b.text))
			}
			r.blocks(rest)
			r.sb.WriteString("</div>\n")
		}
	}
}

// O modelo imita um documento digitado no Google Docs: fonte serifada 12, margens de 2,54 cm,
// logo à esquerda com título e identificação ao lado, texto justificado e nenhum enfeite.
// A única coisa "pronta" são os prints de código.
const style = `
@page { size: A4; margin: 2.54cm; }
body { font: 12pt/1.25 "Times New Roman", "Liberation Serif", Tinos, serif; color: #000; margin: 0; }
header { display: flex; align-items: flex-start; gap: 0.7cm; margin-bottom: 1.1cm; }
header img { width: 2.5cm; height: auto; flex: none; }
header .id { flex: 1; min-width: 0; padding-top: 0.15cm; }
h1 { font-size: 14pt; font-weight: bold; margin: 0 0 12pt; text-align: left; }
header p { margin: 0; text-align: left; }
h2 { font-size: 12pt; font-weight: bold; margin: 14pt 0 6pt; break-after: avoid; }
h3 { font-size: 12pt; font-weight: bold; font-style: italic; margin: 10pt 0 4pt; break-after: avoid; }
p { margin: 0 0 6pt; text-align: justify; }
.ans { margin-bottom: 8pt; }
.ans > p:first-child { break-after: avoid; }
.ans.sub { margin-left: 1cm; margin-bottom: 2pt; }
img { max-width: 100%; }
img.shot { display: block; margin: 2pt 0 10pt; break-inside: avoid; }
pre { font: 10pt/1.3 "Courier New", "Liberation Mono", monospace; white-space: pre-wrap; overflow-wrap: anywhere; margin: 0 0 8pt; text-align: left; }
code { font-family: inherit; }
ul { margin: 0 0 6pt; padding-left: 1.27cm; }
table { border-collapse: collapse; margin: 4pt 0 10pt; break-inside: avoid; }
td { border: 1px solid #000; padding: 3pt 6pt; }
`

// ExtraCSS entra depois do estilo padrão: é como a pessoa ajusta o modelo (fonte, margens,
// tamanho da logo) sem recompilar. Quem chama lê de documento.css na pasta de dados.
var ExtraCSS string

// HTML monta a página completa no modelo padrão. shots são os prints dos blocos de código,
// na ordem do documento; sem eles o código sai como texto em fonte de máquina.
func HTML(meta Meta, blocks []block, baseDir string, logo []byte, shots []Shot) string {
	r := &renderer{baseDir: baseDir, shots: shots}
	sb := &r.sb
	sb.WriteString("<!doctype html><html lang=\"pt-BR\"><head><meta charset=\"utf-8\">")
	fmt.Fprintf(sb, "<title>%s</title><style>%s%s</style></head><body>\n", html.EscapeString(meta.Title), style, ExtraCSS)

	// logo à esquerda; ao lado, o título e quem fez, para quem e de qual matéria
	sb.WriteString("<header>")
	if len(logo) > 0 {
		fmt.Fprintf(sb, `<img src="%s" alt="">`, dataURI(logo, "logo.png"))
	}
	sb.WriteString(`<div class="id">` + "\n")
	if meta.Title != "" {
		fmt.Fprintf(sb, "<h1>%s</h1>\n", html.EscapeString(meta.Title))
	}
	for _, line := range [][2]string{{"Disciplina", meta.Course}, {"Professor", meta.Professor}, {"Aluno", meta.Student}} {
		if line[1] != "" {
			fmt.Fprintf(sb, "<p>%s: %s</p>\n", line[0], html.EscapeString(line[1]))
		}
	}
	sb.WriteString("</div></header>\n")
	r.blocks(blocks)
	sb.WriteString("</body></html>\n")
	return sb.String()
}

// Render faz o caminho inteiro: fotografa os blocos de código e monta a página.
func Render(meta Meta, blocks []block, baseDir string, logo []byte) string {
	var codes [][2]string
	collectCode(blocks, &codes)
	return HTML(meta, blocks, baseDir, logo, Shots(codes))
}

// Logo devolve a logo do cabeçalho: logo.png na pasta de dados do supaco, ou a do IFRN embutida.
func Logo(dataDir string) []byte {
	if data, err := os.ReadFile(filepath.Join(dataDir, "logo.png")); err == nil {
		return data
	}
	return defaultLogo
}

var browsers = []string{"google-chrome-stable", "google-chrome", "chromium", "chromium-browser", "brave", "microsoft-edge-stable"}

// ToPDF imprime o HTML em PDF com um navegador sem janela (o mesmo motor em qualquer atividade).
// Sem navegador da família Chromium, tenta o LibreOffice.
func ToPDF(page, out string) error {
	tmp, err := os.MkdirTemp("", "supaco-doc-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	src := filepath.Join(tmp, "documento.html")
	if err := os.WriteFile(src, []byte(page), 0600); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		return err
	}

	for _, name := range browsers {
		bin, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		// perfil próprio e descartável: não mexe no navegador que a pessoa tem aberto
		cmd := exec.Command(bin, "--headless=new", "--no-sandbox", "--disable-gpu", "--no-first-run", "--no-pdf-header-footer",
			"--user-data-dir="+filepath.Join(tmp, "perfil"), "--print-to-pdf="+out, "file://"+src)
		if err := cmd.Run(); err == nil {
			if info, statErr := os.Stat(out); statErr == nil && info.Size() > 0 {
				return nil
			}
		}
	}
	if bin, err := exec.LookPath("soffice"); err == nil {
		cmd := exec.Command(bin, "--headless", "--convert-to", "pdf", "--outdir", tmp, src)
		if err := cmd.Run(); err == nil {
			if data, readErr := os.ReadFile(filepath.Join(tmp, "documento.pdf")); readErr == nil {
				return os.WriteFile(out, data, 0644)
			}
		}
	}
	return fmt.Errorf("não achei Chrome, Chromium nem LibreOffice para gerar o PDF")
}
