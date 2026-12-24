package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/Slim-Root/neon-agent-light/quota"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")
	kern32 = windows.NewLazySystemDLL("kernel32.dll")

	pRegisterClass  = user32.NewProc("RegisterClassExW")
	pCreateWindow   = user32.NewProc("CreateWindowExW")
	pDefWindowProc  = user32.NewProc("DefWindowProcW")
	pGetMessage     = user32.NewProc("GetMessageW")
	pDispatch       = user32.NewProc("DispatchMessageW")
	pPostMessage    = user32.NewProc("PostMessageW")
	pPostQuit       = user32.NewProc("PostQuitMessage")
	pDestroyWindow  = user32.NewProc("DestroyWindow")
	pSetTimer       = user32.NewProc("SetTimer")
	pKillTimer      = user32.NewProc("KillTimer")
	pUpdateLayered  = user32.NewProc("UpdateLayeredWindow")
	pGetWindowRect  = user32.NewProc("GetWindowRect")
	pSysMetrics     = user32.NewProc("GetSystemMetrics")
	pMonitorFromPt  = user32.NewProc("MonitorFromRect")
	pSetWindowPos   = user32.NewProc("SetWindowPos")
	pCreateMenu     = user32.NewProc("CreatePopupMenu")
	pAppendMenu     = user32.NewProc("AppendMenuW")
	pTrackMenu      = user32.NewProc("TrackPopupMenu")
	pDestroyMenu    = user32.NewProc("DestroyMenu")
	pGetCursorPos   = user32.NewProc("GetCursorPos")
	pSetForeground  = user32.NewProc("SetForegroundWindow")
	pPlaySound      = windows.NewLazySystemDLL("winmm.dll").NewProc("PlaySoundW")
	pMessageBox     = user32.NewProc("MessageBoxW")
	pLoadCursor     = user32.NewProc("LoadCursorW")
	pSetCapture     = user32.NewProc("SetCapture")
	pReleaseCapture = user32.NewProc("ReleaseCapture")
	pMonitorInfo    = user32.NewProc("GetMonitorInfoW")
	pSysParams      = user32.NewProc("SystemParametersInfoW")
	pGetDpi         = user32.NewProc("GetDpiForWindow")
	pSetDpiCtx      = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetWindowLong  = user32.NewProc("GetWindowLongPtrW")
	pSetWindowLong  = user32.NewProc("SetWindowLongPtrW")
	pRegisterHotKey = user32.NewProc("RegisterHotKey")
	pCreateDC       = gdi32.NewProc("CreateCompatibleDC")
	pDeleteDC       = gdi32.NewProc("DeleteDC")
	pCreateDIB      = gdi32.NewProc("CreateDIBSection")
	pSelectObject   = gdi32.NewProc("SelectObject")
	pDeleteObject   = gdi32.NewProc("DeleteObject")
	pGetModule      = kern32.NewProc("GetModuleHandleW")
)

type point struct{ x, y int32 }
type rect struct{ l, t, r, b int32 }
type msgT struct {
	hwnd    uintptr
	message uint32
	wp, lp  uintptr
	time    uint32
	pt      point
	_       uint32
}
type wndClass struct {
	size, style            uint32
	proc                   uintptr
	clsExtra, wndExtra     int32
	inst, icon, cursor, bg uintptr
	menu, name             *uint16
	iconSm                 uintptr
}
type bmih struct {
	size         uint32
	w, h         int32
	planes, bits uint16
	comp, img    uint32
	xp, yp       int32
	used, imp    uint32
}

const (
	wmUpdate = 0x8001
	timerID  = 1
	cmdSize  = iota + 100
	cmdMute
	cmdConfig
	cmdProbe
	cmdQuit
	cmdThrough
	cmdAuto
	cmdCode
	cmdAgy
	cmdHide
	cmdDetail
	cmdOpacity = 1000 // 加上百分比
	cmdSound   = 2000 // 加上序號
	cmdVolume  = 3000 // 加上百分比
)

type App struct {
	mu      sync.Mutex
	cfg     Config
	path    string
	saveOK  bool
	sources map[string][]Item
	order   []string
	errs    map[string]string
	usage   map[string]quota.Usage
	hooked  map[string]bool

	hwnd                          uintptr
	owner                         uintptr // 隱藏視窗,只負責開選單
	ax, ay                        int     // 燈柱(含光暈)在螢幕上的左上角;展開收合都以它為準
	left                          bool    // 往左展開
	slide                         float64
	content                       float64
	frameAt                       time.Time
	held, moving                  bool
	cues                          Cues
	wav                           []byte // 播放中的音效,不可被回收
	wait                          bool   // 剛取消固定,等滑鼠離開
	lamp                          int
	partyAt                       time.Time
	grab                          point
	grabX, grabY                  int
	away                          int // 滑鼠離開了幾個 tick
	rate                          uintptr
	rend                          *Renderer
	start                         time.Time
	hidden, hover, inMenu, hotkey bool
	still                         bool
	tray                          tray
	taskbarMsg                    uint32
	ticks                         int
}

