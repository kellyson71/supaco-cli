package watch

import (
	"fmt"
	"strconv"

	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
)

// EvSuapGrade: nota nova (ou alterada) no boletim do SUAP.
const EvSuapGrade = "suap_grade"

// suapGrades lê o boletim (respeitando o cache de 15 min do SUAP) e devolve as notas por
// "diário:etapa". Sem login no SUAP, ou sem rede, devolve nil e nada muda.
func suapGrades(cfg *config.Config) (map[string]string, map[string]string) {
	if cfg.Matricula == "" || (cfg.AccessToken == "" && cfg.Senha == "") {
		return nil, nil
	}
	svc := data.New(cfg)
	// perfil e requisitos têm validade de um dia no cache: sem o painel aberto, só o monitor os renova
	snap, err := svc.RefreshOf(false, data.ResDiaries|data.ResBoletim|data.ResAcademic|data.ResCompletion)
	if err != nil || snap == nil || len(snap.Diaries) == 0 {
		return nil, nil
	}
	grades, labels := map[string]string{}, map[string]string{}
	for _, d := range snap.Diaries {
		if d.Boletim == nil {
			continue
		}
		for i, g := range d.Boletim.Etapas() {
			if g == nil {
				continue
			}
			key := fmt.Sprintf("%d:N%d", d.ID, i+1)
			grades[key] = strconv.FormatFloat(*g, 'f', -1, 64)
			labels[key] = fmt.Sprintf("%s · N%d: %s/100", d.Nome(), i+1, grades[key])
		}
		if f := d.Boletim.NotaAvaliacaoFinal.Nota; f.OK {
			key := fmt.Sprintf("%d:final", d.ID)
			grades[key] = strconv.FormatFloat(f.V, 'f', -1, 64)
			labels[key] = fmt.Sprintf("%s · prova final: %s/100", d.Nome(), grades[key])
		}
	}
	return grades, labels
}

// applySuapGrades compara com o que já se conhecia; na primeira leitura só anota.
func applySuapGrades(st *State, grades, labels map[string]string) {
	if grades == nil {
		return
	}
	known := st.SuapGrades != nil
	for key, v := range grades {
		if known && st.SuapGrades[key] != v {
			st.push(EvSuapGrade, "", "Nota nova no SUAP", labels[key])
		}
	}
	st.SuapGrades = grades
}
