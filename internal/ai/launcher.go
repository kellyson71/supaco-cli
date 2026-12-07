package ai

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/kellyson71/supaco-cli/internal/cache"
	"github.com/kellyson71/supaco-cli/internal/config"
)

// OpenResultType indica o tipo de destino aberto.
type OpenResultType string

const (
	OpenTypePDF      OpenResultType = "pdf"
	OpenTypeRepo     OpenResultType = "repo"
	OpenTypeNemo     OpenResultType = "nemo"
	OpenTypeTerminal OpenResultType = "terminal"
)

// ChromeProfile acha a pasta do perfil do Chrome que deve abrir o Classroom. hint pode ser o
// nome do perfil, a pasta ou o e-mail; sem acerto exato, vale o perfil cuja conta é do mesmo
// domínio da escola que orgEmail (aluno@academico.escola.br casa com aluno@escolar.escola.br).
func ChromeProfile(hint, orgEmail string) (bin, dir string) {
	bin, err := exec.LookPath("google-chrome-stable")
	if err != nil {
		if bin, err = exec.LookPath("google-chrome"); err != nil {
			return "", ""
		}
	}
	home, _ := os.UserHomeDir()
	raw, err := os.ReadFile(filepath.Join(home, ".config", "google-chrome", "Local State"))
	if err != nil {
		return bin, ""
	}
	var state struct {
		Profile struct {
			Info map[string]chromeProfileInfo `json:"info_cache"`
		} `json:"profile"`
	}
	if json.Unmarshal(raw, &state) != nil {
		return bin, ""
	}
	return bin, pickChromeProfile(state.Profile.Info, hint, orgEmail)
}

type chromeProfileInfo struct {
	Name         string `json:"name"`
	UserName     string `json:"user_name"`
	HostedDomain string `json:"hosted_domain"`
}

// pickChromeProfile escolhe, entre os perfis do Local State, o da conta da escola.
// Ordem: o perfil configurado; a conta do mesmo domínio da escola; e, sem e-mail da escola
// (cache do SUAP vazio), o único perfil com conta institucional (Google Workspace).
func pickChromeProfile(info map[string]chromeProfileInfo, hint, orgEmail string) string {
	if hint != "" {
		for d, p := range info {
			if strings.EqualFold(hint, d) || strings.EqualFold(hint, p.Name) || strings.EqualFold(hint, p.UserName) {
				return d
			}
		}
	}
	// "academico.ifrn.edu.br" e "escolar.ifrn.edu.br" são a mesma escola: compara sem o primeiro rótulo
	if _, domain, ok := strings.Cut(strings.ToLower(orgEmail), "@"); ok {
		org := domain
		if _, rest, ok := strings.Cut(domain, "."); ok && strings.Contains(rest, ".") {
			org = rest
		}
		for d, p := range info {
			user := strings.ToLower(p.UserName)
			if strings.HasSuffix(user, "@"+org) || strings.HasSuffix(user, "."+org) {
				return d
			}
		}
	}
	workspace := ""
	for d, p := range info {
		if p.HostedDomain == "" || p.HostedDomain == "NO_HOSTED_DOMAIN" {
			continue
		}
		if workspace != "" {
			return "" // mais de uma conta institucional: sem palpite, quem decide é chrome_profile
		}
		workspace = d
	}
	return workspace
}

// Gerenciadores de userscript conhecidos, pelo ID na Chrome Web Store.
var userscriptManagers = []string{
	"dhdgffkkebhmkfjojejmpbldmpobfkfo", // Tampermonkey
	"gcalenpjmijncebpfijmoaglllgpjagf", // Tampermonkey Beta
	"jinjaccalgkegednnccohejagnlnfdag", // Violentmonkey
}

// TampermonkeyURL é a página de instalação na Chrome Web Store.
const TampermonkeyURL = "https://chromewebstore.google.com/detail/tampermonkey/dhdgffkkebhmkfjojejmpbldmpobfkfo"

// HasUserscriptManager diz se o perfil do Chrome tem onde rodar o script de entrega.
// Extensão é por perfil: ter o Tampermonkey em outro perfil não adianta.
func HasUserscriptManager(profileDir string) bool {
	home, _ := os.UserHomeDir()
	for _, id := range userscriptManagers {
		if _, err := os.Stat(filepath.Join(home, ".config", "google-chrome", profileDir, "Extensions", id)); err == nil {
			return true
		}
	}
	return false
}

// OpenInProfile abre o endereço no perfil do Chrome indicado; sem perfil, no navegador padrão.
func OpenInProfile(bin, dir, url string) error {
	if bin == "" || dir == "" {
		return OpenBrowser(url)
	}
	cmd := exec.Command(bin, "--profile-directory="+dir, url)
	if err := cmd.Start(); err != nil {
		return OpenBrowser(url)
	}
	go cmd.Wait()
	return nil
}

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
// OpenTerminalWith abre um emulador de terminal na pasta já rodando o comando (ex.: retomar uma sessão do Claude).
func OpenTerminalWith(dir string, argv []string) error {
	terminals := [][]string{
		{"kitty", "--directory", dir},
		{"alacritty", "--working-directory", dir, "-e"},
		{"foot", "-D", dir},
		{"ghostty", "--working-directory=" + dir, "-e"},
		{"wezterm", "start", "--cwd", dir, "--"},
		{"gnome-terminal", "--working-directory=" + dir, "--"},
		{"xfce4-terminal", "--working-directory=" + dir, "-x"},
	}
	for _, t := range terminals {
		p, err := exec.LookPath(t[0])
		if err != nil {
			continue
		}
		cmd := exec.Command(p, append(append([]string(nil), t[1:]...), argv...)...)
		cmd.Dir = dir
		if err := cmd.Start(); err == nil {
			go cmd.Wait()
			return nil
		}
	}
	return fmt.Errorf("nenhum emulador de terminal encontrado (kitty, alacritty, foot, etc.)")
}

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

	// atividades novas guardam o que é entrega numa pasta própria: é ela que interessa abrir
	if len(Deliverables(repoDir, folder)) > 0 {
		targetDir = ActivityPaths(repoDir, folder).Deliver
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
				tell("SUPACO · Resultado pronto 📄", fmt.Sprintf("%s\n%s", title, msg), "normal")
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
			tell("SUPACO · Resultado pronto 💻", fmt.Sprintf("%s\n%s", title, repoURL), "normal")
			return msg, OpenTypeRepo, nil
		}
	}

	// 3. Não sabe e são arquivos: abre no Nemo
	if err := OpenNemo(targetDir); err != nil {
		return "", OpenTypeNemo, err
	}
	msg := fmt.Sprintf("Arquivos abertos no Nemo: %s", filepath.Base(folder))
	tell("SUPACO · Resultado pronto 📁", fmt.Sprintf("%s\nAberta no Nemo: %s", title, targetDir), "normal")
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

// ClassroomProfile acha o perfil do Chrome logado na conta da escola. O e-mail acadêmico vem
// do cache do SUAP mesmo vencido: ele não muda, e sem ele o link caía no perfil pessoal.
func ClassroomProfile(cfg *config.Config) (bin, dir string) {
	email := ""
	if c := cache.Load(cfg.Matricula); c.Academic != nil && c.Academic.Data != nil {
		email = c.Academic.Data.EmailAcademico
	}
	return ChromeProfile(cfg.ChromeProfile, email)
}

// OpenClassroom abre um endereço do Classroom no perfil da escola.
func OpenClassroom(cfg *config.Config, url string) error {
	bin, dir := ClassroomProfile(cfg)
	return OpenInProfile(bin, dir, url)
}
