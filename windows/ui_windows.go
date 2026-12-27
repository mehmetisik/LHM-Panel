//go:build windows

package main

import (
	"encoding/json"
	"math"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	wmMouseMove      = 0x0200
	wmLButtonDown    = 0x0201
	wmLButtonUp      = 0x0202
	wmLButtonDbl     = 0x0203
	wmCaptureChanged = 0x0215
	wmSetCursor      = 0x0020
	wmCommand        = 0x0111
	wmCtlColorEdit   = 0x0133
)

func itoa(i int) string { return strconv.Itoa(i) }
func debugFree()        { debug.FreeOSMemory() }
func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// ---------------------------------------------------------------- tıklama bölgeleri
type hit struct {
	r    rect
	down func(x, y int)
	dbl  func()
	cur  uintptr
}
type dragState struct {
	move func(x, y int)
	up   func()
}
type overlay struct {
	kind string // ren | addr
	key  string
	idx  int
	orig string
}

func ptIn(r rect, x, y int) bool {
	return x >= int(r.left) && x < int(r.right) && y >= int(r.top) && y < int(r.bottom)
}

func (a *App) addHit(r rect, down func(x, y int)) *hit {
	if a.clipOn {
		if r.top < a.clip.top {
			r.top = a.clip.top
		}
		if r.bottom > a.clip.bottom {
			r.bottom = a.clip.bottom
		}
		if r.left < a.clip.left {
			r.left = a.clip.left
		}
		if r.right > a.clip.right {
			r.right = a.clip.right
		}
		if r.top >= r.bottom || r.left >= r.right {
			return &hit{}
		}
	}
	a.hits = append(a.hits, hit{r: r, down: down})
	return &a.hits[len(a.hits)-1]
}

func (a *App) mouseDown(lp uintptr, dbl bool) {
	x, y := int(int16(lp)), int(int16(lp>>16))
	call(pSetFocus, a.hwnd)
	for i := len(a.hits) - 1; i >= 0; i-- {
		h := a.hits[i]
		if !ptIn(h.r, x, y) {
			continue
		}
		if dbl && h.dbl != nil {
			h.dbl()
			return
		}
		if h.down != nil {
			h.down(x, y)
			if a.drag != nil {
				call(pSetCapture, a.hwnd)
			}
		}
		return
	}
	if a.cfg.Frameless && !a.full && !dbl { // çerçevesizken boş alandan sürükleyerek taşı
		call(pReleaseCapture)
		call(pSendMessageW, a.hwnd, 0x00A1, 2, 0) // WM_NCLBUTTONDOWN, HTCAPTION
	}
}

// Başlık çubuğunu (simge durumu / kapat düğmeleri dahil) gizler / geri getirir.
func (a *App) applyFrame() {
	if a.full {
		return
	}
	st := call(pGetWindowLongPtrW, a.hwnd, i32(gwlStyle))
	const bars = 0x00C00000 | 0x00080000 | 0x00020000 | 0x00010000 // CAPTION|SYSMENU|MINIMIZEBOX|MAXIMIZEBOX
	if a.cfg.Frameless {
		st &^= bars
	} else {
		st |= bars
	}
	call(pSetWindowLongPtrW, a.hwnd, i32(gwlStyle), st)
	call(pSetWindowPos, a.hwnd, 0, 0, 0, 0, 0, 0x37) // NOMOVE|NOSIZE|NOZORDER|NOACTIVATE|FRAMECHANGED
	a.invalidate()
}

func (a *App) toggleFrameless() {
	if a.full {
		return
	}
	a.cfg.Frameless = !a.cfg.Frameless
	a.applyFrame()
	a.saveConfig()
}

func (a *App) endDrag() {
	d := a.drag
	if d == nil {
		return
	}
	a.drag = nil
	call(pReleaseCapture)
	if d.up != nil {
		d.up()
	}
}

