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

var ErrClassroomAuth = errors.New("reconecte o Google Classroom: supaco google login")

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
	client := &http.Client{Timeout: 5 * time.Second}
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
	resp, err := (&http.Client{Timeout: 15 * time.Second}).PostForm(googleTokenURL, form)
	if err != nil {
		return nil, ErrOffline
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

	http *http.Client
}

func NewClassroom(creds GoogleCreds, tok GoogleToken) *Classroom {
	return &Classroom{Creds: creds, Token: tok, http: &http.Client{Timeout: 20 * time.Second}}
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

func (c *Classroom) get(path string, out interface{}) error {
	token, err := c.accessToken()
	if err != nil {
		return err
	}
	req, _ := http.NewRequest("GET", classroomURL+path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return ErrOffline
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return ErrClassroomAuth
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("classroom respondeu %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

type TaskMaterial struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Task é uma atividade do Classroom ainda não entregue.
type Task struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Course      string         `json:"course"`
	Professor   string         `json:"professor,omitempty"`
	Link        string         `json:"link"`
	Due         time.Time      `json:"due"` // zero = sem prazo
	Late        bool           `json:"late"`
	Materials   []TaskMaterial `json:"materials,omitempty"`
}

func (t Task) HasDue() bool { return !t.Due.IsZero() }

type gCourse struct{ ID, Name string }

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
	ID            string      `json:"id"`
	Title         string      `json:"title"`
	Description   string      `json:"description"`
	AlternateLink string      `json:"alternateLink"`
	CreationTime  string      `json:"creationTime"`
	DueDate       *struct {
		Year, Month, Day int
	} `json:"dueDate"`
	DueTime *struct {
		Hours, Minutes int
	} `json:"dueTime"`
	Materials []gMaterial `json:"materials"`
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

func (w gWork) created() time.Time {
	t, _ := time.Parse(time.RFC3339, w.CreationTime)
	return t.Local()
}

// FetchPendingTasks lista tarefas não entregues com prazo futuro, atrasadas há até 60 dias ou sem prazo.
func (c *Classroom) FetchPendingTasks() ([]Task, error) {
	var courses struct {
		Courses []gCourse `json:"courses"`
	}
	if err := c.get("courses?courseStates=ACTIVE&studentId=me&pageSize=50", &courses); err != nil {
		return nil, err
	}

	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		all  []Task
		fail error
	)
	now := time.Now()
	cutoff := now.AddDate(0, 0, -60)
	for _, course := range courses.Courses {
		wg.Add(1)
		go func(course gCourse) {
			defer wg.Done()
			var work struct {
				CourseWork []gWork `json:"courseWork"`
			}
			var subs struct {
				StudentSubmissions []struct {
					CourseWorkID string `json:"courseWorkId"`
					State        string `json:"state"`
				} `json:"studentSubmissions"`
			}
			var wg2 sync.WaitGroup
			var e1, e2 error
			wg2.Add(2)
			go func() {
				defer wg2.Done()
				e1 = c.get("courses/"+course.ID+"/courseWork?orderBy=dueDate%20desc&pageSize=40", &work)
			}()
			go func() {
				defer wg2.Done()
				e2 = c.get("courses/"+course.ID+"/courseWork/-/studentSubmissions?pageSize=100", &subs)
			}()
			wg2.Wait()
			for _, e := range []error{e1, e2} {
				if errors.Is(e, ErrClassroomAuth) {
					mu.Lock()
					fail = e
					mu.Unlock()
					return
				}
			}
			done := map[string]bool{}
			for _, s := range subs.StudentSubmissions {
				if s.State == "TURNED_IN" || s.State == "RETURNED" {
					done[s.CourseWorkID] = true
				}
			}
			var local []Task
			for _, w := range work.CourseWork {
				if done[w.ID] {
					continue
				}
				due := w.due()
				if !due.IsZero() && due.Before(cutoff) {
					continue
				}
				if due.IsZero() && !w.created().IsZero() && w.created().Before(cutoff) {
					continue
				}
				var mats []TaskMaterial
				for _, m := range w.Materials {
					if m.DriveFile != nil {
						mats = append(mats, TaskMaterial{
							Title: m.DriveFile.DriveFile.Title,
							URL:   m.DriveFile.DriveFile.AlternateLink,
						})
					}
					if m.Link != nil {
						mats = append(mats, TaskMaterial{
							Title: m.Link.Title,
							URL:   m.Link.URL,
						})
					}
					if m.YoutubeVideo != nil {
						mats = append(mats, TaskMaterial{
							Title: m.YoutubeVideo.Title,
							URL:   m.YoutubeVideo.AlternateLink,
						})
					}
					if m.Form != nil {
						mats = append(mats, TaskMaterial{
							Title: m.Form.Title,
							URL:   m.Form.FormURL,
						})
					}
				}
				local = append(local, Task{
					ID:          w.ID,
					Title:       w.Title,
					Description: strings.TrimSpace(w.Description),
					Course:      course.Name,
					Link:        w.AlternateLink,
					Due:         due,
					Late:        !due.IsZero() && due.Before(now),
					Materials:   mats,
				})
			}
			mu.Lock()
			all = append(all, local...)
			mu.Unlock()
		}(course)
	}
	wg.Wait()
	if fail != nil {
		return nil, fail
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Due.IsZero() != all[j].Due.IsZero() {
			return !all[i].Due.IsZero()
		}
		return all[i].Due.Before(all[j].Due)
	})
	return all, nil
}

// HasGoogleCreds diz se há um client ID configurado.
func (g GoogleCreds) Configured() bool { return strings.TrimSpace(g.ClientID) != "" }
