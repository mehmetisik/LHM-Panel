//go:build windows

package main

import (
	"math"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// Görev çubuğu kutusu UpdateLayeredWindow ile piksel başına saydamlıkla çizilir: arka plan
// şeffaf/yarı şeffaf olabilirken yazılar tam opak kalır. Her bilgisayarın değerleri kendi
// arka planıyla çizilebilir (Source.TbBg), yoksa genel ayar (Config.TbBg) kullanılır.

var pUpdateLayeredWindow = user32.NewProc("UpdateLayeredWindow")

// tbAlphaDef: görev çubuğu kutusunun varsayılan genel opaklığı (%). Eskiden 92'ydi; artık arka plan
// opaklığı ayrı seçilebildiği için varsayılan tam opak (seçilen renk tam o renk görünür).
const tbAlphaDef = 100

type tbGfx struct {
	dc, bmp, old    uintptr // sonuç (önceden çarpılmış BGRA)
	mdc, mbmp, mold uintptr // yazı maskesi (siyah üstüne beyaz yazı)
	px, mask        []uint32
	w, h            int
	fonts           map[[2]int]uintptr
}

// tbUnder: kutunun altında olduğu varsayılan renk (görev çubuğu: Windows temasına göre).
func (a *App) tbUnder() uint32 {
	if a.tbLight() {
		return rgb(0xf3, 0xf3, 0xf3)
	}
	return rgb(0x20, 0x20, 0x20)
}

// tbBgSpec: değerin bağlı olduğu bilgisayarın ayarı, yoksa genel ayar.
func (a *App) tbBgSpec(key string) string {
	if s := a.cfg.SrcOf(key); s != nil && s.TbBg != "" {
		return s.TbBg
	}
	return a.cfg.TbBg
}

// tbBgOf: çizilecek arka plan rengi ve % opaklığı.
func (a *App) tbBgOf(key string) (uint32, int) {
	k, col, opa := ParseBg(a.tbBgSpec(key))
	if k != BgColor {
		col = a.tbUnder()
	}
	return col, opa
}

// tbFont: gri tonlamalı kenar yumuşatmalı yazı tipi (ClearType renk saçaklarını saydam zeminde göstermez).
func (a *App) tbFont(px, weight int) uintptr {
	g := &a.tb.gfx
	px = max(px, 7)
	k := [2]int{px, weight}
	if f, ok := g.fonts[k]; ok {
		return f
	}
	if g.fonts == nil || len(g.fonts) > 24 {
		for _, f := range g.fonts {
			call(pDeleteObject, f)
		}
		g.fonts = map[[2]int]uintptr{}
	}
	f := call(pCreateFontW, i32(-px), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 4, 0, uintptr(unsafe.Pointer(u16p("Segoe UI"))))
	g.fonts[k] = f
	return f
}

func (a *App) tbGfxFree() {
	g := &a.tb.gfx
	for _, p := range [][3]*uintptr{{&g.dc, &g.bmp, &g.old}, {&g.mdc, &g.mbmp, &g.mold}} {
		dc, bmp, old := p[0], p[1], p[2]
		if *dc != 0 {
			if *old != 0 {
				call(pSelectObject, *dc, *old)
			}
			call(pDeleteDC, *dc)
		}
		if *bmp != 0 {
			call(pDeleteObject, *bmp)
		}
		*dc, *bmp, *old = 0, 0, 0
	}
	g.px, g.mask, g.w, g.h = nil, nil, 0, 0
}

func (a *App) tbGfxDestroy() {
	a.tbGfxFree()
	for _, f := range a.tb.gfx.fonts {
		call(pDeleteObject, f)
	}
	a.tb.gfx.fonts = nil
}

func (a *App) tbGfxEnsure(w, h int) bool {
	g := &a.tb.gfx
	if g.dc != 0 && g.mdc != 0 && g.w == w && g.h == h {
		return true
	}
	a.tbGfxFree()
	scr := call(pGetDC, 0)
	defer call(pReleaseDC, 0, scr)
	mk := func(dc, bmp, old *uintptr) []uint32 {
		*dc = call(pCreateCompatibleDC, scr)
		bi := bmpInfo{size: 40, width: int32(w), height: int32(-h), planes: 1, bitCount: 32}
		var bits uintptr
		*bmp = call(pCreateDIBSection, scr, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
		if *dc == 0 || *bmp == 0 || bits == 0 {
			return nil
		}
		*old = call(pSelectObject, *dc, *bmp)
		// bits Windows'un ayırdığı bellek (Go yığını/heap'i değil), taşınmaz
		return unsafe.Slice((*uint32)(unsafe.Add(unsafe.Pointer(nil), bits)), w*h)
	}
	g.px = mk(&g.dc, &g.bmp, &g.old)
	g.mask = mk(&g.mdc, &g.mbmp, &g.mold)
	if g.px == nil || g.mask == nil {
		a.tbGfxFree()
		return false
	}
	g.w, g.h = w, h
	call(pSetBkMode, g.mdc, transparent)
	call(pSetTextColor, g.mdc, 0xffffff)
	return true
}

// premul: COLORREF + opaklık (0–1) → önceden çarpılmış BGRA piksel.
func premul(col uint32, al float64) uint32 {
	al = math.Min(1, math.Max(0, al))
	r, g, b := float64(col&255), float64(col>>8&255), float64(col>>16&255)
	return uint32(math.Round(b*al)) | uint32(math.Round(g*al))<<8 | uint32(math.Round(r*al))<<16 | uint32(math.Round(255*al))<<24
}

// over: dst üstüne al opaklıkta col rengini bindirir (önceden çarpılmış "over").
func over(dst, col uint32, al float64) uint32 {
	if al <= 0 {
		return dst
	}
	al = math.Min(1, al)
	inv := 1 - al
	ch := func(src float64, sh uint) uint32 {
		return uint32(math.Round(src*al+float64(dst>>sh&255)*inv)) << sh
	}
	return ch(float64(col>>16&255), 0) | ch(float64(col>>8&255), 8) | ch(float64(col&255), 16) | ch(255, 24)
}

type tbSegStyle struct {
	col, fg, lbl, halo uint32
	alpha              float64 // arka plan opaklığı 0–1
	useHalo            bool
}

// tbStyles: her değerin arka planı ve okunur yazı renkleri.
func (a *App) tbStyles() []tbSegStyle {
	t := &a.tb
	ks := a.tbK()
	under := a.tbUnder()
	out := make([]tbSegStyle, len(t.texts))
	for i := range out {
		key := ""
		if i < len(ks) {
			key = ks[i]
		}
		col, opa := a.tbBgOf(key)
		eff := Blend(under, col, float64(opa)/100) // gözün göreceği zemin (tahmini)
		fg := AutoText(eff)
		if hx := a.cfg.TbColor[key]; key != "" && hx != "" {
			r, g, b := ParseHex(hx)
			fg = Readable(rgb(r, g, b), eff, 3)
		}
		out[i] = tbSegStyle{col: col, alpha: float64(opa) / 100, fg: fg, lbl: Readable(mixc(eff, fg, .72), eff, 2.5),
			halo: HaloFor(fg), useHalo: opa < 60}
	}
	return out
}

// tbRender: kutuyu baştan çizip ekrana basar.
func (a *App) tbRender() {
	t := &a.tb
	if t.hwnd == 0 || t.w <= 0 || t.h <= 0 || !a.tbGfxEnsure(t.w, t.h) {
		return
	}
	g := &t.gfx
	W, H := t.w, t.h
	st := a.tbStyles()
	call(pGdiFlush)

	// 1) zemin. Tamamen şeffaf yerde bile çok küçük bir opaklık bırakılır; yoksa Windows
	// fare tıklamalarını kutunun arkasına geçirir (sağ tık menüsü açılmaz).
	cst := int(alpha255(a.cfg.TbAlpha, tbAlphaDef))
	minA := float64((255+cst-1)/cst+1) / 255
	for i := range g.px {
		g.px[i] = premul(0, minA)
	}
	for i, s := range st {
		r := a.segRect(i)
		p := premul(s.col, math.Max(s.alpha, minA))
		for y := max(int(r.top), 0); y < min(int(r.bottom), H); y++ {
			row := g.px[y*W:]
			for x := max(int(r.left), 0); x < min(int(r.right), W); x++ {
				row[x] = p
			}
		}
	}
	// 2) ayraç çizgisi: yalnızca aynı zemindeki komşu değerler arasında (zemin değişiyorsa renk zaten ayırır)
	for i := 1; i < len(st); i++ {
		if st[i].col != st[i-1].col || st[i].alpha != st[i-1].alpha {
			continue
		}
		sr := a.segRect(i)
		w, sh, y0 := int(sr.right-sr.left), int(sr.bottom-sr.top), int(sr.top)
		var l rect
		if t.vert {
			l = rect{int32(w / 6), int32(y0), int32(w - w/6), int32(y0 + 1)}
		} else {
			l = rect{sr.left, int32(sh / 4), sr.left + 1, int32(sh - sh/4)}
		}
		for y := max(int(l.top), 0); y < min(int(l.bottom), H); y++ {
			for x := max(int(l.left), 0); x < min(int(l.right), W); x++ {
				g.px[y*W+x] = over(g.px[y*W+x], st[i].fg, .3)
			}
		}
	}
	// 3) yuvarlak köşeler (kenar yumuşatmalı): her zemin grubunun (aynı arka planlı komşu değerler)
	// dış köşeleri ve daha saydam bir komşuya bakan köşeleri yuvarlanır; iki dolu grup düz birleşir.
	if !t.fill { // doldururken çubuğa yapışık durur, köşeler düz kalır
		a.tbRoundGroups(st, minA)
	}
	// 4) yazılar
	vfont, lfont := a.tbFont(t.vpx, 700), a.tbFont(t.lpx, 400)
	ks := a.tbK()
	for i, tx := range t.texts {
		sr := a.segRect(i)
		x, w, y0, sh := int(sr.left), int(sr.right-sr.left), int(sr.top), int(sr.bottom-sr.top)
		rr := rect{int32(x), int32(y0), int32(x + w), int32(y0 + sh)}
		lbl := ""
		if t.hasLbl && i < len(ks) {
			lbl = a.cfg.TbLabel[ks[i]]
			rr.top, rr.bottom = int32(y0+sh*3/100), int32(y0+sh*64/100) // değer yukarı dayalı
		}
		s := st[i]
		a.tbText(tx, vfont, rr, dtCenter|dtVCenter, s.fg, s.useHalo, s.halo)
		if lbl != "" {
			lr := rect{int32(x), int32(y0 + sh*60/100), int32(x + w), int32(y0 + sh*97/100)}
			a.tbText(lbl, lfont, lr, dtCenter|dtVCenter|dtEndEllipsis, s.lbl, s.useHalo, s.halo)
		}
	}
	// 5) ekrana
	sz, src := sizeT{int32(W), int32(H)}, point{}
	bf := [4]byte{0, 0, byte(cst), 1} // AC_SRC_OVER, 0, genel opaklık, AC_SRC_ALPHA
	scr := call(pGetDC, 0)
	call(pUpdateLayeredWindow, t.hwnd, scr, 0, uintptr(unsafe.Pointer(&sz)), g.dc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&bf)), 2)
	call(pReleaseDC, 0, scr)
}

