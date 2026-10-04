# SUPACO CLI

**Terminal moderno para o SUAP do IFRN.**
Veja suas aulas, frequência, notas e notificações direto no terminal — sem abrir o navegador.

```
  ____  _   _ ____   _    ____ ___
 / ___|| | | |  _ \ / \  / ___/ _ \
 \___ \| | | | |_) / _ \| |  | | | |
  ___) | |_| |  __/ ___ \ |__| |_| |
 |____/ \___/|_| /_/   \_\____\___/
        CLI do SUAP · IFRN
```

> ⚠️ **Projeto não oficial.** Desenvolvido pela comunidade, sem vínculo com o IFRN.

---

## Screenshots
![alt text](image.png)

![alt text](image-1.png)
---

## Funcionalidades

| Tela | O que mostra |
|------|-------------|
| 📅 **Aulas de Hoje** | Horário, sala e professor das aulas do dia. Indicador de frequência em tempo real. |
| 📆 **Grade da Semana** | Visão semanal completa com todos os horários. |
| 📊 **Frequência e Faltas** | Quantas faltas você tem e quantas ainda pode dar por disciplina. |
| 📝 **Notas do Semestre** | Notas por etapa e médias parciais/finais. |
| 👤 **Meu Perfil** | Dados acadêmicos, IRA e progresso de conclusão do curso. |
| 🔔 **Notificações** | Mensagens não lidas enviadas pelo SUAP. |
| 🧩 **Atividades** | Tarefas pendentes do **Google Classroom (GSA)** + próximas avaliações do SUAP, agrupadas por prazo. |

**Painel interativo:** `←/→` ou `1–8` trocam de aba, `↑/↓` rolam (em *Atividades*, selecionam; `o` abre no navegador), `r` atualiza. Os dados aparecem na hora (cache) e são renovados em segundo plano.

### Google Classroom (opcional)

O Google exige um app OAuth próprio para ler o Classroom. É um passo único:

