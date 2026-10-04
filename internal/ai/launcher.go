package ai

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/kellyson71/supaco-cli/internal/notify"
)

// OpenResultType indica o tipo de destino aberto.
type OpenResultType string

const (
	OpenTypePDF      OpenResultType = "pdf"
	OpenTypeRepo     OpenResultType = "repo"
	OpenTypeNemo     OpenResultType = "nemo"
	OpenTypeTerminal OpenResultType = "terminal"
)

// OpenBrowser abre uma URL ou arquivo no navegador padrão do sistema.
func OpenBrowser(urlOrPath string) error {
	target := urlOrPath
	if filepath.IsAbs(target) && !strings.HasPrefix(target, "file://") {
		target = "file://" + target
	}

	browsers := []string{"google-chrome-stable", "zen-browser", "firefox", "brave", "chromium"}
	for _, b := range browsers {
		if p, err := exec.LookPath(b); err == nil {
			cmd := exec.Command(p, target)
			if err := cmd.Start(); err == nil {
				return nil
			}
		}
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	return cmd.Start()
}

// OpenPDFInBrowser abre um arquivo PDF diretamente em uma aba do navegador.
func OpenPDFInBrowser(pdfPath string) error {
	abs, err := filepath.Abs(pdfPath)
	if err == nil {
		pdfPath = abs
	}
	fileURL := "file://" + pdfPath

	browsers := []string{"google-chrome-stable", "zen-browser", "firefox", "brave", "chromium"}
	for _, b := range browsers {
		if p, err := exec.LookPath(b); err == nil {
			cmd := exec.Command(p, fileURL)
			if err := cmd.Start(); err == nil {
				return nil
			}
		}
	}
	return OpenBrowser(fileURL)
}

// OpenNemo abre o diretório diretamente no gerenciador de arquivos Nemo.
func OpenNemo(dir string) error {
	if p, err := exec.LookPath("nemo"); err == nil {
		cmd := exec.Command(p, dir)
		return cmd.Start()
	}

	// Fallback padrão
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", dir)
	case "windows":
		cmd = exec.Command("explorer", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	return cmd.Start()
}

// OpenTerminal abre o emulador de terminal (Kitty, Alacritty, etc.) na pasta indicada.
func OpenTerminal(dir string) error {
	terminals := [][]string{
		{"kitty", "--directory", dir},
		{"alacritty", "--working-directory", dir},
		{"foot", "-D", dir},
		{"ghostty", "--working-directory", dir},
		{"wezterm", "start", "--cwd", dir},
		{"gnome-terminal", "--working-directory=" + dir},
		{"xfce4-terminal", "--working-directory=" + dir},
	}

	if envTerm := os.Getenv("TERMINAL"); envTerm != "" {
		if p, err := exec.LookPath(envTerm); err == nil {
			cmd := exec.Command(p)
			cmd.Dir = dir
			if err := cmd.Start(); err == nil {
				return nil
			}
		}
	}

	for _, t := range terminals {
		if p, err := exec.LookPath(t[0]); err == nil {
			args := append([]string(nil), t[1:]...)
			cmd := exec.Command(p, args...)
			cmd.Dir = dir
			if err := cmd.Start(); err == nil {
				return nil
			}
		}
	}
	return fmt.Errorf("nenhum emulador de terminal encontrado (kitty, alacritty, foot, etc.)")
}

// OpenSmartResult analisa o conteúdo e abre da forma mais adequada:
// 1. Se tem arquivo para enviar (PDF) -> abre o PDF no navegador
// 2. Se foi no repositório (com GitHub remote) -> abre a URL do repositório no navegador
// 3. Se não sabe / são arquivos -> abre no Nemo
func OpenSmartResult(repoDir, folder, title string) (string, OpenResultType, error) {
	targetDir := filepath.Join(repoDir, folder)
	if _, err := os.Stat(targetDir); err != nil {
		return "", "", fmt.Errorf("pasta não encontrada: %s", targetDir)
	}

	files, err := os.ReadDir(targetDir)
	if err != nil {
		_ = OpenNemo(targetDir)
		return "Abrindo pasta no Nemo", OpenTypeNemo, nil
	}

	// 1. Se é só um arquivo pra enviar, como um PDF: abre o PDF no navegador
	for _, f := range files {
		if f.IsDir() || strings.HasPrefix(f.Name(), ".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(f.Name()))
		if ext == ".pdf" {
			pdfPath := filepath.Join(targetDir, f.Name())
			if err := OpenPDFInBrowser(pdfPath); err == nil {
				msg := fmt.Sprintf("PDF aberto no navegador: %s", f.Name())
				_ = notify.Send("SUPACO · Resultado pronto 📄", fmt.Sprintf("%s\n%s", title, msg), "normal")
				return msg, OpenTypePDF, nil
			}
		}
	}

	// 2. Foi no repositório: se tem remote git do GitHub, abre o repositório no navegador
	remoteOut, err := exec.Command("git", "-C", repoDir, "remote", "get-url", "origin").Output()
	if err == nil && strings.TrimSpace(string(remoteOut)) != "" {
		remote := strings.TrimSpace(string(remoteOut))
		baseURL := GitRemoteToURL(remote)
		branchOut, _ := exec.Command("git", "-C", repoDir, "rev-parse", "--abbrev-ref", "HEAD").Output()
		branch := strings.TrimSpace(string(branchOut))
		if branch == "" || branch == "HEAD" {
			branch = "main"
		}
		repoURL := fmt.Sprintf("%s/tree/%s/%s", baseURL, branch, folder)
		if err := OpenBrowser(repoURL); err == nil {
			msg := fmt.Sprintf("Repositório aberto no GitHub: %s", folder)
			_ = notify.Send("SUPACO · Resultado pronto 💻", fmt.Sprintf("%s\n%s", title, repoURL), "normal")
			return msg, OpenTypeRepo, nil
		}
	}

	// 3. Não sabe e são arquivos: abre no Nemo
	if err := OpenNemo(targetDir); err != nil {
		return "", OpenTypeNemo, err
	}
	msg := fmt.Sprintf("Arquivos abertos no Nemo: %s", filepath.Base(folder))
	_ = notify.Send("SUPACO · Resultado pronto 📁", fmt.Sprintf("%s\nAberta no Nemo: %s", title, targetDir), "normal")
	return msg, OpenTypeNemo, nil
}

// GitRemoteToURL converte uma URL remota git (SSH ou HTTPS) para URL web HTTPS.
func GitRemoteToURL(remote string) string {
	r := strings.TrimSuffix(remote, ".git")
	if strings.HasPrefix(r, "git@github.com:") {
		return "https://github.com/" + strings.TrimPrefix(r, "git@github.com:")
	}
	if strings.HasPrefix(r, "https://") {
		if idx := strings.Index(r, "@github.com/"); idx != -1 {
			return "https://github.com/" + r[idx+len("@github.com/"):]
		}
		return r
	}
	return r
}
