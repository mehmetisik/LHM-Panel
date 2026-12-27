//go:build windows

package main

import (
	"fmt"
	"math"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const wmTray = 0x8002 // WM_APP+2: bildirim alanı simgesi

var (
	advapi32                    = syscall.NewLazyDLL("advapi32.dll")
	pRegGetValueW               = advapi32.NewProc("RegGetValueW")
	pShellNotifyIconW           = shell32.NewProc("Shell_NotifyIconW")
	pRegisterWindowMessageW     = user32.NewProc("RegisterWindowMessageW")
	pFindWindowW                = user32.NewProc("FindWindowW")
	pFindWindowExW              = user32.NewProc("FindWindowExW")
	pSetLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	pSetWindowRgn               = user32.NewProc("SetWindowRgn")
	pDestroyWindow              = user32.NewProc("DestroyWindow")
	pGetDC                      = user32.NewProc("GetDC")
	pReleaseDC                  = user32.NewProc("ReleaseDC")
	pLoadImageW                 = user32.NewProc("LoadImageW")
	pCreateRoundRectRgn         = gdi32.NewProc("CreateRoundRectRgn")
)

// ---------------------------------------------------------------- bildirim alanı (saatin yanı)
type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID, uFlags      uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guid             [16]byte
	hBalloonIcon     uintptr
}

func (a *App) trayAdd() {
	inst := call(pGetModuleHandleW, 0)
	sz := call(pGetSystemMetrics, 49) // SM_CXSMICON
	if sz < 16 {
		sz = 16
	}
	n := notifyIconData{hWnd: a.hwnd, uID: 1, uFlags: 7, uCallbackMessage: wmTray}
	n.cbSize = uint32(unsafe.Sizeof(n))
	n.hIcon = call(pLoadImageW, inst, 1, 1, sz, sz, 0)
	if n.hIcon == 0 {
		n.hIcon = call(pLoadIconW, inst, 1)
	}
	copy(n.szTip[:], utf16.Encode([]rune("LHM Panel")))
	call(pShellNotifyIconW, 0, uintptr(unsafe.Pointer(&n))) // NIM_ADD
	a.trayOn = true
}

func (a *App) trayRemove() {
	if !a.trayOn {
		return
	}
	n := notifyIconData{hWnd: a.hwnd, uID: 1}
	n.cbSize = uint32(unsafe.Sizeof(n))
	call(pShellNotifyIconW, 2, uintptr(unsafe.Pointer(&n))) // NIM_DELETE
	a.trayOn = false
}

func (a *App) hideToTray() {
	a.closeOverlay()
	a.hidden = true
	call(pShowWindow, a.hwnd, 0) // SW_HIDE: görev çubuğu düğmesi de kalkar
	a.trayUpdate()
	a.freeBackbuffer()
	debugFree()
}

func (a *App) restoreFromTray() {
	a.hidden = false
	a.trayUpdate()
	call(pShowWindow, a.hwnd, 9) // SW_RESTORE
	call(pSetForegroundWnd, a.hwnd)
	a.startFetch()
	a.invalidate()
}

func (a *App) showMain() {
	if a.hidden {
		a.restoreFromTray()
		return
	}
	call(pShowWindow, a.hwnd, 9)
	call(pSetForegroundWnd, a.hwnd)
}

func (a *App) trayEvent(lp uintptr) {
	switch uint32(lp) & 0xFFFF {
	case 0x202, 0x203: // sol tık
		a.showMain()
	case 0x205: // sağ tık
		m := call(pCreatePopupMenu)
		defer call(pDestroyMenu, m)
		add := func(id int, t string, chk bool) {
			fl := uintptr(0)
			if chk {
				fl = 8
			}
			call(pAppendMenuW, m, fl, uintptr(id), uintptr(unsafe.Pointer(u16p(t))))
		}
		add(1, "Göster", false)
		add(4, "Oyun üstü göstergeyi aç / kapat", a.cfg.GameOn)
		if a.game.unlocked {
			add(6, "Oyun göstergesini kilitle", false)
		} else {
			add(5, "Oyun göstergesini sürükleyerek taşı", false)
		}
		add(3, "Görev çubuğunda değer göster", a.cfg.TbOn)
		call(pAppendMenuW, m, 0x800, 0, 0)
		add(2, "Çıkış", false)
		var pt point
		call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
		call(pSetForegroundWnd, a.hwnd)
		id := int(call(pTrackPopupMenu, m, 0x102, i32(int(pt.x)), i32(int(pt.y)), 0, a.hwnd, 0))
		call(pPostMessageW, a.hwnd, 0, 0, 0)
		switch id {
		case 1:
			a.restoreFromTray()
		case 2:
			call(pPostMessageW, a.hwnd, wmDestroy, 0, 0)
		case 3:
			a.tbToggle()
		case 4:
			a.toggleGame()
		case 5:
			a.gameLock(false)
		case 6:
			a.gameLock(true)
		}
	}
}

// ---------------------------------------------------------------- görev çubuğu değeri
type tbState struct {
	hwnd       uintptr
	cb         uintptr
	registered bool
	texts      []string
	segW       []int
	segH       int
	vert       bool
	fill       bool // görev çubuğunu üstten alta doldur (köşeler düz)
	w, h, x, y int
	drag       bool
	moved      bool
	startX     int32
	startY     int32
	startDX    int
	startPX    int
	startPY    int
	horiz      bool
	palHwnd    uintptr
	palCb      uintptr
	palReg     bool
	palIdx     int
	hasLbl     bool
	vpx, lpx   int
	tracking   bool
	hoverSeg   int
	tipHwnd    uintptr
	tipCb      uintptr
	tipReg     bool
	tipLines   [2]string
	tipW, tipH int
	placedAt   time.Time
	gfx        tbGfx // piksel başına saydam çizim tamponları (tbbg_windows.go)
}

func (a *App) tbLight() bool {
	var v, sz uint32 = 0, 4
	k := u16p(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	n := u16p("SystemUsesLightTheme")
	r := call(pRegGetValueW, 0x80000001, uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(n)), 0x10, 0, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&sz)))
	return r == 0 && v == 1
}

func (a *App) tbToggle() {
	if a.cfg.TbOn {
		a.cfg.TbOn = false
	} else {
		if len(a.tbK()) == 0 {
			a.showMain()
			a.box("Önce hangi bilginin gösterileceğini seç:\n\nDüzenleme ekranında istediğin sensörün satırındaki + simgesine tıkla ve \"Görev çubuğuna sayı olarak ekle\" seçeneğini seç. İstediğin kadar sensör ekleyebilirsin; yan yana dizilirler.", 0x40)
			return
		}
		a.cfg.TbOn = true
	}
	a.saveConfig()
	a.tbRefresh()
}

