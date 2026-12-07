package pessoal

import (
	"errors"
	"net"
	"sync"
	"time"
)

// Quando o painel falha (Blob suspenso, função fora do ar, limite da Vercel), tentar de novo a cada ciclo
// do monitor só gasta a cota da conta. Cada rotina espera cada vez mais entre as tentativas: 1 min, 2, 4…
// até 1 h. Um envio bem-sucedido zera a espera.

const (
	backoffMin = time.Minute
	backoffMax = time.Hour
)

type backoff struct {
	mu    sync.Mutex
	delay map[string]time.Duration
	until map[string]time.Time
}

var pause = &backoff{delay: map[string]time.Duration{}, until: map[string]time.Time{}}

// wait diz quanto falta para a rotina poder tentar de novo (0: pode agora).
func (b *backoff) wait(name string) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	if d := time.Until(b.until[name]); d > 0 {
		return d
	}
	return 0
}

// fail registra uma falha e dobra a espera.
func (b *backoff) fail(name string) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.delay[name] * 2
	if d < backoffMin {
		d = backoffMin
	}
	if d > backoffMax {
		d = backoffMax
	}
	b.delay[name], b.until[name] = d, time.Now().Add(d)
	return d
}

func (b *backoff) ok(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.delay, name)
	delete(b.until, name)
}

// httpError é uma resposta diferente de 200 do painel.
type httpError struct {
	Status int
	What   string
}

func (e *httpError) Error() string { return e.What }

// serverDown diz se o erro é do painel como um todo (não de um arquivo): aí não adianta tentar os outros.
func serverDown(err error) bool {
	if err == nil {
		return false
	}
	var he *httpError
	if errors.As(err, &he) {
		return he.Status >= 500 || he.Status == 429 || he.Status == 401 || he.Status == 403
	}
	var ce *commandHTTPError
	if errors.As(err, &ce) {
		return ce.Status >= 500 || ce.Status == 429 || ce.Status == 401 || ce.Status == 403
	}
	var ne net.Error // sem rede, DNS, timeout (o *url.Error do http.Client cai aqui)
	return errors.As(err, &ne)
}
