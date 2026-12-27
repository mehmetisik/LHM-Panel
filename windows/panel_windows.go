//go:build windows

package main

import (
	"math"
	"strings"
	"unsafe"
)

func (a *App) alignOffset(avail, used int) int {
	switch a.cfg.Align {
	case "center":
		return (avail - used) / 2
	case "right":
		return avail - used
	}
	return 0
}

// ---------------------------------------------------------------- panel içeriği
func (a *App) drawContent(p *painter, w, top int) int {
	cfg := a.cfg
	pl := p.p
	pad := p.e(1)
	availW := w - 2*pad
	origin := top - a.scrollY
	a.origin = origin
	if cfg.Design == "dash" {
		return a.drawDash(p, w, top)
	}
	y := pad
	note := func(s string) {
		a.cvBreak(p, w, top)
		r := rect{int32(pad * 2), int32(top + p.e(3)), int32(w - pad*2), int32(top + p.e(18))}
		p.text(s, r, dtCenter|dtWordBreak, a.fn.normal, pl.mute)
	}
	if len(cfg.Sources) == 0 {
		note("LHM Panel\n\nHenüz bir LibreHardwareMonitor adresi yok.\n\nÜstteki \"Düzenle\" → \"Bilgisayarlar\" bölümünden adres ekle (örn. 192.168.1.10:8085).")
		return 0
	}
	sn := a.snapshot()
	if sn == nil {
		note("Bağlanılıyor…")
		return 0
	}
	for _, addr := range sn.errAddrs {
		if cfg.Design == "cards" && (len(a.cv.last[addr]) > 0 || cfg.addrHidden(addr)) {
			continue // kartlarda bilgisayar adının yanında "bağlantı yok" yazar
		}
		a.cvBreak(p, w, top)
		p.text("! "+addr+": "+sn.errs[addr], rect{int32(pad), int32(origin + y), int32(w - pad), int32(origin + y + p.e(1.6))}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, a.fn.normal, pl.warm)
		y += p.e(1.6)
	}
	machines := Filter(cfg, sn.machines)
	empty := func() int {
		a.cvBreak(p, w, top)
		p.text("Gösterilecek veri yok.", rect{int32(pad), int32(origin + y), int32(w - pad), int32(origin + y + p.e(2))}, dtLeft|dtVCenter|dtSingleLine, a.fn.normal, pl.mute)
		return y + p.e(2) + pad
	}

	if cfg.Design == "simple" {
		items := SimpleItems(cfg, machines)
		if len(items) == 0 {
			return empty()
		}
		bw := p.e(40)
		if bw > availW {
			bw = availW
		}
		bh := p.e(.5)*2 + len(items)*p.e(rowEm)
		bx := pad + a.alignOffset(availW, bw)
		sy := origin + y
		p.round(rect{int32(bx), int32(sy), int32(bx + bw), int32(sy + bh)}, pl.card, pl.line, p.e(1.7), true)
		sv := call(pSaveDC, p.dc)
		call(pIntersectClipRect, p.dc, uintptr(bx+1), uintptr(sy+1), uintptr(bx+bw-1), uintptr(sy+bh-1))
		ry := sy + p.e(.5)
		for i, it := range items {
			if ry+p.e(rowEm) >= top && ry <= a.bbH {
				p.drawRow(it.Row, bx+p.e(.6), ry, bw-2*p.e(.6), i == len(items)-1, pl.card)
			}
			ry += p.e(rowEm)
		}
		call(pRestoreDC, p.dc, uintptr(^uintptr(0)))
		_ = sv
		return y + bh + pad
	}

	if y == pad {
		y = 0
	}
	if h := a.drawCards(p, w, top, sn, y); h >= 0 {
		return h
	}
	y = max(y, pad)
	return empty()
}

