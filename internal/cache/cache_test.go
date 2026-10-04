package cache

import (
	"testing"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
)

func TestRoundTripAndTTL(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	Update("123", func(c *Cache) {
		c.Messages = New(&api.MessagesResponse{Count: 2})
		c.Boletim = &Entry[[]api.BoletimEntry]{At: time.Now().Add(-time.Hour), Data: []api.BoletimEntry{{CodigoDiario: "1"}}}
	})
	c := Load("123")
	if !c.Messages.Fresh(TTLMessages) || c.Messages.Data.Count != 2 {
		t.Error("mensagens deveriam estar frescas")
	}
	if c.Boletim.Fresh(TTLBoletim) || !c.Boletim.Usable() {
		t.Error("boletim de 1h atrás: vencido, mas ainda utilizável offline")
	}
	if Load("999").Messages != nil {
		t.Error("cache de outra matrícula não pode vazar")
	}
	// atualizações de recursos diferentes não se sobrescrevem
	Update("123", func(c *Cache) { c.Semestre = "2025.1" })
	if c := Load("123"); c.Messages == nil || c.Semestre != "2025.1" {
		t.Error("update perdeu dados")
	}
}
