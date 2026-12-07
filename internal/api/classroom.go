package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Google Classroom (GSA): mesmas consultas do supaco-react, mas com OAuth de app instalado
// (loopback + PKCE), já que o fluxo de token do navegador não existe num terminal.

const (
	googleAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL = "https://oauth2.googleapis.com/token"
	classroomURL   = "https://classroom.googleapis.com/v1/"
	googleScopes   = "https://www.googleapis.com/auth/classroom.courses.readonly https://www.googleapis.com/auth/classroom.coursework.me.readonly https://www.googleapis.com/auth/classroom.student-submissions.me.readonly https://www.googleapis.com/auth/classroom.rosters.readonly https://www.googleapis.com/auth/drive.readonly"
)

var (
	// ErrClassroomAuth é a única falha que encerra a sessão: o Google recusou o refresh token.
	ErrGoogleOffline = errors.New("sem conexão com o Google")
	ErrClassroomAuth = errors.New("reconecte o Google Classroom: supaco google login")
	// ErrClassroomDenied vale só para a turma consultada (a escola pode bloquear a API nela).
	ErrClassroomDenied = errors.New("o Classroom negou acesso a esta turma")
	// ErrClassroomBusy é passageiro: limite de requisições ou instabilidade do Google.
	ErrClassroomBusy = errors.New("o Classroom está limitando as requisições")
)

type GoogleCreds struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
}

type GoogleToken struct {
	Access  string    `json:"access"`
	Refresh string    `json:"refresh"`
	Expiry  time.Time `json:"expiry"`
}

func (t GoogleToken) Valid() bool {
	return t.Access != "" && time.Now().Add(60*time.Second).Before(t.Expiry)
}

// HasDriveScope verifica se o token possui permissão de leitura no Google Drive
func HasDriveScope(token string) bool {
	if token == "" {
		return false
	}
	client := NewGoogleClient(5 * time.Second)
	req, err := http.NewRequest("GET", "https://www.googleapis.com/drive/v3/files?pageSize=1", nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == 200
}

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// GoogleLogin abre um servidor local, devolve a URL de consentimento e uma função que
// espera o redirect do Google e troca o código por tokens.
func GoogleLogin(creds GoogleCreds) (authURL string, wait func(ctx context.Context) (*GoogleToken, error), err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	redirect := fmt.Sprintf("http://127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)
	verifier := randomString(48)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	state := randomString(16)

	q := url.Values{
		"client_id":             {creds.ClientID},
		"redirect_uri":          {redirect},
		"response_type":         {"code"},
		"scope":                 {googleScopes},
		"access_type":           {"offline"},
		"prompt":                {"consent"},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	authURL = googleAuthURL + "?" + q.Encode()

	type result struct {
		code string
		err  error
	}
	ch := make(chan result, 1)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			http.NotFound(w, r)
			return
		}
		if e := r.URL.Query().Get("error"); e != "" {
			ch <- result{err: fmt.Errorf("acesso negado: %s", e)}
		} else {
			ch <- result{code: r.URL.Query().Get("code")}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><title>SUPACO</title>
<body style="font-family:system-ui;background:#0b1020;color:#e6e9f5;display:grid;place-items:center;height:100vh;margin:0">
<div style="text-align:center"><h1>Classroom conectado ✓</h1><p>Pode fechar esta aba e voltar ao terminal.</p></div></body>`)
	})}
	go srv.Serve(ln)

	wait = func(ctx context.Context) (*GoogleToken, error) {
		defer srv.Close()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case r := <-ch:
			if r.err != nil {
				return nil, r.err
			}
			return exchangeGoogle(creds, url.Values{
				"grant_type":    {"authorization_code"},
				"code":          {r.code},
				"redirect_uri":  {redirect},
				"code_verifier": {verifier},
			}, "")
		}
	}
	return authURL, wait, nil
}

func exchangeGoogle(creds GoogleCreds, form url.Values, keepRefresh string) (*GoogleToken, error) {
	form.Set("client_id", creds.ClientID)
	if creds.ClientSecret != "" {
		form.Set("client_secret", creds.ClientSecret)
	}
	resp, err := NewGoogleClient(15*time.Second).PostForm(googleTokenURL, form)
	if err != nil {
		return nil, ErrGoogleOffline
	}
	defer resp.Body.Close()
	var out struct {
		Access    string `json:"access_token"`
		Refresh   string `json:"refresh_token"`
		ExpiresIn int    `json:"expires_in"`
		Error     string `json:"error"`
		Desc      string `json:"error_description"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 || out.Access == "" {
		if out.Error == "invalid_grant" {
			return nil, ErrClassroomAuth
		}
		return nil, fmt.Errorf("google: %s %s", out.Error, out.Desc)
	}
	if out.Refresh == "" {
		out.Refresh = keepRefresh
	}
	return &GoogleToken{Access: out.Access, Refresh: out.Refresh, Expiry: time.Now().Add(time.Duration(out.ExpiresIn) * time.Second)}, nil
}

// Classroom consulta tarefas; renova o access token sozinho a partir do refresh token.
type Classroom struct {
	Creds GoogleCreds

	mu    sync.Mutex
	Token GoogleToken
	// OnToken persiste o token renovado.
	OnToken func(GoogleToken)
	// Reload devolve o token que está em disco: outro processo pode já ter renovado.
	Reload func() GoogleToken

	http *http.Client
}

func NewClassroom(creds GoogleCreds, tok GoogleToken) *Classroom {
	return &Classroom{Creds: creds, Token: tok, http: NewGoogleClient(20 * time.Second)}
}

func (c *Classroom) AccessToken() (string, error) {
	return c.accessToken()
}

func (c *Classroom) accessToken() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Token.Valid() {
		return c.Token.Access, nil
	}
	if c.Reload != nil {
		disk := c.Reload()
		if disk.Refresh != "" {
			c.Token.Refresh = disk.Refresh
		}
		if disk.Valid() && disk.Access != c.Token.Access {
			c.Token = disk
			return disk.Access, nil
		}
	}
	if c.Token.Refresh == "" {
		return "", ErrClassroomAuth
	}
	t, err := exchangeGoogle(c.Creds, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.Token.Refresh}}, c.Token.Refresh)
	if err != nil {
		return "", err
	}
	c.Token = *t
	if c.OnToken != nil {
		c.OnToken(*t)
	}
	return t.Access, nil
}

