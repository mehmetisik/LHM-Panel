//go:build windows

package main

import (
	"fmt"
	"math"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// ---------------------------------------------------------------- oyun üstü gösterge
type gameState struct {
	hwnd, cb uintptr
	reg      bool
	w, h     int
	names    []string
	vals     []string
	last     []string
	keys     []string // "" = cihaz başlığı satırı
	unlocked bool
	drag     bool
	dx, dy   int32
	x, y     int
}

func (a *App) gameDestroy() {
	g := &a.game
	g.unlocked, g.drag = false, false
	if g.hwnd != 0 {
		h := g.hwnd
		g.hwnd = 0
		call(pDestroyWindow, h)
	}
}

func measureText(hdc, font uintptr, s string) int {
	u := utf16.Encode([]rune(s))
	if len(u) == 0 {
		return 0
	}
	call(pSelectObject, hdc, font)
	var sz sizeT
	call(pGetTextExtentPoint32W, hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&sz)))
	return int(sz.cx)
}

func (a *App) gameRefresh() {
	g := &a.game
	if !a.cfg.GameOn || len(a.cfg.TbKeys) == 0 {
		a.gameDestroy()
		return
	}
	if g.hwnd == 0 {
		inst := call(pGetModuleHandleW, 0)
		cls := u16p("LHMPanelGame")
		if !g.reg {
			g.cb = syscall.NewCallback(a.gameProc)
			wc := wndClassEx{lpfnWndProc: g.cb, hInstance: inst, lpszClassName: cls, style: 0x8, hCursor: call(pLoadCursorW, 0, 32646)}
			wc.cbSize = uint32(unsafe.Sizeof(wc))
			call(pRegisterClassExW, uintptr(unsafe.Pointer(&wc)))
			g.reg = true
		}
		// TOPMOST | TOOLWINDOW | LAYERED | TRANSPARENT (tıklamayı geçirir) | NOACTIVATE
		g.hwnd = call(pCreateWindowExW, 0x8|0x80|0x80000|0x20|0x08000000, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16p("LHM"))), 0x80000000, 0, 0, 50, 30, 0, 0, inst, 0)
		if g.hwnd == 0 {
			return
		}
		call(pSetLayeredWindowAttributes, g.hwnd, 0, alpha255(a.cfg.GameAlpha, 85), 2)
		g.w, g.h = 0, 0
	}
	sn := a.snapshot()
	g.names, g.vals, g.keys = g.names[:0], g.vals[:0], g.keys[:0]
	// cihaz cihaz grupla; birden fazla cihaz varsa her grubun üstüne cihaz adı
	var order []string
	groups := map[string][]string{}
	for _, k := range a.cfg.TbKeys {
		id, _, _ := strings.Cut(k, "|")
		if _, ok := groups[id]; !ok {
			order = append(order, id)
		}
		groups[id] = append(groups[id], k)
	}
	for _, id := range order {
		if len(order) > 1 {
			hn := a.keyPC(groups[id][0])
			if hn == "" {
				hn = "Bilgisayar " + id
			}
			g.names, g.vals, g.keys = append(g.names, hn), append(g.vals, ""), append(g.keys, "")
		}
		for _, k := range groups[id] {
			g.names = append(g.names, a.keyName(k))
			g.vals = append(g.vals, a.tbOne(sn, k))
			g.keys = append(g.keys, k)
		}
	}
	px := 16 * pct(a.cfg.GameFont) * a.dpi() / 9600
	if px < 10 {
		px = 10
	}
	nf, bf := a.fontPx(px, 400), a.fontPx(px, 700)
	hdc := call(pGetDC, g.hwnd)
	nw, vw := 0, 0
	hw := 0
	for i := range g.names {
		if g.keys[i] == "" {
			hw = max(hw, measureText(hdc, bf, g.names[i]))
			continue
		}
		nw = max(nw, measureText(hdc, nf, g.names[i]))
		vw = max(vw, measureText(hdc, bf, g.vals[i]))
	}
	call(pReleaseDC, g.hwnd, hdc)
	rowH, pad, gap := px*14/10, px*7/10, px
	if hw > nw+gap+vw {
		nw = hw - gap - vw
	}
	w, h := pad*2+nw+gap+vw, pad*2+len(g.names)*rowH
	sw, sh := int(call(pGetSystemMetrics, 0)), int(call(pGetSystemMetrics, 1))
	mg := 16 * a.dpi() / 96
	x, y := mg, mg
	if a.cfg.GameCorner == 1 || a.cfg.GameCorner == 3 {
		x = sw - w - mg
	}
	if a.cfg.GameCorner == 2 || a.cfg.GameCorner == 3 {
		y = sh - h - mg
	}
	if a.cfg.GameFree {
		vx, vy := int(int32(call(pGetSystemMetrics, 76))), int(int32(call(pGetSystemMetrics, 77)))
		vw, vh := int(call(pGetSystemMetrics, 78)), int(call(pGetSystemMetrics, 79))
		if vw == 0 || vh == 0 {
			vx, vy, vw, vh = 0, 0, sw, sh
		}
		x = min(max(a.cfg.GameX, vx), vx+vw-w)
		y = min(max(a.cfg.GameY, vy), vy+vh-h)
	}
	g.x, g.y = x, y
	if w != g.w || h != g.h {
		rgn := call(pCreateRoundRectRgn, 0, 0, uintptr(w+1), uintptr(h+1), uintptr(pad), uintptr(pad))
		call(pSetWindowRgn, g.hwnd, rgn, 1)
	}
	g.w, g.h = w, h
	call(pSetWindowPos, g.hwnd, ^uintptr(0), i32(x), i32(y), uintptr(w), uintptr(h), 0x10|0x40)
	call(pInvalidateRect, g.hwnd, 0, 1)
}