func (a *App) tbRoundGroups(st []tbSegStyle, minA float64) {
	t := &a.tb
	type grp struct {
		r     rect
		alpha float64
		pix   uint32 // grubun zemin pikseli (komşu köşesini doldurmak için)
	}
	var gs []grp
	for i, s := range st {
		r := a.segRect(i)
		if i > 0 && s.col == st[i-1].col && s.alpha == st[i-1].alpha {
			last := &gs[len(gs)-1]
			last.r.right, last.r.bottom = max(last.r.right, r.right), max(last.r.bottom, r.bottom)
			continue
		}
		gs = append(gs, grp{r, s.alpha, premul(s.col, math.Max(s.alpha, minA))})
	}
	rad := float64(t.segH) / 4
	for i, g := range gs {
		// "önce" tarafı: yatayda sol, dikeyde üst; "sonra" tarafı: sağ / alt
		before, after := uint32(0), uint32(0) // dış kenar: tamamen saydam
		roundB, roundA := i == 0, i == len(gs)-1
		if i > 0 && gs[i-1].alpha < g.alpha {
			roundB, before = true, gs[i-1].pix
		}
		if i < len(gs)-1 && gs[i+1].alpha < g.alpha {
			roundA, after = true, gs[i+1].pix
		}
		r := g.r
		// köşe: (x, y) köşe pikseli, (sx, sy) içeri doğru yön
		corner := func(x, y, sx, sy int, outside uint32) { a.tbRoundCorner(x, y, sx, sy, rad, outside) }
		if t.vert {
			if roundB {
				corner(int(r.left), int(r.top), 1, 1, before)
				corner(int(r.right)-1, int(r.top), -1, 1, before)
			}
			if roundA {
				corner(int(r.left), int(r.bottom)-1, 1, -1, after)
				corner(int(r.right)-1, int(r.bottom)-1, -1, -1, after)
			}
		} else {
			if roundB {
				corner(int(r.left), int(r.top), 1, 1, before)
				corner(int(r.left), int(r.bottom)-1, 1, -1, before)
			}
			if roundA {
				corner(int(r.right)-1, int(r.top), -1, 1, after)
				corner(int(r.right)-1, int(r.bottom)-1, -1, -1, after)
			}
		}
	}
}