// expire descarta um access token que o Google recusou, para a próxima chamada renovar.
func (c *Classroom) expire(access string) {
	c.mu.Lock()
	if c.Token.Access == access {
		c.Token.Expiry = time.Time{}
	}
	c.mu.Unlock()
}

// get faz o GET com renovação em 401 e novas tentativas em falhas passageiras.
// Só devolve ErrClassroomAuth quando a sessão realmente acabou.
func (c *Classroom) get(path string, out interface{}) error {
	var last error
	renewed := false
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 600 * time.Millisecond)
		}
		token, err := c.accessToken()
		if err != nil {
			return err
		}
		req, _ := http.NewRequest("GET", classroomURL+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := c.http.Do(req)
		if err != nil {
			last = ErrGoogleOffline
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()

		switch {
		case resp.StatusCode == 200:
			if readErr != nil {
				last = ErrGoogleOffline
				continue
			}
			return json.Unmarshal(body, out)
		case resp.StatusCode == 401:
			if renewed {
				return ErrClassroomAuth
			}
			renewed = true
			c.expire(token)
			attempt--
			continue
		case resp.StatusCode == 403:
			text := string(body)
			switch {
			case strings.Contains(text, "ateLimitExceeded") || strings.Contains(text, "RATE_LIMIT") || strings.Contains(text, "RESOURCE_EXHAUSTED"):
				last = ErrClassroomBusy
				continue
			case strings.Contains(text, "SCOPE_INSUFFICIENT") || strings.Contains(text, "insufficientPermissions"):
				return ErrClassroomAuth
			}
			return ErrClassroomDenied
		case resp.StatusCode == 429 || resp.StatusCode >= 500:
			last = ErrClassroomBusy
			continue
		default:
			return fmt.Errorf("classroom respondeu %d", resp.StatusCode)
		}
	}
	return last
}

