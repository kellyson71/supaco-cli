# Maintainer: kellyson71 <https://github.com/kellyson71>
# Para publicar: crie a tag vX.Y.Z no GitHub e rode scripts/aur-update.sh X.Y.Z (atualiza versão e sha256).

pkgname=supaco-cli
pkgver=2.0.0
pkgrel=1
pkgdesc="CLI e TUI do SUAP (IFRN): aulas, faltas, notas, atividades do Classroom e entrega com IA"
arch=('x86_64' 'aarch64')
url="https://github.com/kellyson71/supaco-cli"
license=('MIT')
depends=()
makedepends=('go')
optdepends=('wl-clipboard: copiar links no Wayland'
            'libnotify: notificações de prazos'
            'quickshell: Dynamic Island (supaco ilha install)')
provides=('supaco')
conflicts=('supaco')
source=("$pkgname-$pkgver.tar.gz::https://github.com/kellyson71/$pkgname/archive/refs/tags/v$pkgver.tar.gz")
sha256sums=('SKIP') # scripts/aur-update.sh troca pelo hash do tarball publicado

build() {
    cd "$pkgname-$pkgver"
    export CGO_ENABLED=0
    go build -trimpath -mod=vendor -ldflags="-s -w -X main.version=$pkgver" -o supaco .
}

check() {
    cd "$pkgname-$pkgver"
    go test -mod=vendor ./...
}

package() {
    cd "$pkgname-$pkgver"
    install -Dm755 supaco "$pkgdir/usr/bin/supaco"
    install -Dm644 completions/supaco.fish "$pkgdir/usr/share/fish/vendor_completions.d/supaco.fish"
    install -Dm644 completions/supaco.bash "$pkgdir/usr/share/bash-completion/completions/supaco"
    install -Dm644 completions/_supaco "$pkgdir/usr/share/zsh/site-functions/_supaco"
    install -Dm644 LICENSE "$pkgdir/usr/share/licenses/$pkgname/LICENSE"
}
