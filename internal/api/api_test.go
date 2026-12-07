package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNumAcceptsStringsAndNull(t *testing.T) {
	var b BoletimEntry
	raw := `{"nota_etapa_1":{"nota":"58,5","faltas":2},"nota_etapa_2":{"nota":null},"media_disciplina":"71,2","percentual_carga_horaria_frequentada":88}`
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		t.Fatal(err)
	}
	if !b.NotaEtapa1.Nota.OK || b.NotaEtapa1.Nota.V != 58.5 {
		t.Errorf("etapa 1: %+v", b.NotaEtapa1)
	}
	if b.NotaEtapa2.Nota.OK {
		t.Error("etapa 2 deveria ser vazia")
	}
	if b.MediaDisciplina.V != 71.2 || b.PercentualCargaHorariaFrequentada.V != 88 {
		t.Errorf("médias: %+v %+v", b.MediaDisciplina, b.PercentualCargaHorariaFrequentada)
	}
}

func f(v float64) *float64 { return &v }

func TestNeededGrade(t *testing.T) {
	// pesos 2 e 3: (60*5 - 58*2) / 3 = 61.33 → 62
	need, left, ok := NeededGrade([]*float64{f(58), nil})
	if !ok || left != 1 || need != 62 {
		t.Fatalf("need=%v left=%v ok=%v", need, left, ok)
	}
	if _, _, ok := NeededGrade([]*float64{f(60), f(60)}); ok {
		t.Error("sem etapas restantes não há nota necessária")
	}
	if need, _, _ := NeededGrade([]*float64{f(100), nil}); need != 0 {
		// (300-200)/3 = 33.3 → 34, não zero: conferência de que 100 na N1 não dispensa a N2
		if need != 34 {
			t.Errorf("need=%v", need)
		}
	}
}

func TestNeededFinal(t *testing.T) {
	naf, ok := NeededFinal([]*float64{f(30), f(40)})
	if !ok || naf <= 0 || naf > 100 {
		t.Fatalf("naf=%v ok=%v", naf, ok)
	}
}

func TestOutlookWithPartials(t *testing.T) {
	d := Diary{
		Boletim:  &BoletimEntry{Situacao: "Cursando", QuantidadeAvaliacoes: 2, NotaEtapa1: BoletimNota{Nota: Num{V: 50, OK: true}}},
		Parciais: []Partial{{Etapa: 2, Sigla: "A1", Nota: f(80)}},
	}
	if !d.HasPartial() {
		t.Fatal("deveria usar a parcial da etapa 2")
	}
	if o := d.Outlook(); o.Kind != OutlookPassed {
		t.Errorf("com N1=50 e parcial 80 a projeção passa: %+v", o)
	}
}

func tokenWithExp(exp time.Time) string {
	p, _ := json.Marshal(map[string]int64{"exp": exp.Unix()})
	return "h." + base64.RawURLEncoding.EncodeToString(p) + ".s"
}

func TestTokenExpired(t *testing.T) {
	if !tokenExpired(tokenWithExp(time.Now().Add(-time.Minute))) {
		t.Error("token vencido")
	}
	if tokenExpired(tokenWithExp(time.Now().Add(time.Hour))) {
		t.Error("token válido")
	}
}

