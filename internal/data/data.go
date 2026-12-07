// Package data junta API + cache numa única fonte para a UI e os comandos rápidos.
package data

import (
	"errors"
	"sync"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/cache"
	"github.com/kellyson71/supaco-cli/internal/config"
)

type Snapshot struct {
	Matricula   string
	Semestre    string
	Academic    *api.AcademicData
	Diaries     []api.Diary
	Completion  *api.CompletionReqs
	Messages    *api.MessagesResponse
	Evaluations []api.Evaluation
	Tasks       []api.Task
	Aulas       []api.Aula
	Adjustments []api.AppliedShift // trocas de horário detectadas (com a decisão da pessoa)
	Calendar    *api.Calendar
	Frequency   *api.Frequency
	TasksLinked bool  // há conta Google conectada
	TasksErr    error // falha ao consultar o Classroom (ex.: precisa reconectar)
	UpdatedAt   time.Time
	Warning     string // aviso não fatal (ex.: offline, usando cache)
}

func (s *Snapshot) Empty() bool { return s == nil || (s.Academic == nil && len(s.Diaries) == 0) }

type Service struct {
	Client    *api.Client
	Cfg       *config.Config
	Classroom *api.Classroom // nil se não conectado
}

// New monta o serviço: cliente SUAP com refresh + relogin automático e Classroom se conectado.
func New(cfg *config.Config) *Service {
	s := &Service{Client: api.NewClient(), Cfg: cfg}
	s.Client.SetTokens(cfg.AccessToken, cfg.RefreshToken)
	s.Client.OnRefresh = func(access, refresh string) {
		cfg.AccessToken, cfg.RefreshToken = access, refresh
		config.Update(func(c *config.Config) { c.AccessToken, c.RefreshToken = access, refresh })
	}
	s.Client.Reauth = func() (*api.TokenPair, error) {
		if cfg.Matricula == "" || cfg.Senha == "" {
			return nil, api.ErrSessionExpired
		}
		return s.Client.Login(cfg.Matricula, cfg.Senha)
	}
	if cfg.GoogleLinked() {
		id, secret := cfg.GoogleClient()
		s.Classroom = api.NewClassroom(api.GoogleCreds{ClientID: id, ClientSecret: secret}, api.GoogleToken{
			Access: cfg.GoogleAccess, Refresh: cfg.GoogleRefresh, Expiry: cfg.GoogleExpiry,
		})
		s.Classroom.OnToken = func(t api.GoogleToken) {
			cfg.GoogleAccess, cfg.GoogleRefresh, cfg.GoogleExpiry = t.Access, t.Refresh, t.Expiry
			config.Update(func(c *config.Config) {
				c.GoogleAccess, c.GoogleRefresh, c.GoogleExpiry = t.Access, t.Refresh, t.Expiry
			})
		}
		s.Classroom.Reload = func() api.GoogleToken {
			disk, _ := config.Load()
			return api.GoogleToken{Access: disk.GoogleAccess, Refresh: disk.GoogleRefresh, Expiry: disk.GoogleExpiry}
		}
	}
	return s
}

// GoogleToken devolve o token de acesso do Google (se configurado).
func (s *Service) GoogleToken() string {
	if s.Classroom != nil {
		if tok, err := s.Classroom.AccessToken(); err == nil {
			return tok
		}
	}
	if s.Cfg != nil {
		return s.Cfg.GoogleAccess
	}
	return ""
}

// FromCache monta o que existe em disco, mesmo vencido. Instantâneo.
func (s *Service) FromCache() *Snapshot {
	return s.assemble(cache.Load(s.Cfg.Matricula))
}

func (s *Service) assemble(c *cache.Cache) *Snapshot {
	snap := &Snapshot{Matricula: s.Cfg.Matricula, Semestre: c.Semestre, TasksLinked: s.Classroom != nil, UpdatedAt: c.Updated()}
	if c.Academic.Usable() {
		snap.Academic = c.Academic.Data
	}
	if c.Completion.Usable() {
		snap.Completion = c.Completion.Data
	}
	if c.Messages.Usable() {
		snap.Messages = c.Messages.Data
	}
	if c.Evaluations.Usable() {
		snap.Evaluations = c.Evaluations.Data
	}
	if c.Tasks.Usable() {
		snap.Tasks = c.Tasks.Data
	}
	if c.Lessons.Usable() {
		snap.Aulas = c.Lessons.Data
	}
	if c.Calendar.Usable() {
		snap.Calendar = c.Calendar.Data
	}
	if c.Frequency.Usable() {
		snap.Frequency = c.Frequency.Data
	}
	if c.Diaries.Usable() {
		diaries := c.Diaries.Data
		if c.Boletim.Usable() {
			diaries = api.MergeBoletim(diaries, c.Boletim.Data)
		}
		if c.Stages.Usable() {
			for i := range diaries {
				diaries[i].Parciais = c.Stages.Data[idStr(diaries[i].ID)]
			}
		}
		// trocas de dia detectadas (calculadas só quando as aulas ou os diários mudam; aqui só aplica)
		if c.Shifts != nil {
			snap.Adjustments = api.ApplyShifts(diaries, c.Shifts.Data, loadDecisions(s.Cfg.Matricula))
		}
		snap.Diaries = diaries
	}
	return snap
}

