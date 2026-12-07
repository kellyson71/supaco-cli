package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

var baseURL = "https://suap.ifrn.edu.br"

// Erros tipados para a UI decidir o que mostrar sem comparar strings.
var (
	ErrSessionExpired = errors.New("sessão expirada, faça login novamente")
	ErrBadCredentials = errors.New("matrícula ou senha incorretas")
	ErrOffline        = errors.New("sem conexão com o SUAP")
)

type Client struct {
	http *http.Client

	mu           sync.Mutex
	AccessToken  string
	RefreshToken string

	// OnRefresh é chamado quando os tokens mudam (para persistir em disco).
	OnRefresh func(access, refresh string)
	// Reauth tenta um novo login silencioso (senha salva) quando o refresh falha.
	Reauth func() (*TokenPair, error)

	refreshing sync.Mutex
}

func NewClient() *Client {
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 12, // chamadas paralelas reaproveitam conexões TLS
		IdleConnTimeout:     60 * time.Second,
		TLSHandshakeTimeout: 8 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	// a mesma rede que derruba o TLS 1.3 do Go com o Google pode fazer isso com o SUAP
	return &Client{http: &http.Client{Transport: WithTLSFallback(tr), Timeout: 20 * time.Second}}
}

func (c *Client) SetTokens(access, refresh string) {
	c.mu.Lock()
	c.AccessToken, c.RefreshToken = access, refresh
	c.mu.Unlock()
}

func (c *Client) tokens() (string, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.AccessToken, c.RefreshToken
}