func (a *App) gameProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			logCrash("gameProc", r, msg)
			ret = call(pDefWindowProcW, hwnd, msg, wp, lp)
		}
	}()
	g := &a.game
	switch msg {
	case 0x0014:
		return 1
	case 0x000F:
		var ps paintStruct
		hdc := call(pBeginPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
		defer call(pEndPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
		r := rect{0, 0, int32(g.w), int32(g.h)}
		call(pFillRect, hdc, uintptr(unsafe.Pointer(&r)), a.brush(rgb(0x14, 0x14, 0x14)))
		if g.unlocked { // taşıma modu: mavi çerçeve
			bw := int32(2 * a.dpi() / 96)
			for _, e := range []rect{{0, 0, r.right, bw}, {0, r.bottom - bw, r.right, r.bottom}, {0, 0, bw, r.bottom}, {r.right - bw, 0, r.right, r.bottom}} {
				e := e
				call(pFillRect, hdc, uintptr(unsafe.Pointer(&e)), a.brush(rgb(0x4f, 0xa3, 0xff)))
			}
		}
		call(pSetBkMode, hdc, transparent)
		px := 16 * pct(a.cfg.GameFont) * a.dpi() / 9600
		if px < 10 {
			px = 10
		}
		nf, bf := a.fontPx(px, 400), a.fontPx(px, 700)
		rowH, pad := px*14/10, px*7/10
		for i := range g.names {
			y := int32(pad + i*rowH)
			nr := rect{int32(pad), y, int32(g.w - pad), y + int32(rowH)}
			if i < len(g.keys) && g.keys[i] == "" { // cihaz başlığı
				if i > 0 {
					ln := rect{int32(pad), y + 1, int32(g.w - pad), y + 2}
					call(pFillRect, hdc, uintptr(unsafe.Pointer(&ln)), a.brush(rgb(0x3a, 0x3a, 0x3a)))
				}
				if u := utf16.Encode([]rune(g.names[i])); len(u) > 0 {
					call(pSelectObject, hdc, bf)
					call(pSetTextColor, hdc, uintptr(rgb(0x4f, 0xa3, 0xff)))
					call(pDrawTextW, hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&nr)), dtLeft|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)
				}
				continue
			}
			if u := utf16.Encode([]rune(g.names[i])); len(u) > 0 {
				call(pSelectObject, hdc, nf)
				call(pSetTextColor, hdc, uintptr(rgb(0xb4, 0xb4, 0xb4)))
				call(pDrawTextW, hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&nr)), dtLeft|dtVCenter|dtSingleLine|dtNoPrefix)
			}
			col := rgb(0xff, 0xff, 0xff)
			if i < len(g.keys) {
				k := g.keys[i]
				if hx := a.cfg.TbColor[k]; hx != "" {
					cr, cg, cb := ParseHex(hx)
					col = rgb(cr, cg, cb)
				}
			}
			if u := utf16.Encode([]rune(g.vals[i])); len(u) > 0 {
				call(pSelectObject, hdc, bf)
				call(pSetTextColor, hdc, uintptr(col))
				call(pDrawTextW, hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&nr)), dtRight|dtVCenter|dtSingleLine|dtNoPrefix)
			}
		}
		return 0
	case 0x0201: // sol tık: sürüklemeye başla (yalnızca kilit açıkken tıklama gelir)
		if g.unlocked {
			var pt point
			call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
			g.drag, g.dx, g.dy = true, pt.x-int32(g.x), pt.y-int32(g.y)
			call(pSetCapture, hwnd)
		}
		return 0
	case 0x0200:
		if g.drag {
			var pt point
			call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
			a.cfg.GameFree, a.cfg.GameX, a.cfg.GameY = true, int(pt.x-g.dx), int(pt.y-g.dy)
			a.gameRefresh()
		}
		return 0
	case 0x0202:
		if g.drag {
			g.drag = false
			call(pReleaseCapture)
			a.saveConfig()
		}
		return 0
	case 0x0205, 0x0203: // sağ tık veya çift tık: kilitle
		if g.unlocked {
			a.gameLock(true)
		}
		return 0
	}
	return call(pDefWindowProcW, hwnd, msg, wp, lp)
}

