package ai

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/kellyson71/supaco-cli/internal/notify"
)

// Sessão em segundo plano do Claude Code (`claude --bg`). É uma conversa de verdade, a mesma que
// `claude attach` abre num terminal: dá para ver o Claude trabalhando e responder quando ele
// pergunta algo que só a pessoa sabe. O worker acompanha pelo `claude agents --json` (trabalhando,
// esperando resposta, terminou) e pela transcrição que o Claude grava em ~/.claude/projects.

// errBgUnavailable: o Claude não subiu a sessão em segundo plano (pasta sem confiança, versão
// antiga). Quem chama volta para o `claude -p` de sempre.
var errBgUnavailable = errors.New("sessão em segundo plano indisponível")

type bgAgent struct {
	ID         string `json:"id"`
	SessionID  string `json:"sessionId"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Status     string `json:"status"`
	State      string `json:"state"`
	WaitingFor string `json:"waitingFor"`
}

func listBgAgents() ([]bgAgent, error) {
	out, err := exec.Command(GetToolPath(ToolClaude), "agents", "--json", "--all").Output()
	if err != nil {
		return nil, err
	}
	var list []bgAgent
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func findBgAgent(id string) (*bgAgent, error) {
	list, err := listBgAgents()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, nil
}

var reBackgrounded = regexp.MustCompile(`backgrounded · ([0-9a-f]{6,})`)

// StopBgSession encerra a sessão em segundo plano da atividade, se houver. A conversa fica
// guardada: `claude attach` reabre e `--resume` continua.
func StopBgSession(rec *AutoTaskRecord) {
	if rec == nil || rec.BgID == "" {
		return
	}
	_ = exec.Command(GetToolPath(ToolClaude), "stop", rec.BgID).Run()
}

// AttachArgs é o comando que abre a sessão da atividade num terminal.
func AttachArgs(rec *AutoTaskRecord) []string {
	return []string{GetToolPath(ToolClaude), "attach", rec.BgID}
}

func bgName(rec *AutoTaskRecord) string {
	return "supaco · " + rec.Title
}

// startBg sobe a vez do Claude e devolve o id curto que o `claude --bg` imprime. Para continuar a
// mesma conversa (correção pedida pelo revisor), a sessão é parada e retomada sem opções: com
// opções, ou com ela ainda viva, o Claude abre uma cópia.
func startBg(dir, prompt string, rec *AutoTaskRecord, resume bool) (string, error) {
	var args []string
	if resume {
		StopBgSession(rec)
		args = []string{"--bg", "--resume", rec.SessionID, prompt}
	} else {
		args = append([]string{"--bg", "-n", bgName(rec)}, claudeFlags("", "")...)
		args = append(args, prompt)
	}
	cmd := exec.Command(GetToolPath(ToolClaude), args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if m := reBackgrounded.FindStringSubmatch(string(out)); m != nil {
		return m[1], nil
	}
	msg := strings.TrimSpace(string(out))
	if i := strings.IndexByte(msg, '\n'); i > 0 {
		msg = msg[:i]
	}
	if msg == "" && err != nil {
		msg = err.Error()
	}
	return "", fmt.Errorf("%w: %s", errBgUnavailable, msg)
}

// transcriptTail lê a transcrição da sessão aos poucos, só as linhas novas.
type transcriptTail struct {
	sessionID string
	path      string
	off       int64
}

type trEntry struct {
	Type       string `json:"type"`
	IsAPIError bool   `json:"isApiErrorMessage"`
	Message    struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type trBlock struct {
	Type    string                 `json:"type"`
	Text    string                 `json:"text"`
	Name    string                 `json:"name"`
	Input   map[string]interface{} `json:"input"`
	Content json.RawMessage        `json:"content"`
}

// pump escreve no log o que apareceu desde a última leitura, no mesmo formato do `claude -p`.
// Devolve o texto dos erros da API (para detectar limite de uso) e as últimas perguntas feitas.
func (t *transcriptTail) pump(lf io.Writer, rec *AutoTaskRecord) (apiErrors string, asked []AskedQuestion) {
	if t.path == "" {
		home, _ := os.UserHomeDir()
		m, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", t.sessionID+".jsonl"))
		if len(m) == 0 {
			return "", nil
		}
		t.path = m[0]
	}
	f, err := os.Open(t.path)
	if err != nil {
		return "", nil
	}
	defer f.Close()
	if _, err := f.Seek(t.off, io.SeekStart); err != nil {
		return "", nil
	}
	r := bufio.NewReaderSize(f, 1<<16)
	var errs strings.Builder
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			break // linha incompleta: fica para a próxima leitura
		}
		t.off += int64(len(line))
		var e trEntry
		if json.Unmarshal(line, &e) != nil || (e.Type != "assistant" && e.Type != "user") {
			continue
		}
		var blocks []trBlock
		if json.Unmarshal(e.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch {
			case e.Type == "assistant" && b.Type == "text":
				if strings.TrimSpace(b.Text) != "" {
					fmt.Fprintln(lf, b.Text)
				}
				if e.IsAPIError {
					errs.WriteString(b.Text + "\n")
				}
			case e.Type == "assistant" && b.Type == "tool_use":
				fmt.Fprintf(lf, "→ %s\n", describeStep(b.Name, b.Input, true))
				rec.Step = describeStep(b.Name, b.Input, false)
				if b.Name == "AskUserQuestion" {
					asked = parseAsked(b.Input)
				}
			case e.Type == "user" && b.Type == "tool_result":
				if p := resultPreview(b.Content); p != "" {
					fmt.Fprintln(lf, p)
				}
			}
		}
	}
	return errs.String(), asked
}

// AskedQuestion é uma pergunta que o Claude fez à pessoa (ferramenta AskUserQuestion).
type AskedQuestion struct {
	Question string   `json:"question"`
	Options  []string `json:"options,omitempty"`
}

func parseAsked(in map[string]interface{}) []AskedQuestion {
	raw, _ := json.Marshal(in["questions"])
	var qs []struct {
		Question string `json:"question"`
		Options  []struct {
			Label string `json:"label"`
		} `json:"options"`
	}
	_ = json.Unmarshal(raw, &qs)
	var out []AskedQuestion
	for _, q := range qs {
		a := AskedQuestion{Question: q.Question}
		for _, o := range q.Options {
			a.Options = append(a.Options, o.Label)
		}
		out = append(out, a)
	}
	return out
}

// OpenAskWindow abre a sessão num terminal pequeno no canto inferior direito, onde a pessoa
// responde as perguntas na própria tela do Claude. No Hyprland a regra deixa flutuando e fixa.
func OpenAskWindow(rec *AutoTaskRecord) error {
	_, err := openAskWindow(rec)
	return err
}

// openAskWindow devolve o processo da janelinha (nil se caiu num terminal genérico), para quem
// abriu poder fechá-la quando a pergunta for respondida.
func openAskWindow(rec *AutoTaskRecord) (*exec.Cmd, error) {
	if rec == nil || rec.BgID == "" {
		return nil, fmt.Errorf("esta resolução não tem sessão para abrir")
	}
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		if h, err := exec.LookPath("hyprctl"); err == nil {
			_ = exec.Command(h, "eval", `hl.window_rule({ match = { class = "supaco-perguntas" }, float = true, pin = true, size = "(monitor_w*0.38) (monitor_h*0.52)", move = "(monitor_w*0.62-24) (monitor_h*0.48-24)" })`).Run()
		}
	}
	dir := rec.RepoDir
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	if p, err := exec.LookPath("kitty"); err == nil {
		cmd := exec.Command(p, append([]string{"--class", "supaco-perguntas", "--title", "supaco · " + rec.Title,
			"-o", "font_size=10", "--directory", dir}, AttachArgs(rec)...)...)
		if err := cmd.Start(); err == nil {
			go cmd.Wait()
			return cmd, nil
		}
	}
	return nil, OpenTerminalWith(dir, AttachArgs(rec))
}

// runClaudeBg roda uma vez do Claude como sessão em segundo plano e espera ela terminar. Quando o
// Claude para esperando resposta, avisa e abre a janelinha das perguntas (uma vez por pergunta).
func runClaudeBg(prompt, dir string, lf io.Writer, rec *AutoTaskRecord, resume bool) (string, error) {
	id, err := startBg(dir, prompt, rec, resume)
	if err != nil {
		return "", err
	}
	rec.BgID = id
	var agent *bgAgent
	for i := 0; i < 20 && (agent == nil || agent.SessionID == ""); i++ {
		agent, _ = findBgAgent(id)
		if agent == nil || agent.SessionID == "" {
			time.Sleep(500 * time.Millisecond)
		}
	}
	if agent == nil || agent.SessionID == "" {
		return "", fmt.Errorf("a sessão %s não apareceu no claude agents", id)
	}
	rec.SessionID = agent.SessionID
	_ = SaveAutoRecord(rec)
	fire("", rec)
	fmt.Fprintf(lf, "  sessão do Claude: claude attach %s\n", id)

	tail := &transcriptTail{sessionID: agent.SessionID}
	var errs strings.Builder
	var asked []AskedQuestion
	misses := 0
	lastSave := time.Time{}
	var popup *exec.Cmd
	closePopup := func() {
		if popup != nil && popup.Process != nil {
			_ = popup.Process.Signal(syscall.SIGTERM)
		}
		popup = nil
	}
	defer closePopup()
	for {
		time.Sleep(2 * time.Second)
		e, q := tail.pump(lf, rec)
		errs.WriteString(e)
		if q != nil {
			asked = q
		}
		a, lerr := findBgAgent(id)
		if lerr != nil || a == nil {
			// o claude agents pode falhar uma vez; sumiço de verdade é a sessão parada por fora
			if misses++; misses >= 5 {
				return errs.String(), fmt.Errorf("a sessão %s foi encerrada", id)
			}
			continue
		}
		misses = 0
		switch a.State {
		case "blocked":
			if !rec.Waiting {
				rec.Waiting, rec.Asked = true, asked
				_ = SaveAutoRecord(rec)
				fire("waiting", rec)
				fmt.Fprintf(lf, "\n[%s] O Claude parou para perguntar a você.\n", time.Now().Format("15:04:05"))
				msg := "O Claude precisa de uma resposta sua para continuar."
				if len(asked) > 0 {
					msg = asked[0].Question
				}
				_ = notify.Send("SUPACO · "+rec.Title, msg, "critical")
				var err error
				if popup, err = openAskWindow(rec); err != nil {
					fmt.Fprintf(lf, "  ⚠ não abri a janela das perguntas: %v\n", err)
				}
			}
			continue
		case "done":
			e, _ := tail.pump(lf, rec)
			errs.WriteString(e)
			rec.Waiting, rec.Asked = false, nil
			return errs.String(), nil
		case "working", "":
		default:
			return errs.String(), fmt.Errorf("a sessão terminou como %q", a.State)
		}
		if rec.Waiting {
			// respondeu: a janelinha some e o Claude segue sozinho
			rec.Waiting, rec.Asked = false, nil
			lastSave = time.Time{}
			closePopup()
		}
		if time.Since(lastSave) > 2*time.Second {
			lastSave = time.Now()
			_ = SaveAutoRecord(rec)
			fire("", rec)
		}
	}
}
