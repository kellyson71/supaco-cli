package doc

import (
	"strings"
	"testing"
)

const sample = `---
titulo: FK INSERT SELECT
disciplina: Banco de Dados
---

## Chave estrangeira

1.
` + "```sql\nALTER TABLE fornecedor\n    ADD COLUMN nome VARCHAR(100) NOT NULL;\n```" + `

2. Fica opcional porque nem todo
produto tem fornecedor.

3.
a) Dá erro.
b) Não.

Texto solto depois das respostas.

## Tabela

| id | nome |
|----|------|
| 1  | Ana  |
`

func TestParse(t *testing.T) {
	meta, blocks := Parse(sample)
	if meta.Title != "FK INSERT SELECT" || meta.Course != "Banco de Dados" {
		t.Fatalf("cabeçalho: %+v", meta)
	}

	var labels []string
	for _, b := range blocks {
		if b.kind == kAnswer {
			labels = append(labels, b.text)
		}
	}
	if got := strings.Join(labels, " "); got != "1. 2. 3. a) b)" {
		t.Fatalf("rótulos das respostas: %q", got)
	}

	// 1. tem só o código; 2. junta as linhas quebradas num parágrafo
	first, second := blocks[1], blocks[2]
	if len(first.children) != 1 || first.children[0].kind != kCode || !strings.Contains(first.children[0].text, "    ADD COLUMN") {
		t.Errorf("resposta 1: %+v", first.children)
	}
	if len(second.children) != 1 || second.children[0].text != "Fica opcional porque nem todo produto tem fornecedor." {
		t.Errorf("resposta 2: %+v", second.children)
	}

	last := blocks[len(blocks)-1]
	if last.kind != kTable || len(last.rows) != 2 || last.rows[1][1] != "Ana" {
		t.Errorf("tabela: %+v", last)
	}
}

func TestHTML(t *testing.T) {
	meta, blocks := Parse(sample)
	meta.Student, meta.Professor = "Fulana <de Tal>", "Beltrano"

	// sem print disponível, o código sai como texto simples
	page := HTML(meta, blocks, ".", nil, nil)
	for _, want := range []string{
		"<h1>FK INSERT SELECT</h1>", "<p>Disciplina: Banco de Dados</p>", "<p>Professor: Beltrano</p>",
		"<p>Aluno: Fulana &lt;de Tal&gt;</p>", "<p>2. Fica opcional porque nem todo produto tem fornecedor.</p>",
		`<div class="ans sub">` + "\n<p>a) Dá erro.</p>",
		"<pre>ALTER TABLE fornecedor\n    ADD COLUMN nome VARCHAR(100) NOT NULL;</pre>",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("faltou no HTML: %s", want)
		}
	}
	// o texto é justificado, mas o código nunca: foi o defeito que motivou o modelo
	if !strings.Contains(page, `overflow-wrap: anywhere; margin: 0 0 8pt; text-align: left; }`) {
		t.Error("o código em texto precisa ficar alinhado à esquerda")
	}
	if strings.Index(page, "<h1>") > strings.Index(page, "</header>") {
		t.Error("o título fica no cabeçalho, ao lado da logo")
	}

	// com print, o bloco vira figura
	page = HTML(meta, blocks, ".", nil, []Shot{{URI: "data:image/png;base64,AAAA", Width: 500, Height: 68}})
	if !strings.Contains(page, `<img class="shot" src="data:image/png;base64,AAAA" style="width:340px"`) || strings.Contains(page, "<pre>") {
		t.Error("o print do código não entrou no lugar do texto")
	}
}

func TestHighlight(t *testing.T) {
	got := Highlight("ALTER TABLE t ADD nome VARCHAR(10) DEFAULT 'a'; -- fim", "sql")
	for _, want := range []string{
		`<span style="color:#569cd6">ALTER</span>`, `<span style="color:#4ec9b0">VARCHAR</span>`,
		`<span style="color:#b5cea8">10</span>`, `<span style="color:#ce9178">&#39;a&#39;</span>`,
		`<span style="color:#6a9955">-- fim</span>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("faltou %s em %s", want, got)
		}
	}
	if got := Highlight("a < b", ""); got != "a &lt; b" {
		t.Errorf("sem linguagem só escapa: %q", got)
	}
	if w, h := shotSize("uma\nduas linhas"); h != 2*shotLine+2*shotPad || w != shotMinW {
		t.Errorf("tamanho do print: %dx%d", w, h)
	}
}