// gameLock: kilitliyken gösterge tıklamaları geçirir (oyunu engellemez); kilit açıkken sürüklenebilir.
func (a *App) gameLock(lock bool) {
	g := &a.game
	if !a.cfg.GameOn {
		a.toggleGame()
	}
	if g.hwnd == 0 {
		return
	}
	ex := call(pGetWindowLongPtrW, g.hwnd, i32(-20))
	if lock {
		ex |= 0x20
		a.saveConfig()
		a.flash("Oyun göstergesi kilitlendi", true)
	} else {
		ex &^= 0x20
		a.flash("Göstergeyi sürükle; bitince sağ tıkla veya çift tıkla → kilitle", true)
	}
	g.unlocked = !lock
	call(pSetWindowLongPtrW, g.hwnd, i32(-20), ex)
	call(pSetWindowPos, g.hwnd, ^uintptr(0), 0, 0, 0, 0, 0x13|0x20) // FRAMECHANGED
	call(pInvalidateRect, g.hwnd, 0, 1)
}

func (a *App) toggleGame() {
	if !a.cfg.GameOn && len(a.cfg.TbKeys) == 0 {
		a.showMain()
		a.box("Oyun üstü gösterge, görev çubuğuna eklediğin bilgileri gösterir.\n\nÖnce düzenleme ekranında bir sensörün + simgesinden \"Görev çubuğuna sayı olarak ekle\" seç.", 0x40)
		return
	}
	a.cfg.GameOn = !a.cfg.GameOn
	a.saveConfig()
	a.gameRefresh()
}

// ---------------------------------------------------------------- geçmiş grafiği penceresi
type histState struct {
	hwnd, cb uintptr
	reg      bool
	key      string
	rng      int
}

var histRanges = [3]struct {
	n    int
	text string
}{{360, "1 saat"}, {2160, "6 saat"}, {8640, "24 saat"}}

const (
	histW = 400
	histH = 230
)

