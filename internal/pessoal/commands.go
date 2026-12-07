package pessoal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

// Pedidos de entrega feitos na página: o monitor do PC busca e roda o mesmo "Enviar" da ilha
// (o Google não deixa um app de terceiros entregar pela API, então a entrega passa pelo Chrome).

type commandHTTPError struct {
	Status int
	Op     string
}

func (e *commandHTTPError) Error() string {
	return fmt.Sprintf("painel respondeu %d em %s", e.Status, e.Op)
}

type Command struct {
	ID     string `json:"id"`
	Task   string `json:"task"`
	Action string `json:"action"` // send | review
	Status string `json:"status"`
	At     int64  `json:"at"`
}

func call(cfg *config.Config, method, op string, body interface{}, out interface{}) error {
	token, err := data.New(cfg).Client.ValidToken()
	if err != nil {
		return fmt.Errorf("sem sessão do SUAP: %w", err)
	}
	var reader *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, URL(cfg)+"?op="+op, reader)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return &commandHTTPError{Status: resp.StatusCode, Op: op}
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func setStatus(cfg *config.Config, c Command, status, detail string) error {
	return call(cfg, "POST", "cmdstatus", map[string]interface{}{"id": c.ID, "at": c.At, "status": status, "detail": detail}, nil)
}

// Poll busca os pedidos na fila e executa um de cada vez. Devolve quantos rodou.
func Poll(cfg *config.Config, logf func(string, ...interface{})) (int, error) {
	if pause.wait("cmds") > 0 {
		return 0, nil // o painel falhou há pouco: espera antes de perguntar de novo
	}
	unlock, ok := config.TryLock("pessoal-cmds")
	if !ok {
		return 0, nil // outra rodada ainda está entregando
	}
	defer unlock()
	n, err := poll(cfg, logf)
	if serverDown(err) {
		pause.fail("cmds")
	} else if err == nil {
		pause.ok("cmds")
	}
	return n, err
}

func poll(cfg *config.Config, logf func(string, ...interface{})) (int, error) {
	if err := flushAcknowledgements(func(a acknowledgement) error { return setStatus(cfg, a.Command, a.Status, a.Detail) }); err != nil {
		logf("Confirmação aguardando sincronização: %v", err)
	}
	finish := func(c Command, status, detail string) {
		if err := queueAcknowledgement(acknowledgement{Command: c, Status: status, Detail: detail}); err != nil {
			logf("Não consegui persistir o resultado: %v", err)
			if err := setStatus(cfg, c, status, detail); err != nil {
				logf("Resultado não sincronizado: %v", err)
			}
			return
		}
		if err := flushAcknowledgements(func(a acknowledgement) error { return setStatus(cfg, a.Command, a.Status, a.Detail) }); err != nil {
			logf("Resultado salvo para reenvio: %v", err)
		}
	}
	var queue []Command
	if err := call(cfg, "GET", "cmds", nil, &queue); err != nil {
		return 0, err
	}
	for _, c := range queue {
		if c.Action != "send" && c.Action != "review" {
			finish(c, "failed", "ação desconhecida")
			continue
		}
		if time.Since(time.UnixMilli(c.At)) > 15*time.Minute {
			finish(c, "failed", "pedido expirou; peça novamente")
			continue
		}
		it := watch.Load().Tasks[c.Task]
		if it == nil {
			finish(c, "failed", "o monitor não conhece esta atividade")
			continue
		}
		if !it.Pending() {
			finish(c, "done", "já estava entregue")
			continue
		}
		if err := setStatus(cfg, c, "running", "abrindo o Classroom no PC"); err != nil {
			logf("Pedido não adquirido: %v", err)
			continue
		}
		logf("Painel pessoal: entrega pedida pela página (%s) — %s", c.Action, it.Title)
		err := runDeliver(c)
		state := watch.Load().Tasks[c.Task]
		switch {
		case state != nil && state.State == api.StateTurnedIn:
			finish(c, "done", "entregue e confirmada no Classroom")
		case c.Action == "review" && err == nil:
			finish(c, "done", "aberta no PC com os anexos; falta clicar em Entregar")
		case err != nil:
			finish(c, "failed", err.Error())
		default:
			finish(c, "failed", "o Classroom ainda não mostra como entregue: confira no PC")
		}
	}
	if len(queue) > 0 {
		_, _ = Push(cfg, true)
	}
	return len(queue), nil
}

// runDeliver roda `supaco entregar <id> [--enviar] --auto` e espera (até 15 min).
func runDeliver(c Command) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{"entregar", c.Task, "--auto"}
	if c.Action != "review" {
		args = append(args, "--enviar")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, args...)
	logDir := filepath.Join(config.Dir(), "logs")
	_ = os.MkdirAll(logDir, 0755)
	if out, err := os.OpenFile(filepath.Join(logDir, "entrega-painel.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
		defer out.Close()
		fmt.Fprintf(out, "\n=== %s · pedido %s (%s)\n", time.Now().Format("02/01 15:04"), c.ID, c.Action)
		cmd.Stdout, cmd.Stderr = out, out
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("a entrega parou: %v", err)
	}
	return nil
}

type acknowledgement struct {
	Command Command `json:"command"`
	Status  string  `json:"status"`
	Detail  string  `json:"detail"`
}

func acknowledgementsPath() string {
	return filepath.Join(config.Dir(), "pessoal-acknowledgements.json")
}
func readAcknowledgements() []acknowledgement {
	var pending []acknowledgement
	b, _ := os.ReadFile(acknowledgementsPath())
	_ = json.Unmarshal(b, &pending)
	return pending
}
func saveAcknowledgements(pending []acknowledgement) error {
	b, _ := json.Marshal(pending)
	return config.WriteFileAtomic(acknowledgementsPath(), b, 0600)
}

// Poll holds pessoal-cmds across execution and acknowledgement updates.
func queueAcknowledgement(a acknowledgement) error {
	pending := readAcknowledgements()
	for i, old := range pending {
		if old.Command.ID == a.Command.ID && old.Command.At == a.Command.At {
			pending[i] = a
			return saveAcknowledgements(pending)
		}
	}
	return saveAcknowledgements(append(pending, a))
}
func flushAcknowledgements(send func(acknowledgement) error) error {
	pending := readAcknowledgements()
	for len(pending) > 0 {
		err := send(pending[0])
		var response *commandHTTPError
		// A newer attempt owns the slot: never overwrite it with an old acknowledgement.
		if err != nil && !(errors.As(err, &response) && (response.Status == 409 || response.Status == 404)) {
			return err
		}
		pending = pending[1:]
		if err := saveAcknowledgements(pending); err != nil {
			return err
		}
	}
	return nil
}