var app *App

// clientAnimation:尊重 Windows「顯示動畫效果」設定。
func clientAnimation() bool {
	on := int32(1)
	pSysParams.Call(0x1042, 0, uintptr(unsafe.Pointer(&on)), 0)
	return on != 0
}

func hideConsole(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

func killTree(c *exec.Cmd) {
	k := exec.Command("taskkill", "/T", "/F", "/PID", fmt.Sprint(c.Process.Pid)) // 只結束自己啟動的這一棵
	hideConsole(k)
	_ = k.Run()
}

func shortPath(s string) string {
	if !strings.ContainsAny(s, " '&()") {
		return s
	}
	buf := make([]uint16, 1024)
	if n, err := windows.GetShortPathName(u16(s), &buf[0], uint32(len(buf))); err != nil || n == 0 {
		return s
	}
	return windows.UTF16ToString(buf)
}

func u16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

func alertBox(s string) {
	pMessageBox.Call(0, uintptr(unsafe.Pointer(u16(s))), uintptr(unsafe.Pointer(u16("AgentLight"))), 0x40040)
}

func (a *App) items() []Item {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []Item
	for _, k := range a.order {
		out = append(out, a.sources[k]...)
	}
	now := time.Now()
	for i := range out {
		k := quotaKey(out[i])
		out[i].NoHook = (k == "code" || k == "agy") && !a.hooked[k]
		if u, ok := a.usage[k]; ok {
			out[i].Quota, out[i].HasQuota = u.Lowest(now)
			limit := int64(3600)
			if k == "codex" { // 主動查詢的,太久沒更新就是查詢失敗
				limit = 900
			}
			out[i].Stale = now.Unix()-u.At > limit
		}
	}
	return out
}

// quotaKey:Claude 桌面版與 Claude Code 同帳號共用額度。
func quotaKey(it Item) string {
	if strings.HasPrefix(it.Key, "herdr/") {
		return strings.Fields(it.Name + " ")[0]
	}
	if it.Name == "Claude" {
		return "code"
	}
	return ""
}

func (a *App) setUsage(src string, u quota.Usage) {
	a.mu.Lock()
	a.usage[src] = u
	a.mu.Unlock()
	pPostMessage.Call(a.hwnd, wmUpdate, 0, 0)
}

// codexState 回傳所有 codex 裡最忙的狀態。
func (a *App) codexState() State {
	top := Off
	for _, it := range a.items() {
		if quotaKey(it) == "codex" && it.State > top {
			top = it.State
		}
	}
	return top
}

// detail 列出每家的完整額度,方便跟各家自己的畫面核對。
func (a *App) detail() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	var sb strings.Builder
	for _, k := range []string{"code", "codex", "agy"} {
		sb.WriteString(k + "\n")
		if u, ok := a.usage[k]; ok {
			sb.WriteString(u.Detail(now))
		} else if k != "codex" && !a.hooked[k] {
			sb.WriteString("  還沒接上:右鍵選「讀取 " + k + " 額度」\n")
		} else {
			sb.WriteString("  還沒有資料\n")
		}
		if e := a.errs[k+" 額度"]; e != "" {
			sb.WriteString("  最近一次查詢失敗:" + e + "\n")
		}
		sb.WriteString("\n")
	}
	return sb.String() + "視窗顯示的是「剩餘」,而且是兩個時段中剩比較少的。\nClaude 桌面版跟 code 共用同一組數字。"
}

