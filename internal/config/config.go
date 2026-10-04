package config

import (
	"encoding/json"
	"os"
	"path/filepath"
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

	// DefaultAI define o agente de IA padrão (agy, claude, codex)
	DefaultAI string `json:"default_ai,omitempty"`
}

func Dir() string {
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
	return &cfg, err
}

// Save grava de forma atômica: nunca deixa um config.json pela metade.
func (c *Config) Save() error {
	if err := os.MkdirAll(Dir(), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(Dir(), "config-*.tmp")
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
	if err := os.Chmod(tmp.Name(), 0600); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), configPath())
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
