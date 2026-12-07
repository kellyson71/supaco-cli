package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type Config struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	Matricula    string `json:"matricula"`
	Senha        string `json:"senha,omitempty"`

	// Serio desliga as frases e memes do "posso faltar?" (padrão: zueira ligada).
	Serio bool `json:"serio,omitempty"`

	// Google Classroom (opcional). Client ID de app "Desktop" criado no Google Cloud.
	GoogleClientID     string    `json:"google_client_id,omitempty"`
	GoogleClientSecret string    `json:"google_client_secret,omitempty"`
	GoogleAccess       string    `json:"google_access,omitempty"`
	GoogleRefresh      string    `json:"google_refresh,omitempty"`
	GoogleExpiry       time.Time `json:"google_expiry,omitempty"`
	// GoogleLinkedAt marca o último consentimento: serve para explicar quedas de sessão
	// (app OAuth em modo "Teste" perde o refresh token em 7 dias).
	GoogleLinkedAt time.Time `json:"google_linked_at,omitempty"`

	// Nome aparece no cabeçalho dos documentos.
	Nome string `json:"nome,omitempty"`

	// ChromeProfile é o perfil do Chrome em que o Classroom está logado (nome, pasta ou e-mail).
	// Vazio = descobre sozinho pelo domínio do e-mail acadêmico.
	ChromeProfile string `json:"chrome_profile,omitempty"`
	// EntregaSemPush desliga o commit e push automáticos da pasta da atividade ao entregar.
	EntregaSemPush bool `json:"entrega_sem_push,omitempty"`
	// PessoalSync envia o retrato das atividades para o painel pessoal (supaco-react /pessoal).
	PessoalSync bool   `json:"pessoal_sync,omitempty"`
	PessoalURL  string `json:"pessoal_url,omitempty"`
	// EntregaNaoAbrir: no fim do prazo, só avisa; não abre o Classroom sozinho.
	EntregaNaoAbrir bool `json:"entrega_nao_abrir,omitempty"`

	// DefaultAI define o agente de IA padrão (agy, claude, codex)
	DefaultAI string `json:"default_ai,omitempty"`
	// ClaudeModel é o modelo passado ao Claude Code (padrão: Sonnet 5.5).
	ClaudeModel string `json:"claude_model,omitempty"`

	// Vigiar (auto-resolve de tarefas do Classroom)
	VigiarInterval      string   `json:"vigiar_interval,omitempty"` // "5m"
	VigiarAutoResolve   bool     `json:"vigiar_auto_resolve"`       // true
	VigiarTool          string   `json:"vigiar_tool,omitempty"`     // "claude"
	VigiarIgnoreCourses []string `json:"vigiar_ignore_courses,omitempty"`
	VigiarNotify        bool     `json:"vigiar_notify"` // true
	// VigiarIsland: a Dynamic Island mostra os eventos; as notificações de desktop ficam caladas.
	VigiarIsland bool `json:"vigiar_island,omitempty"`
}

func Dir() string {
	// SUPACO_DIR troca a pasta de dados (testes e contas separadas).
	if d := os.Getenv("SUPACO_DIR"); d != "" {
		return d
	}
	if d, err := os.UserConfigDir(); err == nil {
		// mantém ~/.config/supaco no Linux, que é onde já estavam os dados
		if home, _ := os.UserHomeDir(); home != "" && d == filepath.Join(home, ".config") {
			return filepath.Join(d, "supaco")
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "supaco")
}

func configPath() string { return filepath.Join(Dir(), "config.json") }

func Load() (*Config, error) {
	data, err := os.ReadFile(configPath())
	if err != nil {
		return &Config{}, nil
	}
	var cfg Config
	err = json.Unmarshal(data, &cfg)

	// Aplica defaults para campos ausentes em configs antigas
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(data, &raw)
	if _, ok := raw["vigiar_auto_resolve"]; !ok {
		cfg.VigiarAutoResolve = true
	}
	if _, ok := raw["vigiar_notify"]; !ok {
		cfg.VigiarNotify = true
	}
	return &cfg, err
}

// Save grava de forma atômica: nunca deixa um config.json pela metade.
func (c *Config) Save() error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(configPath(), data, 0600)
}

