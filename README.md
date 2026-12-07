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

Depois disso `supaco atividades` abre a janela com as tarefas (`supaco atividades --texto` mostra a lista no terminal). `supaco google logout` desconecta.

`supaco google status` confere tudo de uma vez: sessão, escopos, turmas, rede e monitor. Se a sua rede derrubar conexões TLS 1.3 (acontece em algumas redes de campus), o supaco cai sozinho para TLS 1.2.

> Publique o app OAuth como **Em produção** no Google Cloud: em modo *Teste*, o Google invalida o login 7 dias depois.

#### Entrega planejada

O monitor (`supaco vigiar`) resolve a atividade assim que ela chega, mas não entrega na hora:

- **Data recomendada:** cerca de 60% do caminho entre a postagem e o prazo, com pelo menos 2 dias depois de chegar e 1 dia antes do prazo, às 20h. A aba *Atividades* mostra `✓ entregar sex 06/11` e, chegado o dia, `➤ ENTREGAR`.
- **Dia do prazo:** às 22h (ou 2 h antes, se o prazo for mais cedo), a Dynamic Island mostra um cartão em destaque com **Enviar** (anexa e entrega sozinho), **Revisar** (anexa e para antes de Entregar) e **adiar 30 min**.
- **Última hora:** sem resposta, 1 h antes do prazo o supaco abre a atividade no Chrome da escola com os anexos prontos (desligue com `entrega_nao_abrir` no config).
- **Conferência antes de entregar:** arquivo vazio, PDF inválido, link do GitHub que dá 404 sem login, tipo de entrega diferente do pedido. No modo Enviar, qualquer problema sério cancela o envio automático.
- **Confirmação:** depois de entregar, o supaco confere no Classroom se a atividade ficou como entregue e avisa na ilha.

Notas novas (do Classroom e do boletim do SUAP) também aparecem na ilha. Atualize o script do Tampermonkey com `supaco entregar script` para ter o botão Enviar.

#### Barra de status e painel pessoal

- `supaco barra`: JSON da waybar (`--texto` para tmux/polybar, `--json` com a lista). Lê só o estado local, então pode rodar a cada poucos segundos.
- `supaco pessoal on`: envia o retrato das atividades para `supaco.vercel.app/pessoal`, que só abre para a sua matrícula do SUAP.

#### Resolver atividades com IA (`agy`, `claude`, `codex`)

Você pode resolver qualquer tarefa pendente do Classroom diretamente com o seu agente de IA preferido:

- **Via linha de comando rápida:**
  ```bash
  supaco resolver           # painel em tela cheia: pendentes, resolvidas e menu de ações
  supaco resolver 1         # resolve a tarefa 1 com o Claude Code (padrão, no Sonnet 5.5)
  supaco resolver 1 agy     # resolve a tarefa 1 com o Antigravity CLI
  supaco resolver 1 claude  # resolve a tarefa 1 com o Claude Code
  supaco resolver 1 codex   # resolve a tarefa 1 com o Codex CLI
  ```
  Ao executar `supaco atividades --texto`, você também pode digitar o número da tarefa diretamente no rodapé para iniciar a resolução.

- **No painel interativo (`supaco`):**
  Na aba **Atividades** (tecla `7`), navegue com `↑/↓` e use os atalhos:
  - `Enter` ou `a`: Resolve com a IA padrão (**Claude Code**, salvo `default_ai` no config)
  - `c`: Resolve com **Claude Code (`claude`)**
  - `x`: Resolve com **Codex CLI (`codex`)**
  - `o`: Abre o link original no navegador

O Supaco localiza ou cria o repositório da matéria em `~/Documentos/Github`, calcula a próxima pasta sequencial no padrão `ATV-XXX-Nome-Da-Atividade` (ex: `ATV-008-...`), injeta todas as orientações acadêmicas e abre o agente interativo.

#### Pasta da atividade e documento de respostas (`supaco doc`)

Cada atividade separa o que vai para o professor do que só serviu para chegar lá:

```
ATV-003-Nome-Da-Atividade/
├── entrega/    # só o que é entregue: PDF de respostas, código final, arquivos pedidos
├── trabalho/   # respostas.md (fonte do PDF), testes, rascunhos, scripts auxiliares
└── anexos/     # material do professor, como veio
```

Todo documento escrito (respostas, relatório, descrição) sai do mesmo modelo, feito para parecer
digitado no Google Docs: fonte serifada 12, logo à esquerda com o título, a disciplina, o
professor e o aluno ao lado, texto corrido sem enfeite. Todo bloco de código entra como imagem,
um print do editor (tema escuro do VS Code, cores de sintaxe e números de linha). A IA escreve só
o conteúdo em Markdown dentro de `trabalho/`, e o comando cuida da aparência:

```bash
supaco doc trabalho/respostas.md     # grava entrega/<Título> - <Nome>.pdf
supaco doc nome "Seu Nome Completo"  # nome que vai no cabeçalho
```

````markdown
## Chave estrangeira