func (a *App) tbTexts() []string {
	sn := a.snapshot()
	out := make([]string, 0, len(a.tbK()))
	for _, key := range a.tbK() {
		out = append(out, a.tbOne(sn, key))
	}
	return out
}

func (a *App) tbOne(sn *snapshot, key string) string {
	if sn == nil || sn.idx == nil {
		return "…"
	}
	n := sn.idx[key]
	if n == nil {
		return "–"
	}
	v, unit, ok := ParseVal(n.Value)
	if !ok {
		return "–"
	}
	var s string
	switch {
	case math.Abs(v) >= 100 || unit == "%" || unit == "°C" || strings.EqualFold(unit, "rpm"):
		s = fmt.Sprintf("%.0f", v)
	default:
		s = fmt.Sprintf("%.1f", v)
	}
	if a.cfg.TbUnit && unit != "" {
		s += " " + unit
	}
	return s
}

func (a *App) tbRefresh() {
	if !a.cfg.TbOn || len(a.tbK()) == 0 {
		a.tbDestroy()
		return
	}
	t := &a.tb
	if t.hwnd == 0 {
		a.tbCreate()
		if t.hwnd == 0 {
			return
		}
	}
	t.texts = a.tbTexts()
	a.tbPlace()
	t.placedAt = time.Now()
	a.tbRender()
}

func sameStrs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// tbTick: veri yenilemesinde çağrılır. Değerler değişmediyse hiçbir şey yapmaz; değiştiyse
// yalnızca uzunluk değişiminde yeniden yerleştirir, aksi halde sadece yeniden çizer.
func (a *App) tbTick() {
	t := &a.tb
	if !a.cfg.TbOn || len(a.tbK()) == 0 || t.hwnd == 0 || t.drag {
		if t.hwnd == 0 && a.cfg.TbOn && len(a.tbK()) > 0 {
			a.tbRefresh()
		}
		return
	}
	nt := a.tbTexts()
	if sameStrs(nt, t.texts) {
		if time.Since(t.placedAt) > 20*time.Second { // görev çubuğu taşındı/boyut değişti mi diye ara sıra kontrol
			a.tbPlace()
			t.placedAt = time.Now()
		}
		return
	}
	relayout := len(nt) != len(t.texts)
	for i := range nt {
		if !relayout && len([]rune(nt[i])) != len([]rune(t.texts[i])) {
			relayout = true
		}
	}
	t.texts = nt
	if relayout || time.Since(t.placedAt) > 20*time.Second {
		a.tbPlace()
		t.placedAt = time.Now()
	}
	a.tbRender()
}

func (a *App) tbCreate() {
	t := &a.tb
	inst := call(pGetModuleHandleW, 0)
	cls := u16p("LHMPanelTaskbar")
	if !t.registered {
		t.cb = syscall.NewCallback(a.tbProc)
		wc := wndClassEx{lpfnWndProc: t.cb, hInstance: inst, hCursor: call(pLoadCursorW, 0, 32512), lpszClassName: cls, style: 0x8}
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		call(pRegisterClassExW, uintptr(unsafe.Pointer(&wc)))
		t.registered = true
	}
	// TOPMOST | TOOLWINDOW | LAYERED | NOACTIVATE. İçerik UpdateLayeredWindow ile verilir (tbRender);
	// SetLayeredWindowAttributes çağrılmamalı, yoksa UpdateLayeredWindow çalışmaz.
	t.hwnd = call(pCreateWindowExW, 0x8|0x80|0x80000|0x08000000, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16p("LHM"))), 0x80000000, 0, 0, 40, 24, 0, 0, inst, 0)
	if t.hwnd != 0 {
		t.w, t.h = 0, 0
		t.hoverSeg, t.tracking = -1, false
		call(pSetTimer, t.hwnd, 8, 5000, 0) // yedek: ön plan bildirimi kaçarsa (asıl iş olay kancasında)
		a.hookForeground()
	}
}

func (a *App) tbDestroy() {
	t := &a.tb
	a.tipHide()
	a.tbPalClose()
	a.bgPalClose()
	if t.hwnd != 0 {
		hw := t.hwnd
		t.hwnd = 0
		t.drag = false
		call(pDestroyWindow, hw)
	}
	a.tbGfxDestroy()
}