func (a *App) setCursor() bool {
	var pt point
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pScreenToClient, a.hwnd, uintptr(unsafe.Pointer(&pt)))
	x, y := int(pt.x), int(pt.y)
	for i := len(a.hits) - 1; i >= 0; i-- {
		h := a.hits[i]
		if ptIn(h.r, x, y) {
			c := h.cur
			if c == 0 && h.down != nil {
				c = 32649 // el
			}
			if c == 0 {
				return false
			}
			call(pSetCursor, call(pLoadCursorW, 0, c))
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- ek çizim yardımcıları
func rgbOf(c uint32) (uint8, uint8, uint8) { return uint8(c), uint8(c >> 8), uint8(c >> 16) }
func mixc(bg, fg uint32, a float64) uint32 {
	r, g, b := rgbOf(fg)
	return mix(bg, r, g, b, a)
}

func (p *painter) frame(r rect, c uint32, rad int) {
	call(pSelectObject, p.dc, call(pGetStockObject, 5)) // NULL_BRUSH
	call(pSelectObject, p.dc, p.a.pen(c))
	call(pRoundRect, p.dc, uintptr(r.left), uintptr(r.top), uintptr(r.right), uintptr(r.bottom), uintptr(rad), uintptr(rad))
}

// dir: 0 yukarı, 1 aşağı, 2 sola, 3 sağa
func (p *painter) tri(cx, cy, s, dir int, c uint32) {
	var pts [3]point
	h := s / 2
	switch dir {
	case 0:
		pts = [3]point{{int32(cx - s), int32(cy + h)}, {int32(cx + s), int32(cy + h)}, {int32(cx), int32(cy - h)}}
	case 1:
		pts = [3]point{{int32(cx - s), int32(cy - h)}, {int32(cx + s), int32(cy - h)}, {int32(cx), int32(cy + h)}}
	case 2:
		pts = [3]point{{int32(cx + h), int32(cy - s)}, {int32(cx + h), int32(cy + s)}, {int32(cx - h), int32(cy)}}
	default:
		pts = [3]point{{int32(cx - h), int32(cy - s)}, {int32(cx - h), int32(cy + s)}, {int32(cx + h), int32(cy)}}
	}
	call(pSelectObject, p.dc, p.a.brush(c))
	call(pSelectObject, p.dc, call(pGetStockObject, 8))
	call(pPolygon, p.dc, uintptr(unsafe.Pointer(&pts[0])), 3)
}

func (p *painter) checkbox(r rect, on bool) {
	pl := p.p
	if on {
		p.round(r, pl.acc, pl.acc, p.e(.3), true)
		in := p.e(.28)
		p.round(rect{r.left + int32(in), r.top + int32(in), r.right - int32(in), r.bottom - int32(in)}, mixc(pl.acc, 0xffffff, .85), 0, p.e(.15), false)
	} else {
		p.round(r, pl.card, pl.mute, p.e(.3), true)
	}
}

// ---------------------------------------------------------------- akış (satır sarmalı) yerleşimi
type flow struct {
	a                    *App
	p                    *painter
	x0, x, y, w, rowH, g int
}

func newFlow(a *App, p *painter, x0, y, w int) *flow {
	return &flow{a: a, p: p, x0: x0, x: x0, y: y, w: w, rowH: p.e(2.0), g: p.e(.45)}
}
func (f *flow) at(wd int) (int, int) {
	if f.x+wd > f.x0+f.w && f.x > f.x0 {
		f.nl()
	}
	x := f.x
	f.x += wd + f.g
	return x, f.y
}
func (f *flow) nl()         { f.x = f.x0; f.y += f.rowH + f.g }
func (f *flow) sep()        { f.x += f.p.e(.7) }
func (f *flow) bottom() int { return f.y + f.rowH }

func (f *flow) btn(label string, on bool, fn func()) {
	p, pl := f.p, f.p.p
	wd := p.measure(label, f.a.fn.normal) + p.e(1.5)
	x, y := f.at(wd)
	r := rect{int32(x), int32(y), int32(x + wd), int32(y + f.rowH)}
	bg, ln, tc := pl.card, pl.line, pl.text
	if on {
		bg, ln, tc = mixc(pl.card, pl.acc, .22), pl.acc, pl.acc
	}
	p.round(r, bg, ln, p.e(.6), true)
	p.text(label, r, dtCenter|dtVCenter|dtSingleLine, f.a.fn.normal, tc)
	f.a.addHit(r, func(int, int) { fn() })
}

func (f *flow) check(label string, on bool, fn func()) {
	p, pl := f.p, f.p.p
	bs := p.e(1.15)
	tw := p.measure(label, f.a.fn.normal)
	wd := bs + p.e(.5) + tw + p.e(.3)
	x, y := f.at(wd)
	r := rect{int32(x), int32(y), int32(x + wd), int32(y + f.rowH)}
	by := y + (f.rowH-bs)/2
	p.checkbox(rect{int32(x), int32(by), int32(x + bs), int32(by + bs)}, on)
	p.text(label, rect{int32(x + bs + p.e(.5)), int32(y), int32(x + wd), int32(y + f.rowH)}, dtLeft|dtVCenter|dtSingleLine, f.a.fn.normal, pl.text)
	f.a.addHit(r, func(int, int) { fn() })
}

func (f *flow) label(s string, c uint32) {
	wd := f.p.measure(s, f.a.fn.normal) + f.p.e(.2)
	x, y := f.at(wd)
	f.p.text(s, rect{int32(x), int32(y), int32(x + wd), int32(y + f.rowH)}, dtLeft|dtVCenter|dtSingleLine, f.a.fn.normal, c)
}

func (f *flow) edit(h uintptr, wd int) {
	p, pl := f.p, f.p.p
	x, y := f.at(wd)
	r := rect{int32(x), int32(y), int32(x + wd), int32(y + f.rowH)}
	p.round(r, pl.card, pl.line, p.e(.6), true)
	eh := p.e(1.4)
	f.a.placeEdit(h, rect{int32(x + p.e(.6)), int32(y + (f.rowH-eh)/2), int32(x + wd - p.e(.6)), int32(y + (f.rowH+eh)/2)})
}

func (f *flow) slider(val, lo, hi float64, wd int, set func(float64)) {
	p, pl := f.p, f.p.p
	x, y := f.at(wd)
	cy := y + f.rowH/2
	tr := rect{int32(x), int32(cy - 2), int32(x + wd), int32(cy + 2)}
	p.round(tr, pl.line, 0, 4, false)
	fr := (val - lo) / (hi - lo)
	kx := x + int(fr*float64(wd))
	p.round(rect{int32(x), int32(cy - 2), int32(kx), int32(cy + 2)}, pl.acc, 0, 4, false)
	kr := p.e(.55)
	p.round(rect{int32(kx - kr), int32(cy - kr), int32(kx + kr), int32(cy + kr)}, pl.acc, pl.card, kr*2, true)
	h := f.a.addHit(rect{int32(x - kr), int32(y), int32(x + wd + kr), int32(y + f.rowH)}, func(mx, my int) {
		upd := func(px int) {
			v := lo + float64(px-x)/float64(wd)*(hi-lo)
			set(math.Round(math.Max(lo, math.Min(hi, v))))
			f.a.invalidate()
		}
		upd(mx)
		f.a.drag = &dragState{move: func(px, py int) { upd(px) }, up: func() { f.a.touch() }}
	})
	h.cur = 32649
}

// ---------------------------------------------------------------- yardımcılar
func (a *App) touch() { call(pSetTimer, a.hwnd, 2, 500, 0) }

func (a *App) flash(s string, ok bool) {
	a.msg, a.msgOK = s, ok
	call(pSetTimer, a.hwnd, 3, 2500, 0)
	a.invalidate()
}

func (a *App) setMode(m string) {
	a.closeOverlay()
	a.mode = m
	a.scrollY = 0
	a.syncEdits()
	a.invalidate()
}
func (a *App) setView(v string) {
	a.closeOverlay()
	a.view = v
	a.scrollY = 0
	a.invalidate()
}

func (a *App) exportJSON() string {
	c := *a.cfg
	c.Topmost, c.Win, c.Theme = false, nil, ""
	b, _ := json.MarshalIndent(&c, "", "  ")
	return string(b)
}

func (a *App) setClipboardText(s string) bool {
	if call(pOpenClipboard, a.hwnd) == 0 {
		return false
	}
	defer call(pCloseClipboard)
	call(pEmptyClipboard)
	u := utf16.Encode([]rune(s))
	u = append(u, 0)
	h := call(pGlobalAlloc, 0x2, uintptr(len(u)*2))
	if h == 0 {
		return false
	}
	ptr := call(pGlobalLock, h)
	if ptr == 0 {
		return false
	}
	dst := unsafe.Slice((*uint16)(unsafe.Add(unsafe.Pointer(nil), ptr)), len(u))
	copy(dst, u)
	call(pGlobalUnlock, h)
	return call(pSetClipboardData, 13, h) != 0
}

type chooseColor struct {
	lStructSize    uint32
	hwndOwner      uintptr
	hInstance      uintptr
	rgbResult      uint32
	lpCustColors   uintptr
	flags          uint32
	lCustData      uintptr
	lpfnHook       uintptr
	lpTemplateName uintptr
}

// custColors: renk seçicinin "özel renkler" dizisi. Global olmalı: adresi struct içinde
// uintptr olarak verildiği için yığında dursa, renk penceresi açıkken yığın taşınınca
// Windows eski adrese yazardı. Global değişken hiç taşınmaz (ve özel renkler hatırlanır).
var custColors [16]uint32

func (a *App) pickBarColor() {
	r, g, b := ParseHex(a.cfg.BarColor)
	cc := chooseColor{hwndOwner: a.hwnd, rgbResult: rgb(r, g, b), lpCustColors: uintptr(unsafe.Pointer(&custColors[0])), flags: 0x3}
	cc.lStructSize = uint32(unsafe.Sizeof(cc))
	if call(pChooseColorW, uintptr(unsafe.Pointer(&cc))) != 0 {
		c := cc.rgbResult
		a.cfg.BarColor = "#" + hex2(uint8(c)) + hex2(uint8(c>>8)) + hex2(uint8(c>>16))
		a.touch()
		a.invalidate()
	}
}
func hex2(v uint8) string {
	const d = "0123456789abcdef"
	return string([]byte{d[v>>4], d[v&15]})
}

// ---------------------------------------------------------------- bilgisayar listesi
func (a *App) addSource() {
	used := map[string]bool{}
	for _, s := range a.cfg.Sources {
		used[s.ID] = true
	}
	id := 1
	for used[itoa(id)] {
		id++
	}
	a.cfg.Sources = append(a.cfg.Sources, Source{ID: itoa(id), Addr: ""})
	a.view = "src"
	a.touch()
	a.beginOverlay("addr", "", len(a.cfg.Sources)-1, "")
	a.invalidate()
}

func (a *App) removeSource(i int) {
	cfg := a.cfg
	if i < 0 || i >= len(cfg.Sources) {
		return
	}
	a.closeOverlay()
	src := cfg.Sources[i]
	a.stashSource(src) // ayarlar silinmez, kayıtlı listede saklanır
	cfg.Sources = append(cfg.Sources[:i], cfg.Sources[i+1:]...)
	a.mu.Lock()
	a.snap = nil
	a.mu.Unlock()
	a.saveConfig()
	a.probeAt = time.Time{} // çevrimiçi durumu hemen yenilensin
	a.tbRefresh()           // görev çubuğundaki ve oyun üstü değerler de kalkar
	a.gameRefresh()
	a.startFetch()
	a.invalidate()
}

func (a *App) disconnectAddr(addr string) {
	for i, s := range a.cfg.Sources {
		if strings.EqualFold(strings.TrimSpace(s.Addr), strings.TrimSpace(addr)) {
			a.removeSource(i)
			a.flash("Bağlantı kesildi — ayarlar saklandı", true)
			return
		}
	}
}

// ---------------------------------------------------------------- yerel metin kutuları
func getText(h uintptr) string {
	n := int(call(pGetWindowTextLength, h))
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	call(pGetWindowTextW, h, uintptr(unsafe.Pointer(&buf[0])), uintptr(n+1))
	return string(utf16.Decode(buf[:n]))
}
func (a *App) setText(h uintptr, s string) {
	a.noEn = true
	call(pSetWindowTextW, h, uintptr(unsafe.Pointer(u16p(s))))
	a.noEn = false
}

func (a *App) createEdits() {
	inst := call(pGetModuleHandleW, 0)
	cb := syscall.NewCallback(a.editProc)
	mk := func() uintptr {
		h := call(pCreateWindowExW, 0, uintptr(unsafe.Pointer(u16p("EDIT"))), 0, 0x40000000|0x80, 0, 0, 10, 10, a.hwnd, 0, inst, 0)
		old := call(pSetWindowLongPtrW, h, i32(-4), cb)
		if a.subOrig == 0 {
			a.subOrig = old
		}
		return h
	}
	a.edTitle, a.edSearch, a.edInterval, a.edOv = mk(), mk(), mk(), mk()
	a.syncEdits()
}

func (a *App) editProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			logCrash("editProc", r, msg)
			ret = 0
		}
	}()
	return a.editProc0(hwnd, msg, wp, lp)
}