// listAll segue nextPageToken (até maxPages) e junta a lista que vem em `key`.
// O caminho precisa já ter "?" e pedir nextPageToken em fields.
func listAll[T any](c *Classroom, path, key string, maxPages int) ([]T, error) {
	var all []T
	token := ""
	for i := 0; i < maxPages; i++ {
		p := path
		if token != "" {
			p += "&pageToken=" + url.QueryEscape(token)
		}
		var page map[string]json.RawMessage
		if err := c.get(p, &page); err != nil {
			return all, err
		}
		if raw, ok := page[key]; ok {
			var items []T
			if err := json.Unmarshal(raw, &items); err != nil {
				return all, err
			}
			all = append(all, items...)
		}
		token = ""
		if raw, ok := page["nextPageToken"]; ok {
			_ = json.Unmarshal(raw, &token)
		}
		if token == "" {
			break
		}
	}
	if token != "" {
		return nil, fmt.Errorf("consulta incompleta: ainda há páginas em %s", key)
	}
	return all, nil
}

// WorkKind é o tipo prático da atividade: decide o ícone e se a IA consegue resolver sozinha.
type WorkKind string

const (
	KindCode     WorkKind = "code"     // programa, script, SQL, repositório
	KindDoc      WorkKind = "doc"      // relatório, resumo, documento
	KindSlides   WorkKind = "slides"   // apresentação ou seminário
	KindQuiz     WorkKind = "quiz"     // formulário do Google anexado
	KindQuestion WorkKind = "question" // pergunta de resposta curta
	KindChoice   WorkKind = "choice"   // pergunta de múltipla escolha
	KindTask     WorkKind = "task"     // tarefa sem pista do formato
)

// Auto diz se a atividade pode ser resolvida sem a pessoa: só o que vira arquivo numa pasta.
// Formulário, pergunta e apresentação dependem de quem vai responder ou apresentar.
func (k WorkKind) Auto() bool { return k == KindCode || k == KindDoc || k == KindTask }

func (k WorkKind) Label() string {
	switch k {
	case KindCode:
		return "Código"
	case KindDoc:
		return "Documento"
	case KindSlides:
		return "Apresentação"
	case KindQuiz:
		return "Formulário"
	case KindQuestion:
		return "Pergunta"
	case KindChoice:
		return "Múltipla escolha"
	}
	return "Tarefa"
}

// Estados de entrega, já simplificados a partir dos do Classroom.
const (
	StatePending  = "pending"   // NEW, CREATED, RECLAIMED_BY_STUDENT
	StateTurnedIn = "turned_in" // TURNED_IN
	StateReturned = "returned"  // RETURNED (com ou sem nota)
)

type TaskMaterial struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Kind  string `json:"kind,omitempty"` // drive, link, youtube, form
}

// Task é uma atividade do Classroom com a situação da entrega.
type Task struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Course      string         `json:"course"`
	CourseID    string         `json:"course_id,omitempty"`
	Professor   string         `json:"professor,omitempty"`
	Link        string         `json:"link"`
	Due         time.Time      `json:"due"` // zero = sem prazo
	Late        bool           `json:"late"`
	Materials   []TaskMaterial `json:"materials,omitempty"`

	Kind      WorkKind  `json:"kind,omitempty"`
	Choices   []string  `json:"choices,omitempty"` // opções da múltipla escolha
	State     string    `json:"state,omitempty"`
	MaxPoints float64   `json:"max_points,omitempty"`
	Grade     *float64  `json:"grade,omitempty"` // nota lançada pelo professor
	Created   time.Time `json:"created,omitempty"`
	Updated   time.Time `json:"updated,omitempty"`    // última edição do enunciado
	Handled   time.Time `json:"handled_at,omitempty"` // última mudança na entrega
}

func (t Task) HasDue() bool { return !t.Due.IsZero() }

// Pending diz se ainda falta entregar (tarefas antigas em cache não têm State).
func (t Task) Pending() bool { return t.State == "" || t.State == StatePending }

type Course struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Link  string `json:"alternateLink,omitempty"`
	Owner string `json:"ownerId,omitempty"`
}