func (a *App) tbPlace() {
	t := &a.tb
	var tr, nr rect
	tray := call(pFindWindowW, uintptr(unsafe.Pointer(u16p("Shell_TrayWnd"))), 0)
	if tray == 0 || call(pGetWindowRect, tray, uintptr(unsafe.Pointer(&tr))) == 0 {
		sw, sh := int32(call(pGetSystemMetrics, 0)), int32(call(pGetSystemMetrics, 1))
		tr = rect{0, sh - 48, sw, sh}
	}
	hasN := false
	if tray != 0 {
		if nw := call(pFindWindowExW, tray, 0, uintptr(unsafe.Pointer(u16p("TrayNotifyWnd"))), 0); nw != 0 {
			hasN = call(pGetWindowRect, nw, uintptr(unsafe.Pointer(&nr))) != 0
		}
	}
	tw, th := int(tr.right-tr.left), int(tr.bottom-tr.top)
	t.horiz = tw >= th
	if !hasN {
		if t.horiz {
			nr = rect{tr.right - 220, tr.top, tr.right, tr.bottom}
		} else {
			nr = rect{tr.left, tr.bottom - 220, tr.right, tr.bottom}
		}
	}
	thick := th
	if !t.horiz {
		thick = tw
	}
	t.hasLbl = false
	for _, k := range a.tbK() {
		if a.cfg.TbLabel[k] != "" {
			t.hasLbl = true
		}
	}
	bh := thick * 62 / 100
	if t.hasLbl {
		bh = thick * 84 / 100
		if bh < 30 {
			bh = 30
		}
	}
	if bh < 18 {
		bh = 18
	}
	if f := pct(a.cfg.TbFont); f != 100 { // yazı boyutu: kutu da orantılı büyür/küçülür
		bh = bh * f / 100
		if a.cfg.TbMode != "free" && bh > thick { // görev çubuğundayken çubuktan taşmasın
			bh = thick
		}
		bh = max(bh, 14)
	}
	// doldur: kutu görev çubuğunun tüm kalınlığını kaplar (üstte/altta boşluk kalmaz);
	// yazı boyutu da çubuğun kalınlığına göre seçilir.
	t.fill = a.cfg.TbFill && a.cfg.TbMode != "free" && t.horiz
	fh := bh // yazı ölçüsünün dayandığı yükseklik
	if t.fill {
		fh = thick * pct(a.cfg.TbFont) / 100
		bh = thick
	}
	t.vpx = fh * 58 / 100
	t.lpx = 0
	if t.hasLbl {
		t.vpx = fh * 44 / 100
		t.lpx = fh * 25 / 100
		if t.lpx < 9 {
			t.lpx = 9
		}
	}
	if t.fill { // büyütülmüş yazı çubuktan taşmasın
		if t.hasLbl {
			t.vpx, t.lpx = min(t.vpx, thick*50/100), min(t.lpx, thick*30/100)
		} else {
			t.vpx = min(t.vpx, thick*75/100)
		}
	}
	vfont := a.fontPx(t.vpx, 700)
	hdc := call(pGetDC, t.hwnd)
	pad := fh * 7 / 10
	t.segW = t.segW[:0]
	bw := 0
	for i, tx := range t.texts {
		sw := measureText(hdc, vfont, tx)
		if t.hasLbl && i < len(a.tbK()) {
			if lb := a.cfg.TbLabel[a.tbK()[i]]; lb != "" {
				sw = max(sw, measureText(hdc, a.fontPx(t.lpx, 400), lb))
			}
		}
		w := sw + pad
		if w < fh*14/10 {
			w = fh * 14 / 10
		}
		t.segW = append(t.segW, w)
		bw += w
	}
	call(pReleaseDC, t.hwnd, hdc)
	segH := bh
	t.segH = segH
	t.vert = a.cfg.TbMode == "free" && a.cfg.TbVert
	if t.vert { // alt alta diz
		mw := 0
		for _, w := range t.segW {
			mw = max(mw, w)
		}
		for i := range t.segW {
			t.segW[i] = mw
		}
		bw, bh = mw, segH*len(t.segW)
	}
	gap := segH / 3
	var x, y int
	if a.cfg.TbMode == "free" {
		// ekranda serbest konum (tüm monitörlerin birleşik alanı içinde)
		vx, vy := int(int32(call(pGetSystemMetrics, 76))), int(int32(call(pGetSystemMetrics, 77)))
		vw, vh := int(call(pGetSystemMetrics, 78)), int(call(pGetSystemMetrics, 79))
		if vw == 0 || vh == 0 {
			vx, vy, vw, vh = 0, 0, int(call(pGetSystemMetrics, 0)), int(call(pGetSystemMetrics, 1))
		}
		x = min(max(a.cfg.TbFX, vx), vx+vw-bw)
		y = min(max(a.cfg.TbFY, vy), vy+vh-bh)
		a.cfg.TbFX, a.cfg.TbFY = x, y
	} else if t.horiz {
		base := int(nr.left) - bw - gap
		x = base + a.cfg.TbDX
		lo, hi := int(tr.left), int(tr.right)-bw
		if x > hi {
			x = hi
		}
		if x < lo {
			x = lo
		}
		a.cfg.TbDX = x - base
		y = int(tr.top) + (th-bh)/2
	} else {
		base := int(nr.top) - bh - gap
		y = base + a.cfg.TbDX
		lo, hi := int(tr.top), int(tr.bottom)-bh
		if y > hi {
			y = hi
		}
		if y < lo {
			y = lo
		}
		a.cfg.TbDX = y - base
		x = int(tr.left) + (tw-bw)/2
	}
	resized := bw != t.w || bh != t.h // yuvarlak köşeler artık tbRender'da çiziliyor
	t.w, t.h, t.x, t.y = bw, bh, x, y
	// TOPMOST, NOACTIVATE | SHOWWINDOW
	call(pSetWindowPos, t.hwnd, ^uintptr(0), i32(x), i32(y), uintptr(bw), uintptr(bh), 0x10|0x40)
	if resized {
		a.tbRender()
	}
}

// segRect: i. değerin kutu içindeki alanı (yatay: yan yana, dikey: alt alta).
func (a *App) segRect(i int) rect {
	t := &a.tb
	if t.vert {
		return rect{0, int32(i * t.segH), int32(t.w), int32((i + 1) * t.segH)}
	}
	acc := 0
	for k := 0; k < i && k < len(t.segW); k++ {
		acc += t.segW[k]
	}
	w := 0
	if i < len(t.segW) {
		w = t.segW[i]
	}
	return rect{int32(acc), 0, int32(acc + w), int32(t.h)}
}

// tbPopupPos: i. değerin yanında açılacak küçük pencerenin (w×h) konumu.
func (a *App) tbPopupPos(seg, w, h, margin int) (int, int) {
	t := &a.tb
	r := a.segRect(seg)
	if t.vert {
		sw := int(call(pGetSystemMetrics, 0))
		x := t.x + t.w + margin
		if t.x+t.w/2 > sw/2 {
			x = t.x - w - margin
		}
		return x, t.y + int(r.top) + (t.segH-h)/2
	}
	x, y := t.x+int(r.left)+int(r.right-r.left)/2-w/2, t.y-h-margin
	if y < 0 {
		y = t.y + t.h + margin
	}
	return x, y
}

