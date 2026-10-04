package api

import (
	"math"
	"strings"
)

// Regras de aprovação do IFRN (Organização Didática): notas de 0 a 100, média 60,
// prova final com média mínima de 20 e limite de 25% de faltas. Mesmas contas do supaco-react.
const (
	PassGrade = 60.0
	FinalMin  = 20.0
)

func stageWeights(stages int) []float64 {
	switch stages {
	case 1:
		return []float64{1}
	case 2:
		return []float64{2, 3}
	case 4:
		return []float64{2, 2, 3, 3}
	}
	w := make([]float64, stages)
	for i := range w {
		w[i] = 1
	}
	return w
}

func weighted(grades, w []float64) float64 {
	var sum, wsum float64
	for i, g := range grades {
		sum += g * w[i]
		wsum += w[i]
	}
	return sum / wsum
}

type OutlookKind int

const (
	OutlookEmpty   OutlookKind = iota // nenhuma nota lançada
	OutlookNeeds                      // precisa de X nas etapas restantes
	OutlookSecured                    // já garantiu a média 60
	OutlookFinal                      // vai para a prova final
	OutlookPassed
	OutlookFailed
)

type Outlook struct {
	Kind       OutlookKind
	Average    float64
	Needed     float64 // nota necessária (etapas restantes ou prova final)
	HasNeeded  bool
	StagesLeft int
}

// Grades devolve as notas das etapas com as parciais da etapa aberta já aplicadas (estimadas).
// O segundo retorno marca quais etapas são estimativa (média das avaliações lançadas).
func (d Diary) Grades() ([]*float64, []bool) {
	if d.Boletim == nil {
		return nil, nil
	}
	grades := d.Boletim.Etapas()
	partial := make([]bool, len(grades))
	if d.Boletim.MediaFinalDisciplina.OK || isClosed(d.Boletim.Situacao) {
		return grades, partial
	}
	for i, g := range grades {
		if g != nil {
			continue
		}
		var sum float64
		var n int
		for _, p := range d.Parciais {
			if p.Etapa == i+1 && p.Nota != nil {
				sum += *p.Nota
				n++
			}
		}
		if n > 0 {
			v := math.Round(sum / float64(n))
			grades[i] = &v
			partial[i] = true
		}
	}
	return grades, partial
}

func isClosed(situacao string) bool {
	s := strings.ToLower(situacao)
	return strings.Contains(s, "aprovad") || strings.Contains(s, "reprovad")
}

// FinalAverage é a média final quando já existe prova final lançada; senão, a média da disciplina.
func (d Diary) CurrentAverage() (float64, bool) {
	b := d.Boletim
	if b == nil {
		return 0, false
	}
	if b.NotaAvaliacaoFinal.Nota.OK && b.MediaFinalDisciplina.OK {
		mf := b.MediaFinalDisciplina.V
		if mf <= 10 && b.MediaDisciplina.OK && b.MediaDisciplina.V > 10 {
			mf *= 10 // às vezes vem na escala 0–10
		}
		return mf, true
	}
	if b.MediaDisciplina.OK {
		return b.MediaDisciplina.V, true
	}
	grades, _ := d.Grades()
	w := stageWeights(len(grades))
	var sum, wsum float64
	for i, g := range grades {
		if g != nil {
			sum += *g * w[i]
			wsum += w[i]
		}
	}
	if wsum == 0 {
		return 0, false
	}
	return sum / wsum, true
}

// NeededGrade é a menor nota (igual em todas as etapas restantes) para fechar média 60 sem final.
func NeededGrade(grades []*float64) (needed float64, left int, ok bool) {
	w := stageWeights(len(grades))
	var total, done, wLeft float64
	for i, g := range grades {
		total += w[i]
		if g == nil {
			left++
			wLeft += w[i]
		} else {
			done += *g * w[i]
		}
	}
	if left == 0 {
		return 0, 0, false
	}
	return math.Max(0, math.Ceil((PassGrade*total-done)/wLeft)), left, true
}

// NeededFinal é a menor nota na avaliação final que aprova:
// MFD = maior entre (MD+NAF)/2 e a média trocando uma etapa pela NAF.
func NeededFinal(grades []*float64) (float64, bool) {
	vals := make([]float64, len(grades))
	for i, g := range grades {
		if g != nil {
			vals[i] = *g
		}
	}
	w := stageWeights(len(vals))
	md := weighted(vals, w)
	for naf := 0; naf <= 100; naf++ {
		best := (md + float64(naf)) / 2
		for i := range vals {
			alt := append([]float64(nil), vals...)
			alt[i] = float64(naf)
			best = math.Max(best, weighted(alt, w))
		}
		if best >= PassGrade {
			return float64(naf), true
		}
	}
	return 0, false
}

