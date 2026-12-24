package main

import (
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

//go:embed assets/ChakraPetch-Medium.ttf
var chakra []byte

var (
	red    = color.RGBA{255, 46, 99, 255}
	yellow = color.RGBA{255, 210, 63, 255}
	green  = color.RGBA{41, 243, 195, 255}
	gray   = color.RGBA{143, 134, 184, 255}
	cyan   = color.RGBA{33, 230, 255, 255}
	neon   = color.RGBA{255, 43, 214, 255}
	panel  = color.RGBA{18, 6, 31, 255}
	text   = color.RGBA{244, 240, 255, 255}
	dim    = color.RGBA{128, 118, 165, 255}
)

func stateColor(s State) color.RGBA {
	switch s {
	case Blocked:
		return red
	case Working:
		return yellow
	case Done:
		return green
	}
	return gray
}

type Renderer struct {
	scale          float64
	face, num, alt font.Face
	main           *opentype.Font
	halo           []uint8 // 狂歡光暈強度,與 shell 同大小
	core           []uint8 // 狂歡時加粗的邊框
	shell, words   *image.RGBA
}

var (
	mainFont, _ = opentype.Parse(chakra)
	altFont     = loadFont() // 設定檔用中文名稱時的備用字型
)

func loadFont() *opentype.Font {
	win := filepath.Join(os.Getenv("WINDIR"), "Fonts")
	for _, p := range []string{
		os.Getenv("AGENTLIGHT_FONT"),
		filepath.Join(win, "msjh.ttc"), filepath.Join(win, "mingliu.ttc"),
		filepath.Join(win, "msyh.ttc"), filepath.Join(win, "segoeui.ttf"),
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if c, err := opentype.ParseCollection(b); err == nil {
			if f, err := c.Font(0); err == nil {
				return f
			}
		}
	}
	return nil
}

func newRenderer(scale float64) *Renderer {
	mk := func(f *opentype.Font, size float64) font.Face {
		if f == nil {
			return nil
		}
		x, _ := opentype.NewFace(f, &opentype.FaceOptions{Size: size * scale, DPI: 72, Hinting: font.HintingNone})
		return x
	}
	return &Renderer{scale: scale, main: mainFont, face: mk(mainFont, 15), num: mk(mainFont, 13), alt: mk(altFont, 13)}
}

// pick:主字型缺字就改用系統中文字型。
func (r *Renderer) pick(s string) font.Face {
	var buf sfnt.Buffer
	for _, c := range s {
		if i, err := r.main.GlyphIndex(&buf, c); (err != nil || i == 0) && r.alt != nil {
			return r.alt
		}
	}
	return r.face
}

func blend(img *image.RGBA, x, y int, c color.RGBA, a float64) {
	if a <= 0 || !(image.Point{X: x, Y: y}).In(img.Rect) {
		return
	}
	if a > 1 {
		a = 1
	}
	i := img.PixOffset(x, y)
	p := img.Pix[i : i+4 : i+4]
	for k, v := range [4]uint8{c.R, c.G, c.B, 255} { // 預乘 alpha
		p[k] = uint8(float64(v)*a + float64(p[k])*(1-a) + .5)
	}
}

func (r *Renderer) roundRect(img *image.RGBA, x0, y0, x1, y1, rad float64, c color.RGBA, alpha float64) {
	cx, cy, hx, hy := (x0+x1)/2, (y0+y1)/2, (x1-x0)/2-rad, (y1-y0)/2-rad
	for y := int(y0); y < int(math.Ceil(y1)); y++ {
		for x := int(x0); x < int(math.Ceil(x1)); x++ {
			dx := math.Max(math.Abs(float64(x)+.5-cx)-hx, 0)
			dy := math.Max(math.Abs(float64(y)+.5-cy)-hy, 0)
			blend(img, x, y, c, math.Min(1, math.Max(0, rad-math.Hypot(dx, dy)+.5))*alpha)
		}
	}
}

// frame 畫霓虹外框:中間一條亮線,內外各一圈光暈。
func (r *Renderer) frame(img *image.RGBA, x0, y0, x1, y1, rad float64) {
	cx, cy, hx, hy := (x0+x1)/2, (y0+y1)/2, (x1-x0)/2-rad, (y1-y0)/2-rad
	s := r.scale
	b := img.Rect
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			dx, dy := math.Abs(float64(x)+.5-cx)-hx, math.Abs(float64(y)+.5-cy)-hy
			d := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - rad
			if d < 1 {
				blend(img, x, y, panel, math.Min(1, .5-d))
			}
			if g := 1 - math.Abs(d)/(11*s); g > 0 {
				blend(img, x, y, neon, .5*g*g*g)
			}
			blend(img, x, y, color.RGBA{255, 92, 226, 255}, math.Min(1, edgeW*s-math.Abs(d)+.5))
			blend(img, x, y, color.RGBA{255, 190, 246, 255}, .8*math.Min(1, .5*s-math.Abs(d)+.5))
		}
	}
}