func (a *App) tbProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			logCrash("tbProc", r, msg)
			ret = call(pDefWindowProcW, hwnd, msg, wp, lp)
		}
	}()
	t := &a.tb
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F: // WM_PAINT: içerik UpdateLayeredWindow ile verilir; burada yalnızca geçerli say ve tazele
		if t.hwnd == hwnd {
			var ps paintStruct
			call(pBeginPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
			call(pEndPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
			a.tbRender()
			return 0
		}
	case 0x02A3: // WM_MOUSELEAVE
		t.tracking, t.hoverSeg = false, -1
		call(pKillTimer, hwnd, 7)
		a.tipHide()
		return 0
	case 0x0113: // WM_TIMER: üzerinde bekledi → açıklamayı göster
		if wp == 8 || wp == 9 {
			if wp == 9 {
				call(pKillTimer, hwnd, 9)
			}
			a.keepTop()
			return 0
		}
		if wp == 7 {
			call(pKillTimer, hwnd, 7)
			if t.hoverSeg >= 0 && !t.drag {
				a.tipShow(t.hoverSeg)
			}
			return 0
		}
	case 0x0201: // sol düğme basıldı: sürüklemeye başla
		a.tipHide()
		var pt point
		call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
		t.drag, t.moved, t.startX, t.startY, t.startDX = true, false, pt.x, pt.y, a.cfg.TbDX
		t.startPX, t.startPY = t.x, t.y
		call(pSetCapture, hwnd)
		return 0
	case 0x0200: // fare hareketi
		if !t.drag {
			if !t.tracking {
				tme := trackMouseEvent{hwndTrack: hwnd, dwFlags: 2} // TME_LEAVE
				tme.cbSize = uint32(unsafe.Sizeof(tme))
				call(pTrackMouseEvent, uintptr(unsafe.Pointer(&tme)))
				t.tracking = true
			}
			if sg := a.tbSegAt(int(int16(lp&0xFFFF)), int(int16((lp>>16)&0xFFFF))); sg != t.hoverSeg {
				a.tipHide()
				t.hoverSeg = sg
				if sg >= 0 {
					call(pSetTimer, hwnd, 7, 450, 0)
				} else {
					call(pKillTimer, hwnd, 7)
				}
			}
		}
		if t.drag {
			var pt point
			call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
			dx, dy := int(pt.x-t.startX), int(pt.y-t.startY)
			if dx > 3 || dx < -3 || dy > 3 || dy < -3 {
				t.moved = true
			}
			if t.moved {
				if a.cfg.TbMode != "free" {
					along, perp := dx, dy
					if !t.horiz {
						along, perp = dy, dx
					}
					if lim := t.h; perp > lim || perp < -lim {
						// görev çubuğundan uzaklaştırıldı → serbest konuma geç
						a.cfg.TbMode, a.cfg.TbFX, a.cfg.TbFY = "free", t.x, t.y
						t.startX, t.startY, t.startPX, t.startPY = pt.x, pt.y, t.x, t.y
						a.tbPlace()
					} else {
						a.cfg.TbDX = t.startDX + along
						a.tbPlace()
					}
				} else {
					a.cfg.TbFX, a.cfg.TbFY = t.startPX+dx, t.startPY+dy
					a.tbPlace()
				}
			}
		}
		return 0
	case 0x0202: // bırakıldı
		if t.drag {
			t.drag = false
			call(pReleaseCapture)
			if t.moved {
				a.saveConfig()
			}
		}
		return 0
	case 0x0203: // çift tık: paneli göster
		a.showMain()
		return 0
	case 0x0205: // sağ tık: hangi değerin üstünde?
		a.tbMenu(a.tbSegAt(int(int16(lp&0xFFFF)), int(int16((lp>>16)&0xFFFF))))
		return 0
	}
	return call(pDefWindowProcW, hwnd, msg, wp, lp)
}

func (a *App) tbSegAt(x, y int) int {
	for i := range a.tb.segW {
		r := a.segRect(i)
		if x >= int(r.left) && x < int(r.right) && y >= int(r.top) && y < int(r.bottom) {
			return i
		}
	}
	return -1
}