// runQuota:code/agy 讀狀態列留下的檔案;codex 工作中每分鐘問一次、剛做完立刻問、閒置每 5 分鐘。
func (a *App) runQuota() {
	var last time.Time
	was := Off
	for {
		for _, s := range []string{"code", "agy"} {
			on := connected(s)
			a.mu.Lock()
			a.hooked[s] = on
			if !on {
				delete(a.usage, s)
			}
			a.mu.Unlock()
			if u, err := quota.Load(quota.Dir(), s); err == nil && on {
				a.setUsage(s, u)
			}
		}
		st, every := a.codexState(), 5*time.Minute
		if st >= Working {
			every = time.Minute
		}
		if was >= Working && st < Working && st > Unknown {
			every = 0
		}
		was = st
		if bin := findCodex(); bin != "" && time.Since(last) >= every && st != Off {
			last = time.Now()
			u, err := readCodex(bin)
			a.mu.Lock()
			delete(a.errs, "codex 額度")
			if err != nil {
				a.errs["codex 額度"] = err.Error()
			}
			a.mu.Unlock()
			if err == nil {
				a.setUsage("codex", u)
			}
		}
		time.Sleep(5 * time.Second)
	}
}

func (a *App) hookup(src, name string) {
	on := connected(src)
	msg := "要在 " + name + " 的狀態列前面接上額度讀取嗎?\n\n會修改:\n" + settingsPath(src) + "\n原本的狀態列照常顯示,修改前會先備份。"
	if !hasStatusLine(src) {
		msg = "要讀取 " + name + " 的額度嗎?\n\n設定檔裡沒有狀態列,所以會加一個只記錄額度、不顯示內容的指令:\n" + settingsPath(src) + "\n修改前會先備份。外掛畫的狀態列不會被修改。"
		if src == "code" {
			msg += "\n\n副作用:Claude Code 底部的部分提示(例如 ? for shortcuts)可能不再顯示。"
		}
	}
	if on {
		msg = "要移除 " + name + " 的額度讀取,還原狀態列設定嗎?"
	}
	if r, _, _ := pMessageBox.Call(0, uintptr(unsafe.Pointer(u16(msg))), uintptr(unsafe.Pointer(u16("AgentLight"))), 0x40024); r != 6 {
		return
	}
	if err := toggleHookup(src); err != nil {
		alertBox("沒有完成:\n" + err.Error())
	} else if !on {
		alertBox("接好了。" + name + " 下次回應後就會出現額度,沒出現的話重開 " + name + "。")
	}
}

func (a *App) publish(src string, items []Item, err error) {
	a.mu.Lock()
	a.sources[src] = merge(a.sources[src], items, time.Now())
	delete(a.errs, src)
	if err != nil {
		a.errs[src] = err.Error()
	}
	a.mu.Unlock()
	pPostMessage.Call(a.hwnd, wmUpdate, 0, 0)
}

func (a *App) runHerdr(src, machine string) {
	every := time.Duration(a.cfg.HerdrSec) * time.Second
	if machine != "" {
		every = time.Duration(a.cfg.RemoteSec) * time.Second
	}
	for {
		items, err := pollHerdr(a.cfg.HerdrPath, machine)
		a.publish(src, items, err)
		time.Sleep(every)
	}
}

func (a *App) runDesktop(apps []DesktopApp) {
	runtime.LockOSThread()
	u, err := newUIA()
	deb := make([]debounce, len(apps))
	for {
		var items []Item
		var wins []topWindow
		if err == nil {
			wins = topWindows()
		}
		for i := range apps {
			st := Unknown
			if err == nil {
				st = deb[i].next(u.scan(&apps[i], wins))
			}
			items = append(items, Item{Key: "desktop/" + apps[i].Name, Name: apps[i].Name, Detail: "桌面版", State: st})
		}
		a.publish("desktop", items, err)
		time.Sleep(time.Duration(a.cfg.DesktopSec) * time.Second)
	}
}

// probe 把目前看得到的按鈕名稱寫成文字檔,供校正規則。
func probe(cfg Config, errs map[string]string, log []string) (string, error) {
	runtime.LockOSThread() // 不解除:結束時連同 COM 狀態一起回收
	var sb strings.Builder
	fmt.Fprintln(&sb, "AgentLight 偵測資訊。按鈕名稱可能含有對話標題,分享前請先看過。")
	for k, e := range errs {
		fmt.Fprintf(&sb, "[錯誤] %s: %s\r\n", k, e)
	}
	fmt.Fprintf(&sb, "\r\n== 音效紀錄(靜音:%v,音效:%s,音量:%d%%)==\r\n%s\r\n", cfg.Mute, cfg.Sound, cfg.Volume, strings.Join(log, "\r\n"))
	wins := topWindows()
	u, err := newUIA()
	names := map[string]bool{}
	for _, w := range wins {
		names[w.exe] = true
	}
	var list []string
	for n := range names {
		list = append(list, n)
	}
	sort.Strings(list)
	fmt.Fprintf(&sb, "\r\n有視窗的程式: %s\r\n", strings.Join(list, ", "))
	if err != nil {
		fmt.Fprintf(&sb, "[錯誤] %s\r\n", err)
	}
	for i := 0; err == nil && i < len(cfg.DesktopApps); i++ {
		d := &cfg.DesktopApps[i]
		fmt.Fprintf(&sb, "\r\n== %s: %s ==\r\n", d.Name, u.scan(d, wins).Label())
		for _, w := range wins {
			if !d.process.MatchString(w.exe) {
				continue
			}
			b, err := u.buttons(w.hwnd)
			fmt.Fprintf(&sb, "%s 視窗 0x%x, %d 個按鈕 %v\r\n", w.exe, w.hwnd, len(b), errText(err))
			for _, n := range b {
				fmt.Fprintf(&sb, "  %q\r\n", n)
			}
		}
	}
	out := filepath.Join(filepath.Dir(configPath()), "probe.txt")
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	return out, os.WriteFile(out, []byte("\ufeff"+sb.String()), 0o600)
}

