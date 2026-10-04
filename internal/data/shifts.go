package data

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
)

// As decisões sobre trocas de horário ficam em arquivo próprio (não no cache, que pode ser apagado).
func shiftsPath() string { return filepath.Join(config.Dir(), "shifts.json") }

type shiftFile map[string]map[string]api.ShiftDecision // matrícula → chave → decisão

func loadShiftFile() shiftFile {
	f := shiftFile{}
	if b, err := os.ReadFile(shiftsPath()); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	return f
}

func loadDecisions(matricula string) map[string]api.ShiftDecision {
	return loadShiftFile()[matricula]
}

// DecideShift grava a decisão sobre uma troca (nil = volta a "detectada").
func (s *Service) DecideShift(key string, d *api.ShiftDecision) error {
	f := loadShiftFile()
	if f[s.Cfg.Matricula] == nil {
		f[s.Cfg.Matricula] = map[string]api.ShiftDecision{}
	}
	if d == nil {
		delete(f[s.Cfg.Matricula], key)
	} else {
		f[s.Cfg.Matricula][key] = *d
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(config.Dir(), 0700); err != nil {
		return err
	}
	return os.WriteFile(shiftsPath(), b, 0600)
}