// tbRoundCorner: (cx, cy) köşesini rad yarıçapıyla yuvarlar; dairenin dışı outside pikseliyle dolar.
func (a *App) tbRoundCorner(cx, cy, sx, sy int, rad float64, outside uint32) {
	g := &a.tb.gfx
	W, H := g.w, g.h
	rad = math.Min(rad, math.Min(float64(W), float64(H))/2)
	n := int(math.Ceil(rad))
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			// köşe dairesinin merkezine uzaklık → kapsama (piksel merkezi örneklemesi)
			dx, dy := rad-(float64(i)+.5), rad-(float64(j)+.5)
			if dx < 0 || dy < 0 {
				continue
			}
			cov := math.Min(1, math.Max(0, rad-math.Hypot(dx, dy)+.5))
			if cov >= 1 {
				continue
			}
			x, y := cx+i*sx, cy+j*sy
			if x < 0 || y < 0 || x >= W || y >= H {
				continue
			}
			v := g.px[y*W+x]
			mixCh := func(sh uint) uint32 {
				in, out := float64(v>>sh&255), float64(outside>>sh&255)
				return uint32(math.Round(out+(in-out)*cov)) << sh
			}
			g.px[y*W+x] = mixCh(0) | mixCh(8) | mixCh(16) | mixCh(24)
		}
	}
}

