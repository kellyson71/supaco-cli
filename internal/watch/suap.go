package watch

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
)

const (
	// EvSuapGrade: nota nova (ou alterada) no boletim do SUAP.
	EvSuapGrade = "suap_grade"
	// EvSuapMessage: mensagem nova na caixa do SUAP.
	EvSuapMessage = "suap_message"
	// EvClassCancel: mensagem do SUAP avisando que uma aula não vai acontecer.
	EvClassCancel = "class_cancel"
)

// cancelRe reconhece os jeitos comuns de avisar que não haverá aula.
var cancelRe = regexp.MustCompile(`(?i)(aula[s]?\s+(cancelad|suspens|adiad)|(cancelad|suspens)[ao]s?\s+(a|as)?\s*aula|n[ãa]o\s+(haver[áa]|teremos|vai\s+ter)\s+aula|sem\s+aula|aula\s+remarcad|reposi[çc][ãa]o\s+de\s+aula)`)

// IsClassCancel diz se o assunto de uma mensagem fala de aula cancelada, suspensa ou remarcada.
func IsClassCancel(text string) bool { return cancelRe.MatchString(text) }

// suapRead é o que o monitor tira do SUAP a cada ciclo.
type suapRead struct {
	grades, labels map[string]string
	messages       []api.Message
	msgsOK         bool
}

// readSuap lê boletim e mensagens (respeitando o cache do SUAP). Sem login ou sem rede,
// devolve vazio e nada muda.
func readSuap(cfg *config.Config) suapRead {
	var r suapRead
	if cfg.Matricula == "" || (cfg.AccessToken == "" && cfg.Senha == "") {
		return r
	}
	svc := data.New(cfg)
	// perfil e requisitos têm validade de um dia no cache: sem o painel aberto, só o monitor os renova
	snap, err := svc.RefreshOf(false, data.ResDiaries|data.ResBoletim|data.ResAcademic|data.ResCompletion|data.ResMessages|data.ResLessons)
	if err != nil || snap == nil {
		return r
	}
	if snap.Messages != nil {
		r.messages, r.msgsOK = snap.Messages.Results, true
	}
	if len(snap.Diaries) == 0 {
		return r
	}
	r.grades, r.labels = map[string]string{}, map[string]string{}
	for _, d := range snap.Diaries {
		if d.Boletim == nil {
			continue
		}
		for i, g := range d.Boletim.Etapas() {
			if g == nil {
				continue
			}
			key := fmt.Sprintf("%d:N%d", d.ID, i+1)
			r.grades[key] = strconv.FormatFloat(*g, 'f', -1, 64)
			r.labels[key] = fmt.Sprintf("%s · N%d: %s/100", d.Nome(), i+1, r.grades[key])
		}
		if f := d.Boletim.NotaAvaliacaoFinal.Nota; f.OK {
			key := fmt.Sprintf("%d:final", d.ID)
			r.grades[key] = strconv.FormatFloat(f.V, 'f', -1, 64)
			r.labels[key] = fmt.Sprintf("%s · prova final: %s/100", d.Nome(), r.grades[key])
		}
	}
	return r
}

// applySuap compara com o que já se conhecia; na primeira leitura só anota.
func applySuap(st *State, r suapRead) {
	if r.grades != nil {
		known := st.SuapGrades != nil
		for key, v := range r.grades {
			if known && st.SuapGrades[key] != v {
				st.push(EvSuapGrade, "", "Nota nova no SUAP", r.labels[key])
			}
		}
		st.SuapGrades = r.grades
	}
	if r.msgsOK {
		known := st.SuapMsgsRead
		seen := map[int]bool{}
		for _, id := range st.SuapMsgs {
			seen[id] = true
		}
		for _, m := range r.messages {
			if seen[m.ID] {
				continue
			}
			if known {
				sub := strings.TrimSpace(m.Assunto)
				if m.Remetente != "" {
					sub += " · " + m.Remetente
				}
				if IsClassCancel(m.Assunto) {
					st.push(EvClassCancel, "", "Aula cancelada", sub)
				} else {
					st.push(EvSuapMessage, "", "Mensagem nova no SUAP", sub)
				}
			}
			st.SuapMsgs = append(st.SuapMsgs, m.ID)
		}
		st.SuapMsgsRead = true
		if len(st.SuapMsgs) > 200 {
			st.SuapMsgs = st.SuapMsgs[len(st.SuapMsgs)-200:]
		}
	}
}
