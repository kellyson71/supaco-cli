package ai

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/kellyson71/supaco-cli/internal/config"
)

// ── Integração com Systemd User Service ──────────────────────────────────────────
// O laço do monitor mora em internal/watch; aqui fica só a instalação do serviço.

const serviceName = "supaco-watcher.service"

func InstallSystemdService() error {
	home, _ := os.UserHomeDir()
	serviceDir := filepath.Join(home, ".config", "systemd", "user")
	_ = os.MkdirAll(serviceDir, 0755)

	execPath, err := exec.LookPath("supaco")
	if err != nil {
		execPath = filepath.Join(home, ".local", "bin", "supaco")
	}

	_ = os.MkdirAll(filepath.Join(config.Dir(), "logs"), 0755)
	logFile := filepath.Join(config.Dir(), "logs", "watcher.log")
	// KillMode=process: parar ou reiniciar o monitor não mata as resoluções em andamento.
	// ExecReload manda SIGUSR1, que é "verifique agora".
	serviceContent := fmt.Sprintf(`[Unit]
Description=SUPACO - Monitor de atividades do Classroom
After=network-online.target graphical-session.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s vigiar --daemon
ExecReload=/bin/kill -USR1 $MAINPID
Restart=on-failure
RestartSec=30
KillMode=process
Nice=10
StandardOutput=append:%s
StandardError=append:%s

[Install]
WantedBy=default.target
`, execPath, logFile, logFile)

	serviceFile := filepath.Join(serviceDir, serviceName)
	if err := os.WriteFile(serviceFile, []byte(serviceContent), 0644); err != nil {
		return err
	}

	_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	// restart (e não só start) para o serviço já em pé pegar o binário e a unit novos
	_ = exec.Command("systemctl", "--user", "enable", serviceName).Run()
	return exec.Command("systemctl", "--user", "restart", serviceName).Run()
}

// ServiceActive diz se o monitor está rodando pelo systemd.
func ServiceActive() bool {
	return exec.Command("systemctl", "--user", "is-active", "--quiet", serviceName).Run() == nil
}

func ServiceStatus() (string, error) {
	out, err := exec.Command("systemctl", "--user", "status", serviceName).CombinedOutput()
	return string(out), err
}

func StopService() error {
	return exec.Command("systemctl", "--user", "stop", serviceName).Run()
}

func StartService() error {
	return exec.Command("systemctl", "--user", "start", serviceName).Run()
}

func UninstallService() error {
	_ = exec.Command("systemctl", "--user", "disable", "--now", serviceName).Run()
	home, _ := os.UserHomeDir()
	serviceFile := filepath.Join(home, ".config", "systemd", "user", serviceName)
	_ = os.Remove(serviceFile)
	return exec.Command("systemctl", "--user", "daemon-reload").Run()
}