// tbText: yazıyı maskeye çizer, sonra (istenirse önce hale) renkli olarak sonuca bindirir.
func (a *App) tbText(s string, font uintptr, r rect, fl uintptr, col uint32, halo bool, hcol uint32) {
	g := &a.tb.gfx
	u := utf16.Encode([]rune(s))
	if len(u) == 0 {
		return
	}
	W, H := g.w, g.h
	hr := 0
	if halo {
		hr = max(1, (a.dpi()+48)/96)
	}
	x0, y0 := max(int(r.left)-hr, 0), max(int(r.top)-hr, 0)
	x1, y1 := min(int(r.right)+hr, W), min(int(r.bottom)+hr, H)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	call(pGdiFlush)
	for y := y0; y < y1; y++ {
		clear(g.mask[y*W+x0 : y*W+x1])
	}
	call(pSelectObject, g.mdc, font)
	rr := r
	call(pDrawTextW, g.mdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&rr)), fl|dtSingleLine|dtNoPrefix)
	call(pGdiFlush)
	cov := func(x, y int) float64 {
		v := g.mask[y*W+x]
		return float64(max(v&255, v>>8&255, v>>16&255)) / 255
	}
	if halo {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				m := 0.0
				for dy := -hr; dy <= hr; dy++ {
					for dx := -hr; dx <= hr; dx++ {
						xx, yy := x+dx, y+dy
						if xx < x0 || yy < y0 || xx >= x1 || yy >= y1 || dx*dx+dy*dy > hr*hr+hr {
							continue
						}
						m = math.Max(m, cov(xx, yy))
					}
				}
				if m > 0 {
					g.px[y*W+x] = over(g.px[y*W+x], hcol, m*.8)
				}
			}
		}
	}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if c := cov(x, y); c > 0 {
				g.px[y*W+x] = over(g.px[y*W+x], col, c)
			}
		}
	}
}

