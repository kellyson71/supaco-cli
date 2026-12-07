package api

import (
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// Algumas redes (firewall de campus, DPI) derrubam o handshake TLS 1.3 do Go ("connection
// reset by peer"), enquanto TLS 1.2 passa normal. O transporte abaixo tenta o padrão e, se a
// conexão for derrubada, refaz em TLS 1.2 e passa a usá-lo daí em diante (no mesmo processo).
type fallbackTransport struct {
	base, tls12 *http.Transport
	sticky      atomic.Bool
}

// WithTLSFallback embrulha um transporte com a recuperação para TLS 1.2.
func WithTLSFallback(base *http.Transport) http.RoundTripper {
	t12 := base.Clone()
	cfg := &tls.Config{}
	if base.TLSClientConfig != nil {
		cfg = base.TLSClientConfig.Clone()
	}
	cfg.MinVersion, cfg.MaxVersion = tls.VersionTLS12, tls.VersionTLS12
	t12.TLSClientConfig = cfg
	return &fallbackTransport{base: base, tls12: t12}
}

func (f *fallbackTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if f.sticky.Load() {
		return f.tls12.RoundTrip(req)
	}
	resp, err := f.base.RoundTrip(req)
	if err == nil || !isReset(err) {
		return resp, err
	}
	// refaz a requisição (o corpo precisa ser reenviável: GetBody existe para strings/bytes)
	retry := req.Clone(req.Context())
	if req.Body != nil && req.Body != http.NoBody {
		if req.GetBody == nil {
			return nil, err
		}
		body, gerr := req.GetBody()
		if gerr != nil {
			return nil, err
		}
		retry.Body = body
	}
	resp, err2 := f.tls12.RoundTrip(retry)
	if err2 == nil {
		f.sticky.Store(true)
		return resp, nil
	}
	return nil, err
}

// ForcedTLS12 diz se algum transporte do processo precisou cair para TLS 1.2.
func ForcedTLS12() bool { return googleTransport.(*fallbackTransport).sticky.Load() }

func isReset(err error) bool {
	if errors.Is(err, syscall.ECONNRESET) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "connection reset") || (strings.Contains(s, "tls: ") && strings.Contains(s, "handshake"))
}

var googleTransport = func() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = 12
	return WithTLSFallback(t)
}()

// NewGoogleClient devolve um cliente HTTP para as APIs do Google com o fallback de TLS.
func NewGoogleClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: googleTransport}
}