func (a *App) tbMenu(seg int) {
	a.tipHide()
	m := call(pCreatePopupMenu)
	defer call(pDestroyMenu, m)
	add := func(id int, t string, fl uintptr) {
		call(pAppendMenuW, m, fl, uintptr(id), uintptr(unsafe.Pointer(u16p(t))))
	}
	sn := a.snapshot()
	nk := len(a.tbK())
	pcs := map[string]bool{} // görev çubuğunda değeri olan bilgisayarlar
	for _, k := range a.tbK() {
		id, _, _ := strings.Cut(k, "|")
		pcs[id] = true
	}
	segPC, segPCName := "", ""
	if seg >= 0 && seg < nk {
		k := a.tbK()[seg]
		name := k
		if sn != nil && sn.idx != nil && sn.idx[k] != nil {
			name = sn.idx[k].Text
		}
		add(0, name, 3) // başlık (soluk)
		add(20, "Yazı rengini değiştir…", 0)
		if id, _, ok := strings.Cut(k, "|"); ok && len(pcs) > 1 && a.cfg.SrcOf(k) != nil {
			segPC, segPCName = id, a.keyPC(k)
			if segPCName == "" {
				segPCName = "Bilgisayar " + id
			}
			add(28, "Bu bilgisayarın arka planı ("+segPCName+")…", 0)
			if pos, n := a.tbPCPos(segPC); n > 1 {
				if pos > 0 {
					add(31, "◀ "+segPCName+" bilgilerini sola al", 0)
				}
				if pos < n-1 {
					add(32, segPCName+" bilgilerini sağa al ▶", 0)
				}
			}
		}
		if seg > 0 {
			add(21, "◀ Sola taşı", 0)
		}
		if seg < nk-1 {
			add(22, "Sağa taşı ▶", 0)
		}
		add(26, "Altına açıklama yaz…", 0)
		if a.cfg.TbLabel[k] != "" {
			add(27, "Açıklamayı kaldır", 0)
		}
		add(24, "Geçmiş grafiği ve min / maks / ortalama…", 0)
		add(23, "Bunu çıkar", 0)
		call(pAppendMenuW, m, 0x800, 0, 0)
	}
	add(1, "Paneli göster", 0)
	add(2, "Başka bilgi ekle…", 0)
	chk := uintptr(0)
	if a.cfg.TbUnit {
		chk = 8
	}
	add(3, "Birimi de göster", chk)
	add(4, "Konumu sıfırla (görev çubuğuna dön)", 0)
	fillFl := uintptr(0)
	if a.cfg.TbFill {
		fillFl = 8
	}
	add(30, "Görev çubuğunu doldur (üstte / altta boşluk yok)", fillFl)
	mv := call(pCreatePopupMenu)
	madd := func(id int, text string, fl uintptr) {
		call(pAppendMenuW, mv, fl, uintptr(id), uintptr(unsafe.Pointer(u16p(text))))
	}
	free := a.cfg.TbMode == "free"
	chkf := func(b bool) uintptr {
		if b {
			return 8
		}
		return 0
	}
	madd(40, "Görev çubuğunda", chkf(!free))
	madd(49, "Alt alta diz (dikey)", chkf(a.cfg.TbVert && free))
	call(pAppendMenuW, mv, 0x800, 0, 0)
	for i, n := range []string{"Sol üst", "Üst orta", "Sağ üst", "Sol orta", "Sağ orta", "Sol alt", "Alt orta", "Sağ alt"} {
		madd(41+i, "Ekranın "+strings.ToLower(n[:1])+n[1:], 0)
	}
	call(pAppendMenuW, mv, 0x800, 0, 0)
	madd(0, "Serbest: kutuyu sürükleyip istediğin yere bırak", 1)
	call(pAppendMenuW, m, 0x10, mv, uintptr(unsafe.Pointer(u16p("Konumu taşı"))))
	add(29, "Arka plan rengi / şeffaflık…", 0)
	call(pAppendMenuW, m, 0x10, alphaMenu(a.cfg.TbAlpha, tbAlphaDef, 60), uintptr(unsafe.Pointer(u16p("Genel saydamlık (yazılar dahil)"))))
	call(pAppendMenuW, m, 0x10, fontMenu(a.cfg.TbFont, 80), uintptr(unsafe.Pointer(u16p("Yazı boyutu"))))
	call(pAppendMenuW, m, 0x800, 0, 0)
	add(7, "Görev çubuğunu gizle (değerler silinmez)", 0)
	add(5, "Tüm değerleri sil…", 0)
	var pt point
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForegroundWnd, a.tb.hwnd)
	id := int(call(pTrackPopupMenu, m, 0x102, i32(int(pt.x)), i32(int(pt.y)), 0, a.tb.hwnd, 0))
	call(pPostMessageW, a.tb.hwnd, 0, 0, 0)
	switch id {
	case 1:
		a.showMain()
	case 2:
		a.showMain()
		a.setMode("edit")
		a.view = "tree"
		a.flash("Bir sensörün + simgesine tıkla → Görev çubuğuna sayı olarak ekle", true)
	case 3:
		a.cfg.TbUnit = !a.cfg.TbUnit
		a.saveConfig()
		a.tbRefresh()
	case 4:
		a.cfg.TbDX, a.cfg.TbMode = 0, ""
		a.saveConfig()
		a.tbRefresh()
	case 40:
		a.cfg.TbMode = ""
		a.saveConfig()
		a.tbRefresh()
	case 60, 61, 62, 63, 64, 65, 66, 67, 68:
		a.setTbAlpha(alphaSteps[id-60])
	default:
		if v, ok := fontPick(id, 80, a.cfg.TbFont); ok {
			a.setTbFont(v)
		}
	case 41, 42, 43, 44, 45, 46, 47, 48:
		a.tbMoveTo(id - 41)
	case 49:
		a.cfg.TbVert = !a.cfg.TbVert
		if a.cfg.TbMode != "free" {
			a.cfg.TbMode, a.cfg.TbFX, a.cfg.TbFY = "free", a.tb.x, a.tb.y
		}
		a.saveConfig()
		a.tbRefresh()
	case 7:
		a.cfg.TbOn = false
		a.saveConfig()
		a.tbDestroy()
		a.flash("Görev çubuğu gizlendi — geri açmak için sağ tık → Görev çubuğunda değer göster", true)
	case 5:
		if int(call(pMessageBoxW, a.tb.hwnd, uintptr(unsafe.Pointer(u16p("Görev çubuğundaki tüm değerler, renkleri ve açıklamaları silinsin mi?\n\nOyun üstü göstergedeki değerler de silinir.\nSadece gizlemek istiyorsan \"Görev çubuğunu gizle\" seçeneğini kullan."))), uintptr(unsafe.Pointer(u16p("LHM Panel"))), 0x134)) != 6 {
			return
		}
		a.cfg.TbOn = false
		a.cfg.TbKeys = nil
		a.cfg.TbColor = map[string]string{}
		a.cfg.TbLabel = map[string]string{}
		a.saveConfig()
		a.tbDestroy()
	case 30:
		a.cfg.TbFill = !a.cfg.TbFill
		if a.cfg.TbFill && a.cfg.TbMode == "free" { // doldurma yalnızca görev çubuğundayken olur
			a.cfg.TbMode = ""
		}
		a.saveConfig()
		a.tbRefresh()
	case 31, 32:
		if segPC != "" {
			a.tbMovePC(segPC, id == 32)
			a.saveConfig()
			a.tbRefresh()
		}
	case 20:
		a.tbPalette(seg)
	case 28:
		if segPC != "" {
			a.tbBgPicker(seg, segPC, "Arka plan — "+segPCName)
		}
	case 29:
		title := "Arka plan — tüm kutu"
		if len(pcs) > 1 {
			title = "Arka plan — tümü (ayrı renk verilmemiş bilgisayarlar)"
		}
		a.tbBgPicker(seg, "", title)
	case 26:
		if seg >= 0 && seg < nk {
			k := a.tbK()[seg]
			init := a.cfg.TbLabel[k]
			if init == "" {
				init = a.keyName(k)
			}
			txt, ok := a.prompt("Açıklama", "Değerin altında görünecek kısa yazı (örn. CPU ısı). Boş bırakırsan kaldırılır:", init)
			if ok {
				if txt == "" {
					delete(a.cfg.TbLabel, k)
				} else {
					a.cfg.TbLabel[k] = txt
				}
				a.saveConfig()
				a.tbRefresh()
			}
		}
	case 27:
		if seg >= 0 && seg < nk {
			delete(a.cfg.TbLabel, a.tbK()[seg])
			a.saveConfig()
			a.tbRefresh()
		}
	case 24:
		if seg >= 0 && seg < nk {
			a.histShow(a.tbK()[seg])
		}
	case 21, 22:
		j := seg - 1
		if id == 22 {
			j = seg + 1
		}
		if seg >= 0 && seg < nk && j >= 0 && j < nk {
			a.tbSwap(a.tbK()[seg], a.tbK()[j])
			a.saveConfig()
			a.tbRefresh()
		}
	case 23:
		if seg >= 0 && seg < nk {
			delete(a.cfg.TbColor, a.tbK()[seg])
			delete(a.cfg.TbLabel, a.tbK()[seg])
			a.tbRemove(a.tbK()[seg])
			a.saveConfig()
			a.tbRefresh()
		}
	}
}

// ---------------------------------------------------------------- 12 renklik palet
var tbPalette = [12][2]string{
	{"#ffffff", "Beyaz"}, {"#202020", "Siyah"}, {"#ff4d4d", "Kırmızı"}, {"#ff9f1a", "Turuncu"},
	{"#ffd60a", "Sarı"}, {"#34d058", "Yeşil"}, {"#1ec8c8", "Turkuaz"}, {"#4fa3ff", "Mavi"},
	{"#2f5bea", "Lacivert"}, {"#a066ff", "Mor"}, {"#ff6ec7", "Pembe"}, {"#9aa0a6", "Gri"},
}

const (
	palCell = 30
	palGap  = 4
	palPad  = 10
)

func (a *App) tbPalClose() {
	t := &a.tb
	if t.palHwnd == 0 {
		return
	}
	h := t.palHwnd
	t.palHwnd = 0
	call(pReleaseCapture)
	call(pDestroyWindow, h)
}

func (a *App) tbPalette(seg int) {
	t := &a.tb
	if seg < 0 || seg >= len(a.tbK()) || t.hwnd == 0 {
		return
	}
	a.tbPalClose()
	inst := call(pGetModuleHandleW, 0)
	cls := u16p("LHMPanelTbPal")
	if !t.palReg {
		t.palCb = syscall.NewCallback(a.palProc)
		wc := wndClassEx{lpfnWndProc: t.palCb, hInstance: inst, hCursor: call(pLoadCursorW, 0, 32512), lpszClassName: cls}
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		call(pRegisterClassExW, uintptr(unsafe.Pointer(&wc)))
		t.palReg = true
	}
	t.palIdx = seg
	w := palPad*2 + 6*palCell + 5*palGap + 2
	h := palPad + 2*palCell + palGap + 8 + 26 + palPad + 2
	x, y := a.tbPopupPos(seg, w, h, 6)
	sw, sh := int(call(pGetSystemMetrics, 0)), int(call(pGetSystemMetrics, 1))
	if x+w > sw {
		x = sw - w
	}
	if y+h > sh {
		y = sh - h
	}
	if x < 0 {
		x = 0
	}
	// POPUP|BORDER ; TOPMOST|TOOLWINDOW|NOACTIVATE
	t.palHwnd = call(pCreateWindowExW, 0x8|0x80|0x08000000, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16p("Renk"))), 0x80800000, i32(x), i32(y), uintptr(w), uintptr(h), 0, 0, inst, 0)
	if t.palHwnd == 0 {
		return
	}
	call(pShowWindow, t.palHwnd, 4)
	call(pSetCapture, t.palHwnd)
}

