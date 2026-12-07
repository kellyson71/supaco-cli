package ai

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Decisões. A IA resolve sozinha, mas há escolhas que só a pessoa sabe fazer: o que depende do
// professor, da turma, do combinado em sala. No fim da resolução ela deixa em decisoes.md um
// resumo do que a atividade pede, o caminho que seguiu e essas perguntas. Antes de enviar, a
// conversa é reaberta com elas (e com o parecer do revisor), e o que for respondido é aplicado.

// DecisionsPath é o arquivo de decisões da atividade (fora da entrega).
func DecisionsPath(repoDir, folder string) string {
	p := ActivityPaths(repoDir, folder)
	if p.Legacy {
		return filepath.Join(p.Work, "decisoes.md")
	}
	return filepath.Join(filepath.Dir(p.Work), "decisoes.md")
}

var reQuestionLine = regexp.MustCompile(`^\s*\d+[.)]\s+\S`)

// PendingDecisions conta as perguntas ainda sem resposta (as linhas numeradas depois de PERGUNTAS).
func PendingDecisions(repoDir, folder string) int {
	raw, err := os.ReadFile(DecisionsPath(repoDir, folder))
	if err != nil {
		return 0
	}
	n, in := 0, false
	for _, line := range strings.Split(string(raw), "\n") {
		t := strings.TrimSpace(line)
		if strings.EqualFold(strings.Trim(t, "#: "), "perguntas") {
			in = true
			continue
		}
		if in && t != "" && strings.ToUpper(t) == t && !reQuestionLine.MatchString(t) && len(t) > 3 {
			in = false // começou outra seção em maiúsculas
		}
		if in && reQuestionLine.MatchString(t) {
			n++
		}
	}
	return n
}

// decisionsDirective vai no fim do prompt de quem resolve.
func decisionsDirective(repoDir, folder string) string {
	path := DecisionsPath(repoDir, folder)
	return "══ AO TERMINAR: DECISÕES PARA O ESTUDANTE ══\n" +
		"Escreva `" + path + "` (fora da entrega; nunca cite este arquivo) neste formato, em texto puro:\n\n" +
		"RESUMO\n<o que a atividade pede, em 2 a 4 linhas>\n\n" +
		"SEGUI\n<as escolhas que você fez e por quê, uma por linha, curtas>\n\n" +
		"PERGUNTAS\n1. <pergunta> | opções: <A> / <B> | fiz: <A>\n\n" +
		"Em PERGUNTAS entra só o que depende do contexto da sala, do professor ou do combinado com a turma e que o enunciado não deixa claro (formato de entrega, se pode usar tal recurso, interpretação ambígua de um item). Nada que você mesmo consiga decidir lendo o enunciado e o material. Sem dúvidas assim, escreva só `nenhuma` embaixo de PERGUNTAS.\n" +
		"Você já deve ter seguido a opção mais provável em cada pergunta (diga qual em \"fiz:\"), para que a entrega funcione mesmo sem resposta.\n"
}

// decisionsPrompt é a primeira mensagem da conversa reaberta antes do envio.
func decisionsPrompt(rec *AutoTaskRecord) string {
	var sb strings.Builder
	sb.WriteString("Vou entregar esta atividade. Antes:\n")
	sb.WriteString("1. Me mostre o RESUMO e o SEGUI de " + DecisionsPath(rec.RepoDir, rec.Folder) + " em poucas linhas.\n")
	if r := rec.Review; r != nil {
		fmt.Fprintf(&sb, "2. O revisor (professor sem contexto) deu: aprovado=%v, suspeita de IA %d/10, \"%s\".", r.Approved, r.Suspicion, r.Summary)
		if len(r.Problems) > 0 {
			sb.WriteString(" Pendências dele: " + strings.Join(r.Problems, "; ") + ".")
		}
		sb.WriteString(" Diga o que ainda vale ajustar.\n")
	}
	sb.WriteString("3. Faça as PERGUNTAS uma de cada vez, com as opções numeradas, e espere minha resposta.\n")
	sb.WriteString("4. Aplique o que eu responder (com commit curto, se mudar a entrega), e no fim troque o bloco PERGUNTAS do arquivo por `nenhuma`. Não faça push nem entregue: depois eu mando enviar.\n")
	return sb.String()
}

// DecideCmd reabre a conversa da resolução já perguntando as decisões pendentes.
func DecideCmd(rec *AutoTaskRecord) (*exec.Cmd, error) {
	cmd, err := ResumeCmd(rec)
	if err != nil {
		return nil, err
	}
	cmd.Args = append(cmd.Args, decisionsPrompt(rec))
	return cmd, nil
}
