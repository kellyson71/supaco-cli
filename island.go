package main

import (
	"embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/watch"
)

// As vistas da Dynamic Island (Quickshell) viajam dentro do binário: `supaco ilha install`
// as copia para as pastas "local" do shell, que ficam fora do git dele.
//
//go:embed island/*.qml
var islandFiles embed.FS

// O script que anexa o link no Classroom (Tampermonkey); `supaco entregar script` instala.
//
//go:embed island/supaco-classroom.user.js
var classroomScript []byte

// islandTargets diz onde cada arquivo mora dentro da config do Quickshell.
var islandTargets = map[string]string{
	"SupacoBackend.qml": "services/local",
	"DiSupaco.qml":      "modules/ii/bar/local",
	"DiXSupaco.qml":     "modules/ii/bar/local",
	"DiSupacoAsk.qml":   "modules/ii/bar/local",
}

// findIslandShell procura a config do Quickshell que tem a Dynamic Island; prefere a que
// já conhece o Supaco (o encaixe em DynamicIsland.qml é feito uma vez, à mão).
func findIslandShell() (dir string, wired bool) {
	home, _ := os.UserHomeDir()
	matches, _ := filepath.Glob(filepath.Join(home, ".config", "quickshell", "*", "modules", "ii", "bar", "DynamicIsland.qml"))
	for _, m := range matches {
		shell := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(m))))
		data, _ := os.ReadFile(m)
		if strings.Contains(string(data), "supacoComponent") {
			return shell, true
		}
		if dir == "" {
			dir = shell
		}
	}
	return dir, false
}

func runIsland(args []string) {
	sub := "install"
	if len(args) > 0 {
		sub = args[0]
	}
	shell, wired := findIslandShell()
	if len(args) > 1 {
		shell, wired = args[1], true
	}
	if shell == "" {
		fmt.Println(errStyle.Render("✗ ") + "Não achei uma config do Quickshell com a Dynamic Island em ~/.config/quickshell.")
		os.Exit(1)
	}

	switch sub {
	case "install", "instalar":
		for name, rel := range islandTargets {
			data, err := islandFiles.ReadFile("island/" + name)
			if err == nil {
				err = os.MkdirAll(filepath.Join(shell, rel), 0755)
			}
			if err == nil {
				err = os.WriteFile(filepath.Join(shell, rel, name), data, 0644)
			}
			if err != nil {
				fmt.Println(errStyle.Render("✗ ") + err.Error())
				os.Exit(1)
			}
		}
		config.Update(func(c *config.Config) { c.VigiarIsland = true })
		watch.Publish()
		// o Quickshell não vigia as pastas "local": pede a recarga pela própria ilha
		// (na primeira instalação ainda não há quem atenda; o shell carrega as vistas ao reiniciar)
		_ = exec.Command("qs", "ipc", "-c", filepath.Base(shell), "call", "supaco", "reload").Run()
		fmt.Println(okStyle.Render("✓ ") + "Ilha instalada em " + cmdStyle.Render(shell))
		fmt.Println(mutedStyle.Render("  Os eventos aparecem na ilha; alertas críticos também usam as notificações de desktop, quando habilitadas."))
		if !wired {
			fmt.Println(errStyle.Render("! ") + "Este shell ainda não tem o encaixe do Supaco em DynamicIsland.qml e IslandEvents.qml.")
		}
	case "uninstall", "remover":
		for name, rel := range islandTargets {
			_ = os.Remove(filepath.Join(shell, rel, name))
		}
		config.Update(func(c *config.Config) { c.VigiarIsland = false })
		fmt.Println(okStyle.Render("✓ ") + "Ilha removida de " + cmdStyle.Render(shell))
	default:
		fmt.Println("uso: supaco ilha [install|uninstall] [pasta-do-quickshell]")
		os.Exit(1)
	}
}