1.
```sql
ALTER TABLE fornecedor ADD COLUMN nome VARCHAR(100) NOT NULL;
```

2. Fica opcional porque nem todo produto tem fornecedor.

3.
a) Sim.
b) 12 linhas.
````

Título, disciplina, professor (o dono da turma no Classroom) e aluno entram sozinhos. Um
`~/.config/supaco/logo.png` troca a logo e um `~/.config/supaco/documento.css` ajusta o modelo
(fonte, margens, tamanho da logo). O PDF e os prints saem de um Chrome/Chromium sem janela.
#### Entrega (`supaco entregar`)

A API do Classroom não deixa um aplicativo anexar nem entregar em atividade criada pelo
professor (`modifyAttachments` e `turnIn` só valem para o projeto que criou a atividade). Então
a entrega passa pelo navegador:

```bash
supaco entregar script   # instala o userscript no Tampermonkey do perfil da escola (uma vez)
supaco entregar 3        # publica a pasta, abre a atividade e deixa o link anexado
```

O conteúdo de `entrega/` decide o caminho:

| Em `entrega/` | GitHub | No Classroom |
|---|---|---|
| só documento (PDF de respostas, relatório) | nada é publicado | o PDF anexado |
| só código (projeto, aplicação) | commit e push da pasta | o link da pasta `entrega/` |
| os dois | commit e push (código e PDF) | o PDF anexado e o link |

`supaco entregar` abre a atividade no perfil do Chrome logado na conta da escola. O userscript lê
o pedido que vai no endereço, usa "Adicionar ou criar → Arquivo" para enviar o PDF (que o supaco
serve por alguns minutos em `127.0.0.1`) e "→ Link" para colar o link, e **para antes do
Entregar**: o clique final é seu. Se o Classroom não aceitar o clique simulado, o aviso pede para
você abrir o menu e o script assume dali; se algo não for encontrado, o aviso diz o quê, a pasta
`entrega/` já está aberta e clicar no aviso copia um diagnóstico.

Quando há código, só a pasta `entrega/` da atividade vai para o GitHub: `trabalho/`, `anexos/` e
pastas do formato antigo (sem `entrega/`) nunca são publicados. Se a matéria ainda não tem
repositório lá, é criado um público com o nome da pasta.

O perfil do Chrome é achado pelo domínio do e-mail acadêmico; `"chrome_profile"` no config
escolhe outro, e `"entrega_sem_push": true` desliga o commit e push automáticos.

#### Monitor em segundo plano (`supaco vigiar`)

O monitor acompanha o Classroom sem baixar tudo a cada ciclo: sonda cada turma com uma
consulta de poucos bytes e só sincroniza a que mudou. De madrugada espaça as verificações,
recua quando a rede cai e verifica logo depois que o notebook acorda.

```bash
supaco vigiar service install   # sobe o monitor como serviço systemd do usuário
supaco vigiar                   # painel: pendentes, ignoradas, notas e histórico
supaco vigiar sync              # verifica agora
supaco vigiar agora 3           # resolve a 3ª pendente com IA, em segundo plano
supaco vigiar live              # abre a sessão da IA ao vivo: falas, comandos e retornos
supaco vigiar retomar 1         # reabre a sessão do Claude em que a atividade foi feita
supaco vigiar ignorar 3         # tira da lista uma atividade que você não vai entregar
supaco vigiar config auto off   # só avisa, sem resolver sozinho
```

Ele avisa de atividade nova, mudança de prazo ou enunciado, prazo em 24 h e em 3 h, entrega
detectada e nota lançada. Com o auto-resolver ligado, só o que vira arquivo numa pasta (código,
relatório, documento) é resolvido sozinho; formulário, pergunta e apresentação apenas avisam.
A primeira execução registra o que já existia e não resolve nada retroativamente.

Toda resolução feita pelo Claude Code guarda o ID da sessão. No painel (aba **Resolvidas**) ou
na ilha, "Retomar sessão" reabre a mesma conversa com `claude --resume`; uma resolução sem
sessão guardada (feita por outra IA) abre uma conversa nova na pasta da atividade. O modelo
padrão é o Sonnet 5.5; troque com `"claude_model"` em `~/.config/supaco/config.json`.

O estado fica em `~/.config/supaco/island.json`, regravado somente quando algo muda. A Dynamic
Island do Quickshell (end4-pC) lê esse arquivo por inotify; `supaco ilha install` copia as vistas
para as pastas `local/` do shell.

> Se o app OAuth do Google Cloud estiver em modo **Teste**, o Google expira a sessão a cada
> 7 dias. Publique o app como **Em produção** na tela de consentimento para ela não cair.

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

### Tab completion (fish, bash, zsh)

```bash
cp completions/supaco.fish ~/.config/fish/completions/
cp completions/supaco.bash ~/.local/share/bash-completion/completions/supaco
cp completions/_supaco ~/.local/share/zsh/site-functions/   # e adicione a pasta ao fpath
```

O `install.sh` e o pacote do AUR já instalam os três.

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

