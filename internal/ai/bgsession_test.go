package ai

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTranscriptTailPump(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	lines := `{"type":"custom-title","customTitle":"x"}
{"type":"assistant","message":{"content":[{"type":"text","text":"Vou ler o enunciado."},{"type":"tool_use","name":"Read","input":{"file_path":"/a/b/enunciado.pdf"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":"linha 1\nlinha 2"}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"AskUserQuestion","input":{"questions":[{"question":"Você apresentou ou assistiu?","options":[{"label":"Apresentei"},{"label":"Assisti"}]}]}}]}}
{"type":"assistant","isApiErrorMessage":true,"message":{"content":[{"type":"text","text":"API Error: rate limit"}]}}
{"type":"assistant","message":{"content":[{"type":"text","text":"pela met`
	if err := os.WriteFile(p, []byte(lines), 0644); err != nil {
		t.Fatal(err)
	}
	tail := &transcriptTail{path: p}
	rec := &AutoTaskRecord{}
	var log bytes.Buffer
	errs, asked := tail.pump(&log, rec)

	if !strings.Contains(log.String(), "Vou ler o enunciado.") || !strings.Contains(log.String(), "→ Lendo a/b/enunciado.pdf") {
		t.Errorf("log sem o texto ou o passo:\n%s", log.String())
	}
	if !strings.Contains(log.String(), "⎿ linha 1") {
		t.Errorf("log sem a saída da ferramenta:\n%s", log.String())
	}
	if strings.Contains(log.String(), "pela met") {
		t.Error("linha incompleta não deve ser lida antes de terminar")
	}
	if len(asked) != 1 || asked[0].Question != "Você apresentou ou assistiu?" || strings.Join(asked[0].Options, "/") != "Apresentei/Assisti" {
		t.Errorf("perguntas erradas: %+v", asked)
	}
	if !IsLimitError(errs) {
		t.Errorf("erro da API deveria contar como limite: %q", errs)
	}
	if rec.Step != "Perguntando a você" {
		t.Errorf("passo atual = %q", rec.Step)
	}

	// o resto da linha chega depois e é lido na próxima vez
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0644)
	_, _ = f.WriteString(`ade"}]}}` + "\n")
	f.Close()
	log.Reset()
	tail.pump(&log, rec)
	if strings.TrimSpace(log.String()) != "pela metade" {
		t.Errorf("segunda leitura = %q", log.String())
	}
}