// ---------------------------------------------------------------- başlık çubuğu
func (a *App) drawHeader(p *painter, w int) int {
	cfg := a.cfg
	pl := p.p
	pad := p.e(.8)
	f := newFlow(a, p, pad, p.e(.4), w-2*pad)
	rowH := f.rowH
	cy := f.y + rowH/2
	x := f.x
	dot := pl.mute
	if sn := a.snapshot(); sn != nil {
		switch {
		case len(sn.errAddrs) == 0:
			dot = pl.ok
		case len(sn.errAddrs) >= sn.nSrc:
			dot = pl.hot
		default:
			dot = pl.warm
		}
	}
	d := p.e(.65)
	call(pSelectObject, p.dc, a.brush(dot))
	call(pSelectObject, p.dc, call(pGetStockObject, 8))
	call(pEllipse, p.dc, uintptr(x), uintptr(cy-d/2), uintptr(x+d), uintptr(cy+d/2))
	x += d + p.e(.6)
	t := a.title()
	tw := p.measure(t, a.fn.header)
	p.text(t, rect{int32(x), int32(f.y), int32(x + tw + 4), int32(f.y + rowH)}, dtLeft|dtVCenter|dtSingleLine, a.fn.header, pl.text)
	x += tw + p.e(.6)
	// ☰ düğmesi: sağdaki butonları gizler / gösterir
	hb := rect{int32(x), int32(f.y), int32(x + rowH), int32(f.y + rowH)}
	bgc := pl.card
	if cfg.HideBar {
		bgc = mix(pl.card, uint8(pl.acc), uint8(pl.acc>>8), uint8(pl.acc>>16), .22)
	}
	p.round(hb, bgc, pl.line, p.e(.6), true)
	for i := -1; i <= 1; i++ {
		ly := f.y + rowH/2 + i*p.e(.38)
		p.fill(rect{int32(x + p.e(.55)), int32(ly), int32(x + rowH - p.e(.55)), int32(ly + 2)}, pl.text)
	}
	a.addHit(hb, func(int, int) { cfg.HideBar = !cfg.HideBar; a.touch(); a.invalidate() })
	x += rowH + p.e(.5)
	if sn := a.snapshot(); sn != nil {
		ts := sn.when.Format("15:04:05")
		p.text(ts, rect{int32(x), int32(f.y), int32(x + p.measure(ts, a.fn.small) + 4), int32(f.y + rowH)}, dtLeft|dtVCenter|dtSingleLine, a.fn.small, pl.mute)
		x += p.measure(ts, a.fn.small) + p.e(1)
	}
	f.x = x
	if !cfg.HideBar {
		f.btn("Panel", a.mode == "panel", func() { a.setMode("panel") })
		f.btn("Düzenle", a.mode == "edit", func() { a.setMode("edit") })
		if a.mode == "panel" && cfg.Design == "dash" {
			f.sep()
			f.btn("Tasarım: Dashboard", true, func() { a.toggleDesign() })
		} else if a.mode == "panel" {
			f.sep()
			if cfg.Design == "simple" {
				f.btn("Sol", cfg.Align == "left", func() { cfg.Align = "left"; a.touch(); a.invalidate() })
				f.btn("Orta", cfg.Align == "center", func() { cfg.Align = "center"; a.touch(); a.invalidate() })
				f.btn("Sağ", cfg.Align == "right", func() { cfg.Align = "right"; a.touch(); a.invalidate() })
			} else {
				for _, v := range cardViews {
					f.btn(v[1], cfg.CardView == v[0], func() { a.setCardView(v[0]) })
				}
			}
			f.sep()
			f.btn("A-", false, func() { a.setScale(cfg.Scale - .1) })
			f.btn(itoa(int(math.Round(cfg.Scale*100)))+"%", false, func() { a.setScale(1) })
			f.btn("A+", false, func() { a.setScale(cfg.Scale + .1) })
			f.sep()
			if cfg.Design == "simple" {
				f.btn("Min/Max", cfg.ShowMinMax, func() { cfg.ShowMinMax = !cfg.ShowMinMax; a.touch(); a.invalidate() })
			}
			ds := "Tasarım: Kart"
			switch cfg.Design {
			case "simple":
				ds = "Tasarım: Basit"
			case "dash":
				ds = "Tasarım: Dashboard"
			}
			f.btn(ds, cfg.Design != "cards", func() { a.toggleDesign() })
			f.btn("Çubuk", cfg.ShowBars, func() { cfg.ShowBars = !cfg.ShowBars; a.touch(); a.invalidate() })
		}
		f.sep()
		tn := "Açık tema"
		if cfg.Light() {
			tn = "Koyu tema"
		}
		f.btn(tn, false, func() {
			if cfg.Light() {
				cfg.Theme = "dark"
			} else {
				cfg.Theme = "light"
			}
			a.touch()
			a.invalidate()
		})
	}
	bottom := f.bottom() + p.e(.4)
	p.fill(rect{0, int32(bottom), int32(w), int32(bottom + 1)}, pl.line)
	return bottom + 1
}