func idStr(id int) string {
	b := []byte{}
	if id == 0 {
		return "0"
	}
	for id > 0 {
		b = append([]byte{byte('0' + id%10)}, b...)
		id /= 10
	}
	return string(b)
}

// Res seleciona quais recursos atualizar: comandos rápidos só pagam pelo que mostram.
type Res uint

const (
	ResAcademic Res = 1 << iota
	ResDiaries
	ResBoletim
	ResStages
	ResCompletion
	ResMessages
	ResEvaluations
	ResTasks
	ResLessons

	ResAll = ResAcademic | ResDiaries | ResBoletim | ResStages | ResCompletion | ResMessages | ResEvaluations | ResTasks | ResLessons
)

// NeedsRefresh diz se algum recurso principal está vencido.
func (s *Service) NeedsRefresh() bool { return s.NeedsRefreshOf(ResAll &^ ResStages) }

func (s *Service) NeedsRefreshOf(r Res) bool {
	c := cache.Load(s.Cfg.Matricula)
	stale := func(want Res, fresh bool) bool { return r&want != 0 && !fresh }
	return stale(ResAcademic, c.Academic.Fresh(cache.TTLAcademic)) ||
		stale(ResBoletim, c.Boletim.Fresh(cache.TTLBoletim)) ||
		stale(ResDiaries, c.Diaries.Fresh(cache.TTLDiaries)) ||
		stale(ResCompletion, c.Completion.Fresh(cache.TTLCompletion)) ||
		stale(ResMessages, c.Messages.Fresh(cache.TTLMessages)) ||
		stale(ResEvaluations, c.Evaluations.Fresh(cache.TTLEvaluations)) ||
		stale(ResLessons, c.Lessons.Fresh(cache.TTLLessons)) ||
		(s.Classroom != nil && stale(ResTasks, c.Tasks.Fresh(cache.TTLTasks)))
}

// Refresh busca só o que está vencido (ou tudo, com force), em paralelo, gravando cada
// recurso no cache assim que chega. Se a rede falhar, devolve o cache com Warning.
func (s *Service) Refresh(force bool) (*Snapshot, error) { return s.RefreshOf(force, ResAll) }