1. No [Google Cloud Console](https://console.cloud.google.com), crie um projeto e ative a **Google Classroom API**.
2. Tela de consentimento: tipo *Externo*, adicione seu e-mail como usuário de teste.
3. Credenciais → ID do cliente OAuth → tipo **App para computador**.
4. `supaco google config <client_id> <client_secret>` e depois `supaco google login`.

Depois disso `supaco atividades` (ou a aba *Atividades*) mostra as tarefas. `supaco google logout` desconecta.

#### Resolver atividades com IA (`agy`, `claude`, `codex`)

Você pode resolver qualquer tarefa pendente do Classroom diretamente com o seu agente de IA preferido:

- **Via linha de comando rápida:**
  ```bash
  supaco resolver           # menu interativo de seleção de tarefa e ferramenta
  supaco resolver 1         # resolve a tarefa 1 com agy (padrão)
  supaco resolver 1 claude  # resolve a tarefa 1 com o Claude Code
  supaco resolver 1 codex   # resolve a tarefa 1 com o Codex CLI
  ```
  Ao executar `supaco atividades`, você também pode digitar o número da tarefa diretamente no rodapé para iniciar a resolução.

- **No painel interativo (`supaco`):**
  Na aba **Atividades** (tecla `7`), navegue com `↑/↓` e use os atalhos:
  - `Enter` ou `a`: Resolve com **Antigravity CLI (`agy`)**
  - `c`: Resolve com **Claude Code (`claude`)**
  - `x`: Resolve com **Codex CLI (`codex`)**
  - `o`: Abre o link original no navegador

O Supaco localiza ou cria o repositório da matéria em `~/Documentos/Github`, calcula a próxima pasta sequencial no padrão `ATV-XXX-Nome-Da-Atividade` (ex: `ATV-008-...`), injeta todas as orientações acadêmicas e abre o agente interativo.

---

## Instalação

### Via AUR (Arch / Manjaro / CachyOS)

```bash
yay -S supaco-cli
```

### Via `go install`

```bash
go install github.com/kellyson71/supaco-cli@latest
```

### Compilando do fonte

**Pré-requisitos:** [Go 1.21+](https://go.dev/dl/)

```bash
git clone https://github.com/kellyson71/supaco-cli.git
cd supaco-cli
go build -o supaco .

# Instalar globalmente (Linux/macOS)
sudo mv supaco /usr/local/bin/
```

### Arch Linux (manual)

```bash
git clone https://github.com/kellyson71/supaco-cli.git
cd supaco-cli
go build -o supaco .
cp supaco ~/.local/bin/supaco   # ou /usr/local/bin/ com sudo
```

### Tab completion (Fish)

```bash
cp completions/supaco.fish ~/.config/fish/completions/
```

Depois é só digitar `supaco ` + Tab para ver os comandos disponíveis.

---

## Uso

```bash
supaco              # abre o painel interativo (TUI)
supaco hoje         # aulas de hoje
supaco semana       # grade da semana
supaco faltas       # frequência e limite de faltas por disciplina
supaco notas        # notas do semestre
supaco status       # resumo rápido (IRA, hoje, alertas)
supaco help         # ajuda
```

Na primeira execução, uma tela de login aparece. Digite sua **matrícula** e **senha** do SUAP.
Os tokens são salvos em `~/.config/supaco/config.json` (modo `600`) — você não precisará fazer login novamente até o token expirar.

### Navegação

| Tecla | Ação |
|-------|------|
| `↑` / `k` | Subir no menu |
| `↓` / `j` | Descer no menu |
| `Enter` | Selecionar / Confirmar |
| `Esc` / `q` | Voltar / Fechar |
| `r` | Atualizar dados do SUAP |
| `Ctrl+C` | Sair |

---

## Como funciona

O SUPACO usa a API JWT do SUAP:

1. **Login** → `POST /api/token/pair` com matrícula e senha
2. **Token refresh** → automático ao receber `401 Unauthorized`
3. **Dados** carregados em sequência:
   - `/api/ensino/meus-dados-aluno/` — perfil e IRA
   - `/api/ensino/meus-periodos-letivos/` — semestres cursados
   - `/api/ensino/diarios/{semestre}/` — aulas, faltas e notas
   - `/api/ensino/requisitos-conclusao/` — progresso do curso
   - `/api/edu/mensagens/entrada/nao_lidas/` — notificações

---

## Gerando screenshots / GIF

Para gerar o GIF de demonstração incluso no README:

```bash
# 1. Instale o ttyd (necessário pelo VHS)
# Arch: yay -S ttyd
# Ubuntu: snap install ttyd --classic
# macOS: brew install tsl0922/tools/ttyd

# 2. Instale o VHS
go install github.com/charmbracelet/vhs@latest

# 3. Rode o tape
vhs demo.tape
# Gera assets/demo.gif e assets/demo.mp4
```

Para screenshots manuais no Linux:

```bash
# Script incluso (usa grim + slurp no Wayland)
./scripts/screenshot.sh login      # salva assets/login.png
./scripts/screenshot.sh menu       # salva assets/menu.png
./scripts/screenshot.sh hoje       # salva assets/hoje.png

# Ou manualmente:
# Wayland (Hyprland/Sway/KDE Wayland)
grim -g "$(slurp)" assets/screenshot.png

# Flameshot
flameshot gui -p assets/

# GNOME
gnome-screenshot -a -f assets/screenshot.png

# KDE Spectacle
spectacle -r -b -o assets/screenshot.png
```

---

## Estrutura do projeto

```
supaco-cli/
├── main.go                    # Entry point
├── demo.tape                  # VHS tape para gerar GIF
├── assets/                    # Screenshots e GIFs
└── internal/
    ├── api/
    │   ├── client.go          # HTTP client + auth
    │   └── models.go          # Structs da API do SUAP
    ├── config/
    │   └── config.go          # Persistência de tokens
    └── ui/
        ├── app.go             # App principal (Bubble Tea)
        ├── login.go           # Tela de login
        ├── views.go           # Telas de conteúdo
        └── styles.go          # Estilos (Lip Gloss)
```

---

## Stack

- **[Bubble Tea](https://github.com/charmbracelet/bubbletea)** — framework TUI (Elm architecture)
- **[Lip Gloss](https://github.com/charmbracelet/lipgloss)** — estilização de terminal
- **[Bubbles](https://github.com/charmbracelet/bubbles)** — componentes (textinput, viewport, spinner)

---