// ring 是霓虹燈管圈;lit=0 時只剩暗圈。
func (r *Renderer) ring(img *image.RGBA, cx, cy, rad float64, c color.RGBA, lit float64) {
	reach, half := rad*1.5, 1.5*r.scale
	for y := int(cy - reach); y <= int(cy+reach); y++ {
		for x := int(cx - reach); x <= int(cx+reach); x++ {
			d := math.Hypot(float64(x)+.5-cx, float64(y)+.5-cy)
			if d < rad {
				blend(img, x, y, c, lit*(.30+.35*(1-d/rad)))
			}
			if g := 1 - math.Abs(d-rad)/(reach-rad); g > 0 {
				blend(img, x, y, c, .6*lit*g*g)
			}
			w := color.RGBA{c.R + uint8(float64(255-c.R)*.45*lit), c.G + uint8(float64(255-c.G)*.45*lit), c.B + uint8(float64(255-c.B)*.45*lit), 255}
			blend(img, x, y, w, math.Min(1, half-math.Abs(d-rad)+.5)*(.22+.78*lit))
		}
	}
}

// dot:實心=有在跑,空心=沒開或不明。
func (r *Renderer) dot(img *image.RGBA, cx, cy float64, st State, lit float64) {
	rad, reach, c := 3.6*r.scale, 9*r.scale, stateColor(st)
	for y := int(cy - reach); y <= int(cy+reach); y++ {
		for x := int(cx - reach); x <= int(cx+reach); x++ {
			d := math.Hypot(float64(x)+.5-cx, float64(y)+.5-cy)
			if st <= Unknown {
				blend(img, x, y, c, math.Min(1, .6*r.scale-math.Abs(d-rad)+.5)*.6)
				continue
			}
			if g := 1 - (d-rad)/(reach-rad); st >= Done && d > rad && g > 0 {
				blend(img, x, y, c, .55*lit*g*g)
			}
			blend(img, x, y, c, math.Min(1, rad-d+.5)*(.25+.75*lit))
		}
	}
}

// bar 是十格等化器式進度條;ms 是這一列進場後的時間,格子依序充能。
func (r *Renderer) bar(img *image.RGBA, x, y float64, it Item, ms, t float64, c0, c1 int) {
	c := cyan
	if it.Quota < 20 {
		c = red
	} else if it.Quota < 40 {
		c = yellow
	}
	on := int(math.Ceil(it.Quota/10 - 1e-9))
	s := r.scale
	for i := 0; i < 10; i++ {
		sx := x + float64(i)*11*s
		if int(sx) < c0 || int(sx+9*s) > c1 {
			continue
		}
		charge := min(max((ms-float64(i)*segStep)/90, 0), 1)
		r.roundRect(img, sx, y-5*s, sx+8*s, y+5*s, 1.5*s, text, .10*min(1, max(0, ms/90)))
		if i >= on || charge == 0 {
			continue
		}
		a, col := charge, c
		if it.Stale {
			a *= .4
		} else {
			hot := 1 - min(max((ms-float64(i)*segStep-90)/160, 0), 1) // 剛亮時偏白
			if it.State == Working {                                  // 工作中有光波掃過
				hot = max(hot, .55*max(0, 1-math.Abs(math.Mod(t*9, 16)-float64(i))/1.8))
			}
			col = mix(c, color.RGBA{255, 255, 255, 255}, .75*hot)
			r.roundRect(img, sx-1.5*s, y-6.5*s, sx+9.5*s, y+6.5*s, 3*s, c, (.22+.3*hot)*charge)
		}
		r.roundRect(img, sx, y-5*s, sx+8*s, y+5*s, 1.5*s, col, a)
	}
}

func mix(a, b color.RGBA, k float64) color.RGBA {
	f := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*k) }
	return color.RGBA{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), 255}
}

func (r *Renderer) width(f font.Face, s string) float64 {
	if f == nil {
		return 0
	}
	return float64(font.MeasureString(f, s)) / 64
}