// ---------------------------------------------------------------- arka plan seçici
var tbBgPalette = [12][2]string{
	{"#202020", "Koyu gri"}, {"#000000", "Siyah"}, {"#f3f3f3", "Açık gri"}, {"#ffffff", "Beyaz"},
	{"#1e3a8a", "Lacivert"}, {"#2563eb", "Mavi"}, {"#0f766e", "Petrol"}, {"#15803d", "Yeşil"},
	{"#7f1d1d", "Bordo"}, {"#c2410c", "Turuncu"}, {"#6d28d9", "Mor"}, {"#be185d", "Pembe"},
}

var tbBgOpacities = [5]struct {
	v    int
	text string
}{{100, "Opak"}, {75, "%75"}, {50, "%50"}, {25, "%25"}, {0, "Şeffaf"}}

type bgPalState struct {
	hwnd, cb uintptr
	reg      bool
	srcID    string // "" = tüm kutu (genel ayar), aksi halde bilgisayarın kaynak ID'si
	title    string
}

type bgHit struct {
	r   rect
	act int // 0–11 renk, 100+i opaklık, 200 otomatik, 201 özel renk, 202 genel ayarı kullan
}

func (a *App) bgPalLayout() (w, h int, hits []bgHit) {
	p := &a.bgPal
	sc := func(v int) int { return v * a.dpi() / 96 }
	pad, cell, gap, rowH := sc(10), sc(40), sc(6), sc(28)
	w = pad*2 + 6*cell + 5*gap
	y := pad + sc(22) // başlık
	for i := range tbBgPalette {
		cx, cy := pad+(i%6)*(cell+gap), y+(i/6)*(cell+gap)
		hits = append(hits, bgHit{rect{int32(cx), int32(cy), int32(cx + cell), int32(cy + cell)}, i})
	}
	y += 2*cell + gap + sc(10) + sc(18) // ızgara + "Opaklık" yazısı
	ow := (w - pad*2 - 4*gap) / 5
	for i := range tbBgOpacities {
		cx := pad + i*(ow+gap)
		hits = append(hits, bgHit{rect{int32(cx), int32(y), int32(cx + ow), int32(y + rowH)}, 100 + i})
	}
	y += rowH + sc(10)
	bw := (w - pad*2 - gap) / 2
	for i, act := range []int{200, 201} {
		cx := pad + i*(bw+gap)
		hits = append(hits, bgHit{rect{int32(cx), int32(y), int32(cx + bw), int32(y + rowH)}, act})
	}
	if p.srcID != "" { // bilgisayara özel: ayrı satırda, tam genişlik
		y += rowH + gap
		hits = append(hits, bgHit{rect{int32(pad), int32(y), int32(w - pad), int32(y + rowH)}, 202})
	}
	h = y + rowH + pad
	return
}

// bgPalCur: seçicinin şu an düzenlediği ayar (bilgisayar ayarı boşsa genel ayardan devralınan değer).
func (a *App) bgPalCur() (spec string, inherited bool) {
	p := &a.bgPal
	if p.srcID == "" {
		return a.cfg.TbBg, false
	}
	for _, s := range a.cfg.Sources {
		if s.ID == p.srcID && s.TbBg != "" {
			return s.TbBg, false
		}
	}
	return a.cfg.TbBg, true
}

func (a *App) bgPalSet(spec string) {
	p := &a.bgPal
	if p.srcID == "" {
		a.cfg.TbBg = spec
	} else {
		for i := range a.cfg.Sources {
			if a.cfg.Sources[i].ID == p.srcID {
				a.cfg.Sources[i].TbBg = spec
			}
		}
	}
	a.saveConfig()
	a.tbRender()
	if p.hwnd != 0 {
		call(pInvalidateRect, p.hwnd, 0, 1)
	}
}

func (a *App) bgPalClose() {
	p := &a.bgPal
	if p.hwnd == 0 {
		return
	}
	h := p.hwnd
	p.hwnd = 0
	call(pReleaseCapture)
	call(pDestroyWindow, h)
}