func (a *App) editProc0(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmKeyDown:
		if wp == 0x0D || wp == 0x1B {
			call(pSetFocus, a.hwnd)
			return 0
		}
	case wmChar:
		if wp == 0x0D || wp == 0x1B {
			return 0
		}
	}
	return call(pCallWindowProcW, a.subOrig, hwnd, msg, wp, lp)
}

func (a *App) syncEdits() {
	if a.edTitle == 0 {
		return
	}
	a.setText(a.edTitle, a.cfg.Title)
	a.setText(a.edInterval, strconv.FormatFloat(a.cfg.Interval, 'f', -1, 64))
}

func (a *App) placeEdit(h uintptr, r rect) {
	a.edSeen[h] = true
	if a.edRect[h] != r || !a.edShown[h] {
		call(pSetWindowPos, h, 0, i32(int(r.left)), i32(int(r.top)), i32(int(r.right-r.left)), i32(int(r.bottom-r.top)), 0x0014|0x0040)
		a.edRect[h], a.edShown[h] = r, true
	}
}

func (a *App) finishEdits() {
	for _, h := range []uintptr{a.edTitle, a.edSearch, a.edInterval, a.edOv} {
		if !a.edSeen[h] && a.edShown[h] {
			call(pShowWindow, h, 0)
			a.edShown[h] = false
		}
	}
	if a.ovFocus && a.edShown[a.edOv] {
		a.ovFocus = false
		call(pSetFocus, a.edOv)
		call(pSendMessageW, a.edOv, 0x00B1, 0, ^uintptr(0)) // EM_SETSEL(0,-1)
	}
}