// ---------------------------------------------------------------- çizim
func (a *App) paint() {
	var ps paintStruct
	hdc := call(pBeginPaint, a.hwnd, uintptr(unsafe.Pointer(&ps)))
	defer call(pEndPaint, a.hwnd, uintptr(unsafe.Pointer(&ps)))
	var rc rect
	call(pGetClientRect, a.hwnd, uintptr(unsafe.Pointer(&rc)))
	w, h := int(rc.right), int(rc.bottom)
	if w <= 0 || h <= 0 {
		return
	}
	if a.bbDC == 0 || a.bbW != w || a.bbH != h {
		a.freeBackbuffer()
		a.bbDC = call(pCreateCompatibleDC, hdc)
		a.bbBmp = a.makeDIB(hdc, w, h)
		if a.bbBmp == 0 {
			a.bbBmp = call(pCreateCompatibleBitmap, hdc, uintptr(w), uintptr(h))
		}
		a.bbOld = call(pSelectObject, a.bbDC, a.bbBmp)
		a.bbW, a.bbH = w, h
		call(pSetBkMode, a.bbDC, transparent)
	}
	a.render(w, h)
	call(pBitBlt, hdc, 0, 0, uintptr(w), uintptr(h), a.bbDC, 0, 0, srcCopy)
	a.finishEdits()
	if m := a.maxScroll(); a.scrollY > m {
		a.scrollY = m
		a.invalidate()
	}
}

// render: pencerenin içeriğini tampona (bbDC) çizer
func (a *App) render(w, h int) {
	a.ensureFonts()
	pal := darkPal
	if a.cfg.Light() {
		pal = lightPal
	}
	if a.cfg.Design == "dash" && !a.cfg.Light() {
		pal.bg, pal.card, pal.line = rgb(0x26, 0x26, 0x26), rgb(0x1c, 0x1c, 0x1c), rgb(0x4a, 0x4a, 0x4a)
	}
	if a.cfg.Design == "cards" && !a.cfg.Light() { // Android uygulamasının renkleri
		pal.bg, pal.card, pal.line = rgb(0x0e, 0x11, 0x14), rgb(0x17, 0x1b, 0x20), rgb(0x22, 0x27, 0x2e)
		pal.text, pal.mute, pal.acc = rgb(0xe8, 0xeb, 0xef), rgb(0x8e, 0x97, 0xa3), rgb(0x5a, 0xa9, 0xff)
	}
	a.pal = pal
	a.hits = a.hits[:0]
	a.clipOn = false
	for k := range a.edSeen {
		delete(a.edSeen, k)
	}
	p := &painter{a: a, dc: a.bbDC, p: pal, em: a.emPx()}
	a.cv.keep = a.cv.frameOK && a.mode == "panel" && a.cfg.Design == "cards"
	a.cv.frameOK = false
	var top int
	if a.cv.keep { // başlık (saat) yenilenir, kartlardan yalnızca değişenler çizilir
		p.fill(rect{0, 0, int32(w), int32(a.cv.frame.top)}, pal.bg)
		if top = a.drawHeader(p, w); top != a.cv.frame.top {
			a.cv.keep, a.hits = false, a.hits[:0]
		}
	}
	if !a.cv.keep {
		p.fill(rect{0, 0, int32(w), int32(h)}, pal.bg)
		top = a.drawHeader(p, w)
	}
	if a.mode == "edit" {
		top = a.drawToolbar(p, w, top)
	}
	a.viewH = h - top
	sv := call(pSaveDC, a.bbDC)
	call(pIntersectClipRect, a.bbDC, 0, uintptr(top), uintptr(w), uintptr(h))
	a.clip, a.clipOn = rect{0, int32(top), int32(w), int32(h)}, true
	if a.mode == "edit" {
		a.contentH = a.drawEditBody(p, w, top)
	} else {
		a.contentH = a.drawContent(p, w, top)
	}
	a.clipOn = false
	call(pRestoreDC, a.bbDC, uintptr(^uintptr(0)))
	_ = sv
	if a.contentH > a.viewH && a.viewH > 0 {
		th := a.viewH * a.viewH / a.contentH
		if th < p.e(2) {
			th = p.e(2)
		}
		maxS := a.contentH - a.viewH
		ty := top + (a.viewH-th)*a.scrollY/maxS
		bw := p.e(.5)
		p.round(rect{int32(w - bw - 2), int32(ty), int32(w - 2), int32(ty + th)}, mix(pal.bg, uint8(pal.mute), uint8(pal.mute>>8), uint8(pal.mute>>16), .55), 0, bw, false)
	}
}

