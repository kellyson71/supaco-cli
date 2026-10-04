package ai

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/data"
)

// CheckAndDispatch verifica se há atividades no Classroom não resolvidas e inicia a resolução em 2º plano
func CheckAndDispatch(cfg *config.Config, svc *data.Service, forceAll bool, onStatus func(string)) (int, error) {
	if onStatus == nil {
		onStatus = func(string) {}
	}
	snap, err := svc.RefreshOf(true, data.ResTasks)
	if err != nil && (snap == nil || len(snap.Tasks) == 0) {
		return 0, err
	}
	if snap == nil || len(snap.Tasks) == 0 {
		return 0, nil
	}

	if !AutoStateExists() && !forceAll {
		_ = MarkBaseline(snap.Tasks)
		onStatus(fmt.Sprintf("[%s] Histórico inicial configurado com %d atividade(s) existentes. Novas atividades serão resolvidas automaticamente assim que chegarem.", time.Now().Format("15:04:05"), len(snap.Tasks)))
		return 0, nil
	}

	// Se auto-resolve está desativado, só avisa
	if cfg != nil && !cfg.IsAutoResolve() {
		newTasks := 0
		for _, task := range snap.Tasks {
			if cfg.ShouldIgnoreCourse(task.Course) {
				continue
			}
			if !IsTaskDoneOrRunning(task.ID) {
				newTasks++
			}
		}
		if newTasks > 0 {
			onStatus(fmt.Sprintf("[%s] Detectadas %d nova(s) atividade(s), mas auto-resolve está desativado.", time.Now().Format("15:04:05"), newTasks))
		}
		return 0, nil
	}

	dispatched := 0
	googleToken := svc.GoogleToken()

	// Usa a IA preferida da config (padrão: claude)
	preferredTool := ToolClaude
	if cfg != nil && cfg.VigiarTool != "" {
		preferredTool = Tool(cfg.VigiarTool)
	}

	for _, task := range snap.Tasks {
		if !forceAll && IsTaskDoneOrRunning(task.ID) {
			continue
		}
		if cfg != nil && cfg.ShouldIgnoreCourse(task.Course) {
			onStatus(fmt.Sprintf("[%s] Ignorando (curso na lista de exclusão): %s", time.Now().Format("15:04:05"), task.Title))
			continue
		}
		onStatus(fmt.Sprintf("[%s] Nova atividade detectada: %s (%s)", time.Now().Format("15:04:05"), task.Title, task.Course))
		dispatched++

		go func(t api.Task) {
			_, _ = ResolveInBackground(t, googleToken, preferredTool, os.Getpid(), onStatus)
		}(task)
	}

	return dispatched, nil
}

// StartWatcher roda o loop de monitoramento periódico
func StartWatcher(interval time.Duration, onStatus func(string)) error {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	if onStatus == nil {
		onStatus = func(string) {}
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	svc := data.New(cfg)

	onStatus(fmt.Sprintf("[%s] Monitor iniciado (checagem a cada %v).", time.Now().Format("15:04:05"), interval))
	if !cfg.IsAutoResolve() {
		onStatus(fmt.Sprintf("[%s] Auto-resolve DESATIVADO — novas atividades serão detectadas mas não resolvidas.", time.Now().Format("15:04:05")))
	}
	onStatus("Procurando novas atividades no Google Classroom...")

	// Checagem inicial imediata
	count, _ := CheckAndDispatch(cfg, svc, false, onStatus)
	if count > 0 {
		onStatus(fmt.Sprintf("[%s] %d atividade(s) iniciada(s) em segundo plano.", time.Now().Format("15:04:05"), count))
	} else {
		onStatus(fmt.Sprintf("[%s] Nenhuma atividade pendente não resolvida.", time.Now().Format("15:04:05")))
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for range ticker.C {
		cfg, _ = config.Load()
		svc = data.New(cfg)
		n, err := CheckAndDispatch(cfg, svc, false, onStatus)
		if err != nil {
			onStatus(fmt.Sprintf("[%s] Aviso ao consultar Classroom: %v", time.Now().Format("15:04:05"), err))
		} else if n > 0 {
			onStatus(fmt.Sprintf("[%s] %d nova(s) atividade(s) disparada(s) para resolução.", time.Now().Format("15:04:05"), n))
		}
	}
	return nil
}

// ── Integração com Systemd User Service ──────────────────────────────────────────

func InstallSystemdService() error {
	home, _ := os.UserHomeDir()
	serviceDir := filepath.Join(home, ".config", "systemd", "user")
	_ = os.MkdirAll(serviceDir, 0755)

	execPath, err := exec.LookPath("supaco")
	if err != nil {
		execPath = filepath.Join(home, ".local", "bin", "supaco")
	}

	logFile := filepath.Join(config.Dir(), "logs", "watcher.log")
	serviceContent := fmt.Sprintf(`[Unit]
Description=SUPACO - Monitor de Atividades e Resolução em Segundo Plano
After=network-online.target

[Service]
Type=simple
ExecStart=%s vigiar --daemon
Restart=always
RestartSec=60
Environment=DISPLAY=:1
Environment=WAYLAND_DISPLAY=wayland-1
StandardOutput=append:%s
StandardError=append:%s

[Install]
WantedBy=default.target
`, execPath, logFile, logFile)

	serviceFile := filepath.Join(serviceDir, "supaco-watcher.service")
	if err := os.WriteFile(serviceFile, []byte(serviceContent), 0644); err != nil {
		return err
	}

	_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	return exec.Command("systemctl", "--user", "enable", "--now", "supaco-watcher.service").Run()
}

func ServiceStatus() (string, error) {
	out, err := exec.Command("systemctl", "--user", "status", "supaco-watcher.service").CombinedOutput()
	return string(out), err
}

func StopService() error {
	return exec.Command("systemctl", "--user", "stop", "supaco-watcher.service").Run()
}

func StartService() error {
	return exec.Command("systemctl", "--user", "start", "supaco-watcher.service").Run()
}

func UninstallService() error {
	_ = exec.Command("systemctl", "--user", "disable", "--now", "supaco-watcher.service").Run()
	home, _ := os.UserHomeDir()
	serviceFile := filepath.Join(home, ".config", "systemd", "user", "supaco-watcher.service")
	_ = os.Remove(serviceFile)
	return exec.Command("systemctl", "--user", "daemon-reload").Run()
}