func (a *App) editColors(hdc uintptr) uintptr {
	pl := a.pal
	call(pSetTextColor, hdc, uintptr(pl.text))
	call(pSetBkColor, hdc, uintptr(pl.card))
	if a.edBrush == 0 || a.edBrushCol != pl.card {
		if a.edBrush != 0 {
			call(pDeleteObject, a.edBrush)
		}
		a.edBrush, a.edBrushCol = call(pCreateSolidBrush, uintptr(pl.card)), pl.card
	}
	return a.edBrush
}

func (a *App) beginOverlay(kind, key string, idx int, text string) {
	a.ov = &overlay{kind, key, idx, ""}
	if kind == "addr" {
		a.ov.orig = text
	}
	a.setText(a.edOv, text)
	a.ovFocus = true
	a.invalidate()
}
func (a *App) closeOverlay() {
	if a.ov != nil {
		call(pSetFocus, a.hwnd)
	}
}

func (a *App) onCommand(wp, lp uintptr) {
	note := uint32(wp >> 16)
	h := lp
	if a.noEn || h == 0 {
		return
	}
	switch {
	case h == a.edTitle && note == 0x0300:
		a.cfg.Title = getText(h)
		call(pSetWindowTextW, a.hwnd, uintptr(unsafe.Pointer(u16p(a.title()))))
		a.touch()
		a.invalidate()
	case h == a.edSearch && note == 0x0300:
		a.q = strings.ToLower(strings.TrimSpace(getText(h)))
		a.scrollY = 0
		a.invalidate()
	case h == a.edInterval && note == 0x0200:
		v, err := strconv.ParseFloat(strings.TrimSpace(getText(h)), 64)
		if err != nil || v < 1 {
			v = 2
		}
		a.cfg.Interval = math.Min(60, math.Max(1, math.Round(v)))
		a.setText(h, strconv.FormatFloat(a.cfg.Interval, 'f', -1, 64))
		a.touch()
		a.setInterval()
	case h == a.edOv && note == 0x0300 && a.ov != nil:
		t := getText(h)
		switch a.ov.kind {
		case "ren":
			if strings.TrimSpace(t) == "" {
				delete(a.cfg.Renames, a.ov.key)
			} else {
				a.cfg.Renames[a.ov.key] = t
			}
		case "dtitle", "dmin", "dmax":
			if wi := a.ov.idx; wi >= 0 && wi < len(a.cfg.Dash) {
				wg := &a.cfg.Dash[wi]
				switch a.ov.kind {
				case "dtitle":
					wg.Title = t
				default:
					v, _ := strconv.ParseFloat(strings.Replace(strings.TrimSpace(t), ",", ".", 1), 64)
					if a.ov.kind == "dmin" {
						wg.Min = v
					} else {
						wg.Max = v
					}
				}
			}
		case "addr":
			if a.ov.idx >= 0 && a.ov.idx < len(a.cfg.Sources) {
				a.cfg.Sources[a.ov.idx].Addr = strings.TrimSpace(t)
			}
		}
		a.touch()
	case h == a.edOv && note == 0x0200:
		if a.ov != nil && a.ov.kind == "addr" {
			a.switchSourceAddr(a.ov.idx, a.ov.orig)
			a.saveConfig()
			a.startFetch()
		}
		a.ov = nil
		a.invalidate()
	}
}