func (a *App) histClose() {
	h := &a.hist2
	if h.hwnd == 0 {
		return
	}
	hw := h.hwnd
	h.hwnd = 0
	call(pReleaseCapture)
	call(pDestroyWindow, hw)
}

func (a *App) histShow(key string) {
	h := &a.hist2
	a.histClose()
	inst := call(pGetModuleHandleW, 0)
	cls := u16p("LHMPanelHist")
	if !h.reg {
		h.cb = syscall.NewCallback(a.histProc)
		wc := wndClassEx{lpfnWndProc: h.cb, hInstance: inst, hCursor: call(pLoadCursorW, 0, 32512), lpszClassName: cls}
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		call(pRegisterClassExW, uintptr(unsafe.Pointer(&wc)))
		h.reg = true
	}
	h.key = key
	dpi := a.dpi()
	w, hh := histW*dpi/96, histH*dpi/96
	t := &a.tb
	x, y := t.x, t.y-hh-6
	if t.hwnd == 0 || y < 0 {
		y = t.y + t.h + 6
	}
	sw, sh := int(call(pGetSystemMetrics, 0)), int(call(pGetSystemMetrics, 1))
	if x+w > sw {
		x = sw - w
	}
	if y+hh > sh {
		y = sh - hh
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	h.hwnd = call(pCreateWindowExW, 0x8|0x80|0x08000000, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16p("Geçmiş"))), 0x80800000, i32(x), i32(y), uintptr(w), uintptr(hh), 0, 0, inst, 0)
	if h.hwnd == 0 {
		return
	}
	call(pShowWindow, h.hwnd, 4)
	call(pSetCapture, h.hwnd)
}

func (a *App) histProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			logCrash("histProc", r, msg)
			ret = call(pDefWindowProcW, hwnd, msg, wp, lp)
		}
	}()
	h := &a.hist2
	switch msg {
	case 0x0014:
		return 1
	case 0x000F:
		a.histPaint(hwnd)
		return 0
	case 0x0201:
		var rc rect
		call(pGetClientRect, hwnd, uintptr(unsafe.Pointer(&rc)))
		x, y := int32(int16(lp&0xFFFF)), int32(int16((lp>>16)&0xFFFF))
		if x < 0 || y < 0 || x >= rc.right || y >= rc.bottom {
			a.histClose()
		} else {
			h.rng = (h.rng + 1) % len(histRanges)
			call(pInvalidateRect, hwnd, 0, 1)
		}
		return 0
	case 0x0204:
		a.histClose()
		return 0
	case 0x0215:
		if h.hwnd == hwnd {
			a.histClose()
		}
		return 0
	}
	return call(pDefWindowProcW, hwnd, msg, wp, lp)
}