func (r *Renderer) text(img *image.RGBA, f font.Face, x, y float64, s string, c color.RGBA, max float64) {
	if f == nil {
		return
	}
	if r.width(f, s) > max {
		rs := []rune(s)
		for len(rs) > 0 && r.width(f, string(rs)+"…") > max {
			rs = rs[:len(rs)-1]
		}
		s = string(rs) + "…"
	}
	d := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: f,
		Dot: fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(y * 64)}}
	d.DrawString(s)
}

const (
	glowPad = 17.0 // 面板外留給光暈的空間
	edgeW   = 1.6  // 邊框半寬
	poleW   = 71.0
	rowH    = 27.0
	listW   = 254.0
	poleH   = 173.0
	margin  = 10.0

	lampR   = 17.8
	lampGap = 49.5

	openMs    = 260.0 // 面板滑開
	closeMs   = 200.0
	rowDelay  = 70.0 // 第一列開始出現
	rowStep   = 34.0 // 每列間隔
	rowMs     = 170.0
	segStep   = 16.0 // 進度條每格間隔
	contentMs = rowDelay + 200 + 10*segStep + 120
)

func listH(n int) float64 { return math.Max(poleH, float64(n)*rowH+2*margin) }

// View 是一格畫面的展開狀態。
type View struct {
	Left    bool    // 往左展開(燈柱在右)
	Slide   float64 // 0=只有燈 1=全展開(線性,繪製時才套緩動)
	Content float64 // 內容進場的毫秒數
	Button  bool
	Party   float64 // 燈號剛變時的狂歡強度 0-1
	Still   bool    // 關閉動畫效果:只加亮,不閃
}

func ease(p float64) float64 { return 1 - math.Pow(1-min(max(p, 0), 1), 3) }

// Size 是視窗大小。視窗固定用展開後的大小,沒展開的部分透明,動畫時不必搬移視窗。
func (r *Renderer) Size(n int) (int, int) {
	return int((poleW + listW + 2*glowPad) * r.scale), int((listH(n) + 2*glowPad) * r.scale)
}

// Offset 是燈柱左緣(含光暈)在視窗內的位置。
func (r *Renderer) Offset(left bool) int {
	if left {
		return int(listW * r.scale)
	}
	return 0
}

// Span 回傳面板(含光暈)目前佔的左右範圍。
func (r *Renderer) Span(v View) (int, int) {
	full := int((poleW + listW + 2*glowPad) * r.scale)
	w := int((poleW + 2*glowPad) * r.scale)
	w += int(math.Round(float64(full-w) * ease(v.Slide)))
	if v.Left {
		return full - w, full
	}
	return 0, w
}

func (r *Renderer) listX(left bool) float64 {
	if left {
		return glowPad + 9
	}
	return glowPad + poleW - 2
}

// Prepare 先畫好外框與文字;動畫時只做拼接,每格才夠快。
func (r *Renderer) Prepare(items []Item, left bool) {
	s := r.scale
	w, h := r.Size(len(items))
	r.shell = image.NewRGBA(image.Rect(0, 0, w, h))
	r.frame(r.shell, glowPad*s, glowPad*s, float64(w)-glowPad*s, float64(h)-glowPad*s, 16*s)
	r.prepareParty(w, h)
	r.words = image.NewRGBA(r.shell.Rect)
	ox := r.listX(left)
	y := glowPad + (listH(len(items))-float64(len(items))*rowH)/2
	for _, it := range items {
		base := (y + rowH*.5 + 5) * s
		nc := text
		if it.State <= Unknown {
			nc = dim
		} else if it.State >= Working {
			nc = stateColor(it.State)
		}
		r.text(r.words, r.pick(it.Name), (ox+18)*s, base, it.Name, nc, 62*s)
		label, lc := "—", dim
		if it.NoHook && r.alt != nil {
			label = "未接"
		}
		if it.HasQuota {
			label = fmt.Sprintf("%.0f%%", math.Floor(it.Quota))
			if !it.Stale {
				lc = text
			}
			if it.Quota < 20 {
				lc = red
			}
		}
		nf := r.num
		if it.NoHook {
			nf = r.pick(label)
		}
		r.text(r.words, nf, (ox+listW-18)*s-r.width(nf, label), base, label, lc, 60*s)
		y += rowH
	}
}

// pulse 傳回 0..1 亮度:紅燈閃、黃燈呼吸、其餘恆亮。
func pulse(s State, t float64) float64 {
	switch s {
	case Blocked:
		if math.Mod(t, .9) < .5 {
			return 1
		}
		return .15
	case Working:
		return .62 + .38*math.Sin(t*2.6)
	}
	return 1
}