func errText(e error) string {
	if e != nil {
		return e.Error()
	}
	return ""
}

func (a *App) save() {
	x, y := a.ax, a.ay
	a.mu.Lock()
	a.cfg.X, a.cfg.Y = &x, &y
	c, ok := a.cfg, a.saveOK
	a.mu.Unlock()
	if !ok {
		return
	}
	// 只更新視窗相關欄位,保留使用者執行期間手動改的其他設定。
	if disk, err := loadConfig(a.path); err == nil {
		disk.X, disk.Y, disk.Mute, disk.Pinned = c.X, c.Y, c.Mute, c.Pinned
		disk.Opacity, disk.ClickThrough = c.Opacity, c.ClickThrough
		disk.Sound, disk.Volume = c.Sound, c.Volume
		_ = saveConfig(a.path, disk)
	}
}

func (a *App) rebuild() {
	a.updateTray()
	if l := lampOf(overall(a.items())); l != a.lamp {
		if a.lamp != 0 && l != 0 { // 剛啟動、剛讀到資料時不算
			a.partyAt = time.Now()
		}
		a.lamp = l
	}
	a.rend.Prepare(a.items(), a.left)
	a.setRate()
	a.paint()
}

func (a *App) play(c Cue) {
	b := wavFor(a.cfg.Sound, c, a.cfg.Volume)
	if len(b) == 0 {
		return
	}
	// SND_ASYNC|SND_NODEFAULT|SND_MEMORY;呼叫時會先停掉上一個,之後才能放掉舊的記憶體
	pPlaySound.Call(uintptr(unsafe.Pointer(&b[0])), 0, 1|2|4)
	a.wav = b
}

// partyLevel:燈號變了之後狂歡 4 秒,最後 1 秒淡出。
func (a *App) partyLevel() float64 {
	if a.partyAt.IsZero() {
		return 0
	}
	return min(max(4-time.Since(a.partyAt).Seconds(), 0), 1)
}

// want:現在該展開嗎。
func (a *App) want() bool { return a.cfg.Pinned || a.hover }

func (a *App) sliding() bool {
	if a.want() {
		return a.slide < 1 || a.content < contentMs+rowStep*float64(len(a.items()))
	}
	return a.slide > 0
}

// setRate:展開收合時約 60fps,燈在閃時 12fps,其餘不重畫。
func (a *App) setRate() {
	var ms uintptr
	if !a.hidden {
		if a.sliding() {
			ms = 10
		} else if a.partyLevel() > 0 {
			ms = 25
		} else if animated(a.items()) {
			ms = 80
		}
	}
	if ms == a.rate {
		return
	}
	if a.rate == 0 || ms == 10 {
		a.frameAt = time.Now()
	}
	a.rate = ms
	if ms == 0 {
		pKillTimer.Call(a.hwnd, timerID)
	} else {
		pSetTimer.Call(a.hwnd, timerID, ms, 0)
	}
}

// step 依實際經過時間推進動畫,掉格也不會變慢;中途反向會從目前位置接著走。
func (a *App) step() {
	now := time.Now()
	dt := min(float64(now.Sub(a.frameAt).Microseconds())/1000, 50)
	a.frameAt = now
	if a.want() {
		a.slide = min(1, a.slide+dt/openMs)
		a.content += dt
	} else {
		a.slide = max(0, a.slide-dt/closeMs)
		a.content = min(a.content, contentMs) - dt*4
		if a.slide == 0 || a.content < 0 {
			a.content = 0
		}
	}
	if a.still { // 使用者關閉了 Windows 動畫效果
		a.slide, a.content = 0, 0
		if a.want() {
			a.slide, a.content = 1, 1e6
		}
	}
}