// tbBgPicker: srcID "" ise tüm kutunun, değilse o bilgisayarın arka planını seçtirir.
func (a *App) tbBgPicker(seg int, srcID, title string) {
	t := &a.tb
	if t.hwnd == 0 {
		return
	}
	a.tbPalClose()
	a.bgPalClose()
	p := &a.bgPal
	inst := call(pGetModuleHandleW, 0)
	cls := u16p("LHMPanelTbBg")
	if !p.reg {
		p.cb = syscall.NewCallback(a.bgPalProc)
		wc := wndClassEx{lpfnWndProc: p.cb, hInstance: inst, hCursor: call(pLoadCursorW, 0, 32512), lpszClassName: cls}
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		call(pRegisterClassExW, uintptr(unsafe.Pointer(&wc)))
		p.reg = true
	}
	p.srcID, p.title = srcID, title
	w, h, _ := a.bgPalLayout()
	w, h = w+2, h+2 // kenarlık
	var x, y int
	if seg >= 0 {
		x, y = a.tbPopupPos(seg, w, h, 6)
	} else {
		x, y = t.x+t.w/2-w/2, t.y-h-6
		if y < 0 {
			y = t.y + t.h + 6
		}
	}
	sw, sh := int(call(pGetSystemMetrics, 0)), int(call(pGetSystemMetrics, 1))
	x, y = min(max(x, 0), sw-w), min(max(y, 0), sh-h)
	// POPUP|BORDER ; TOPMOST|TOOLWINDOW|NOACTIVATE
	p.hwnd = call(pCreateWindowExW, 0x8|0x80|0x08000000, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16p("Arka plan"))), 0x80800000, i32(x), i32(y), uintptr(w), uintptr(h), 0, 0, inst, 0)
	if p.hwnd == 0 {
		return
	}
	call(pShowWindow, p.hwnd, 4)
	call(pSetCapture, p.hwnd)
}

func (a *App) bgPalProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			logCrash("bgPalProc", r, msg)
			ret = call(pDefWindowProcW, hwnd, msg, wp, lp)
		}
	}()
	p := &a.bgPal
	switch msg {
	case 0x0014:
		return 1
	case 0x000F:
		a.bgPalPaint(hwnd)
		return 0
	case 0x0201, 0x0204: // sol / sağ düğme
		x, y := int32(int16(lp&0xFFFF)), int32(int16((lp>>16)&0xFFFF))
		act := -1
		if msg == 0x0201 {
			_, _, hits := a.bgPalLayout()
			for _, h := range hits {
				if x >= h.r.left && x < h.r.right && y >= h.r.top && y < h.r.bottom {
					act = h.act
				}
			}
		}
		var rc rect
		call(pGetClientRect, hwnd, uintptr(unsafe.Pointer(&rc)))
		if act < 0 {
			if msg == 0x0204 || x < 0 || y < 0 || x >= rc.right || y >= rc.bottom {
				a.bgPalClose() // dışarı tık / sağ tık: kapat
			}
			return 0
		}
		a.bgPalAct(act)
		return 0
	case 0x0215: // WM_CAPTURECHANGED
		if p.hwnd == hwnd {
			a.bgPalClose()
		}
		return 0
	}
	return call(pDefWindowProcW, hwnd, msg, wp, lp)
}

func (a *App) bgPalAct(act int) {
	spec, _ := a.bgPalCur()
	kind, col, opa := ParseBg(spec)
	if kind == BgInherit {
		kind = BgAuto
	}
	keepOpa := func() int {
		if opa == 0 { // şeffaftayken renk seçilirse renk görünsün
			return 100
		}
		return opa
	}
	switch {
	case act >= 0 && act < len(tbBgPalette):
		r, g, b := ParseHex(tbBgPalette[act][0])
		a.bgPalSet(FormatBg(BgColor, rgb(r, g, b), keepOpa()))
	case act >= 100 && act < 100+len(tbBgOpacities):
		a.bgPalSet(FormatBg(kind, col, tbBgOpacities[act-100].v))
	case act == 200:
		a.bgPalSet(FormatBg(BgAuto, 0, keepOpa()))
	case act == 201:
		o := keepOpa()
		if kind != BgColor {
			col = a.tbUnder()
		}
		a.bgPalClose() // renk penceresi açılınca seçici kapanır
		cc := chooseColor{hwndOwner: a.tb.hwnd, rgbResult: col, lpCustColors: uintptr(unsafe.Pointer(&custColors[0])), flags: 0x3}
		cc.lStructSize = uint32(unsafe.Sizeof(cc))
		if call(pChooseColorW, uintptr(unsafe.Pointer(&cc))) != 0 {
			a.bgPalSet(FormatBg(BgColor, cc.rgbResult, o))
		}
	case act == 202:
		a.bgPalSet("")
	}
}

