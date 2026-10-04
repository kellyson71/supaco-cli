package ui

import (
	"fmt"
	"os/exec"
	"time"

	"github.com/kellyson71/supaco-cli/internal/data"
)

// SendNotification envia uma notificação nativa para o desktop Linux via notify-send
func SendNotification(title, message, urgency string) error {
	p, err := exec.LookPath("notify-send")
	if err != nil {
		return err
	}
	args := []string{"-a", "SUPACO", "-i", "dialog-information"}
	if urgency != "" {
		args = append(args, "-u", urgency)
	}
	args = append(args, title, message)
	return exec.Command(p, args...).Run()
}

// NotifyStatus verifica atividades pendentes e riscos de faltas e emite notificações de desktop
func NotifyStatus(snap *data.Snapshot) int {
	if snap == nil {
		return 0
	}
	sent := 0
	now := time.Now()

	// 1. Notifica a atividade mais crítica (atrasada ou vencendo hoje)
	acts := activities(snap)
	for _, a := range acts {
		if a.due.IsZero() {
			continue
		}
		if a.due.Before(now) {
			diff := int(now.Sub(a.due).Hours() / 24)
			tempo := fmt.Sprintf("atrasada há %d dia(s)", diff)
			if diff == 0 {
				tempo = "venceu hoje"
			}
			msg := fmt.Sprintf("%s\n%s · %s", a.title, a.course, tempo)
			if err := SendNotification("SUPACO · Atividade Atrasada ⚠", msg, "critical"); err == nil {
				sent++
			}
			break
		} else if a.due.Before(now.Add(24 * time.Hour)) {
			msg := fmt.Sprintf("%s\n%s · Prazo: hoje às %s", a.title, a.course, a.due.Format("15:04"))
			if err := SendNotification("SUPACO · Atividade Vence Hoje ⏰", msg, "normal"); err == nil {
				sent++
			}
			break
		}
	}

	// 2. Notifica matérias com limite crítico de faltas (restam 2 ou menos)
	for _, d := range snap.Diaries {
		left := d.PodeEFaltar()
		if d.MaxFaltas() > 0 && left <= 2 {
			msg := fmt.Sprintf("%s\nVocê só pode faltar mais %d vez(es)!", d.Nome(), left)
			if err := SendNotification("SUPACO · Alerta de Faltas 🚨", msg, "critical"); err == nil {
				sent++
			}
			break
		}
	}

	return sent
}