func (a *App) view() View {
	return View{Left: a.left, Slide: a.slide, Content: a.content, Button: a.hover, Party: a.partyLevel(), Still: a.still}
}

// workArea 是燈柱所在螢幕的可用範圍(扣掉工作列)。
func (a *App) workArea() (rect, bool) {
	w := int32((poleW + 2*glowPad) * a.rend.scale)
	h := int32((poleH + 2*glowPad) * a.rend.scale)
	rc := rect{int32(a.ax), int32(a.ay), int32(a.ax) + w, int32(a.ay) + h}
	mon, _, _ := pMonitorFromPt.Call(uintptr(unsafe.Pointer(&rc)), 2)
	mi := struct {
		size      uint32
		mon, work rect
		flags     uint32
	}{size: 40}
	ok, _, _ := pMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	return mi.work, ok != 0
}

// place 讓燈柱留在螢幕內,並決定往哪邊展開:在右半邊就往左,才不會跨到隔壁螢幕。
func (a *App) place() {
	wa, ok := a.workArea()
	if !ok {
		return
	}
	g := int(glowPad * a.rend.scale)
	w := int((poleW + 2*glowPad) * a.rend.scale)
	_, h := a.rend.Size(len(a.items()))
	a.ax = max(int(wa.l)-g, min(a.ax, int(wa.r)-w+g))
	a.ay = max(int(wa.t)-g, min(a.ay, int(wa.b)-h+g))
	a.left = a.ax+w/2 > int(wa.l+wa.r)/2
}

func (a *App) drag() {
	var p point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	dx, dy := int(p.x-a.grab.x), int(p.y-a.grab.y)
	if !a.moving && dx*dx+dy*dy < 16 {
		return
	}
	a.moving = true
	a.ax, a.ay = a.grabX+dx, a.grabY+dy
	pSetWindowPos.Call(a.hwnd, 0, uintptr(a.ax-a.rend.Offset(a.left)), uintptr(a.ay), 0, 0, 0x15) // 只移動
}

// drop 結束拖曳;沒有移動而且放在最小化鈕上,就縮到系統匣。
func (a *App) drop(x, y int) {
	if !a.held {
		return
	}
	moved := a.moving
	a.held, a.moving = false, false
	pReleaseCapture.Call()
	if !moved {
		if _, x1 := a.rend.Span(a.view()); a.hover && a.rend.onMin(x1, x, y) {
			a.setHidden(true)
		}
		return
	}
	was := a.left
	if a.place(); a.left != was { // 換邊了:從燈柱重新滑開
		a.slide, a.content = 0, 0
	}
	a.rebuild()
	a.save()
}

// clock:狂歡時從第一拍算起,燈號一變立刻爆亮。
func (a *App) clock() float64 {
	if a.partyLevel() > 0 {
		return time.Since(a.partyAt).Seconds()
	}
	return time.Since(a.start).Seconds()
}

func (a *App) paint() {
	if a.rend.shell == nil || a.hidden {
		return
	}
	img := a.rend.Frame(a.items(), a.view(), a.clock())
	w, h := img.Rect.Dx(), img.Rect.Dy()
	dc, _, _ := pCreateDC.Call(0)
	defer pDeleteDC.Call(dc)
	bmp, bits := newDIB(dc, w, h)
	if bmp == 0 {
		return
	}
	defer pDeleteObject.Call(bmp)
	copyBGRA(bits, img)
	old, _, _ := pSelectObject.Call(dc, bmp)
	size, src := point{int32(w), int32(h)}, point{}
	pos := point{int32(a.ax - a.rend.Offset(a.left)), int32(a.ay)}
	dst := uintptr(unsafe.Pointer(&pos))
	bf := uint32(0x01000000) | a.alpha()<<16 // AC_SRC_OVER, 整體透明度, AC_SRC_ALPHA
	pUpdateLayered.Call(a.hwnd, 0, dst, uintptr(unsafe.Pointer(&size)), dc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&bf)), 2)
	pSelectObject.Call(dc, old)
}

// alpha:平常半透明;等你處理時不透明;展開時跟著滑開的進度變清楚。
func (a *App) alpha() uint32 {
	k := a.partyLevel() // 狂歡時也要夠亮
	if overall(a.items()) == Blocked {
		k = 1
	} else if a.hover || !a.cfg.Pinned {
		k = max(k, ease(a.slide))
	}
	return uint32(float64(a.cfg.Opacity)*2.55*(1-k) + 255*k)
}