type gMaterial struct {
	DriveFile *struct {
		DriveFile struct {
			ID            string `json:"id"`
			Title         string `json:"title"`
			AlternateLink string `json:"alternateLink"`
		} `json:"driveFile"`
	} `json:"driveFile"`
	Link *struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	} `json:"link"`
	YoutubeVideo *struct {
		ID            string `json:"id"`
		Title         string `json:"title"`
		AlternateLink string `json:"alternateLink"`
	} `json:"youtubeVideo"`
	Form *struct {
		FormURL string `json:"formUrl"`
		Title   string `json:"title"`
	} `json:"form"`
}

type gWork struct {
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	Description   string  `json:"description"`
	AlternateLink string  `json:"alternateLink"`
	CreationTime  string  `json:"creationTime"`
	UpdateTime    string  `json:"updateTime"`
	WorkType      string  `json:"workType"`
	MaxPoints     float64 `json:"maxPoints"`
	DueDate       *struct {
		Year, Month, Day int
	} `json:"dueDate"`
	DueTime *struct {
		Hours, Minutes int
	} `json:"dueTime"`
	Materials              []gMaterial `json:"materials"`
	MultipleChoiceQuestion *struct {
		Choices []string `json:"choices"`
	} `json:"multipleChoiceQuestion"`
}

func (w gWork) due() time.Time {
	if w.DueDate == nil {
		return time.Time{}
	}
	h, m := 23, 59
	if w.DueTime != nil {
		h, m = w.DueTime.Hours, w.DueTime.Minutes
	}
	// o Classroom informa o prazo em UTC
	return time.Date(w.DueDate.Year, time.Month(w.DueDate.Month), w.DueDate.Day, h, m, 0, 0, time.UTC).Local()
}

func gTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t.Local()
}

func (w gWork) materials() []TaskMaterial {
	var mats []TaskMaterial
	for _, m := range w.Materials {
		switch {
		case m.DriveFile != nil:
			mats = append(mats, TaskMaterial{Title: m.DriveFile.DriveFile.Title, URL: m.DriveFile.DriveFile.AlternateLink, Kind: "drive"})
		case m.Link != nil:
			mats = append(mats, TaskMaterial{Title: m.Link.Title, URL: m.Link.URL, Kind: "link"})
		case m.YoutubeVideo != nil:
			mats = append(mats, TaskMaterial{Title: m.YoutubeVideo.Title, URL: m.YoutubeVideo.AlternateLink, Kind: "youtube"})
		case m.Form != nil:
			mats = append(mats, TaskMaterial{Title: m.Form.Title, URL: m.Form.FormURL, Kind: "form"})
		}
	}
	return mats
}

var unaccent = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i",
	"ó", "o", "ô", "o", "õ", "o", "ú", "u", "ü", "u", "ç", "c",
)

var (
	slidesWords = []string{"apresentacao", "slides", "slide", "seminario", "pitch"}
	codeWords   = []string{"codigo", "implemente", "implementar", "implementacao", "programa", "script", "sql", "github",
		"repositorio", "algoritmo", "funcao", "classe", "api", "django", "python", "java", "javascript", "html", "css",
		"crud", "query", "consulta", "tabela", "tables", "table", "insert", "select", "create", "commit", "deploy"}
	docWords = []string{"relatorio", "resumo", "redacao", "resenha", "pesquisa", "artigo", "texto", "dissertacao",
		"fichamento", "documento", "pdf", "proposta", "diagrama", "modelo", "mapa"}
)

// ClassifyWork deduz o tipo prático a partir do tipo do Classroom, dos anexos e do enunciado.
func ClassifyWork(workType, title, description string, mats []TaskMaterial) WorkKind {
	switch workType {
	case "SHORT_ANSWER_QUESTION":
		return KindQuestion
	case "MULTIPLE_CHOICE_QUESTION":
		return KindChoice
	}
	for _, m := range mats {
		if m.Kind == "form" || strings.Contains(m.URL, "docs.google.com/forms") || strings.Contains(m.URL, "forms.gle") {
			return KindQuiz
		}
	}
	// o título manda; o enunciado só desempata quando o título não diz nada
	for _, text := range []string{title, description} {
		words := map[string]bool{}
		for _, w := range strings.FieldsFunc(unaccent.Replace(strings.ToLower(text)), func(r rune) bool {
			return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
		}) {
			words[w] = true
		}
		has := func(list []string) bool {
			for _, w := range list {
				if words[w] {
					return true
				}
			}
			return false
		}
		switch {
		case has(slidesWords):
			return KindSlides
		case has(codeWords):
			return KindCode
		case has(docWords):
			return KindDoc
		}
	}
	return KindTask
}

