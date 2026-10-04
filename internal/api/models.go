package api

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

// Num lê números que o SUAP manda ora como número, ora como string com vírgula ("7,5"), ora null.
type Num struct {
	V  float64
	OK bool
}

func (n *Num) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*n = Num{}
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	s := strings.Trim(string(b), `"`)
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	if s == "" || s == "-" {
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil // valor inesperado não deve derrubar o boletim inteiro
	}
	*n = Num{V: f, OK: true}
	return nil
}

func (n Num) MarshalJSON() ([]byte, error) {
	if !n.OK {
		return []byte("null"), nil
	}
	return json.Marshal(n.V)
}

// Ptr devolve nil quando não há valor.
func (n Num) Ptr() *float64 {
	if !n.OK {
		return nil
	}
	v := n.V
	return &v
}

// Auth
type TokenPair struct {
	Access  string `json:"access"`
	Refresh string `json:"refresh"`
}

// Academic data — from /api/ensino/meus-dados-aluno/
type AcademicData struct {
	Ingresso          string `json:"ingresso"`
	EmailAcademico    string `json:"email_academico"`
	PeriodoReferencia int    `json:"periodo_referencia"`
	IRA               string `json:"ira"` // "81,05" — comma decimal
	Curso             string `json:"curso"`
	Matriz            string `json:"matriz"`
	QtdPeriodos       int    `json:"qtd_periodos"`
	Situacao          string `json:"situacao"`
}