func animated(items []Item) bool { return overall(items) >= Working }

// spliceShell 把畫好的外框剪成目前寬度:一端的圓角移到新邊緣,其餘照抄。
func (r *Renderer) spliceShell(img *image.RGBA, v View, x0, x1 int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	end := int((glowPad + 26) * r.scale)
	for y := 0; y < h; y++ {
		row := y * img.Stride
		dst, src := img.Pix[row:row+w*4], r.shell.Pix[row:row+w*4]
		if v.Left {
			copy(dst[(x0+end)*4:], src[(x0+end)*4:])
			copy(dst[x0*4:(x0+end)*4], src[:end*4])
		} else {
			copy(dst[:(x1-end)*4], src[:(x1-end)*4])
			copy(dst[(x1-end)*4:x1*4], src[(w-end)*4:])
		}
	}
}

// prepareParty 先算好光暈形狀,播放時只要乘上拍子。
func (r *Renderer) prepareParty(w, h int) {
	s := r.scale
	r.halo, r.core = make([]uint8, w*h), make([]uint8, w*h)
	rad := 16 * s
	cx, cy := float64(w)/2, float64(h)/2
	hx, hy := cx-glowPad*s-rad, cy-glowPad*s-rad
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := math.Abs(float64(x)+.5-cx)-hx, math.Abs(float64(y)+.5-cy)-hy
			d := math.Abs(math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - rad)
			if g := 1 - d/(glowPad*s); g > 0 {
				r.halo[y*w+x] = uint8(255 * g * g)
			}
			r.core[y*w+x] = uint8(255 * min(1, max(0, 2.6*s-d+.5)))
		}
	}
}

const beatHz = 2.4 // 約 144 BPM;每秒不超過 3 次,避免對光敏感的人不適

// beat:每拍瞬間爆亮再衰減,像跟著大鼓。
func beat(t float64) float64 {
	p := math.Mod(t*beatHz, 1)
	return math.Min(1, p/.08) * math.Exp(-3.2*math.Max(0, p-.08))
}

// party:邊框隨拍子爆亮、變粗,紫、桃紅、洋紅輪流換色,還有光點沿邊框跑。
func (r *Renderer) party(img *image.RGBA, v View, t float64, x0, x1 int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	k, n := beat(t), int(t*beatHz)
	pal := [3]color.RGBA{{255, 43, 214, 255}, {176, 60, 255, 255}, {255, 40, 130, 255}}
	a, b := pal[n%3], pal[(n+1)%3]
	if v.Still {
		k, a, b = .8, pal[0], pal[0]
	}
	wave := make([]float64, w+h) // 斜向光波,等於光點沿著邊框跑
	for i := range wave {
		if v.Still {
			wave[i] = .5
		} else {
			wave[i] = .5 + .5*math.Sin(float64(i)/(17*r.scale)-t*13)
		}
	}
	end := int((glowPad + 26) * r.scale)
	for y := 0; y < h; y++ {
		for x := x0; x < x1; x++ {
			sx := x // 與 spliceShell 相同的拼接
			if v.Left && x < x0+end {
				sx = x - x0
			} else if !v.Left && x >= x1-end {
				sx = w - (x1 - x)
			}
			g := r.halo[y*w+sx]
			if g == 0 {
				continue
			}
			q := wave[x+y]
			c := mix(a, b, q)
			blend(img, x, y, c, v.Party*float64(g)/255*(.18+.82*k)*(.55+.45*q))
			if e := r.core[y*w+sx]; e > 0 {
				blend(img, x, y, mix(c, color.RGBA{255, 255, 255, 255}, .65*k*q), v.Party*float64(e)/255*(.35+.65*k))
			}
		}
	}
}

// laser 是展開時跑在最前緣的亮邊。
func (r *Renderer) laser(img *image.RGBA, x, k float64) {
	s, h := r.scale, float64(img.Rect.Dy())
	reach := 22 * s
	for py := int(glowPad * s); py < int(h-glowPad*s); py++ {
		v := math.Sin(math.Pi * (float64(py) - glowPad*s) / (h - 2*glowPad*s))
		for px := int(x - reach); px <= int(x+reach); px++ {
			g := 1 - math.Abs(float64(px)+.5-x)/reach
			if g <= 0 {
				continue
			}
			blend(img, px, py, cyan, .75*k*v*g*g*g)
			blend(img, px, py, color.RGBA{255, 255, 255, 255}, k*v*math.Max(0, 1.3-math.Abs(float64(px)+.5-x)/s))
		}
	}
}