// Courses lista as turmas ativas em que a pessoa é aluna.
func (c *Classroom) Courses() ([]Course, error) {
	return listAll[Course](c, "courses?courseStates=ACTIVE&studentId=me&pageSize=50&fields=courses(id,name,alternateLink,ownerId),nextPageToken", "courses", 4)
}

// Teacher devolve o nome do professor dono da turma (ou do primeiro listado, se o dono não aparece):
// turmas costumam ter coordenadores e monitores cadastrados como professores também.
func (c *Classroom) Teacher(course Course) (string, error) {
	var out struct {
		Teachers []struct {
			UserID  string `json:"userId"`
			Profile struct {
				Name struct {
					FullName string `json:"fullName"`
				} `json:"name"`
			} `json:"profile"`
		} `json:"teachers"`
	}
	if err := c.get("courses/"+course.ID+"/teachers?pageSize=30&fields=teachers(userId,profile(name(fullName)))", &out); err != nil {
		return "", err
	}
	if len(out.Teachers) == 0 {
		return "", nil
	}
	for _, t := range out.Teachers {
		if t.UserID == course.Owner && course.Owner != "" {
			return t.Profile.Name.FullName, nil
		}
	}
	return out.Teachers[0].Profile.Name.FullName, nil
}

// Probe devolve uma marca da atividade mexida por último na turma. É a consulta barata do
// monitor: uma resposta de poucos bytes que só muda quando o professor cria ou edita algo.
func (c *Classroom) Probe(courseID string) (string, error) {
	var out struct {
		CourseWork []struct {
			ID         string `json:"id"`
			UpdateTime string `json:"updateTime"`
		} `json:"courseWork"`
	}
	if err := c.get("courses/"+courseID+"/courseWork?orderBy=updateTime%20desc&pageSize=1&fields=courseWork(id,updateTime)", &out); err != nil {
		return "", err
	}
	if len(out.CourseWork) == 0 {
		return "-", nil
	}
	return out.CourseWork[0].ID + "@" + out.CourseWork[0].UpdateTime, nil
}

// taskWindow é até quando uma atividade vencida (ou sem prazo) ainda interessa.
const taskWindow = 60 * 24 * time.Hour

// SyncCourse traz as atividades recentes da turma já com a situação da entrega e a nota.
func (c *Classroom) SyncCourse(course Course) ([]Task, error) {
	type gSub struct {
		CourseWorkID  string   `json:"courseWorkId"`
		State         string   `json:"state"`
		AssignedGrade *float64 `json:"assignedGrade"`
		UpdateTime    string   `json:"updateTime"`
	}
	var (
		work   []gWork
		subs   []gSub
		e1, e2 error
		wg     sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		work, e1 = listAll[gWork](c, "courses/"+course.ID+"/courseWork?orderBy=updateTime%20desc&pageSize=50"+
			"&fields=courseWork(id,title,description,alternateLink,creationTime,updateTime,workType,maxPoints,dueDate,dueTime,materials,multipleChoiceQuestion),nextPageToken", "courseWork", 3)
	}()
	go func() {
		defer wg.Done()
		subs, e2 = listAll[gSub](c, "courses/"+course.ID+"/courseWork/-/studentSubmissions?userId=me&pageSize=100"+
			"&fields=studentSubmissions(courseWorkId,state,assignedGrade,updateTime),nextPageToken", "studentSubmissions", 5)
	}()
	wg.Wait()
	for _, e := range []error{e1, e2} {
		if e != nil {
			return nil, e
		}
	}

	byWork := make(map[string]gSub, len(subs))
	for _, s := range subs {
		byWork[s.CourseWorkID] = s
	}
	now := time.Now()
	cutoff := now.Add(-taskWindow)
	var tasks []Task
	for _, w := range work {
		due, created := w.due(), gTime(w.CreationTime)
		if !due.IsZero() && due.Before(cutoff) {
			continue
		}
		if due.IsZero() && !created.IsZero() && created.Before(cutoff) {
			continue
		}
		mats := w.materials()
		t := Task{
			ID:          w.ID,
			Title:       w.Title,
			Description: strings.TrimSpace(w.Description),
			Course:      course.Name,
			CourseID:    course.ID,
			Link:        w.AlternateLink,
			Due:         due,
			Materials:   mats,
			Kind:        ClassifyWork(w.WorkType, w.Title, w.Description, mats),
			State:       StatePending,
			MaxPoints:   w.MaxPoints,
			Created:     created,
			Updated:     gTime(w.UpdateTime),
		}
		if w.MultipleChoiceQuestion != nil {
			t.Choices = w.MultipleChoiceQuestion.Choices
		}
		if s, ok := byWork[w.ID]; ok {
			switch s.State {
			case "TURNED_IN":
				t.State = StateTurnedIn
			case "RETURNED":
				t.State = StateReturned
			}
			t.Grade = s.AssignedGrade
			t.Handled = gTime(s.UpdateTime)
		}
		t.Late = t.Pending() && !due.IsZero() && due.Before(now)
		tasks = append(tasks, t)
	}
	return tasks, nil
}