// tick 每 50ms 檢查滑鼠;每 3 秒重新置頂,避免被其他置頂視窗蓋掉。
func (a *App) tick() {
	if a.inMenu || a.held {
		return
	}
	if a.ticks++; a.ticks%10 == 0 {
		a.updateTray()
		a.cues.MinWork = time.Duration(a.cfg.MinWork) * time.Second
		if c := a.cues.Update(a.items(), time.Now()); c != CueNone && !a.cfg.Mute {
			a.play(c)
		}
	}
	if a.hidden {
		return
	}
	var p point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	x0, x1 := a.rend.Span(a.view())
	_, h := a.rend.Size(len(a.items()))
	wx, g := a.ax-a.rend.Offset(a.left), int(glowPad*a.rend.scale*.6)
	x, y := int(p.x)-wx, int(p.y)-a.ay
	in := !a.cfg.ClickThrough && x >= x0+g && x < x1-g && y >= 0 && y < h-g
	if !in {
		a.wait = false // 滑鼠離開過,之後移上來才再展開
	} else if a.wait {
		in, a.away = false, 9
	}
	if in {
		a.away = 0
	} else {
		a.away++
	}
	// 移上去馬上開;離開約 0.3 秒才收,不小心滑出去不會一直開合
	if h := in || (a.hover && a.away < 6 && !a.cfg.ClickThrough); h != a.hover {
		a.hover = h
		a.setRate()
		a.paint()
	}
	if a.ticks%60 == 0 {
		pSetWindowPos.Call(a.hwnd, ^uintptr(0), 0, 0, 0, 0, 0x13)
	}
}

func (a *App) applyThrough() {
	const exStyle = ^uintptr(19) // GWL_EXSTYLE = -20
	st, _, _ := pGetWindowLong.Call(a.hwnd, exStyle)
	st &^= 0x20
	if a.cfg.ClickThrough {
		st |= 0x20 // WS_EX_TRANSPARENT
	}
	pSetWindowLong.Call(a.hwnd, exStyle, st)
}

func (a *App) toggleThrough() {
	a.mu.Lock()
	a.cfg.ClickThrough = !a.cfg.ClickThrough
	a.mu.Unlock()
	a.hover = false
	a.applyThrough()
	a.paint()
	a.save()
}

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func autostart() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue("AgentLight")
	exe, _ := os.Executable()
	return err == nil && strings.EqualFold(strings.Trim(v, `"`), exe)
}

