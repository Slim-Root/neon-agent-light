package main

import (
	"image"
	"image/color"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32       = windows.NewLazySystemDLL("shell32.dll")
	pNotifyIcon   = shell32.NewProc("Shell_NotifyIconW")
	pCreateIcon   = user32.NewProc("CreateIconIndirect")
	pDestroyIcon  = user32.NewProc("DestroyIcon")
	pShowWindow   = user32.NewProc("ShowWindow")
	pRegisterMsg  = user32.NewProc("RegisterWindowMessageW")
	pCreateBitmap = gdi32.NewProc("CreateBitmap")
)

const wmTray = 0x8002

type notifyData struct {
	size           uint32
	hwnd           uintptr
	id, flags, msg uint32
	icon           uintptr
	tip            [128]uint16
	state, mask    uint32
	info           [256]uint16
	version        uint32
	title          [64]uint16
	infoFlags      uint32
	guid           windows.GUID
	balloon        uintptr
}

type iconInfo struct {
	isIcon, x, y uint32
	mask, color  uintptr
}

type tray struct {
	added bool
	key   string // 目前圖示內容,沒變就不重畫
	icon  uintptr
}

// makeIcon 畫一顆霓虹燈當圖示。
func makeIcon(c color.RGBA, lit float64) uintptr {
	n, _, _ := pSysMetrics.Call(49) // SM_CXSMICON
	if n < 16 {
		n = 16
	}
	img := image.NewRGBA(image.Rect(0, 0, int(n), int(n)))
	f := float64(n)
	r := &Renderer{scale: f / 24}
	r.roundRect(img, 0, 0, f, f, f/2, panel, 1)
	r.roundRect(img, f*.17, f*.17, f*.83, f*.83, f*.33, c, .25+.75*lit)
	bmp, bits := newDIB(0, int(n), int(n))
	if bmp == 0 {
		return 0
	}
	defer pDeleteObject.Call(bmp)
	copyBGRA(bits, img)
	mask, _, _ := pCreateBitmap.Call(n, n, 1, 1, 0)
	defer pDeleteObject.Call(mask)
	ii := iconInfo{isIcon: 1, mask: mask, color: bmp}
	h, _, _ := pCreateIcon.Call(uintptr(unsafe.Pointer(&ii)))
	return h
}

func newDIB(dc uintptr, w, h int) (uintptr, []byte) {
	bi := bmih{size: 40, w: int32(w), h: -int32(h), planes: 1, bits: 32}
	var bits unsafe.Pointer
	bmp, _, _ := pCreateDIB.Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 {
		return 0, nil
	}
	return bmp, unsafe.Slice((*byte)(bits), w*h*4)
}

func copyBGRA(dst []byte, img *image.RGBA) {
	for i := 0; i < len(dst); i += 4 {
		dst[i], dst[i+1], dst[i+2], dst[i+3] = img.Pix[i+2], img.Pix[i+1], img.Pix[i], img.Pix[i+3]
	}
}

func (a *App) notify(op uintptr, flags uint32, tip string) bool {
	d := notifyData{hwnd: a.hwnd, id: 1, flags: flags, msg: wmTray, icon: a.tray.icon}
	d.size = uint32(unsafe.Sizeof(d))
	t := windows.StringToUTF16(tip)
	if len(t) > 127 {
		t = t[:127]
	}
	copy(d.tip[:], t)
	ok, _, _ := pNotifyIcon.Call(op, uintptr(unsafe.Pointer(&d)))
	return ok != 0
}

// updateTray:圖示顏色=總燈號,紅燈會閃;滑鼠停留顯示誰在等你、誰在工作。
func (a *App) updateTray() {
	items := a.items()
	top := overall(items)
	c, lit := stateColor(top), 1.0
	if top == Idle {
		c = green
	}
	if top == Blocked && a.ticks%20 >= 10 {
		lit = 0
	}
	tip := "AgentLight:" + top.Label()
	for _, st := range []State{Blocked, Working} {
		var n []string
		for _, it := range items {
			if it.State == st {
				n = append(n, it.Name)
			}
		}
		if len(n) > 0 {
			tip += "\n" + st.Label() + ":" + strings.Join(n, "、")
		}
	}
	key := tip
	if lit == 0 {
		key += "|off"
	}
	if key == a.tray.key && a.tray.added {
		return
	}
	old := a.tray.icon
	a.tray.icon = makeIcon(c, lit)
	op := uintptr(1) // NIM_MODIFY
	if !a.tray.added {
		op = 0
	}
	if a.notify(op, 7, tip) {
		a.tray.added, a.tray.key = true, key
	}
	if old != 0 {
		pDestroyIcon.Call(old)
	}
}

func (a *App) setHidden(h bool) {
	if h && !a.tray.added {
		if a.updateTray(); !a.tray.added { // 沒有圖示就別藏,不然叫不回來
			alertBox("系統匣圖示建立失敗,所以沒有縮小。")
			return
		}
	}
	a.hidden, a.hover, a.away = h, false, 9
	a.slide, a.content = 0, 0
	if h {
		pShowWindow.Call(a.hwnd, 0)
	} else {
		pShowWindow.Call(a.hwnd, 8) // 顯示但不搶焦點
	}
	a.rebuild()
}