// drawWords 把一列文字依透明度與位移疊上去。
func (r *Renderer) drawWords(img *image.RGBA, y0, y1, dx, clip0, clip1 int, a float64) {
	k := uint32(a * 256)
	w := img.Rect.Dx()
	for y := max(y0, 0); y < min(y1, img.Rect.Dy()); y++ {
		for x := max(clip0, 0, dx); x < min(clip1, w, w+dx); x++ {
			i := r.words.PixOffset(x-dx, y)
			p := r.words.Pix[i : i+4 : i+4]
			if p[3] == 0 {
				continue
			}
			q := img.Pix[img.PixOffset(x, y):]
			inv := 255 - uint32(p[3])*k>>8
			for c := 0; c < 4; c++ {
				q[c] = uint8(min(255, uint32(p[c])*k>>8+uint32(q[c])*inv/255))
			}
		}
	}
}

func (r *Renderer) Frame(items []Item, v View, t float64) *image.RGBA {
	img := image.NewRGBA(r.shell.Rect)
	s, top := r.scale, overall(items)
	h := listH(len(items))
	x0, x1 := r.Span(v)
	r.spliceShell(img, v, x0, x1)
	if v.Party > 0 {
		r.party(img, v, t, x0, x1)
	}
	if v.Slide > 0 {
		r.list(img, items, v, t, x0, x1, h)
	}
	on := func(match bool) float64 {
		if match {
			return pulse(top, t)
		}
		return 0
	}
	cx, cy := float64(r.Offset(v.Left))+(glowPad+poleW/2)*s, glowPad+h/2
	r.ring(img, cx, (cy-lampGap)*s, lampR*s, red, on(top == Blocked))
	r.ring(img, cx, cy*s, lampR*s, yellow, on(top == Working))
	r.ring(img, cx, (cy+lampGap)*s, lampR*s, green, on(top == Done || top == Idle))
	if v.Slide > 0 && v.Slide < 1 {
		edge := float64(x1) - glowPad*s
		if v.Left {
			edge = float64(x0) + glowPad*s
		}
		r.laser(img, edge, math.Sin(math.Pi*math.Sqrt(v.Slide)))
	}
	if v.Button {
		r.minButton(img, x1)
	}
	return img
}

func (r *Renderer) list(img *image.RGBA, items []Item, v View, t float64, x0, x1 int, h float64) {
	s, ox := r.scale, r.listX(v.Left)
	pad := int((glowPad + 3) * s)
	c0, c1 := x0+pad, x1-pad // 內容不可超出面板
	y := glowPad + (h-float64(len(items))*rowH)/2
	for i, it := range items {
		start := rowDelay + rowStep*float64(i)
		p := ease((v.Content - start) / rowMs)
		if p > 0 {
			dx := 18 * (1 - p) * s // 從燈柱那側滑出來
			if !v.Left {
				dx = -dx
			}
			r.drawWords(img, int(y*s), int((y+rowH)*s), int(dx), c0, c1, p)
			if x := (ox+7)*s + dx; int(x-9*s) >= c0-int(6*s) && int(x+4*s) <= c1 {
				r.dot(img, x, (y+rowH/2)*s, it.State, pulse(it.State, t)*p)
			}
			if it.HasQuota {
				r.bar(img, (ox+86)*s+dx, (y+rowH*.5)*s, it, v.Content-start-60, t, c0, c1)
			}
		}
		y += rowH
	}
}

// 最小化鈕騎在右上角外框上,滑鼠移上來才出現。x1 是面板右緣(含光暈)。
const minR = 8.5

func (r *Renderer) minPos(x1 int) (x, y float64) {
	return float64(x1) - (glowPad+20)*r.scale, (glowPad + .5) * r.scale
}

func (r *Renderer) onMin(x1, x, y int) bool {
	cx, cy := r.minPos(x1)
	return math.Hypot(float64(x)-cx, float64(y)-cy) <= (minR+2)*r.scale
}

func (r *Renderer) minButton(img *image.RGBA, x1 int) {
	s := r.scale
	x, y := r.minPos(x1)
	r.roundRect(img, x-minR*s, y-minR*s, x+minR*s, y+minR*s, minR*s, neon, 1)
	r.roundRect(img, x-(minR-1.5)*s, y-(minR-1.5)*s, x+(minR-1.5)*s, y+(minR-1.5)*s, (minR-1.5)*s, panel, 1)
	r.roundRect(img, x-4*s, y-1*s, x+4*s, y+1*s, 1*s, text, 1)
}