// TokenInfo pergunta ao Google os escopos e a validade de um access token.
func TokenInfo(access string) (scopes []string, expires time.Duration, err error) {
	resp, err := NewGoogleClient(10 * time.Second).Get("https://oauth2.googleapis.com/tokeninfo?access_token=" + url.QueryEscape(access))
	if err != nil {
		return nil, 0, ErrGoogleOffline
	}
	defer resp.Body.Close()
	var out struct {
		Scope     string `json:"scope"`
		ExpiresIn string `json:"expires_in"`
		Error     string `json:"error_description"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 {
		return nil, 0, fmt.Errorf("google recusou o token: %s", out.Error)
	}
	secs, _ := strconv.Atoi(out.ExpiresIn)
	return strings.Fields(out.Scope), time.Duration(secs) * time.Second, nil
}

// SubmissionState consulta só a entrega de uma atividade: usado para confirmar que ela foi entregue.
func (c *Classroom) SubmissionState(courseID, workID string) (state string, grade *float64, err error) {
	var out struct {
		StudentSubmissions []struct {
			State         string   `json:"state"`
			AssignedGrade *float64 `json:"assignedGrade"`
		} `json:"studentSubmissions"`
	}
	if err := c.get("courses/"+courseID+"/courseWork/"+workID+"/studentSubmissions?userId=me&fields=studentSubmissions(state,assignedGrade)", &out); err != nil {
		return "", nil, err
	}
	if len(out.StudentSubmissions) == 0 {
		return StatePending, nil, nil
	}
	s := out.StudentSubmissions[0]
	switch s.State {
	case "TURNED_IN":
		return StateTurnedIn, s.AssignedGrade, nil
	case "RETURNED":
		return StateReturned, s.AssignedGrade, nil
	}
	return StatePending, s.AssignedGrade, nil
}

// SortTasks ordena por prazo, deixando as sem prazo por último.
func SortTasks(all []Task) {
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Due.IsZero() != all[j].Due.IsZero() {
			return !all[i].Due.IsZero()
		}
		return all[i].Due.Before(all[j].Due)
	})
}

// FetchPendingTasks lista tarefas não entregues com prazo futuro, atrasadas há até 60 dias ou sem prazo.
func (c *Classroom) FetchPendingTasks() ([]Task, error) {
	courses, err := c.Courses()
	if err != nil {
		return nil, err
	}
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		all  []Task
		fail error
		sem  = make(chan struct{}, 4)
	)
	for _, course := range courses {
		wg.Add(1)
		go func(course Course) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			tasks, err := c.SyncCourse(course)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				// uma turma bloqueada ou instável não derruba as outras
				if errors.Is(err, ErrClassroomAuth) {
					fail = err
				}
				return
			}
			for _, t := range tasks {
				if t.Pending() {
					all = append(all, t)
				}
			}
		}(course)
	}
	wg.Wait()
	if fail != nil {
		return nil, fail
	}
	SortTasks(all)
	return all, nil
}

// HasGoogleCreds diz se há um client ID configurado.
func (g GoogleCreds) Configured() bool { return strings.TrimSpace(g.ClientID) != "" }