func toggleAutostart() error {
	on := autostart()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if on {
		return k.DeleteValue("AgentLight")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue("AgentLight", `"`+exe+`"`)
}

func (a *App) togglePinned() {
	a.mu.Lock()
	a.cfg.Pinned = !a.cfg.Pinned
	a.mu.Unlock()
	if a.wait = !a.cfg.Pinned; a.wait { // 取消固定:滑鼠還在上面也馬上收起
		a.hover = false
	}
	a.rebuild()
	a.save()
}

func (a *App) menu() {
	m, _, _ := pCreateMenu.Call()
	defer pDestroyMenu.Call(m)
	add := func(id int, s string, check bool) {
		f := uintptr(0)
		if check {
			f = 8
		}
		pAppendMenu.Call(m, f, uintptr(id), uintptr(unsafe.Pointer(u16(s))))
	}
	if a.hidden {
		add(cmdHide, "顯示視窗", false)
	} else {
		add(cmdHide, "縮到系統匣", false)
	}
	add(cmdSize, "固定展開", a.cfg.Pinned)
	add(cmdMute, "靜音", a.cfg.Mute)
	sub, _, _ := pCreateMenu.Call()
	for _, n := range []int{100, 85, 70, 55, 40} {
		f := uintptr(0)
		if n == a.cfg.Opacity {
			f = 8
		}
		pAppendMenu.Call(sub, f, uintptr(cmdOpacity+n), uintptr(unsafe.Pointer(u16(fmt.Sprintf("%d%%", n)))))
	}
	pAppendMenu.Call(m, 0x10, sub, uintptr(unsafe.Pointer(u16("不透明度")))) // 隨主選單一起釋放
	snd, _, _ := pCreateMenu.Call()
	for i, p := range soundPacks {
		f := uintptr(0)
		if p.id == a.cfg.Sound {
			f = 8
		}
		pAppendMenu.Call(snd, f, uintptr(cmdSound+i), uintptr(unsafe.Pointer(u16(p.name))))
	}
	pAppendMenu.Call(m, 0x10, snd, uintptr(unsafe.Pointer(u16("音效"))))
	vol, _, _ := pCreateMenu.Call()
	for _, n := range []int{100, 75, 50, 25} {
		f := uintptr(0)
		if n == a.cfg.Volume {
			f = 8
		}
		pAppendMenu.Call(vol, f, uintptr(cmdVolume+n), uintptr(unsafe.Pointer(u16(fmt.Sprintf("%d%%", n)))))
	}
	pAppendMenu.Call(m, 0x10, vol, uintptr(unsafe.Pointer(u16("音量"))))
	add(cmdThrough, "滑鼠穿透\tCtrl+Alt+L", a.cfg.ClickThrough)
	add(cmdAuto, "開機自動啟動", autostart())
	add(cmdCode, "讀取 code 額度", connected("code"))
	add(cmdAgy, "讀取 agy 額度", connected("agy"))
	add(cmdDetail, "額度明細", false)
	add(cmdConfig, "開啟設定檔", false)
	add(cmdProbe, "匯出偵測資訊", false)
	add(cmdQuit, "結束", false)
	var p point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	pSetForeground.Call(a.owner)
	a.inMenu = true
	id, _, _ := pTrackMenu.Call(m, 0x100, uintptr(p.x), uintptr(p.y), 0, a.owner, 0)
	pPostMessage.Call(a.owner, 0, 0, 0)
	a.inMenu = false
	if n := int(id); n >= cmdSound { // 選了就試聽,靜音中也播
		a.mu.Lock()
		if n > cmdVolume {
			a.cfg.Volume = n - cmdVolume
		} else {
			a.cfg.Sound = soundPacks[n-cmdSound].id
		}
		a.mu.Unlock()
		a.play(CueAll)
		a.save()
		return
	}
	if n := int(id) - cmdOpacity; n > 0 {
		a.mu.Lock()
		a.cfg.Opacity = n
		a.mu.Unlock()
		a.paint()
		a.save()
		return
	}
	switch int(id) {
	case cmdHide:
		a.setHidden(!a.hidden)
	case cmdDetail:
		go alertBox(a.detail())
	case cmdThrough:
		a.toggleThrough()
	case cmdCode:
		go a.hookup("code", "Claude Code")
	case cmdAgy:
		go a.hookup("agy", "agy")
	case cmdAuto:
		if err := toggleAutostart(); err != nil {
			alertBox("設定開機啟動失敗: " + err.Error())
		}
	case cmdSize:
		a.togglePinned()
	case cmdMute:
		a.mu.Lock()
		a.cfg.Mute = !a.cfg.Mute
		a.mu.Unlock()
		a.save()
	case cmdConfig:
		_ = exec.Command("notepad.exe", a.path).Start()
	case cmdProbe:
		a.mu.Lock()
		cfg, errs, log := a.cfg, map[string]string{}, slices.Clone(a.cues.Log)
		for k, v := range a.errs {
			errs[k] = v
		}
		a.mu.Unlock()
		go func() {
			if out, err := probe(cfg, errs, log); err != nil {
				alertBox(err.Error())
			} else {
				_ = exec.Command("notepad.exe", out).Start()
			}
		}()
	case cmdQuit:
		a.save()
		pDestroyWindow.Call(a.hwnd)
	}
}

func wndProc(h uintptr, m uint32, wp, lp uintptr) uintptr {
	if app != nil && app.hwnd == h {
		if m == app.taskbarMsg && m != 0 { // 檔案總管重啟後圖示會消失,補回來
			app.tray.added = false
			app.updateTray()
			return 0
		}
		switch m {
		case wmTray:
			switch lp & 0xffff {
			case 0x0202:
				app.setHidden(!app.hidden)
			case 0x0205:
				app.menu()
			}
			return 0
		case 0x0021: // WM_MOUSEACTIVATE:點它不搶走正在打字的視窗
			return 3
		case 0x0201: // 左鍵按下:記住起點,移動超過 4px 才算拖曳
			pGetCursorPos.Call(uintptr(unsafe.Pointer(&app.grab)))
			app.grabX, app.grabY, app.held = app.ax, app.ay, true
			pSetCapture.Call(h)
			return 0
		case 0x0200:
			if app.held {
				app.drag()
			}
			return 0
		case 0x0202:
			app.drop(int(int16(lp)), int(int16(lp>>16)))
			return 0
		case 0x0215: // 滑鼠被別人搶走,當作放開
			if app.held {
				app.drop(-1, -1)
			}
			return 0
		case 0x0203: // 雙擊
			app.togglePinned()
			return 0
		case 0x0205: // 右鍵
			app.menu()
			return 0
		case 0x0113:
			if wp == timerID+1 {
				app.tick()
			} else {
				app.step()
				app.paint()
				app.setRate()
			}
			return 0
		case wmUpdate:
			app.rebuild()
			return 0
		case 0x02E0: // WM_DPICHANGED
			if k := float64(wp&0xffff) / 96; k != app.rend.scale {
				app.rend = newRenderer(k)
				app.rebuild()
			}
			return 0
		case 0x0002:
			app.notify(2, 0, "")
			pPostQuit.Call(0)
			return 0
		}
	}
	r, _, _ := pDefWindowProc.Call(h, uintptr(m), wp, lp)
	return r
}

func main() {
	probeOnly := flag.Bool("probe", false, "輸出偵測資訊後結束")
	flag.Parse()
	runtime.LockOSThread()

	path := configPath()
	cfg, cfgErr := loadConfig(path)
	if *probeOnly {
		if _, err := probe(cfg, nil, nil); err != nil {
			os.Exit(1)
		}
		return
	}
	if _, err := windows.CreateMutex(nil, false, u16("Local\\AgentLight")); err == windows.ERROR_ALREADY_EXISTS {
		return
	}
	if cfgErr != nil {
		alertBox("設定檔有問題,這次先用預設值:\n" + cfgErr.Error())
	}
	if pSetDpiCtx.Find() == nil {
		pSetDpiCtx.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
	}
	app = &App{cfg: cfg, path: path, saveOK: cfgErr == nil, sources: map[string][]Item{}, errs: map[string]string{}, usage: map[string]quota.Usage{}, hooked: map[string]bool{}, start: time.Now()}

	inst, _, _ := pGetModule.Call(0)
	cur, _, _ := pLoadCursor.Call(0, 32512)
	name := u16("AgentLightWnd")
	wc := wndClass{style: 8, proc: syscall.NewCallback(wndProc), inst: inst, cursor: cur, name: name}
	wc.size = uint32(unsafe.Sizeof(wc))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))

	sw, _, _ := pSysMetrics.Call(0)
	x, y := int(sw)-140, 60
	if cfg.X != nil && cfg.Y != nil {
		r := rect{int32(*cfg.X), int32(*cfg.Y), int32(*cfg.X) + 48, int32(*cfg.Y) + 48}
		if mon, _, _ := pMonitorFromPt.Call(uintptr(unsafe.Pointer(&r)), 0); mon != 0 { // 螢幕拔掉就回預設位置
			x, y = *cfg.X, *cfg.Y
		}
	}
	// LAYERED | TOPMOST | TOOLWINDOW | NOACTIVATE
	hwnd, _, err := pCreateWindow.Call(0x80000|8|0x80|0x08000000, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(u16("AgentLight"))),
		0x80000000, uintptr(x), uintptr(y), 10, 10, 0, 0, inst, 0)
	if hwnd == 0 {
		alertBox("建立視窗失敗: " + err.Error())
		return
	}
	app.hwnd = hwnd
	app.owner, _, _ = pCreateWindow.Call(0x80, uintptr(unsafe.Pointer(name)), 0, 0x80000000, 0, 0, 0, 0, 0, 0, inst, 0)
	scale := 1.0
	if pGetDpi.Find() == nil {
		if d, _, _ := pGetDpi.Call(hwnd); d > 0 {
			scale = float64(d) / 96
		}
	}
	app.rend = newRenderer(scale)

	for _, m := range cfg.Machines {
		app.order = append(app.order, "herdr:"+m)
	}
	app.order = append(app.order, "desktop")
	ok, _, _ := pRegisterHotKey.Call(hwnd, 1, 0x4003, 'L') // Ctrl+Alt+L
	app.hotkey = ok != 0
	tb, _, _ := pRegisterMsg.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))
	app.taskbarMsg = uint32(tb)
	app.applyThrough()
	pSetTimer.Call(hwnd, timerID+1, 50, 0)
	app.ax, app.ay = x, y
	app.still = !clientAnimation()
	app.place()
	app.rebuild()
	pSetWindowPos.Call(hwnd, ^uintptr(0), 0, 0, 0, 0, 0x53) // topmost, show, no activate
	for _, m := range cfg.Machines {
		go app.runHerdr("herdr:"+m, m)
	}
	go app.runQuota()
	if len(cfg.DesktopApps) > 0 {
		go app.runDesktop(cfg.DesktopApps)
	}

	var m msgT
	for {
		if r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return
		}
		pDispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}