// tokenExpired lê o `exp` do JWT para renovar antes de gastar uma requisição com 401.
func tokenExpired(token string) bool {
	if token == "" {
		return true
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if json.Unmarshal(raw, &claims) != nil || claims.Exp == 0 {
		return false
	}
	return time.Now().Add(30*time.Second).Unix() >= claims.Exp
}

// ValidToken devolve um access token do SUAP utilizável agora (renova se estiver vencendo).
// Serve para provar a identidade a outros serviços do supaco, como o painel pessoal.
func (c *Client) ValidToken() (string, error) {
	access, _ := c.tokens()
	if tokenExpired(access) {
		if err := c.renew(access); err != nil {
			return "", err
		}
		access, _ = c.tokens()
	}
	return access, nil
}

func (c *Client) Login(matricula, senha string) (*TokenPair, error) {
	body, _ := json.Marshal(map[string]string{"username": matricula, "password": senha})
	resp, err := c.http.Post(baseURL+"/api/token/pair", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, ErrOffline
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 400:
		return nil, ErrBadCredentials
	case resp.StatusCode != 200:
		return nil, fmt.Errorf("erro do servidor SUAP (%d)", resp.StatusCode)
	}
	var tokens TokenPair
	if err := json.NewDecoder(resp.Body).Decode(&tokens); err != nil {
		return nil, fmt.Errorf("resposta inválida do SUAP")
	}
	c.SetTokens(tokens.Access, tokens.Refresh)
	return &tokens, nil
}

// renew garante um único refresh em andamento mesmo com dezenas de chamadas paralelas.
// `stale` é o access token que falhou: se outra goroutine já o trocou, só reaproveita.
func (c *Client) renew(stale string) error {
	c.refreshing.Lock()
	defer c.refreshing.Unlock()

	if access, _ := c.tokens(); access != stale && !tokenExpired(access) {
		return nil
	}
	_, refresh := c.tokens()

	if refresh != "" {
		if err := c.refreshTokens(refresh); err == nil {
			return nil
		} else if !errors.Is(err, ErrSessionExpired) {
			return err
		}
	}
	if c.Reauth != nil {
		tokens, err := c.Reauth()
		if err != nil {
			return err
		}
		c.persist(tokens.Access, tokens.Refresh)
		return nil
	}
	return ErrSessionExpired
}

func (c *Client) persist(access, refresh string) {
	c.SetTokens(access, refresh)
	if c.OnRefresh != nil {
		c.OnRefresh(access, refresh)
	}
}

func (c *Client) refreshTokens(refresh string) error {
	body, _ := json.Marshal(map[string]string{"refresh": refresh})
	resp, err := c.http.Post(baseURL+"/api/token/refresh", "application/json", bytes.NewReader(body))
	if err != nil {
		return ErrOffline
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 400 {
		return ErrSessionExpired
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("não foi possível renovar a sessão (%d)", resp.StatusCode)
	}
	var result struct {
		Access  string `json:"access"`
		Refresh string `json:"refresh"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || result.Access == "" {
		return ErrSessionExpired
	}
	if result.Refresh == "" {
		result.Refresh = refresh
	}
	c.persist(result.Access, result.Refresh)
	return nil
}

// do executa o GET com renovação proativa, retry em 401 e uma nova tentativa em falhas transitórias.
func (c *Client) do(url string) ([]byte, error) {
	access, _ := c.tokens()
	if tokenExpired(access) {
		if err := c.renew(access); err != nil {
			return nil, err
		}
		access, _ = c.tokens()
	}

	var lastErr error
	renewed := false
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			time.Sleep(400 * time.Millisecond)
		}
		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set("Accept", "application/json")

		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = ErrOffline
			continue
		}
		data, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()

		switch {
		case resp.StatusCode == 401:
			if err := c.renew(access); err != nil {
				return nil, err
			}
			access, _ = c.tokens()
			if renewed {
				return nil, ErrSessionExpired
			}
			renewed = true
			attempt-- // o retry pós-refresh não conta como tentativa
			continue
		case resp.StatusCode == 404:
			return nil, &HTTPError{Status: 404, Path: url}
		case resp.StatusCode >= 500 || resp.StatusCode == 429:
			lastErr = &HTTPError{Status: resp.StatusCode, Path: url}
			continue
		case resp.StatusCode != 200:
			return nil, &HTTPError{Status: resp.StatusCode, Path: url}
		}
		if readErr != nil {
			lastErr = ErrOffline
			continue
		}
		return data, nil
	}
	return nil, lastErr
}

type HTTPError struct {
	Status int
	Path   string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("erro %d em %s", e.Status, e.Path) }

func IsNotFound(err error) bool {
	var h *HTTPError
	return errors.As(err, &h) && h.Status == 404
}

func (c *Client) get(path string, out interface{}) error {
	data, err := c.do(baseURL + path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// getAll segue `next` até o fim (limite de 20 páginas) e junta os resultados.
func getAll[T any](c *Client, path string) ([]T, error) {
	var all []T
	url := baseURL + path
	for i := 0; url != "" && i < 20; i++ {
		data, err := c.do(url)
		if err != nil {
			return all, err
		}
		var page struct {
			Results []T    `json:"results"`
			Next    string `json:"next"`
		}
		if err := json.Unmarshal(data, &page); err != nil {
			// algumas rotas devolvem lista pura
			var list []T
			if json.Unmarshal(data, &list) == nil {
				return list, nil
			}
			return all, err
		}
		all = append(all, page.Results...)
		url = strings.Replace(page.Next, "http://", "https://", 1)
	}
	return all, nil
}

func (c *Client) GetAcademicData() (*AcademicData, error) {
	var a AcademicData
	err := c.get("/api/ensino/meus-dados-aluno/", &a)
	return &a, err
}

func (c *Client) GetPeriods() ([]Period, error) {
	list, err := getAll[Period](c, "/api/ensino/meus-periodos-letivos/")
	if err != nil || len(list) == 0 {
		if l2, err2 := getAll[Period](c, "/api/ensino/periodos/"); err2 == nil && len(l2) > 0 {
			return l2, nil
		}
	}
	return list, err
}

func (c *Client) GetDiaries(semestre string) ([]Diary, error) {
	return getAll[Diary](c, "/api/ensino/diarios/"+semestre+"/")
}

func (c *Client) GetBoletim(ano, periodo int) ([]BoletimEntry, error) {
	return getAll[BoletimEntry](c, fmt.Sprintf("/api/ensino/meu-boletim/%d/%d/", ano, periodo))
}

func (c *Client) GetCompletionReqs() (*CompletionReqs, error) {
	var cr CompletionReqs
	err := c.get("/api/ensino/requisitos-conclusao/", &cr)
	return &cr, err
}

func (c *Client) GetUnreadMessages() (*MessagesResponse, error) {
	var msgs MessagesResponse
	err := c.get("/api/ensino/mensagens/entrada/nao_lidas/?page=1", &msgs)
	return &msgs, err
}

// GetEvaluations devolve as próximas avaliações marcadas no SUAP (mesma rota do supaco-react).
func (c *Client) GetEvaluations() ([]Evaluation, error) {
	return getAll[Evaluation](c, "/api/ensino/minhas-proximas-avaliacoes/")
}

// GetStageDetails busca as avaliações de cada etapa (notas parciais antes de a etapa fechar).
// Devolve por código de diário; matérias sem detalhamento liberado ficam de fora.
func (c *Client) GetStageDetails(semestre string, diaries []Diary) map[string][]Partial {
	out := map[string][]Partial{}
	var disciplines []disciplineRaw
	for _, sem := range []string{semestre, strings.ReplaceAll(semestre, ".", "")} {
		if l, err := getAll[disciplineRaw](c, "/api/ensino/disciplinas/"+sem+"/"); err == nil && len(l) > 0 {
			disciplines = l
			break
		}
	}
	if len(disciplines) == 0 {
		return out
	}

	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		sem = make(chan struct{}, 6)
	)
	for _, d := range diaries {
		match := findDiscipline(disciplines, d)
		if match == nil {
			continue
		}
		wg.Add(1)
		go func(code string, id int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			etapas, err := getAll[stageRaw](c, fmt.Sprintf("/api/ensino/disciplinas/%d/etapas/", id))
			if err != nil {
				return
			}
			var parts []Partial
			for _, e := range etapas {
				for _, a := range e.Avaliacoes {
					parts = append(parts, Partial{Etapa: e.NumeroEtapa, Sigla: a.Sigla, Tipo: a.Tipo, Data: a.Data, Nota: a.Nota.Ptr()})
				}
			}
			mu.Lock()
			out[code] = parts
			mu.Unlock()
		}(fmt.Sprint(d.ID), match.ID)
	}
	wg.Wait()
	return out
}

// MergeBoletim faz o merge dos dados do boletim nos diários pelo codigo_diario
func MergeBoletim(diaries []Diary, boletim []BoletimEntry) []Diary {
	index := make(map[string]*BoletimEntry, len(boletim))
	for i := range boletim {
		index[boletim[i].CodigoDiario] = &boletim[i]
	}
	for i := range diaries {
		if b, ok := index[fmt.Sprintf("%d", diaries[i].ID)]; ok {
			diaries[i].Boletim = b
		}
	}
	return diaries
}

// LatestPeriod returns the most recent Period struct
func LatestPeriod(periods []Period) *Period {
	if len(periods) == 0 {
		return nil
	}
	latest := periods[0]
	for _, p := range periods[1:] {
		if p.AnoLetivo > latest.AnoLetivo || (p.AnoLetivo == latest.AnoLetivo && p.PeriodoLetivo > latest.PeriodoLetivo) {
			latest = p
		}
	}
	return &latest
}

// LatestSemester returns the most recent semestre string like "2024.1"
func LatestSemester(periods []Period) string {
	p := LatestPeriod(periods)
	if p == nil {
		return ""
	}
	return fmt.Sprintf("%d.%d", p.AnoLetivo, p.PeriodoLetivo)
}