func (d Diary) Outlook() Outlook {
	b := d.Boletim
	if b == nil {
		return Outlook{Kind: OutlookEmpty}
	}
	avg, hasAvg := d.CurrentAverage()
	s := strings.ToLower(b.Situacao)
	switch {
	case strings.Contains(s, "aprovad"):
		return Outlook{Kind: OutlookPassed, Average: avg}
	case strings.Contains(s, "reprovad"):
		return Outlook{Kind: OutlookFailed, Average: avg}
	}

	grades, _ := d.Grades()
	any := false
	for _, g := range grades {
		if g != nil {
			any = true
		}
	}
	if !any {
		return Outlook{Kind: OutlookEmpty}
	}

	if need, left, ok := NeededGrade(grades); ok {
		if need == 0 {
			return Outlook{Kind: OutlookSecured, StagesLeft: left, Average: avg}
		}
		return Outlook{Kind: OutlookNeeds, Needed: need, HasNeeded: true, StagesLeft: left, Average: avg}
	}

	md := avg
	if !hasAvg {
		vals := make([]float64, len(grades))
		for i, g := range grades {
			vals[i] = *g
		}
		md = weighted(vals, stageWeights(len(vals)))
	}
	switch {
	case md >= PassGrade:
		return Outlook{Kind: OutlookPassed, Average: md}
	case md < FinalMin:
		return Outlook{Kind: OutlookFailed, Average: md}
	}
	o := Outlook{Kind: OutlookFinal, Average: md}
	if !b.NotaAvaliacaoFinal.Nota.OK {
		o.Needed, o.HasNeeded = NeededFinal(grades)
	}
	return o
}

// OverallAverage é a média geral ponderada pela carga horária.
func OverallAverage(diaries []Diary) (float64, bool) {
	var sum, wsum float64
	for _, d := range diaries {
		if avg, ok := d.CurrentAverage(); ok {
			w := float64(d.CargaHoraria())
			if w == 0 {
				w = 1
			}
			sum += avg * w
			wsum += w
		}
	}
	if wsum == 0 {
		return 0, false
	}
	return sum / wsum, true
}

type AbsenceLevel int

const (
	AbsenceSafe AbsenceLevel = iota
	AbsenceCaution
	AbsenceCritical
	AbsenceOver
)

func (d Diary) AbsenceLevel() AbsenceLevel {
	limit := d.MaxFaltas()
	if limit == 0 {
		return AbsenceSafe
	}
	left := limit - d.NumeroFaltas()
	switch {
	case left < 0:
		return AbsenceOver
	case left <= 2:
		return AbsenceCritical
	case float64(left) <= math.Max(4, float64(limit)*0.3):
		return AbsenceCaution
	}
	return AbsenceSafe
}

// StageProgress resume a etapa em andamento a partir das avaliações lançadas.
type StageProgress struct {
	Etapa     int
	Avg       float64
	HasAvg    bool
	Done      int
	Total     int
	Needed    float64
	HasNeeded bool
	Next      string
}

func (d Diary) StageProgress() *StageProgress {
	if len(d.Parciais) == 0 {
		return nil
	}
	stageOpen := 0
	last := 0
	for _, p := range d.Parciais {
		if p.Etapa > last {
			last = p.Etapa
		}
	}
	for n := 1; n <= last && stageOpen == 0; n++ {
		for _, p := range d.Parciais {
			if p.Etapa == n && p.Nota == nil {
				stageOpen = n
				break
			}
		}
	}
	if stageOpen == 0 {
		stageOpen = last
	}
	sp := &StageProgress{Etapa: stageOpen}
	var sum float64
	var pending int
	for _, p := range d.Parciais {
		if p.Etapa != stageOpen {
			continue
		}
		sp.Total++
		if p.Nota != nil {
			sp.Done++
			sum += *p.Nota
		} else {
			pending++
			if sp.Next == "" {
				sp.Next = p.Sigla
			}
		}
	}
	if sp.Done > 0 {
		sp.Avg, sp.HasAvg = sum/float64(sp.Done), true
		if pending > 0 {
			sp.Needed = math.Max(0, math.Ceil((PassGrade*float64(sp.Total)-sum)/float64(pending)))
			sp.HasNeeded = true
		}
	}
	return sp
}

// HasPartial diz se alguma etapa está sendo estimada pela média das avaliações já lançadas.
func (d Diary) HasPartial() bool {
	_, partial := d.Grades()
	for _, p := range partial {
		if p {
			return true
		}
	}
	return false
}