func (a *App) histPaint(hwnd uintptr) {
	h := &a.hist2
	var ps paintStruct
	hdc := call(pBeginPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
	defer call(pEndPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
	var rc rect
	call(pGetClientRect, hwnd, uintptr(unsafe.Pointer(&rc)))
	W, H := int(rc.right), int(rc.bottom)
	call(pFillRect, hdc, uintptr(unsafe.Pointer(&rc)), a.brush(rgb(0x2b, 0x2b, 0x2b)))
	call(pSetBkMode, hdc, transparent)
	dpi := a.dpi()
	sc := func(v int) int { return v * dpi / 96 }
	pad := sc(12)
	text := func(s string, r rect, fl uintptr, font uintptr, col uint32) {
		u := utf16.Encode([]rune(s))
		if len(u) == 0 {
			return
		}
		call(pSelectObject, hdc, font)
		call(pSetTextColor, hdc, uintptr(col))
		call(pDrawTextW, hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&r)), fl|dtNoPrefix|dtSingleLine)
	}
	white, mute := rgb(0xf0, 0xf0, 0xf0), rgb(0x9a, 0xa0, 0xa6)
	text(a.keyName(h.key), rect{int32(pad), int32(pad), int32(W - pad), int32(pad + sc(22))}, dtLeft|dtVCenter|dtEndEllipsis, a.fontPx(sc(16), 700), white)
	s := a.ser[h.key]
	cur := "–"
	if sn := a.snapshot(); sn != nil && sn.idx != nil && sn.idx[h.key] != nil {
		cur = sn.idx[h.key].Value
	}
	stat := "Veri toplanıyor…"
	if s != nil && s.n > 0 {
		stat = fmt.Sprintf("Şimdi %s    Min %s    Maks %s    Ort %s   (bu oturum)", cur, numStr(s.min), numStr(s.max), numStr(s.sum/float64(s.n)))
	}
	text(stat, rect{int32(pad), int32(pad + sc(26)), int32(W - pad), int32(pad + sc(46))}, dtLeft|dtVCenter|dtEndEllipsis, a.fontPx(sc(13), 400), mute)
	gx, gy := pad+sc(34), pad+sc(54)
	gw, gh := W-gx-pad, H-gy-pad-sc(24)
	frame := rect{int32(gx), int32(gy), int32(gx + gw), int32(gy + gh)}
	call(pFillRect, hdc, uintptr(unsafe.Pointer(&frame)), a.brush(rgb(0x20, 0x20, 0x20)))
	rg := histRanges[h.rng]
	var pts []float32
	if s != nil {
		pts = s.pts
		if len(pts) > rg.n {
			pts = pts[len(pts)-rg.n:]
		}
	}
	if len(pts) >= 2 {
		lo, hi := float64(pts[0]), float64(pts[0])
		for _, v := range pts {
			lo, hi = math.Min(lo, float64(v)), math.Max(hi, float64(v))
		}
		if hi-lo < 1e-6 {
			hi, lo = hi+1, lo-1
		}
		span := hi - lo
		lo, hi = lo-span*.05, hi+span*.05
		poly := make([]point, len(pts))
		for i, v := range pts {
			poly[i] = point{int32(gx + i*gw/(len(pts)-1)), int32(gy + gh - int((float64(v)-lo)/(hi-lo)*float64(gh)))}
		}
		call(pSelectObject, hdc, a.penW(rgb(0x4f, 0xa3, 0xff), 2))
		call(pPolyline, hdc, uintptr(unsafe.Pointer(&poly[0])), uintptr(len(poly)))
		text(numStr(hi), rect{int32(pad), int32(gy), int32(gx - 3), int32(gy + sc(16))}, dtRight|dtVCenter, a.fontPx(sc(11), 400), mute)
		text(numStr(lo), rect{int32(pad), int32(gy + gh - sc(16)), int32(gx - 3), int32(gy + gh)}, dtRight|dtVCenter, a.fontPx(sc(11), 400), mute)
	} else {
		text("Grafik için biraz veri toplanması gerekiyor (10 sn'de bir örnek).", frame, dtCenter|dtVCenter, a.fontPx(sc(13), 400), mute)
	}
	text("Son "+rg.text+"  —  tıkla: aralığı değiştir", rect{int32(pad), int32(H - pad - sc(18)), int32(W - pad), int32(H - pad)}, dtLeft|dtVCenter, a.fontPx(sc(12), 400), mute)
}

// gameTick: veri yenilemesinde çağrılır; değerler değişmediyse çizim yapmaz.
func (a *App) gameTick() {
	g := &a.game
	if !a.cfg.GameOn || len(a.cfg.TbKeys) == 0 {
		if g.hwnd != 0 {
			a.gameDestroy()
		}
		return
	}
	if g.hwnd == 0 {
		a.gameRefresh()
		return
	}
	sn := a.snapshot()
	nv := make([]string, 0, len(a.cfg.TbKeys))
	for _, k := range a.cfg.TbKeys {
		nv = append(nv, a.tbOne(sn, k), a.keyName(k), a.keyPC(k)) // ad değişince de yenilensin
	}
	if sameStrs(nv, g.last) {
		return
	}
	g.last = nv
	a.gameRefresh()
}
