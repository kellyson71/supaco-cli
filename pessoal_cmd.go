package main

import (
	"fmt"
	"os"
	"time"

	"github.com/kellyson71/supaco-cli/internal/config"
	"github.com/kellyson71/supaco-cli/internal/pessoal"
)

// supaco pessoal [on|off|sync|status]
func runPessoal(args []string) {
	cfg, _ := config.Load()
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "on", "ligar":
		config.Update(func(c *config.Config) { c.PessoalSync = true })
		fmt.Println(okStyle.Render("✓ ") + "Painel pessoal ligado: o monitor envia quando algo muda.")
		push(cfg, true)
	case "off", "desligar":
		config.Update(func(c *config.Config) { c.PessoalSync = false })
		fmt.Println(okStyle.Render("✓ ") + "Painel pessoal desligado (os dados que já estão lá continuam até o próximo envio).")
	case "sync", "enviar":
		push(cfg, true)
	case "url":
		if len(args) < 2 {
			fmt.Println("uso: supaco pessoal url <https://…/api/pessoal>")
			os.Exit(1)
		}
		config.Update(func(c *config.Config) { c.PessoalURL = args[1] })
		fmt.Println(okStyle.Render("✓ ") + "Endereço salvo.")
	case "status":
		state := "desligado (supaco pessoal on)"
		if cfg.PessoalSync {
			state = "ligado"
		}
		fmt.Println("  Painel pessoal: " + cmdStyle.Render(state))
		fmt.Println("  Envia para:     " + pessoal.URL(cfg))
		if info, err := os.Stat(config.Dir() + "/pessoal.stamp"); err == nil {
			fmt.Println("  Último envio:   " + info.ModTime().Format("02/01 15:04"))
		}
		fmt.Println(mutedStyle.Render("  Abra em https://supaco.vercel.app/pessoal com a sua conta do SUAP."))
	default:
		fmt.Println("uso: supaco pessoal [on|off|sync|status|url]")
		os.Exit(1)
	}
}

func push(cfg *config.Config, force bool) {
	start := time.Now()
	if _, err := pessoal.Push(cfg, force); err != nil {
		fmt.Println(errStyle.Render("✗ ") + err.Error())
		os.Exit(1)
	}
	fmt.Println(okStyle.Render("✓ ") + fmt.Sprintf("Painel atualizado (%.1fs).", time.Since(start).Seconds()))
}