// Várias chamadas paralelas com o token vencido devem gerar UM único refresh.
func TestSingleFlightRefresh(t *testing.T) {
	var refreshes int32
	fresh := tokenWithExp(time.Now().Add(time.Hour))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/token/refresh":
			atomic.AddInt32(&refreshes, 1)
			time.Sleep(50 * time.Millisecond)
			fmt.Fprintf(w, `{"access":%q}`, fresh)
		default:
			if r.Header.Get("Authorization") != "Bearer "+fresh {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"results":[],"next":null}`)
		}
	}))
	defer srv.Close()
	old := baseURL
	baseURL = srv.URL
	defer func() { baseURL = old }()

	c := NewClient()
	c.SetTokens(tokenWithExp(time.Now().Add(-time.Hour)), "refresh")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.GetBoletim(2025, 1); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := atomic.LoadInt32(&refreshes); n != 1 {
		t.Errorf("refreshes = %d, esperado 1", n)
	}
}

func TestReauthWhenRefreshExpired(t *testing.T) {
	fresh := tokenWithExp(time.Now().Add(time.Hour))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/token/refresh" {
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+fresh {
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, `{"results":[{"ano_letivo":2025,"periodo_letivo":1}]}`)
	}))
	defer srv.Close()
	old := baseURL
	baseURL = srv.URL
	defer func() { baseURL = old }()

	c := NewClient()
	c.SetTokens("expirado", "refresh-expirado")
	c.Reauth = func() (*TokenPair, error) { return &TokenPair{Access: fresh, Refresh: "novo"}, nil }
	p, err := c.GetPeriods()
	if err != nil || len(p) != 1 {
		t.Fatalf("p=%v err=%v", p, err)
	}
}

func TestSessionExpiredWithoutReauth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer srv.Close()
	old := baseURL
	baseURL = srv.URL
	defer func() { baseURL = old }()

	c := NewClient()
	c.SetTokens("x", "y")
	if _, err := c.GetAcademicData(); err != ErrSessionExpired {
		t.Errorf("err = %v", err)
	}
}

func TestMessageShapes(t *testing.T) {
	var a, b MessagesResponse
	if err := json.Unmarshal([]byte(`{"count":1,"results":[{"id":1,"assunto":"A","data":"01/10","remetente":"Fulano"}]}`), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"count":1,"results":[{"id":2,"assunto":"B","data_envio":"2025-10-01","remetente":{"nome":"Beltrano","email":"x"}}]}`), &b); err != nil {
		t.Fatal(err)
	}
	if a.Results[0].Remetente != "Fulano" || b.Results[0].Remetente != "Beltrano" || b.Results[0].Data != "2025-10-01" {
		t.Errorf("%+v %+v", a.Results[0], b.Results[0])
	}
}

func TestClassifyWork(t *testing.T) {
	form := []TaskMaterial{{Title: "Quiz", URL: "https://docs.google.com/forms/d/x", Kind: "form"}}
	cases := []struct {
		workType, title, desc string
		mats                  []TaskMaterial
		want                  WorkKind
	}{
		{"SHORT_ANSWER_QUESTION", "Implemente em SQL", "", nil, KindQuestion},
		{"MULTIPLE_CHOICE_QUESTION", "Qual a saída?", "", nil, KindChoice},
		{"ASSIGNMENT", "Avaliação 1", "", form, KindQuiz},
		{"ASSIGNMENT", "CREATE e ALTER TABLES", "", nil, KindCode},
		{"ASSIGNMENT", "Atividade Introdução ao Django", "", nil, KindCode},
		{"ASSIGNMENT", "Seminário de redes", "entregue o código", nil, KindSlides},
		{"ASSIGNMENT", "Envio de proposta", "depois haverá apresentação", nil, KindDoc}, // o título manda
		{"ASSIGNMENT", "Entrega 2", "Enviar o relatório em PDF", nil, KindDoc},
		{"ASSIGNMENT", "Entrega 3", "", nil, KindTask},
	}
	for _, c := range cases {
		if got := ClassifyWork(c.workType, c.title, c.desc, c.mats); got != c.want {
			t.Errorf("%q: %s, esperado %s", c.title, got, c.want)
		}
	}
	for kind, auto := range map[WorkKind]bool{KindCode: true, KindDoc: true, KindTask: true, KindQuiz: false, KindQuestion: false, KindChoice: false, KindSlides: false} {
		if kind.Auto() != auto {
			t.Errorf("%s.Auto() = %v", kind, kind.Auto())
		}
	}
}