func (a *App) palProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			logCrash("palProc", r, msg)
			ret = call(pDefWindowProcW, hwnd, msg, wp, lp)
		}
	}()
	t := &a.tb
	switch msg {
	case 0x0014:
		return 1
	case 0x000F:
		var ps paintStruct
		hdc := call(pBeginPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
		defer call(pEndPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
		var rc rect
		call(pGetClientRect, hwnd, uintptr(unsafe.Pointer(&rc)))
		call(pFillRect, hdc, uintptr(unsafe.Pointer(&rc)), a.brush(rgb(0x2b, 0x2b, 0x2b)))
		cur := ""
		if t.palIdx < len(a.tbK()) {
			cur = a.cfg.TbColor[a.tbK()[t.palIdx]]
		}
		for i, c := range tbPalette {
			cx, cy := palPad+(i%6)*(palCell+palGap), palPad+(i/6)*(palCell+palGap)
			r := rect{int32(cx), int32(cy), int32(cx + palCell), int32(cy + palCell)}
			ring := rgb(0x55, 0x55, 0x55)
			if strings.EqualFold(cur, c[0]) {
				ring = rgb(0xff, 0xff, 0xff)
			}
			call(pFillRect, hdc, uintptr(unsafe.Pointer(&r)), a.brush(ring))
			r2 := rect{r.left + 2, r.top + 2, r.right - 2, r.bottom - 2}
			cr, cg, cb := ParseHex(c[0])
			call(pFillRect, hdc, uintptr(unsafe.Pointer(&r2)), a.brush(rgb(cr, cg, cb)))
		}
		call(pSetBkMode, hdc, transparent)
		call(pSetTextColor, hdc, uintptr(rgb(0xe6, 0xe6, 0xe6)))
		call(pSelectObject, hdc, a.fontPx(15, 400))
		ty := int32(palPad + 2*palCell + palGap + 8)
		tr := rect{0, ty, rc.right, ty + 26}
		u := utf16.Encode([]rune("Varsayılan renge dön"))
		call(pDrawTextW, hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&tr)), dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
		return 0
	case 0x0201, 0x0204: // sol / sağ düğme
		x, y := int(int16(lp&0xFFFF)), int(int16((lp>>16)&0xFFFF))
		idx := t.palIdx
		hit := -2 // -2: dışarı/iptal, -1: varsayılan
		if msg == 0x0201 {
			for i := range tbPalette {
				cx, cy := palPad+(i%6)*(palCell+palGap), palPad+(i/6)*(palCell+palGap)
				if x >= cx && x < cx+palCell && y >= cy && y < cy+palCell {
					hit = i
				}
			}
			ty := palPad + 2*palCell + palGap + 8
			if x >= 0 && x < palPad*2+6*palCell+5*palGap && y >= ty && y < ty+26 {
				hit = -1
			}
		}
		a.tbPalClose()
		if hit != -2 && idx < len(a.tbK()) {
			k := a.tbK()[idx]
			if hit == -1 {
				delete(a.cfg.TbColor, k)
			} else {
				a.cfg.TbColor[k] = tbPalette[hit][0]
			}
			a.saveConfig()
			a.tbRender()
		}
		return 0
	case 0x0215: // WM_CAPTURECHANGED
		if t.palHwnd == hwnd {
			a.tbPalClose()
		}
		return 0
	}
	return call(pDefWindowProcW, hwnd, msg, wp, lp)
}

// ---------------------------------------------------------------- üzerine gelince açıklama balonu
type trackMouseEvent struct {
	cbSize      uint32
	dwFlags     uint32
	hwndTrack   uintptr
	dwHoverTime uint32
}

var pTrackMouseEvent = user32.NewProc("TrackMouseEvent")

func (a *App) tipHide() {
	t := &a.tb
	if t.tipHwnd != 0 {
		h := t.tipHwnd
		t.tipHwnd = 0
		call(pDestroyWindow, h)
	}
}

// keyPC: "<kaynakID>|..." anahtarının ait olduğu bilgisayarın adı.
func (a *App) keyPC(key string) string {
	id, _, ok := strings.Cut(key, "|")
	if !ok {
		return ""
	}
	for _, s := range a.cfg.Sources {
		if s.ID == id {
			if sn := a.snapshot(); sn != nil { // düzenlemede verilen ad öncelikli
				for _, m := range sn.machines {
					if m.Addr == s.Addr {
						return a.nodeName(m)
					}
				}
			}
			if n := a.machineName(s.Addr); n != "" {
				return n
			}
			return s.Addr
		}
	}
	return ""
}

func (a *App) tipShow(seg int) {
	t := &a.tb
	if seg < 0 || seg >= len(a.tbK()) || t.hwnd == 0 {
		return
	}
	a.tipHide()
	k := a.tbK()[seg]
	l2 := ""
	if pc := a.keyPC(k); pc != "" {
		l2 = pc + "  ·  "
	}
	cur := "–"
	if sn := a.snapshot(); sn != nil && sn.idx != nil && sn.idx[k] != nil {
		cur = sn.idx[k].Value
	}
	t.tipLines = [2]string{a.keyName(k), l2 + cur}
	inst := call(pGetModuleHandleW, 0)
	cls := u16p("LHMPanelTip")
	if !t.tipReg {
		t.tipCb = syscall.NewCallback(a.tipProc)
		wc := wndClassEx{lpfnWndProc: t.tipCb, hInstance: inst, lpszClassName: cls}
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		call(pRegisterClassExW, uintptr(unsafe.Pointer(&wc)))
		t.tipReg = true
	}
	dpi := a.dpi()
	px := 13 * dpi / 96
	pad := 8 * dpi / 96
	hdc := call(pGetDC, t.hwnd)
	w1 := measureText(hdc, a.fontPx(px, 700), t.tipLines[0])
	w2 := measureText(hdc, a.fontPx(px, 400), t.tipLines[1])
	call(pReleaseDC, t.hwnd, hdc)
	w := max(w1, w2) + pad*2 + 4
	h := px*14/10*2 + pad*2 + 4
	t.tipW, t.tipH = w, h
	x, y := a.tbPopupPos(seg, w, h, 8)
	sw, sh := int(call(pGetSystemMetrics, 0)), int(call(pGetSystemMetrics, 1))
	if x+w > sw {
		x = sw - w
	}
	if x < 0 {
		x = 0
	}
	if y+h > sh {
		y = sh - h
	}
	// POPUP|BORDER ; TOPMOST|TOOLWINDOW|NOACTIVATE|TRANSPARENT (fareyi engellemez)
	t.tipHwnd = call(pCreateWindowExW, 0x8|0x80|0x08000000|0x20, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16p("ipucu"))), 0x80800000, i32(x), i32(y), uintptr(w), uintptr(h), 0, 0, inst, 0)
	if t.tipHwnd != 0 {
		call(pShowWindow, t.tipHwnd, 4)
	}
}

