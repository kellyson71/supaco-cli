#!/usr/bin/env bash
# Traz o Supaco do PC (via Tailscale/SSH) para o Mac, compila o CLI e instala o vigia.
# Uso (no Mac): bash <(ssh cachyos-kellyson 'cat ~/Documentos/Github/Supaco/supaco-cli/scripts/macos/setup-mac.sh')
set -euo pipefail

PC="${SUPACO_PC:-cachyos-kellyson}"
DEST="$HOME/Documentos/Github"
BIN="$HOME/.local/bin"

step() { printf '\n\033[1m> %s\033[0m\n' "$*"; }

step "Ferramentas (Homebrew)"
if ! command -v brew >/dev/null; then
  echo "Instale o Homebrew primeiro: https://brew.sh" >&2; exit 1
fi
for pkg in go node gh rsync; do
  brew list "$pkg" >/dev/null 2>&1 || brew install "$pkg"
done
RSYNC="$(brew --prefix)/bin/rsync"

step "Repositórios do Supaco"
mkdir -p "$DEST" "$HOME/projetos" "$HOME/.config" "$BIN"
"$RSYNC" -ah --info=progress2 \
  --exclude node_modules --exclude build --exclude .gradle --exclude dist \
  --exclude tmp --exclude '*.apk' --exclude '/supaco-cli/supaco' \
  "$PC:Documentos/Github/Supaco" "$DEST/"

step "Estado do CLI e skill"
"$RSYNC" -ah --exclude janela-chrome --exclude '*.lock' --exclude logs \
  "$PC:.config/supaco" "$HOME/.config/"
mkdir -p "$HOME/.config/supaco/logs"
"$RSYNC" -ah "$PC:projetos/skill-atividade-ifrn" "$HOME/projetos/"

step "Compilando o supaco"
(cd "$DEST/Supaco/supaco-cli" && go build -o "$BIN/supaco" .)
grep -q '.local/bin' "$HOME/.zshrc" 2>/dev/null || echo 'export PATH="$HOME/.local/bin:$PATH"' >> "$HOME/.zshrc"

step "Dependências do supaco-react"
(cd "$DEST/Supaco/supaco-react" && npm install --silent)

step "Vigia (LaunchAgent)"
PLIST="$HOME/Library/LaunchAgents/com.kellyson.supaco-watcher.plist"
mkdir -p "$(dirname "$PLIST")"
cat > "$PLIST" <<PL
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>com.kellyson.supaco-watcher</string>
  <key>ProgramArguments</key>
  <array><string>$BIN/supaco</string><string>vigiar</string><string>--daemon</string></array>
  <key>EnvironmentVariables</key>
  <dict><key>PATH</key><string>$BIN:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin</string></dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
  <key>ThrottleInterval</key><integer>30</integer>
  <key>ProcessType</key><string>Background</string>
  <key>StandardOutPath</key><string>$HOME/.config/supaco/logs/watcher.log</string>
  <key>StandardErrorPath</key><string>$HOME/.config/supaco/logs/watcher.log</string>
</dict>
</plist>
PL
if [ "${SUPACO_VIGIA:-0}" = "1" ]; then
  launchctl bootout "gui/$(id -u)" "$PLIST" 2>/dev/null || true
  launchctl bootstrap "gui/$(id -u)" "$PLIST"
  echo "Vigia ligado. Log: ~/.config/supaco/logs/watcher.log"
else
  echo "Vigia instalado mas desligado (para não rodar junto com o do PC)."
  echo "Ligar:     launchctl bootstrap gui/\$(id -u) $PLIST"
  echo "Desligar:  launchctl bootout gui/\$(id -u) $PLIST"
fi

step "Pronto"
"$BIN/supaco" --help >/dev/null 2>&1 && echo "supaco OK em $BIN/supaco" || echo "supaco compilado, mas --help falhou; rode-o para ver o erro"
