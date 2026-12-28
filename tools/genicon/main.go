// 生成 evwatch 应用图标：电池轮廓 + 镂空闪电（品牌蓝渐变底 / 透明安全区前景）
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

func fmtF(v float64) string { return fmt.Sprintf("%.2f", v) }

// roundRect 用三次贝塞尔曲线构造圆角矩形子路径（不依赖 A 弧线指令）
func roundRect(x, y, w, h, r float64) string {
	k := 0.5522847498307936 * r
	return fmt.Sprintf(
		"M %s %s L %s %s C %s %s %s %s %s %s L %s %s C %s %s %s %s %s %s L %s %s C %s %s %s %s %s %s L %s %s C %s %s %s %s %s %s Z",
		fmtF(x+r), fmtF(y),
		fmtF(x+w-r), fmtF(y),
		fmtF(x+w-r+k), fmtF(y), fmtF(x+w), fmtF(y+r-k), fmtF(x+w), fmtF(y+r),
		fmtF(x+w), fmtF(y+h-r),
		fmtF(x+w), fmtF(y+h-r+k), fmtF(x+w-r+k), fmtF(y+h), fmtF(x+w-r), fmtF(y+h),
		fmtF(x+r), fmtF(y+h),
		fmtF(x+r-k), fmtF(y+h), fmtF(x), fmtF(y+h-r+k), fmtF(x), fmtF(y+h-r),
		fmtF(x), fmtF(y+r),
		fmtF(x), fmtF(y+r-k), fmtF(x+r-k), fmtF(y), fmtF(x+r), fmtF(y),
	)
}

const (
	bgHexTop = "#3B82F6" // 亮品牌蓝
	bgHexBot = "#1D4ED8" // 深品牌蓝
)