func (a AcademicData) IRAFloat() float64 {
	s := strings.ReplaceAll(a.IRA, ",", ".")
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

// Short course name (removes code prefix and campus suffix)
func (a AcademicData) CursoNome() string {
	// "09404 - Tecnologia em ADS (2012) - Campus X" → "Tecnologia em ADS (2012)"
	parts := strings.SplitN(a.Curso, " - ", 3)
	if len(parts) >= 2 {
		return strings.TrimSpace(parts[1])
	}
	return a.Curso
}

// Periods — paginated
type Period struct {
	AnoLetivo     int `json:"ano_letivo"`
	PeriodoLetivo int `json:"periodo_letivo"`
}

type PaginatedPeriods struct {
	Results []Period `json:"results"`
	Count   int      `json:"count"`
}

// Diary structures — from /api/ensino/diarios/{semestre}/
type DiaryHorario struct {
	Dia     string `json:"dia"`     // "Terça"
	Horario string `json:"horario"` // "13:00 - 13:45"
}

func (h DiaryHorario) Start() string {
	parts := strings.SplitN(h.Horario, " - ", 2)
	if len(parts) == 2 {
		return strings.TrimSpace(parts[0])
	}
	return h.Horario
}

func (h DiaryHorario) End() string {
	parts := strings.SplitN(h.Horario, " - ", 2)
	if len(parts) == 2 {
		return strings.TrimSpace(parts[1])
	}
	return h.Horario
}

type DiaryLocal struct {
	ID   int    `json:"id"`
	Sala string `json:"sala"`
}

type Professor struct {
	Nome  string `json:"nome"`
	Email string `json:"email"`
}

type DiaryDisciplina struct {
	ID         int     `json:"id"`
	Descricao  string  `json:"descricao"`
	Sigla      string  `json:"sigla"`
	CHTotal    int     `json:"ch_total_aula"`
	CHCumprida int     `json:"ch_cumprida_aula"`
	QtdFaltas  int     `json:"qtd_faltas"`
	Frequencia float64 `json:"frequencia"`
	Notas      []Note  `json:"notas"`
	Medias     []Media `json:"medias"`
}

type Note struct {
	Etapa int `json:"etapa"`
	Nota  Num `json:"nota"`
}

type Media struct {
	Descricao string  `json:"descricao"`
	Media     float64 `json:"media"`
}

type Diary struct {
	ID          int             `json:"id"`
	Disciplina  DiaryDisciplina `json:"disciplina"`
	Professores []Professor     `json:"professores"`
	Horarios    []DiaryHorario  `json:"horarios"`
	Local       *DiaryLocal     `json:"local"`
	// Boletim é preenchido após merge com /api/ensino/meu-boletim/
	Boletim *BoletimEntry `json:"boletim,omitempty"`
	// Parciais são as avaliações de cada etapa (notas lançadas antes de a etapa fechar).
	Parciais []Partial `json:"parciais,omitempty"`
	// Moved: trocas de dia detectadas pelas aulas lançadas (não vai para o cache).
	Moved []Shift `json:"-"`
}

type PaginatedDiaries struct {
	Results []Diary `json:"results"`
	Count   int     `json:"count"`
}

// DayBlock groups all horarios of a diary for a specific day
type DayBlock struct {
	Dia   string
	Start string
	End   string
}

func (d Diary) DayBlocks() map[string]DayBlock {
	blocks := map[string]DayBlock{}
	for _, h := range d.Horarios {
		if b, ok := blocks[h.Dia]; !ok {
			blocks[h.Dia] = DayBlock{Dia: h.Dia, Start: h.Start(), End: h.End()}
		} else {
			// keep earliest start, latest end
			if h.Start() < b.Start {
				b.Start = h.Start()
			}
			if h.End() > b.End {
				b.End = h.End()
			}
			blocks[h.Dia] = b
		}
	}
	return blocks
}

func (d Diary) ProfNames() string {
	names := make([]string, len(d.Professores))
	for i, p := range d.Professores {
		// "Breno Mauricio de Freitas Viana" → "Breno Viana"
		parts := strings.Fields(p.Nome)
		if len(parts) >= 2 {
			names[i] = parts[0] + " " + parts[len(parts)-1]
		} else {
			names[i] = p.Nome
		}
	}
	return strings.Join(names, ", ")
}

func (d Diary) SalaShort() string {
	if d.Local == nil {
		return ""
	}
	// "Chave 117 - Sala de Aula 16 (Piso 02) - Bloco 10 - Salas de Aula (PF)" → "Sala 16"
	sala := d.Local.Sala
	if idx := strings.Index(sala, "Sala de Aula "); idx >= 0 {
		rest := sala[idx+len("Sala de Aula "):]
		num := strings.Fields(rest)[0]
		return "Sala " + num
	}
	// fallback: first 20 chars
	if len(sala) > 20 {
		return sala[:20] + "…"
	}
	return sala
}

func (d Diary) CargaHoraria() int {
	if d.Boletim != nil {
		return d.Boletim.CargaHoraria
	}
	return d.Disciplina.CHTotal
}

func (d Diary) CargaHorariaCumprida() int {
	if d.Boletim != nil {
		return d.Boletim.CargaHorariaCumprida
	}
	return d.Disciplina.CHCumprida
}

// AbsenceUsagePct returns how much of the absence budget has been used (0-100+)
func (d Diary) AbsenceUsagePct() float64 {
	maxF := d.MaxFaltas()
	if maxF == 0 {
		return 0
	}
	return float64(d.NumeroFaltas()) / float64(maxF) * 100
}

func (d Diary) NumeroFaltas() int {
	if d.Boletim != nil {
		return d.Boletim.NumeroFaltas
	}
	return d.Disciplina.QtdFaltas
}

func (d Diary) Frequencia() float64 {
	if d.Boletim != nil && d.Boletim.PercentualCargaHorariaFrequentada.OK {
		return d.Boletim.PercentualCargaHorariaFrequentada.V
	}
	return d.Disciplina.Frequencia
}

func (d Diary) MaxFaltas() int {
	ch := d.CargaHoraria()
	if ch == 0 {
		return 0
	}
	return int(float64(ch) * 0.25)
}

func (d Diary) PodeEFaltar() int {
	return d.MaxFaltas() - d.NumeroFaltas()
}

func (d Diary) Nome() string {
	if d.Boletim != nil && d.Boletim.Disciplina != "" {
		return CleanName(d.Boletim.Disciplina)
	}
	return d.Disciplina.Descricao
}

// Boletim — from /api/ensino/meu-boletim/{ano}/{periodo}/
// Esta é a fonte correta para faltas, frequência e notas reais.

type BoletimNota struct {
	Nota   Num `json:"nota"`
	Faltas int `json:"faltas"`
}

type BoletimEntry struct {
	CodigoDiario                      string      `json:"codigo_diario"`
	Disciplina                        string      `json:"disciplina"`
	CargaHoraria                      int         `json:"carga_horaria"`
	CargaHorariaCumprida              int         `json:"carga_horaria_cumprida"`
	NumeroFaltas                      int         `json:"numero_faltas"`
	PercentualCargaHorariaFrequentada Num         `json:"percentual_carga_horaria_frequentada"`
	Situacao                          string      `json:"situacao"`
	QuantidadeAvaliacoes              int         `json:"quantidade_avaliacoes"`
	NotaEtapa1                        BoletimNota `json:"nota_etapa_1"`
	NotaEtapa2                        BoletimNota `json:"nota_etapa_2"`
	NotaEtapa3                        BoletimNota `json:"nota_etapa_3"`
	NotaEtapa4                        BoletimNota `json:"nota_etapa_4"`
	MediaDisciplina                   Num         `json:"media_disciplina"`
	NotaAvaliacaoFinal                BoletimNota `json:"nota_avaliacao_final"`
	MediaFinalDisciplina              Num         `json:"media_final_disciplina"`
}

// Etapas devolve as notas das etapas do diário (tamanho = nº de etapas), nil onde não há nota.
func (b BoletimEntry) Etapas() []*float64 {
	all := []BoletimNota{b.NotaEtapa1, b.NotaEtapa2, b.NotaEtapa3, b.NotaEtapa4}
	n := b.Stages()
	out := make([]*float64, n)
	for i := 0; i < n; i++ {
		out[i] = all[i].Nota.Ptr()
	}
	return out
}

// Stages é o número de etapas do diário (1, 2 ou 4; padrão 2).
func (b BoletimEntry) Stages() int {
	switch b.QuantidadeAvaliacoes {
	case 1, 2, 4:
		return b.QuantidadeAvaliacoes
	}
	return 2
}

// Evaluation é uma avaliação futura marcada no SUAP.
type Evaluation struct {
	ID         int    `json:"id"`
	Tipo       string `json:"tipo"`
	Sigla      string `json:"sigla"`
	Descricao  string `json:"descricao"`
	Data       string `json:"data"` // yyyy-mm-dd
	NotaMaxima Num    `json:"nota_maxima"`
	Peso       Num    `json:"peso"`
	Diario     string `json:"diario"`
	Etapa      string `json:"etapa"`
}

// Partial é a nota de uma avaliação dentro de uma etapa ainda aberta.
type Partial struct {
	Etapa int      `json:"etapa"`
	Sigla string   `json:"sigla"`
	Tipo  string   `json:"tipo"`
	Data  string   `json:"data,omitempty"`
	Nota  *float64 `json:"nota"`
}

type disciplineRaw struct {
	ID        int    `json:"id"`
	Sigla     string `json:"sigla"`
	Descricao string `json:"descricao"`
}

type stageRaw struct {
	NumeroEtapa int `json:"numero_etapa"`
	Avaliacoes  []struct {
		Tipo  string `json:"tipo"`
		Sigla string `json:"sigla"`
		Data  string `json:"data"`
		Nota  Num    `json:"nota"`
	} `json:"avaliacoes"`
}

func findDiscipline(list []disciplineRaw, d Diary) *disciplineRaw {
	sigla := d.Disciplina.Sigla
	name := strings.ToLower(d.Nome())
	for i := range list {
		if sigla != "" && list[i].Sigla == sigla {
			return &list[i]
		}
	}
	for i := range list {
		if strings.ToLower(CleanName(list[i].Descricao)) == name {
			return &list[i]
		}
	}
	return nil
}

// CleanName tira o código ("TEC.0017 - ") e o sufixo de curso "(NCT)".
func CleanName(raw string) string {
	if i := strings.Index(raw, " - "); i > 0 && i <= 12 && strings.Contains(raw[:i], ".") {
		raw = raw[i+3:]
	}
	if j := strings.LastIndex(raw, " ("); j > 0 && strings.HasSuffix(raw, ")") {
		raw = raw[:j]
	}
	return strings.TrimSpace(raw)
}

// Completion requirements — from /api/ensino/requisitos-conclusao/
type CHBlock struct {
	CHEsperada int `json:"ch_esperada"`
	CHCumprida int `json:"ch_cumprida"`
	CHPendente int `json:"ch_pendente"`
}

type CompletionReqs struct {
	PercentualCumprida string  `json:"percentual_cumprida"` // "20.97"
	Obrigatorios       CHBlock `json:"regulares_obrigatorios"`
	Optativos          CHBlock `json:"regulares_optativos"`
}

func (c CompletionReqs) Percentual() float64 {
	f, _ := strconv.ParseFloat(c.PercentualCumprida, 64)
	return f
}

// Messages
type Message struct {
	ID        int    `json:"id"`
	Assunto   string `json:"assunto"`
	Data      string `json:"data"`
	Remetente string `json:"remetente"`
}

// UnmarshalJSON aceita as duas formas que o SUAP usa: remetente como texto ou como
// objeto {nome, email}, e a data em "data" ou "data_envio".
func (m *Message) UnmarshalJSON(b []byte) error {
	var raw struct {
		ID        int             `json:"id"`
		Assunto   string          `json:"assunto"`
		Data      string          `json:"data"`
		DataEnvio string          `json:"data_envio"`
		Remetente json.RawMessage `json:"remetente"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	m.ID, m.Assunto, m.Data = raw.ID, raw.Assunto, raw.Data
	if m.Data == "" {
		m.Data = raw.DataEnvio
	}
	var obj struct {
		Nome string `json:"nome"`
	}
	if json.Unmarshal(raw.Remetente, &obj) == nil && obj.Nome != "" {
		m.Remetente = obj.Nome
	} else {
		_ = json.Unmarshal(raw.Remetente, &m.Remetente)
	}
	return nil
}

type MessagesResponse struct {
	Results []Message `json:"results"`
	Count   int       `json:"count"`
}
