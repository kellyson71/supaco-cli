#!/usr/bin/env bash
# Atualiza PKGBUILD e .SRCINFO para uma versão já publicada no GitHub (tag vX.Y.Z).
# Uso: scripts/aur-update.sh 2.0.0   (depois: commit e push no repositório do AUR)
set -euo pipefail
cd "$(dirname "$0")/.."

ver="${1:?uso: $0 <versão sem v>}"
url="https://github.com/kellyson71/supaco-cli/archive/refs/tags/v${ver}.tar.gz"
tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT

echo "› baixando $url"
curl -fsSL "$url" -o "$tmp"
sum="$(sha256sum "$tmp" | cut -d' ' -f1)"

sed -i -E "s/^pkgver=.*/pkgver=${ver}/; s/^pkgrel=.*/pkgrel=1/; s/^sha256sums=.*/sha256sums=('${sum}')/" PKGBUILD
if command -v makepkg >/dev/null; then
    makepkg --printsrcinfo > .SRCINFO
else
    sed -i -E "s/(pkgver = ).*/\1${ver}/; s/(pkgrel = ).*/\11/; s#(source = ).*#\1supaco-cli-${ver}.tar.gz::${url}#; s/(sha256sums = ).*/\1${sum}/" .SRCINFO
fi
echo "✓ PKGBUILD e .SRCINFO em ${ver} (sha256 ${sum:0:12}…)"