// ---------------------------------------------------------------- pencere
func (a *App) wndProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			logCrash("wndProc", r, msg)
			ret = call(pDefWindowProcW, hwnd, msg, wp, lp)
		}
	}()
	return a.wndProc0(hwnd, msg, wp, lp)
}

func (a *App) wndProc0(hwnd, msg, wp, lp uintptr) uintptr {
	if msg != 0x0113 && msg != 0x0200 && msg != 0x0084 && msg != 0x0020 {
		setLastMsg(msg)
	}
	switch msg {
	case 0x0010:
		logNote("WM_CLOSE alındı (pencere kapatma isteği)")
	case 0x0011:
		logNote("WM_QUERYENDSESSION (Windows kapanıyor / oturum kapanıyor)")
	case 0x0016:
		logNote("WM_ENDSESSION")
		a.saveTot()
	}
	switch msg {
	case wmCreate:
		a.hwnd = hwnd
		a.createEdits()
		a.setInterval()
		return 0
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		a.paint()
		return 0
	case wmSize:
		if wp == 1 { // simge durumu: bellek boşalt
			a.freeBackbuffer()
			debugFree()
		} else {
			a.invalidate()
		}
		return 0
	case wmDpiChanged:
		a.invalidate()
		return 0
	case wmTimer:
		switch wp {
		case 1:
			if (call(pIsIconic, hwnd) == 0 && !a.hidden) || a.cfg.TbOn { // simge durumundayken ağ/CPU harcama
				a.startFetch()
			}
			if a.mode == "edit" && a.view == "src" && !a.hidden {
				a.probeDevices()
			}
		case 2:
			call(pKillTimer, hwnd, 2)
			a.saveConfig()
			a.gameTick() // adlandırma vb. oyun göstergesine hemen yansısın
		case 3:
			call(pKillTimer, hwnd, 3)
			a.msg = ""
			a.invalidate()
		}
		return 0
	case wmData:
		a.applyLabels(a.snapshot())
		sn := a.snapshot()
		a.cvData(sn)
		a.record(sn)
		a.recordSeries(sn)
		a.rememberPCs()
		a.writeLog(sn)
		a.autoBackup()
		a.tbTick()   // yalnızca değer değiştiyse yeniden çizer
		a.gameTick() // aynı şekilde
		if a.hist2.hwnd != 0 {
			call(pInvalidateRect, a.hist2.hwnd, 0, 1)
		}
		if !a.hidden && call(pIsIconic, hwnd) == 0 {
			a.invalidate()
		}
		return 0
	case wmTray:
		a.trayEvent(lp)
		return 0
	case wmShowMe:
		a.showMain()
		return 0
	case wmProbe:
		a.invalidate()
		return 0
	case wmScan:
		a.scanDone()
		return 0
	case 0x0312: // WM_HOTKEY
		a.toggleGame()
		return 0
	case wmMouseWheel:
		d := int(int16(uint16(wp >> 16)))
		if wp&0x8 != 0 { // Ctrl + tekerlek: yakınlaştır
			if d > 0 {
				a.setScale(a.cfg.Scale + .1)
			} else {
				a.setScale(a.cfg.Scale - .1)
			}
			return 0
		}
		a.closeOverlay()
		a.scrollBy(-d * int(a.emPx()*5) / 120)
		return 0
	case wmLButtonDown:
		a.mouseDown(lp, false)
		return 0
	case wmLButtonDbl:
		a.mouseDown(lp, true)
		return 0
	case wmMouseMove:
		if a.drag != nil {
			a.drag.move(int(int16(lp)), int(int16(lp>>16)))
		}
		return 0
	case wmLButtonUp, wmCaptureChanged:
		a.endDrag()
		return 0
	case wmSetCursor:
		if uint16(lp) == 1 && a.setCursor() {
			return 1
		}
	case wmCommand:
		a.onCommand(wp, lp)
		return 0
	case wmCtlColorEdit:
		return a.editColors(wp)
	case wmRButtonUp:
		if it := a.cvAt(int(int16(lp)), int(int16(lp>>16))); it != nil {
			a.cardMenu(*it)
		} else {
			a.menu()
		}
		return 0
	case wmChar:
		if a.mode != "panel" {
			return 0
		}
		cfg := a.cfg
		switch wp {
		case '+', '=':
			a.setScale(cfg.Scale + .1)
		case '-':
			a.setScale(cfg.Scale - .1)
		case '0':
			a.setScale(1)
		case 'm', 'M':
			cfg.ShowMinMax = !cfg.ShowMinMax
			a.touch()
			a.invalidate()
		case 'b', 'B':
			cfg.ShowBars = !cfg.ShowBars
			a.touch()
			a.invalidate()
		case 't', 'T':
			a.toggleDesign()
		case 'h', 'H':
			cfg.HideBar = !cfg.HideBar
			a.touch()
			a.invalidate()
		case 'v', 'V':
			if cfg.Design == "cards" {
				a.nextCardView()
			}
		}
		return 0
	case wmKeyDown:
		page := a.viewH * 9 / 10
		switch wp {
		case 0x74: // F5
			a.startFetch()
		case 0x78: // F9: çerçevesiz mod
			a.toggleFrameless()
		case 0x7A: // F11
			a.toggleFullscreen()
		case 0x1B: // Esc
			if a.cv.swap != "" {
				a.cv.swap = ""
				a.invalidate()
			} else if a.full {
				a.toggleFullscreen()
			}
		case 0x26:
			a.scrollBy(-int(a.emPx() * 3))
		case 0x28:
			a.scrollBy(int(a.emPx() * 3))
		case 0x21:
			a.scrollBy(-page)
		case 0x22:
			a.scrollBy(page)
		case 0x24:
			a.scrollBy(-1 << 30)
		case 0x23:
			a.scrollBy(1 << 30)
		}
		return 0
	case wmDestroy:
		if !a.full && call(pIsIconic, hwnd) == 0 {
			var r rect
			call(pGetWindowRect, hwnd, uintptr(unsafe.Pointer(&r)))
			a.cfg.Win = &WinState{X: int(r.left), Y: int(r.top), W: int(r.right - r.left), H: int(r.bottom - r.top)}
		}
		a.saveConfig()
		a.saveTot()
		logNote("kapanış (WM_DESTROY)")
		call(pKillTimer, hwnd, 1)
		a.trayRemove()
		a.tbDestroy()
		a.gameDestroy()
		a.histClose()
		call(pPostQuitMessage, 0)
		return 0
	}
	if a.taskbarMsg != 0 && msg == uintptr(a.taskbarMsg) { // gezgin yeniden başladı
		if a.hidden {
			a.trayAdd()
		}
		a.tbRefresh()
		return 0
	}
	return call(pDefWindowProcW, hwnd, msg, wp, lp)
}

var _ = strings.TrimSpace