func (a *App) tipProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			logCrash("tipProc", r, msg)
			ret = call(pDefWindowProcW, hwnd, msg, wp, lp)
		}
	}()
	t := &a.tb
	switch msg {
	case 0x0014:
		return 1
	case 0x000F:
		var ps paintStruct
		hdc := call(pBeginPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
		defer call(pEndPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
		var rc rect
		call(pGetClientRect, hwnd, uintptr(unsafe.Pointer(&rc)))
		call(pFillRect, hdc, uintptr(unsafe.Pointer(&rc)), a.brush(rgb(0x2b, 0x2b, 0x2b)))
		call(pSetBkMode, hdc, transparent)
		dpi := a.dpi()
		px := 13 * dpi / 96
		pad := 8 * dpi / 96
		lh := px * 14 / 10
		for i, s := range t.tipLines {
			f, col := a.fontPx(px, 700), rgb(0xf0, 0xf0, 0xf0)
			if i == 1 {
				f, col = a.fontPx(px, 400), rgb(0xb4, 0xb4, 0xb4)
			}
			r := rect{int32(pad), int32(pad/2 + 2 + i*lh), int32(int(rc.right) - pad), int32(pad/2 + 2 + (i+1)*lh)}
			if u := utf16.Encode([]rune(s)); len(u) > 0 {
				call(pSelectObject, hdc, f)
				call(pSetTextColor, hdc, uintptr(col))
				call(pDrawTextW, hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&r)), dtLeft|dtVCenter|dtSingleLine|dtNoPrefix)
			}
		}
		return 0
	}
	return call(pDefWindowProcW, hwnd, msg, wp, lp)
}

var pSystemParametersInfoW = user32.NewProc("SystemParametersInfoW")

// tbMoveTo: kutuyu ekranın bir kenarına/köşesine taşır (serbest konum moduna geçer).
// 0 sol üst, 1 üst orta, 2 sağ üst, 3 sol orta, 4 sağ orta, 5 sol alt, 6 alt orta, 7 sağ alt
func (a *App) tbMoveTo(p int) {
	t := &a.tb
	// sol/sağ orta: dikey, diğerleri yatay; boyut değişeceği için önce yeniden yerleştir
	a.cfg.TbMode, a.cfg.TbVert = "free", p == 3 || p == 4
	a.tbRefresh()
	var wa rect
	if call(pSystemParametersInfoW, 0x30, 0, uintptr(unsafe.Pointer(&wa)), 0) == 0 { // SPI_GETWORKAREA
		wa = rect{0, 0, int32(call(pGetSystemMetrics, 0)), int32(call(pGetSystemMetrics, 1))}
	}
	m := 12 * a.dpi() / 96
	l, r := int(wa.left)+m, int(wa.right)-t.w-m
	top, bot := int(wa.top)+m, int(wa.bottom)-t.h-m
	cx, cy := (int(wa.left)+int(wa.right)-t.w)/2, (int(wa.top)+int(wa.bottom)-t.h)/2
	pos := [8][2]int{{l, top}, {cx, top}, {r, top}, {l, cy}, {r, cy}, {l, bot}, {cx, bot}, {r, bot}}
	if p < 0 || p >= len(pos) {
		return
	}
	a.cfg.TbMode, a.cfg.TbFX, a.cfg.TbFY = "free", pos[p][0], pos[p][1]
	a.saveConfig()
	a.tbRefresh()
}

// ---------------------------------------------------------------- üstte kalma (olay tabanlı)
var (
	pSetWinEventHook = user32.NewProc("SetWinEventHook")
	winEventCb       uintptr
	winEventHook     uintptr
)

// keepTop: görev çubuğu kutusunu ve oyun göstergesini yeniden en üste alır.
func (a *App) keepTop() {
	t := &a.tb
	if t.hwnd != 0 && !t.drag {
		call(pSetWindowPos, t.hwnd, ^uintptr(0), 0, 0, 0, 0, 0x13) // TOPMOST, NOMOVE|NOSIZE|NOACTIVATE
	}
	if g := a.game.hwnd; g != 0 {
		call(pSetWindowPos, g, ^uintptr(0), 0, 0, 0, 0, 0x13)
	}
}

// hookForeground: ön plandaki pencere değişince (ör. görev çubuğuna tıklanınca) Windows bizi haberdar eder;
// sürekli zamanlayıcıyla kontrol etmeye gerek kalmaz.
func (a *App) hookForeground() {
	if winEventHook != 0 {
		return
	}
	if winEventCb == 0 {
		winEventCb = syscall.NewCallback(func(hook, event, hwnd, idObj, idChild, thread, ts uintptr) uintptr {
			defer func() { _ = recover() }()
			a.keepTop()
			if a.tb.hwnd != 0 { // görev çubuğu kendini biraz sonra yine öne alabiliyor
				call(pSetTimer, a.tb.hwnd, 9, 150, 0)
			}
			return 0
		})
	}
	// EVENT_SYSTEM_FOREGROUND (3) ve EVENT_SYSTEM_MINIMIZEEND (0x17) arası; WINEVENT_OUTOFCONTEXT
	winEventHook = call(pSetWinEventHook, 3, 3, 0, winEventCb, 0, 0, 0)
}

// tbK: görev çubuğunda gösterilecek değerler (görev çubuğu kapalı bilgisayarlarınkiler hariç).
func (a *App) tbK() []string {
	out := make([]string, 0, len(a.cfg.TbKeys))
	for _, k := range a.cfg.TbKeys {
		if s := a.cfg.SrcOf(k); s != nil && s.NoTb {
			continue
		}
		out = append(out, k)
	}
	return out
}

