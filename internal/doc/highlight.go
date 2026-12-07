package doc

import (
	"html"
	"strings"
)

// Cores do tema Dark+ do VS Code: é o editor que o print de código imita.
const (
	colText    = "#d4d4d4"
	colKeyword = "#569cd6"
	colString  = "#ce9178"
	colNumber  = "#b5cea8"
	colComment = "#6a9955"
	colFunc    = "#dcdcaa"
	colType    = "#4ec9b0"
)

type syntax struct {
	keywords   map[string]bool
	types      map[string]bool
	foldCase   bool     // SQL não diferencia maiúsculas
	lineMarks  []string // início de comentário de linha
	blockMarks bool     // aceita /* ... */
	backtick   bool     // crase abre string
}

func set(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

var syntaxes = map[string]*syntax{
	"sql": {
		foldCase: true, lineMarks: []string{"--"}, blockMarks: true,
		keywords: set(`select from where insert into values update set delete create alter drop table column add constraint
			primary key foreign references unique check default not null and or in is like between exists as on join inner
			left right full outer cross group by order having limit offset distinct union all index view database schema
			if cascade restrict begin commit rollback transaction trigger procedure function returns return declare case when
			then else end asc desc with grant revoke to use show describe truncate rename modify change auto_increment
			serial true false`),
		types: set(`int integer bigint smallint tinyint decimal numeric float double real char varchar text date time
			timestamp datetime boolean bool blob json uuid`),
	},
	"python": {
		lineMarks: []string{"#"},
		keywords: set(`def class return if elif else for while in not and or is import from as try except finally raise
			with lambda pass break continue yield global nonlocal assert del async await None True False`),
		types: set(`int str float bool list dict set tuple object bytes`),
	},
	"c-like": {
		lineMarks: []string{"//"}, blockMarks: true, backtick: true,
		keywords: set(`function return if else for while do switch case break continue default new delete class extends
			implements interface import export from const let var public private protected static final void this super
			try catch finally throw throws async await typeof instanceof in of null undefined true false package func
			type struct map range go defer chan select enum abstract`),
		types: set(`int long short byte char float double boolean bool string String number any Integer List Map Set
			ArrayList HashMap Object error`),
	},
	"shell": {
		lineMarks: []string{"#"},
		keywords:  set(`if then else elif fi for in do done while case esac function return export local echo cd exit set`),
	},
}

func syntaxFor(lang string) *syntax {
	switch strings.ToLower(lang) {
	case "sql", "mysql", "postgres", "postgresql", "plsql", "sqlite":
		return syntaxes["sql"]
	case "python", "py":
		return syntaxes["python"]
	case "bash", "sh", "shell", "zsh", "fish":
		return syntaxes["shell"]
	case "", "text", "txt", "plain":
		return nil
	}
	return syntaxes["c-like"]
}

func isWord(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c >= 0x80
}

// Highlight devolve o código em HTML com as cores do tema. Sem linguagem conhecida, só escapa.
func Highlight(code, lang string) string {
	sx := syntaxFor(lang)
	if sx == nil {
		return html.EscapeString(code)
	}
	var sb strings.Builder
	span := func(color, text string) {
		sb.WriteString(`<span style="color:` + color + `">` + html.EscapeString(text) + `</span>`)
	}
	for i := 0; i < len(code); {
		c := code[i]
		rest := code[i:]

		// comentários
		mark := ""
		for _, m := range sx.lineMarks {
			if strings.HasPrefix(rest, m) {
				mark = m
			}
		}
		if mark != "" {
			end := strings.IndexByte(rest, '\n')
			if end < 0 {
				end = len(rest)
			}
			span(colComment, rest[:end])
			i += end
			continue
		}
		if sx.blockMarks && strings.HasPrefix(rest, "/*") {
			end := strings.Index(rest[2:], "*/")
			if end < 0 {
				end = len(rest)
			} else {
				end += 4
			}
			span(colComment, rest[:end])
			i += end
			continue
		}

		switch {
		case c == '\'' || c == '"' || (c == '`' && sx.backtick):
			j := 1
			for j < len(rest) && rest[j] != c && rest[j] != '\n' {
				if rest[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j+1, len(rest))
			span(colString, rest[:j])
			i += j
		case c >= '0' && c <= '9':
			j := 1
			for j < len(rest) && (isWord(rest[j]) || rest[j] == '.') {
				j++
			}
			span(colNumber, rest[:j])
			i += j
		case isWord(c):
			j := 1
			for j < len(rest) && isWord(rest[j]) {
				j++
			}
			word := rest[:j]
			key := word
			if sx.foldCase {
				key = strings.ToLower(word)
			}
			switch {
			case sx.keywords[key]:
				span(colKeyword, word)
			case sx.types[key]:
				span(colType, word)
			case j < len(rest) && rest[j] == '(':
				span(colFunc, word)
			default:
				sb.WriteString(html.EscapeString(word))
			}
			i += j
		default:
			sb.WriteString(html.EscapeString(string(c)))
			i++
		}
	}
	return sb.String()
}
