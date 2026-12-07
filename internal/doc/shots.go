package doc

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Geometria do "editor" fotografado, em pixels de CSS. Tudo fixo: assim dá para saber onde
// cada bloco começa e termina na captura sem perguntar nada ao navegador.
const (
	shotFont    = 15  // tamanho da fonte do editor
	shotLine    = 22  // altura de linha
	shotPad     = 12  // respiro acima e abaixo do código
	shotGutter  = 54  // coluna dos números de linha
	shotMinW    = 380 // um print nunca é mais estreito que isso
	shotScale   = 2   // captura em dobro para o texto ficar nítido
	shotBatchPx = 6000
)

// Shot é a imagem de um bloco de código, pronta para colar no documento.
type Shot struct {
	URI    string // data URI do PNG
	Width  int    // tamanho em pixels de CSS
	Height int
}

func shotSize(code string) (w, h int) {
	lines := strings.Split(code, "\n")
	longest := 0
	for _, l := range lines {
		n := len([]rune(strings.ReplaceAll(l, "\t", "    ")))
		longest = max(longest, n)
	}
	// 0,62 em por caractere cobre as fontes monoespaçadas comuns, com uma folga à direita
	w = max(shotMinW, shotGutter+int(float64(longest)*shotFont*0.62)+36)
	h = len(lines)*shotLine + 2*shotPad
	return w, h
}

func shotHTML(code, lang string, w, h int) string {
	lines := strings.Split(Highlight(strings.ReplaceAll(code, "\t", "    "), lang), "\n")
	var sb strings.Builder
	fmt.Fprintf(&sb, `<div class="ed" style="width:%dpx;height:%dpx">`, w, h)
	for i, l := range lines {
		fmt.Fprintf(&sb, `<div class="ln"><span class="no">%d</span><span class="tx">%s</span></div>`, i+1, l)
	}
	sb.WriteString("</div>\n")
	return sb.String()
}

const shotStyle = `
html, body { margin: 0; padding: 0; background: #1e1e1e; }
.ed { background: #1e1e1e; color: #d4d4d4; overflow: hidden; padding: 12px 0; box-sizing: border-box;
      font: 15px/22px "JetBrainsMono Nerd Font", "JetBrains Mono", "CaskaydiaCove Nerd Font Mono", "Cascadia Code", "DejaVu Sans Mono", "Liberation Mono", monospace; }
.ln { height: 22px; white-space: pre; }
.no { display: inline-block; width: 38px; margin-right: 16px; text-align: right; color: #858585; }
`

// findBrowser acha um navegador da família Chromium para imprimir e fotografar.
func findBrowser() string {
	for _, name := range browsers {
		if bin, err := exec.LookPath(name); err == nil {
			return bin
		}
	}
	return ""
}

// Shots fotografa os blocos de código como se fossem prints do editor. Empilha vários numa
// página só e recorta cada um da captura: uma ida ao navegador serve para o documento inteiro.
// Sem navegador (ou se a captura falhar), devolve nil e o documento usa texto simples.
func Shots(codes [][2]string) []Shot {
	bin := findBrowser()
	if bin == "" || len(codes) == 0 {
		return nil
	}
	tmp, err := os.MkdirTemp("", "supaco-shot-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(tmp)

	shots := make([]Shot, len(codes))
	for start := 0; start < len(codes); {
		// um lote: blocos empilhados até a altura máxima de uma captura
		var page strings.Builder
		page.WriteString("<!doctype html><meta charset=\"utf-8\"><style>" + shotStyle + "</style>\n")
		type rect struct{ y, w, h int }
		var rects []rect
		width, y, end := 0, 0, start
		for ; end < len(codes); end++ {
			w, h := shotSize(codes[end][0])
			if y > 0 && y+h > shotBatchPx {
				break
			}
			page.WriteString(shotHTML(codes[end][0], codes[end][1], w, h))
			rects = append(rects, rect{y, w, h})
			width, y = max(width, w), y+h
		}

		src, out := filepath.Join(tmp, "blocos.html"), filepath.Join(tmp, "blocos.png")
		if os.WriteFile(src, []byte(page.String()), 0600) != nil {
			return nil
		}
		cmd := exec.Command(bin, "--headless=new", "--disable-gpu", "--no-first-run", "--hide-scrollbars",
			"--user-data-dir="+filepath.Join(tmp, "perfil"), fmt.Sprintf("--force-device-scale-factor=%d", shotScale),
			fmt.Sprintf("--window-size=%d,%d", width, y), "--screenshot="+out, "file://"+src)
		if cmd.Run() != nil {
			return nil
		}
		f, err := os.Open(out)
		if err != nil {
			return nil
		}
		full, err := png.Decode(f)
		f.Close()
		if err != nil {
			return nil
		}

		for i, r := range rects {
			area := image.Rect(0, r.y*shotScale, r.w*shotScale, (r.y+r.h)*shotScale).Intersect(full.Bounds())
			if area.Empty() {
				return nil
			}
			crop := image.NewRGBA(image.Rect(0, 0, area.Dx(), area.Dy()))
			draw.Draw(crop, crop.Bounds(), full, area.Min, draw.Src)
			var buf bytes.Buffer
			if png.Encode(&buf, crop) != nil {
				return nil
			}
			shots[start+i] = Shot{
				URI:   "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()),
				Width: r.w, Height: r.h,
			}
		}
		start = end
	}
	return shots
}