func (a *App) tbSwap(k1, k2 string) {
	i, j := -1, -1
	for n, k := range a.cfg.TbKeys {
		if k == k1 {
			i = n
		}
		if k == k2 {
			j = n
		}
	}
	if i >= 0 && j >= 0 {
		a.cfg.TbKeys[i], a.cfg.TbKeys[j] = a.cfg.TbKeys[j], a.cfg.TbKeys[i]
	}
}

// tbPCOrder: görev çubuğunda görünen bilgisayarların soldan sağa sırası (ilk değerlerine göre).
func (a *App) tbPCOrder() []string {
	var out []string
	seen := map[string]bool{}
	for _, k := range a.tbK() {
		id, _, _ := strings.Cut(k, "|")
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// tbPCPos: bilgisayarın görünen sıradaki yeri ve görünen bilgisayar sayısı.
func (a *App) tbPCPos(id string) (int, int) {
	o := a.tbPCOrder()
	for i, v := range o {
		if v == id {
			return i, len(o)
		}
	}
	return -1, len(o)
}

// tbMovePC: bir bilgisayarın tüm değerlerini, görünen komşu bilgisayarın soluna / sağına taşır.
// Değerler bilgisayar bilgisayar gruplanır; her grubun kendi içindeki sırası korunur.
func (a *App) tbMovePC(id string, right bool) {
	vis := a.tbPCOrder()
	pos := -1
	for i, v := range vis {
		if v == id {
			pos = i
		}
	}
	nbi := pos - 1
	if right {
		nbi = pos + 1
	}
	if pos < 0 || nbi < 0 || nbi >= len(vis) {
		return
	}
	nb := vis[nbi]
	groups := map[string][]string{}
	var order []string
	for _, k := range a.cfg.TbKeys {
		g, _, _ := strings.Cut(k, "|")
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], k)
	}
	o2 := make([]string, 0, len(order))
	for _, g := range order {
		if g != id {
			o2 = append(o2, g)
		}
	}
	j := len(o2)
	for i, g := range o2 {
		if g == nb {
			j = i
			if right {
				j++
			}
		}
	}
	o2 = append(o2[:j], append([]string{id}, o2[j:]...)...)
	keys := make([]string, 0, len(a.cfg.TbKeys))
	for _, g := range o2 {
		keys = append(keys, groups[g]...)
	}
	a.cfg.TbKeys = keys
}

func (a *App) tbRemove(key string) {
	out := a.cfg.TbKeys[:0:0]
	for _, k := range a.cfg.TbKeys {
		if k != key {
			out = append(out, k)
		}
	}
	a.cfg.TbKeys = out
}

// setSrcVis: bir bilgisayarın panelde / görev çubuğunda görünmesini değiştirir.
func (a *App) setSrcVis(idx int, panel bool) {
	if idx < 0 || idx >= len(a.cfg.Sources) {
		return
	}
	s := &a.cfg.Sources[idx]
	if panel {
		s.NoPanel = !s.NoPanel
	} else {
		s.NoTb = !s.NoTb
	}
	a.saveConfig()
	a.tbRefresh()
	a.gameRefresh()
	a.invalidate()
}

var alphaSteps = []int{100, 90, 80, 70, 60, 50, 40, 30, 20}

// alpha255: yüzde opaklığı (0 = varsayılan) 0–255 değerine çevirir.
func alpha255(p, def int) uintptr {
	if p <= 0 {
		p = def
	}
	p = min(max(p, 10), 100)
	return uintptr(p * 255 / 100)
}

// alphaMenu: opaklık alt menüsü; seçenek kimlikleri base+i.
func alphaMenu(cur, def, base int) uintptr {
	m := call(pCreatePopupMenu)
	if cur <= 0 {
		cur = def
	}
	for i, v := range alphaSteps {
		fl := uintptr(0)
		if v == cur {
			fl = 8
		}
		t := "%" + itoa(v)
		if v == 100 {
			t += " (tam opak)"
		}
		call(pAppendMenuW, m, fl, uintptr(base+i), uintptr(unsafe.Pointer(u16p(t))))
	}
	return m
}

func (a *App) setTbAlpha(p int) {
	a.cfg.TbAlpha = p
	a.tbRender() // genel opaklık UpdateLayeredWindow'a veriliyor
	a.saveConfig()
}

func (a *App) setGameAlpha(p int) {
	a.cfg.GameAlpha = p
	if a.game.hwnd != 0 {
		call(pSetLayeredWindowAttributes, a.game.hwnd, 0, alpha255(p, 85), 2)
	}
	a.saveConfig()
}

var fontSteps = []int{70, 80, 90, 100, 115, 130, 150, 175, 200}

func pct(v int) int {
	if v <= 0 {
		return 100
	}
	return min(max(v, 50), 300)
}

// fontMenu: yazı boyutu alt menüsü (Büyüt / Küçült + hazır oranlar); kimlikler base+i, base+20 küçült, base+21 büyüt.
func fontMenu(cur, base int) uintptr {
	m := call(pCreatePopupMenu)
	cur = pct(cur)
	call(pAppendMenuW, m, 0, uintptr(base+21), uintptr(unsafe.Pointer(u16p("Büyüt  (A+)"))))
	call(pAppendMenuW, m, 0, uintptr(base+20), uintptr(unsafe.Pointer(u16p("Küçült  (A−)"))))
	call(pAppendMenuW, m, 0x800, 0, 0)
	for i, v := range fontSteps {
		fl := uintptr(0)
		if v == cur {
			fl = 8
		}
		t := "%" + itoa(v)
		if v == 100 {
			t += " (varsayılan)"
		}
		call(pAppendMenuW, m, fl, uintptr(base+i), uintptr(unsafe.Pointer(u16p(t))))
	}
	return m
}

// fontPick: menü kimliğinden yeni yüzdeyi bulur; ok=false ise bu menüye ait değil.
func fontPick(id, base, cur int) (int, bool) {
	cur = pct(cur)
	switch {
	case id >= base && id < base+len(fontSteps):
		return fontSteps[id-base], true
	case id == base+21:
		for _, v := range fontSteps {
			if v > cur {
				return v, true
			}
		}
		return cur, true
	case id == base+20:
		for i := len(fontSteps) - 1; i >= 0; i-- {
			if fontSteps[i] < cur {
				return fontSteps[i], true
			}
		}
		return cur, true
	}
	return 0, false
}

func (a *App) setTbFont(p int) {
	a.cfg.TbFont = p
	a.saveConfig()
	a.tbRefresh()
	a.flash("Görev çubuğu yazısı: %"+itoa(pct(p)), true)
}

func (a *App) setGameFont(p int) {
	a.cfg.GameFont = p
	a.saveConfig()
	a.gameRefresh()
	a.flash("Oyun göstergesi yazısı: %"+itoa(pct(p)), true)
}