func renderGlyphSVG(px int) *image.RGBA {
	// 电池体 (23,32,82,68 r16) 内挖镂空闪电；顶部正极帽独立路径避免 evenodd 交叠穿孔
	body := roundRect(23, 32, 82, 68, 16)
	bolt := "M 68 40 L 44 70 L 60 70 L 56 92 L 84 62 L 67 62 Z"
	nub := roundRect(48, 21, 32, 16, 5) // 下伸到本体内消除接缝凹腰（两个独立 path 不做 evenodd 交叠）
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128" width="128" height="128">
		<path d="%s" fill="#FFFFFF"/>
		<path d="%s %s" fill="#FFFFFF" fill-rule="evenodd"/>
	</svg>`, nub, body, bolt)
	s, err := ui.ParseSVG([]byte(svg))
	if err != nil {
		panic(err)
	}
	return s.Image(px, px, color.NRGBA{255, 255, 255, 255})
}

// parseSVGWithColor 把 SVG 中的 fill 固定为指定色，确保 ui.Icon / Image 的 current 不影响填充

func smoothstep(edge0, edge1, x float64) float64 {
	t := math.Max(0, math.Min(1, (x-edge0)/(edge1-edge0)))
	return t * t * (3 - 2*t)
}

// roundRectMaskCoverage 返回点 (px,py) 在圆角矩形内部的抗锯齿覆盖率（0..1）
func roundedCoverage(px, py, x0, y0, w, h, r float64) float64 {
	cx, cy := x0+w/2, y0+h/2
	dx := math.Abs(px-cx) - (w/2 - r)
	dy := math.Abs(py-cy) - (h/2 - r)
	outside := math.Hypot(math.Max(dx, 0), math.Max(dy, 0))
	inside := math.Min(math.Max(dx, dy), 0)
	sdf := outside + inside - r
	return 1 - smoothstep(-0.75, 0.75, sdf)
}

func hexRGB(h string) (float64, float64, float64) {
	var r, g, b uint8
	fmt.Sscanf(h, "#%02x%02x%02x", &r, &g, &b)
	return float64(r), float64(g), float64(b)
}

func writePNG(path string, img image.Image) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
	fmt.Println("wrote", path)
}

// writeTrayIcon 生成 macOS 菜单栏模板图标 32×32：黑字透明底。
// IconIsTemplate 的 NSImage 只取 alpha 通道着色，带蓝底的 icon.png 会让
// 整个圆角方块被涂成一个白方块，所以托盘必须单独用这个透明底的图形。
func writeTrayIcon(outDir string) {
	src := renderGlyphSVG(256)
	b := src.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if src.RGBAAt(x, y).A > 0 {
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x), max(maxY, y)
			}
		}
	}
	glyph := image.Rect(minX, minY, maxX+1, maxY+1)
	const n, h = 32, 28
	w := int(math.Round(float64(glyph.Dx()) * h / float64(glyph.Dy())))
	dst := image.NewRGBA(image.Rect(0, 0, n, n))
	offX, offY := (n-w)/2, (n-h)/2
	sx, sy := float64(glyph.Dx())/float64(w), float64(glyph.Dy())/float64(h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			x0, x1 := glyph.Min.X+int(float64(x)*sx), glyph.Min.X+max(int(float64(x+1)*sx), int(float64(x)*sx)+1)
			y0, y1 := glyph.Min.Y+int(float64(y)*sy), glyph.Min.Y+max(int(float64(y+1)*sy), int(float64(y)*sy)+1)
			sum, cnt := 0, 0
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					sum += int(src.RGBAAt(xx, yy).A)
					cnt++
				}
			}
			dst.SetRGBA(offX+x, offY+y, color.RGBA{A: uint8(float64(sum)/float64(cnt) + 0.5)})
		}
	}
	writePNG(filepath.Join(outDir, "tray.png"), dst)
}

func main() {
	outDir := os.Args[1]
	// 1. Mac / 通用图标 1024×1024：透明外边距 + 824 圆角渐变方块 + 居中白色电池闪电
	n := 1024
	bg := image.NewRGBA(image.Rect(0, 0, n, n))
	r1, g1, b1 := hexRGB(bgHexTop)
	r2, g2, b2 := hexRGB(bgHexBot)
	margin, size, radius := 100.0, 824.0, 188.0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			cov := roundedCoverage(float64(x)+0.5, float64(y)+0.5, margin, margin, size, size, radius)
			if cov <= 0 {
				continue
			}
			t := ((float64(x)-margin)*0.45 + (float64(y)-margin)*0.55) / size
			if t < 0 {
				t = 0
			}
			if t > 1 {
				t = 1
			}
			idx := y*bg.Stride + x*4
			bg.Pix[idx+0] = uint8(r1 + (r2-r1)*t + 0.5)
			bg.Pix[idx+1] = uint8(g1 + (g2-g1)*t + 0.5)
			bg.Pix[idx+2] = uint8(b1 + (b2-b1)*t + 0.5)
			bg.Pix[idx+3] = uint8(cov*255 + 0.5)
		}
	}
	glyph512 := renderGlyphSVG(520)
	draw.Draw(bg, image.Rect(252, 246, 252+520, 246+520), glyph512, image.Point{}, draw.Over)
	writePNG(filepath.Join(outDir, "icon.png"), bg)

	// 2. Android 自适应前景 432×432 透明画布：白色图形严格收在中央 248px 安全区（小于 264px 圆安全直径）
	fg := image.NewRGBA(image.Rect(0, 0, 432, 432))
	glyphFg := renderGlyphSVG(248)
	draw.Draw(fg, image.Rect(92, 92, 92+248, 92+248), glyphFg, image.Point{}, draw.Over)
	writePNG(filepath.Join(outDir, "icon-foreground.png"), fg)

	prev := image.NewRGBA(image.Rect(0, 0, 432, 432))
	draw.Draw(prev, prev.Bounds(), &image.Uniform{C: color.NRGBA{R: 0x25, G: 0x63, B: 0xEB, A: 0xFF}}, image.Point{}, draw.Src)
	draw.Draw(prev, prev.Bounds(), fg, image.Point{}, draw.Over)
	writePNG("/tmp/evwatch-android-icon-preview.png", prev)

	// 3. macOS 菜单栏模板图标 32×32：黑字透明底（IconIsTemplate 只看 alpha 通道）
	writeTrayIcon(outDir)
}