// WriteFileAtomic grava num temporário e renomeia: quem lê nunca vê o arquivo pela metade.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), perm); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Lock pega uma trava exclusiva entre processos (TUI, monitor e workers dividem os mesmos arquivos).
func Lock(name string) (unlock func()) {
	unlock, _ = lock(name, syscall.LOCK_EX)
	return unlock
}

// TryLock não espera: devolve ok=false se outro processo já segura a trava.
func TryLock(name string) (unlock func(), ok bool) {
	return lock(name, syscall.LOCK_EX|syscall.LOCK_NB)
}

func lock(name string, how int) (func(), bool) {
	_ = os.MkdirAll(Dir(), 0700)
	f, err := os.OpenFile(filepath.Join(Dir(), name+".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return func() {}, false
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		f.Close()
		return func() {}, false
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, true
}

// Update relê o config do disco, aplica só a alteração e grava, tudo sob trava.
// Processos de vida longa usam isto para persistir tokens sem apagar o que outro processo salvou.
func Update(fn func(c *Config)) (*Config, error) {
	defer Lock("config")()
	cfg, _ := Load()
	fn(cfg)
	return cfg, cfg.Save()
}

func Clear() error {
	return os.Remove(configPath())
}

// GoogleLinked diz se há uma conta Google conectada.
func (c *Config) GoogleLinked() bool { return c.GoogleRefresh != "" }

// GoogleCreds lê o client do config ou das variáveis de ambiente.
func (c *Config) GoogleClient() (id, secret string) {
	id, secret = c.GoogleClientID, c.GoogleClientSecret
	if v := os.Getenv("SUPACO_GOOGLE_CLIENT_ID"); v != "" {
		id = v
	}
	if v := os.Getenv("SUPACO_GOOGLE_CLIENT_SECRET"); v != "" {
		secret = v
	}
	return
}

// DefaultTool é o agente usado quando ninguém escolhe outro (padrão: claude).
func (c *Config) DefaultTool() string {
	if c == nil || c.DefaultAI == "" {
		return "claude"
	}
	return c.DefaultAI
}

// Model devolve o modelo do Claude Code para resolver e retomar atividades.
func (c *Config) Model() string {
	if c == nil || c.ClaudeModel == "" {
		return "claude-sonnet-5-5"
	}
	return c.ClaudeModel
}

// ── Vigiar settings (com defaults seguros) ─────────────────────────────────────

// WatchInterval devolve o intervalo de checagem do watcher.
// Padrão: 5 minutos. Valores < 10s são forçados para 5 min.
func (c *Config) WatchInterval() time.Duration {
	if c == nil || c.VigiarInterval == "" {
		return 5 * time.Minute
	}
	d, err := time.ParseDuration(c.VigiarInterval)
	if err != nil || d < 10*time.Second {
		return 5 * time.Minute
	}
	return d
}

// IsAutoResolve diz se novas tasks do Classroom devem ser resolvidas automaticamente.
func (c *Config) IsAutoResolve() bool {
	return c != nil && c.VigiarAutoResolve
}

// WatchTool devolve a IA preferida para auto-resolução (padrão: claude).
func (c *Config) WatchTool() string {
	if c == nil || c.VigiarTool == "" {
		return "claude"
	}
	return c.VigiarTool
}

// ShouldIgnoreCourse filtra disciplinas que o usuário não quer monitorar.
func (c *Config) ShouldIgnoreCourse(course string) bool {
	if c == nil {
		return false
	}
	for _, ig := range c.VigiarIgnoreCourses {
		if strings.EqualFold(strings.TrimSpace(ig), strings.TrimSpace(course)) {
			return true
		}
	}
	return false
}
