package watch

import (
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/config"
)

// ErrAlreadyRunning: já existe um monitor nesta conta.
var ErrAlreadyRunning = errors.New("o monitor já está rodando")

// nextDelay decide quando verificar de novo. Com falha, recua (30 s, 1 min, 2 min… até 30 min).
// De madrugada ninguém posta atividade: se o intervalo não foi escolhido à mão, espaça para 30 min.
func nextDelay(cfg *config.Config, fails int, now time.Time) time.Duration {
	if fails > 0 {
		d := 30 * time.Second << uint(min(fails-1, 6))
		return min(d, 30*time.Minute)
	}
	base := cfg.WatchInterval()
	if h := now.Hour(); cfg.VigiarInterval == "" && (h >= 23 || h < 7) {
		return max(base, 30*time.Minute)
	}
	return base
}

// Poke pede ao monitor em execução uma verificação imediata. Devolve false se não há monitor.
// AfterCycle roda depois de cada verificação do monitor (ex.: enviar o painel pessoal).
// Fica fora do laço principal: se demorar ou falhar, não atrasa o monitor.
var AfterCycle func(logf func(format string, args ...interface{}))

func Poke() bool {
	pid := Load().DaemonPID
	if pid <= 0 || pid == os.Getpid() {
		return false
	}
	return syscall.Kill(pid, syscall.SIGUSR1) == nil
}

// Alive diz se há um monitor de pé.
func Alive() bool {
	pid := Load().DaemonPID
	return pid > 0 && syscall.Kill(pid, 0) == nil
}

// Run é o laço do monitor. Bloqueia até receber SIGTERM/SIGINT.
//
// O laço acorda a cada 30 s só para olhar o relógio de parede: é o que faz a verificação
// acontecer logo depois de o notebook voltar da suspensão (os timers do Go não contam o
// tempo dormindo). Rede só é usada quando chega a hora, ou quando alguém manda SIGUSR1.
func Run(log func(string)) error {
	unlock, ok := config.TryLock("watcher")
	if !ok {
		return ErrAlreadyRunning
	}
	defer unlock()

	eng := &Engine{Log: log, hold: true}
	ai.DropBaseline()
	Mutate(func(st *State) { st.DaemonPID = os.Getpid() })
	defer func() {
		Mutate(func(st *State) { st.DaemonPID = 0 })
		Publish()
	}()

	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGUSR1, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	defer signal.Stop(sig)

	eng.logf("Monitor iniciado.")
	next, full := time.Now(), true
	result := make(chan error, 1)
	running, requested := false, false
	localTick := func() {
		Mutate(func(st *State) { st.Heartbeat = time.Now() })
		eng.CheckDeadlines()
		Publish()
		if AfterCycle != nil {
			go AfterCycle(eng.logf)
		}
	}
	localTick()
	for {
		if !running && !time.Now().Before(next) {
			running = true
			doFull := full
			full = false
			go func() { result <- eng.Cycle(doFull) }()
		}
		select {
		case <-tick.C:
			localTick()
		case err := <-result:
			running = false
			cfg, _ := config.Load()
			st := Load()
			delay := nextDelay(cfg, 0, time.Now())
			if err != nil {
				delay = nextDelay(cfg, max(st.Fails, 1), time.Now())
			} else if st.Auth != AuthOK {
				delay = 30 * time.Minute
			}
			next = time.Now().Add(delay).Round(0)
			if requested {
				next, full, requested = time.Now(), true, false
			}
			Mutate(func(st *State) { st.NextCheck = next })
			localTick()
		case s := <-sig:
			if s == syscall.SIGTERM || s == syscall.SIGINT {
				eng.logf("Monitor encerrado.")
				return nil
			}
			if running {
				requested = true
			} else {
				next, full = time.Now(), true
			}
		}
	}

}

// SyncNow faz uma verificação completa: acorda o monitor se ele existe, ou roda um ciclo aqui mesmo.
func SyncNow(log func(string)) error {
	if Poke() {
		return nil
	}
	// sem monitor vivo, o PID gravado é resto de uma execução que morreu
	Mutate(func(st *State) { st.DaemonPID = 0 })
	return (&Engine{Log: log}).Cycle(true)
}
