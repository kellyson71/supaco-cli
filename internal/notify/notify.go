package notify

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

// Send envia uma notificação nativa: notify-send no Linux, osascript no macOS.
func Send(title, message, urgency string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if runtime.GOOS == "darwin" {
		// o app da barra (SupacoBar) já mostra tudo que o monitor publica: não duplica
		if exec.CommandContext(ctx, "pgrep", "-x", "SupacoBar").Run() == nil {
			return nil
		}
		script := "display notification " + strconv.Quote(message) + " with title " + strconv.Quote(title)
		if urgency == "critical" {
			script += ` sound name "Glass"`
		}
		return exec.CommandContext(ctx, "osascript", "-e", script).Run()
	}

	p, err := exec.LookPath("notify-send")
	if err != nil {
		return err
	}
	args := []string{"-a", "SUPACO", "-i", "dialog-information"}
	if urgency != "" {
		args = append(args, "-u", urgency)
	}
	args = append(args, title, message)
	return exec.CommandContext(ctx, p, args...).Run()
}

// SendDesktop é um alias para Send.
func SendDesktop(title, message, urgency string) error {
	return Send(title, message, urgency)
}
