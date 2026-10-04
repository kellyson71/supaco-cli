package notify

import (
	"os/exec"
)

// Send envia uma notificação nativa para o desktop Linux via notify-send
func Send(title, message, urgency string) error {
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

// SendDesktop é um alias para Send.
func SendDesktop(title, message, urgency string) error {
	return Send(title, message, urgency)
}