func (a *App) bgPalPaint(hwnd uintptr) {
	p := &a.bgPal
	var ps paintStruct
	hdc := call(pBeginPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
	defer call(pEndPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
	var rc rect
	call(pGetClientRect, hwnd, uintptr(unsafe.Pointer(&rc)))
	call(pFillRect, hdc, uintptr(unsafe.Pointer(&rc)), a.brush(rgb(0x2b, 0x2b, 0x2b)))
	call(pSetBkMode, hdc, transparent)
	sc := func(v int) int { return v * a.dpi() / 96 }
	text := func(s string, r rect, fl uintptr, font uintptr, col uint32) {
		u := utf16.Encode([]rune(s))
		if len(u) == 0 {
			return
		}
		call(pSelectObject, hdc, font)
		call(pSetTextColor, hdc, uintptr(col))
		call(pDrawTextW, hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&r)), fl|dtSingleLine|dtNoPrefix)
	}
	fill := func(r rect, c uint32) { call(pFillRect, hdc, uintptr(unsafe.Pointer(&r)), a.brush(c)) }
	white, mute, ring, accent := rgb(0xf0, 0xf0, 0xf0), rgb(0x9a, 0xa0, 0xa6), rgb(0x55, 0x55, 0x55), rgb(0x4f, 0xa3, 0xff)
	pad := sc(10)
	text(p.title, rect{int32(pad), int32(pad), rc.right - int32(pad), int32(pad + sc(20))}, dtLeft|dtVCenter|dtEndEllipsis, a.fontPx(sc(13), 700), white)

	spec, inherited := a.bgPalCur()
	kind, col, opa := ParseBg(spec)
	if kind == BgInherit {
		kind = BgAuto
	}
	_, _, hits := a.bgPalLayout()
	small := a.fontPx(sc(12), 400)
	for _, h := range hits {
		r := h.r
		switch {
		case h.act < len(tbBgPalette): // renk kutusu: içinde o zeminde okunacak örnek yazı
			cr, cg, cb := ParseHex(tbBgPalette[h.act][0])
			c := rgb(cr, cg, cb)
			sel := !inherited && kind == BgColor && col == c && opa > 0
			if sel {
				fill(r, white)
			} else {
				fill(r, ring)
			}
			in := rect{r.left + 2, r.top + 2, r.right - 2, r.bottom - 2}
			if sel {
				in = rect{r.left + 3, r.top + 3, r.right - 3, r.bottom - 3}
			}
			fill(in, c)
			text("42", in, dtCenter|dtVCenter, a.fontPx(sc(13), 700), AutoText(c))
		case h.act >= 100 && h.act < 200:
			o := tbBgOpacities[h.act-100]
			sel := !inherited && opa == o.v
			bg := rgb(0x3a, 0x3a, 0x3a)
			if sel {
				bg = accent
			}
			fill(r, bg)
			text(o.text, r, dtCenter|dtVCenter, small, white)
		default:
			label := map[int]string{200: "Otomatik (tema)", 201: "Özel renk seç…", 202: "Genel ayarı kullan (tümüyle aynı)"}[h.act]
			sel := (h.act == 200 && !inherited && kind == BgAuto && opa > 0) || (h.act == 202 && inherited)
			bg := rgb(0x3a, 0x3a, 0x3a)
			if sel {
				bg = accent
			}
			fill(r, bg)
			text(label, r, dtCenter|dtVCenter|dtEndEllipsis, small, white)
		}
	}
	// "Opaklık" başlığı: opaklık düğmelerinin hemen üstünde
	for _, h := range hits {
		if h.act == 100 {
			text("Opaklık (yazılar her zaman net kalır)", rect{int32(pad), h.r.top - int32(sc(20)), rc.right - int32(pad), h.r.top - int32(sc(2))}, dtLeft|dtVCenter|dtEndEllipsis, small, mute)
		}
	}
}