// RefreshOf é como Refresh, limitado aos recursos pedidos.
func (s *Service) RefreshOf(force bool, want Res) (*Snapshot, error) {
	mat := s.Cfg.Matricula
	c := cache.Load(mat)
	due := func(fresh bool) bool { return force || !fresh }
	need := func(r Res, fresh bool) bool { return want&r != 0 && due(fresh) }

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		tasksErr error

		diariesUpdated bool
	)
	fail := func(err error) {
		mu.Lock()
		if firstErr == nil || (errors.Is(err, api.ErrSessionExpired) && !errors.Is(firstErr, api.ErrSessionExpired)) {
			firstErr = err
		}
		mu.Unlock()
	}
	run := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }

	// Fase 1: tudo que não depende de mais nada
	periods := c.Periods
	needSemester := want&(ResDiaries|ResBoletim|ResStages) != 0
	if needSemester && due(c.Periods.Fresh(cache.TTLPeriods)) {
		run(func() {
			p, err := s.Client.GetPeriods()
			if err != nil || len(p) == 0 {
				if err != nil {
					fail(err)
				}
				return
			}
			e := cache.New(p)
			cache.Update(mat, func(c *cache.Cache) { c.Periods = e })
			mu.Lock()
			periods = e
			mu.Unlock()
		})
	}
	if need(ResAcademic, c.Academic.Fresh(cache.TTLAcademic)) {
		run(func() {
			a, err := s.Client.GetAcademicData()
			if err != nil {
				fail(err)
				return
			}
			cache.Update(mat, func(c *cache.Cache) { c.Academic = cache.New(a) })
		})
	}
	if need(ResCompletion, c.Completion.Fresh(cache.TTLCompletion)) {
		run(func() {
			if cr, err := s.Client.GetCompletionReqs(); err == nil {
				cache.Update(mat, func(c *cache.Cache) { c.Completion = cache.New(cr) })
			}
		})
	}
	if need(ResMessages, c.Messages.Fresh(cache.TTLMessages)) {
		run(func() {
			if m, err := s.Client.GetUnreadMessages(); err == nil {
				cache.Update(mat, func(c *cache.Cache) { c.Messages = cache.New(m) })
			}
		})
	}
	if need(ResEvaluations, c.Evaluations.Fresh(cache.TTLEvaluations)) {
		run(func() {
			if ev, err := s.Client.GetEvaluations(); err == nil {
				cache.Update(mat, func(c *cache.Cache) { c.Evaluations = cache.New(ev) })
			}
		})
	}
	if s.Classroom != nil && need(ResTasks, c.Tasks.Fresh(cache.TTLTasks)) {
		run(func() {
			t, err := s.Classroom.FetchPendingTasks()
			if err != nil {
				mu.Lock()
				tasksErr = err
				mu.Unlock()
				return
			}
			cache.Update(mat, func(c *cache.Cache) { c.Tasks = cache.New(t) })
		})
	}

	// Fase 2: diário e boletim dependem do semestre. Se já temos períodos em cache, não espera a fase 1.
	semestre := ""
	var latest *api.Period
	if periods.Usable() {
		semestre, latest = api.LatestSemester(periods.Data), api.LatestPeriod(periods.Data)
	} else {
		wg.Wait()
		if periods.Usable() {
			semestre, latest = api.LatestSemester(periods.Data), api.LatestPeriod(periods.Data)
		}
	}

	changed := c.Semestre != semestre
	if semestre != "" && needSemester {
		cache.Update(mat, func(c *cache.Cache) { c.Semestre = semestre })
		if need(ResDiaries, c.Diaries.Fresh(cache.TTLDiaries)) || (changed && want&ResDiaries != 0) {
			run(func() {
				d, err := s.Client.GetDiaries(semestre)
				if err != nil {
					fail(err)
					return
				}
				cache.Update(mat, func(c *cache.Cache) { c.Diaries = cache.New(d) })
				mu.Lock()
				diariesUpdated = true
				mu.Unlock()
			})
		}
		if latest != nil && (need(ResBoletim, c.Boletim.Fresh(cache.TTLBoletim)) || (changed && want&ResBoletim != 0)) {
			run(func() {
				b, err := s.Client.GetBoletim(latest.AnoLetivo, latest.PeriodoLetivo)
				if err != nil {
					fail(err)
					return
				}
				cache.Update(mat, func(c *cache.Cache) { c.Boletim = cache.New(b) })
			})
		}
	}
	wg.Wait()

	// Fase 3: calendário, frequência oficial e aulas lançadas (usadas pelo "posso faltar?")
	if latest != nil && want&ResLessons != 0 {
		cur := cache.Load(mat)
		lessonsUpdated := false
		var wg3 sync.WaitGroup
		cal := cur.Calendar
		if force || !cur.Calendar.Fresh(cache.TTLCalendar) {
			if c, err := s.Client.GetCalendar(latest.AnoLetivo, latest.PeriodoLetivo); err == nil && c != nil {
				cal = cache.New(c)
				cache.Update(mat, func(c *cache.Cache) { c.Calendar = cal })
			}
		}
		if force || !cur.Frequency.Fresh(cache.TTLLessons) {
			wg3.Add(1)
			go func() {
				defer wg3.Done()
				if f, err := s.Client.GetFrequency(latest.AnoLetivo, latest.PeriodoLetivo); err == nil {
					cache.Update(mat, func(c *cache.Cache) { c.Frequency = cache.New(f) })
				}
			}()
		}
		if force || !cur.Lessons.Fresh(cache.TTLLessons) {
			from := time.Now().AddDate(0, -3, 0)
			if cal.Usable() && cal.Data != nil {
				if st, ok := cal.Data.Start(); ok {
					from = st
				}
			}
			if l, err := s.Client.GetLessons(from); err == nil {
				cache.Update(mat, func(c *cache.Cache) { c.Lessons = cache.New(l) })
				lessonsUpdated = true
			}
		}
		wg3.Wait()
		// A detecção de trocas de horário só roda quando as aulas ou os diários mudaram
		// (ou nunca rodou); nas demais execuções o resultado guardado é só aplicado.
		if cur2 := cache.Load(mat); cur2.Diaries.Usable() && cur2.Lessons.Usable() && (lessonsUpdated || diariesUpdated || cur2.Shifts == nil) {
			var calStart time.Time
			if cur2.Calendar.Usable() && cur2.Calendar.Data != nil {
				calStart, _ = cur2.Calendar.Data.Start()
			}
			shifts := api.DetectShifts(cur2.Diaries.Data, cur2.Lessons.Data, time.Now(), calStart)
			cache.Update(mat, func(c *cache.Cache) { c.Shifts = cache.New(shifts) })
		}
	}

	// Fase 4: notas parciais (opcional; precisa dos diários)
	if semestre != "" && need(ResStages, cache.Load(mat).Stages.Fresh(cache.TTLStages)) {
		if cur := cache.Load(mat); cur.Diaries.Usable() {
			stages := s.Client.GetStageDetails(semestre, cur.Diaries.Data)
			cache.Update(mat, func(c *cache.Cache) { c.Stages = cache.New(stages) })
		}
	}

	snap := s.assemble(cache.Load(mat))
	snap.TasksErr = tasksErr
	if firstErr != nil {
		if errors.Is(firstErr, api.ErrSessionExpired) || errors.Is(firstErr, api.ErrBadCredentials) {
			return snap, api.ErrSessionExpired
		}
		if snap.Empty() {
			return snap, firstErr
		}
		snap.Warning = firstErr.Error() + " — mostrando dados salvos"
	}
	return snap, nil
}
