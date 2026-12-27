//go:build windows

package main

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"unsafe"
)

const histMax = 300
const histShow = 120

var dashPalette = []string{"#5b3cff", "#22d63a", "#ff1fd2", "#ff2a2a", "#2aa8ff", "#ffcc00", "#b04bd8", "#16e0c0"}

func fmtNum(v float64) string {
	if v == math.Trunc(v) {
		return strconv.Itoa(int(v))
	}
	return strconv.FormatFloat(v, 'f', 1, 64)
}
func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---------------------------------------------------------------- geçmiş
func (a *App) record(sn *snapshot) {
	cards := a.cfg.Design == "cards" && a.cfg.CardSpark
	if sn == nil || (len(a.cfg.Dash) == 0 && !cards) {
		return
	}
	if a.hist == nil {
		a.hist = map[string][]float64{}
	}
	need := map[string]bool{}
	for _, w := range a.cfg.Dash {
		for _, k := range w.Keys {
			need[k] = true
		}
	}
	if cards { // kartların arkasındaki geçmiş çizgisi
		for _, d := range a.cvDevs(sn) {
			for _, s := range d.s {
				need[s.key] = true
			}
		}
	}
	for k := range need {
		n := sn.idx[k]
		if n == nil {
			continue
		}
		v, _, ok := ParseVal(n.Value)
		if !ok {
			continue
		}
		h := a.hist[k]
		if len(h) >= histMax {
			copy(h, h[1:])
			h = h[:len(h)-1]
		}
		a.hist[k] = append(h, v)
	}
	for k := range a.hist {
		if !need[k] {
			delete(a.hist, k)
		}
	}
}

// ---------------------------------------------------------------- yazı tipi önbelleği
func (a *App) fontPx(px, weight int) uintptr {
	if px < 7 {
		px = 7
	}
	k := [2]int{px, weight}
	if f, ok := a.fontCache[k]; ok {
		return f
	}
	if len(a.fontCache) > 60 {
		for kk, f := range a.fontCache {
			call(pDeleteObject, f)
			delete(a.fontCache, kk)
		}
	}
	f := call(pCreateFontW, i32(-px), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16p("Segoe UI"))))
	a.fontCache[k] = f
	return f
}

func (a *App) penW(c uint32, w int) uintptr {
	k := [2]uint32{c, uint32(w)}
	if p, ok := a.pensW[k]; ok {
		return p
	}
	if len(a.pensW) > 120 {
		for kk, p := range a.pensW {
			call(pDeleteObject, p)
			delete(a.pensW, kk)
		}
	}
	p := call(pCreatePen, 0, uintptr(w), uintptr(c))
	a.pensW[k] = p
	return p
}

// ---------------------------------------------------------------- kenar yumuşatmalı yay
type bmpInfo struct {
	size                uint32
	width, height       int32
	planes, bitCount    uint16
	compression, imgSz  uint32
	xppm, yppm          int32
	clrUsed, clrImportt uint32
}

func (a *App) makeDIB(hdc uintptr, w, h int) uintptr {
	bi := bmpInfo{size: 40, width: int32(w), height: int32(-h), planes: 1, bitCount: 32}
	var bits uintptr
	bmp := call(pCreateDIBSection, hdc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp != 0 && bits != 0 {
		a.bits = unsafe.Slice((*uint32)(unsafe.Add(unsafe.Pointer(nil), bits)), w*h)
	}
	return bmp
}

// açı: derece, saat yönünde, 0 = doğu (ekran koordinatı)
func (p *painter) arcAA(cx, cy, r, th, a0, sweep float64, col uint32, alpha float64) {
	a := p.a
	if len(a.bits) != a.bbW*a.bbH || sweep < 0.4 || r <= th {
		return
	}
	call(pGdiFlush)
	cr, cg, cb := rgbOf(col)
	rin := r - th
	rm := r - th/2
	k := math.Pi / 180 * rm
	sweepLen := sweep * k
	x0, x1 := int(cx-r-2), int(cx+r+3)
	y0, y1 := int(cy-r-2), int(cy+r+3)
	if x0 < int(a.clip.left) {
		x0 = int(a.clip.left)
	}
	if x1 > int(a.clip.right) {
		x1 = int(a.clip.right)
	}
	if y0 < int(a.clip.top) {
		y0 = int(a.clip.top)
	}
	if y1 > int(a.clip.bottom) {
		y1 = int(a.clip.bottom)
	}
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > a.bbW {
		x1 = a.bbW
	}
	if y1 > a.bbH {
		y1 = a.bbH
	}
	ex := func(ang float64) (float64, float64) {
		rad := ang * math.Pi / 180
		return cx + rm*math.Cos(rad), cy + rm*math.Sin(rad)
	}
	sx, sy := ex(a0)
	fx, fy := ex(a0 + sweep)
	full := sweep >= 359.5
	in2, out2 := math.Max(0, rin-1), r+1
	in2, out2 = in2*in2, out2*out2
	// Uçlardan uzak pikselin yayın içinde olup olmadığı açı hesaplamadan, uç doğrultularına göre bulunur.
	ux, uy, vx, vy := sx-cx, sy-cy, fx-cx, fy-cy
	near := (th/2 + 3) * (th/2 + 3)
	fast := sweep > 1 && sweep < 359
	for y := y0; y < y1; y++ {
		dy := float64(y) + .5 - cy
		for x := x0; x < x1; x++ {
			dx := float64(x) + .5 - cx
			d := dx*dx + dy*dy
			if d < in2 { // halkanın boş ortası: karşı kenara atla
				if dx < 0 {
					x = max(x, int(cx+math.Sqrt(in2-dy*dy))-2)
				}
				continue
			}
			if d > out2 {
				continue
			}
			d = math.Sqrt(d)
			rc := min(d-rin+.5, r-d+.5)
			if rc <= 0 {
				continue
			}
			if rc > 1 {
				rc = 1
			}
			cov := 0.0
			px, py := float64(x)+.5, float64(y)+.5
			if full {
				cov = rc
			} else if fast && (px-sx)*(px-sx)+(py-sy)*(py-sy) > near && (px-fx)*(px-fx)+(py-fy)*(py-fy) > near {
				c1, c2 := ux*dy-uy*dx >= 0, vx*dy-vy*dx <= 0 // başlangıçtan sonra, bitişten önce
				if (sweep <= 180 && !(c1 && c2)) || (sweep > 180 && !(c1 || c2)) {
					continue
				}
				cov = rc
			} else {
				ang := math.Atan2(dy, dx)*180/math.Pi - a0
				ang = math.Mod(ang, 360)
				if ang < 0 {
					ang += 360
				}
				s := ang * k
				if ang > (sweep+360)/2 {
					s = (ang - 360) * k
				}
				ca := clamp01(math.Min(s+.5, sweepLen-s+.5))
				cov = rc * ca
				c1 := clamp01(th/2 - math.Hypot(px-sx, py-sy) + .5)
				c2 := clamp01(th/2 - math.Hypot(px-fx, py-fy) + .5)
				cov = math.Max(cov, math.Max(c1, c2))
			}
			cov *= alpha
			if cov <= 0 {
				continue
			}
			i := y*a.bbW + x
			if cov >= 1 {
				a.bits[i] = uint32(cr)<<16 | uint32(cg)<<8 | uint32(cb)
				continue
			}
			dst := a.bits[i]
			db, dg, dr := float64(dst&255), float64(dst>>8&255), float64(dst>>16&255)
			nb := db + (float64(cb)-db)*cov
			ng := dg + (float64(cg)-dg)*cov
			nr := dr + (float64(cr)-dr)*cov
			a.bits[i] = uint32(nr+.5)<<16 | uint32(ng+.5)<<8 | uint32(nb+.5)
		}
	}
}

func (p *painter) textAt(s string, cx, cy int, font uintptr, color uint32) {
	p.text(s, rect{int32(cx - 600), int32(cy - 100), int32(cx + 600), int32(cy + 100)}, dtCenter|dtVCenter|dtSingleLine, font, color)
}

// ---------------------------------------------------------------- değer yardımcıları
func (a *App) nodeName(n *Node) string {
	if n == nil {
		return "—"
	}
	if r := strings.TrimSpace(a.cfg.Renames[n.key]); r != "" {
		return r
	}
	return n.Text
}

func widgetColor(wg Widget, idx int) uint32 {
	c := wg.Color
	if c == "" {
		c = dashPalette[idx%len(dashPalette)]
	}
	r, g, b := ParseHex(c)
	return rgb(r, g, b)
}

func (a *App) widgetRange(wg Widget, n *Node, unit string) (float64, float64) {
	if wg.Max > wg.Min {
		return wg.Min, wg.Max
	}
	u := strings.ToLower(unit)
	if strings.HasPrefix(u, "%") || strings.HasPrefix(u, "°c") {
		return 0, 100
	}
	if n != nil {
		if mv, mu, ok := ParseVal(n.Max); ok && strings.EqualFold(mu, unit) && mv > 0 {
			return 0, NiceMax(mv * 1.05)
		}
	}
	return 0, 100
}

// değerin sayı kısmı, birimi ve sayısal değeri
func splitVal(n *Node) (string, string, float64, bool) {
	if n == nil {
		return "—", "", 0, false
	}
	m := numRe.FindStringSubmatch(n.Value)
	v, unit, ok := ParseVal(n.Value)
	if m == nil || !ok {
		return n.Value, "", 0, false
	}
	return m[1], unit, v, true
}

func (p *painter) fitFont(s string, px, maxW int, weight int) uintptr {
	for px > 8 {
		f := p.a.fontPx(px, weight)
		if p.measure(s, f) <= maxW {
			return f
		}
		px = px * 9 / 10
	}
	return p.a.fontPx(8, weight)
}

// ---------------------------------------------------------------- parçalar
func (a *App) drawGauge(p *painter, r rect, wg Widget, n *Node, col uint32) {
	pl := p.p
	x, y, wd, ht := int(r.left), int(r.top), int(r.right-r.left), int(r.bottom-r.top)
	R := float64(minInt(wd, ht)) * .5 * .97
	cx, cy := float64(x)+float64(wd)/2, float64(y)+float64(ht)/2
	th := math.Max(4, R*.19)
	num, unit, val, ok := splitVal(n)
	lo, hi := a.widgetRange(wg, n, unit)
	frac := 0.0
	if ok && hi > lo {
		frac = clamp01((val - lo) / (hi - lo))
	}
	p.arcAA(cx, cy, R, th, 135, 270, mixc(pl.bg, pl.text, .16), 1)
	if frac > .002 {
		p.arcAA(cx, cy, R, th, 135, 270*frac, col, 1)
	}
	inner := int(2 * (R - th) * .92)
	title := wg.Title
	if title == "" {
		title = a.nodeName(n)
	}
	tf := p.fitFont(title, int(R*.27), inner, 400)
	p.textAt(title, int(cx), int(cy-R*.5), tf, mixc(pl.bg, pl.text, .85))
	vf := p.fitFont(num, int(R*.66), inner, 700)
	p.textAt(num, int(cx), int(cy+R*.02), vf, pl.text)
	if unit != "" {
		p.textAt(unit, int(cx), int(cy+R*.5), p.fitFont(unit, int(R*.3), inner, 400), mixc(pl.bg, pl.text, .85))
	}
	lf := a.fontPx(int(math.Max(9, R*.2)), 400)
	us := unit
	if strings.HasPrefix(unit, "°") || strings.HasPrefix(unit, "%") {
		us = unit
	}
	ly := int(cy + R*.86)
	mc := mixc(pl.bg, pl.text, .6)
	if ok {
		p.textAt(fmtNum(lo)+us, int(cx-R*.62), ly, lf, mc)
		p.textAt(fmtNum(hi)+us, int(cx+R*.62), ly, lf, mc)
	}
}

func (a *App) drawNumber(p *painter, r rect, wg Widget, n *Node, col uint32) {
	pl := p.p
	p.round(r, pl.card, pl.line, p.e(.8), true)
	x, y, wd, ht := int(r.left), int(r.top), int(r.right-r.left), int(r.bottom-r.top)
	num, unit, _, _ := splitVal(n)
	title := wg.Title
	if title == "" {
		title = a.nodeName(n)
	}
	tpx := int(math.Max(9, float64(ht)*.15))
	p.text(title, rect{int32(x + p.e(.6)), int32(y + p.e(.3)), int32(x + wd - p.e(.6)), int32(y + p.e(.3) + tpx*2)}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, a.fontPx(tpx, 400), mixc(pl.card, pl.text, .75))
	vf := p.fitFont(num, int(float64(ht)*.5), int(float64(wd)*.62), 700)
	nw := p.measure(num, vf)
	uf := a.fontPx(int(math.Max(9, float64(ht)*.2)), 400)
	uw := p.measure(unit, uf)
	cx := x + wd/2
	sx := cx - (nw+uw+p.e(.3))/2
	cy := y + ht/2 + tpx/2
	p.text(num, rect{int32(sx), int32(cy - ht/2), int32(sx + nw + 4), int32(cy + ht/2)}, dtLeft|dtVCenter|dtSingleLine, vf, col)
	p.text(unit, rect{int32(sx + nw + p.e(.3)), int32(cy - ht/2 + ht/6), int32(sx + nw + uw + p.e(.6)), int32(cy + ht/2 + ht/6)}, dtLeft|dtVCenter|dtSingleLine, uf, mixc(pl.card, pl.text, .75))
}

type series struct {
	key  string
	name string
	col  uint32
	data []float64
}

func (a *App) drawGraph(p *painter, r rect, wg Widget, sn *snapshot, idx int, multi bool) {
	pl := p.p
	p.round(r, pl.card, pl.line, p.e(.4), true)
	x, y, wd, ht := int(r.left)+1, int(r.top)+1, int(r.right-r.left)-2, int(r.bottom-r.top)-2
	var ss []series
	unit := ""
	var first *Node
	for i, k := range wg.Keys {
		n := sn.idx[k]
		if i == 0 {
			first = n
		}
		_, u, _, _ := splitVal(n)
		if unit == "" {
			unit = u
		}
		c := widgetColor(wg, idx)
		if multi || i > 0 {
			c = widgetColor(Widget{}, idx+i)
			if i == 0 && wg.Color != "" {
				c = widgetColor(wg, idx)
			}
		}
		d := a.hist[k]
		if len(d) > histShow {
			d = d[len(d)-histShow:]
		}
		ss = append(ss, series{k, a.nodeName(n), c, d})
		if !multi {
			break
		}
	}
	if len(ss) == 0 {
		return
	}
	hdrPx := int(math.Max(9, math.Min(float64(ht)*.16, float64(p.e(1.1)))))
	hdrH := hdrPx * 2
	// ölçek
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, s := range ss {
		for _, v := range s.data {
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
	}
	switch {
	case wg.Max > wg.Min:
		lo, hi = wg.Min, wg.Max
	case strings.HasPrefix(unit, "%"):
		lo, hi = 0, 100
	case math.IsInf(lo, 1):
		lo, hi = 0, 100
	default:
		if hi-lo < 1e-9 {
			hi = lo + 1
		}
		pad := (hi - lo) * .1
		lo, hi = lo-pad, hi+pad
		if lo < 0 && !math.IsInf(lo, 0) {
			// negatif olmayan değerlerde 0'ın altına inme
			allPos := true
			for _, s := range ss {
				for _, v := range s.data {
					if v < 0 {
						allPos = false
					}
				}
			}
			if allPos {
				lo = 0
			}
		}
	}
	px0, px1 := x+p.e(.2), x+wd-p.e(.2)
	py0, py1 := y+hdrH, y+ht-p.e(.2)
	if py1-py0 < 10 || px1-px0 < 10 {
		return
	}
	// ızgara ve eksen değerleri
	lf := a.fontPx(int(math.Max(8, float64(hdrPx)*.8)), 400)
	gc := mixc(pl.card, pl.text, .1)
	for i := 0; i <= 2; i++ {
		gy := py1 - (py1-py0)*i/2
		if i > 0 && i < 2 || true {
			yy := gy
			if i == 2 {
				yy = py0
			}
			p.fill(rect{int32(px0), int32(yy), int32(px1), int32(yy + 1)}, gc)
		}
		lv := lo + (hi-lo)*float64(i)/2
		ty := gy - hdrPx
		if i == 0 {
			ty = gy - hdrPx*3/2
		}
		if i == 2 {
			ty = py0
		}
		p.text(fmtNum(math.Round(lv*10)/10)+unit, rect{int32(px0 + 2), int32(ty), int32(px1), int32(ty + hdrPx + 2)}, dtLeft|dtVCenter|dtSingleLine, lf, mixc(pl.card, pl.text, .5))
	}
	dx := float64(px1-px0) / float64(histShow-1)
	for si, s := range ss {
		if len(s.data) < 2 {
			continue
		}
		pts := make([]point, len(s.data))
		for i, v := range s.data {
			fx := float64(px1) - float64(len(s.data)-1-i)*dx
			fy := float64(py1) - clamp01((v-lo)/(hi-lo))*float64(py1-py0)
			pts[i] = point{int32(math.Round(fx)), int32(math.Round(fy))}
		}
		if !multi && si == 0 {
			poly := append(append([]point{}, pts...), point{pts[len(pts)-1].x, int32(py1)}, point{pts[0].x, int32(py1)})
			call(pSelectObject, p.dc, a.brush(mixc(pl.card, s.col, .35)))
			call(pSelectObject, p.dc, call(pGetStockObject, 8))
			call(pPolygon, p.dc, uintptr(unsafe.Pointer(&poly[0])), uintptr(len(poly)))
		}
		call(pSelectObject, p.dc, a.penW(s.col, 2))
		call(pPolyline, p.dc, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
	}
	// başlık / gösterge
	hf := a.fontPx(hdrPx, 400)
	if !multi {
		title := wg.Title
		if title == "" {
			title = a.nodeName(first)
		}
		cur, _, _, _ := splitVal(first)
		vw := p.measure(cur+" "+unit, a.fontPx(hdrPx, 700)) + p.e(.5)
		p.text(title, rect{int32(x + p.e(.5)), int32(y + 2), int32(x + wd - vw - p.e(.5)), int32(y + hdrH)}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, hf, mixc(pl.card, pl.text, .85))
		p.text(cur+" "+unit, rect{int32(x + wd - vw - p.e(.3)), int32(y + 2), int32(x + wd - p.e(.3)), int32(y + hdrH)}, dtRight|dtVCenter|dtSingleLine, a.fontPx(hdrPx, 700), ss[0].col)
		return
	}
	lx := x + p.e(.5)
	slot := (wd - p.e(1)) / len(ss)
	for _, s := range ss {
		sq := hdrPx * 6 / 10
		p.fill(rect{int32(lx), int32(y + hdrH/2 - sq/2), int32(lx + sq), int32(y + hdrH/2 + sq/2)}, s.col)
		lab := s.name
		if n := sn.idx[s.key]; n != nil {
			lab += " " + n.Value
		}
		p.text(lab, rect{int32(lx + sq + p.e(.3)), int32(y + 2), int32(lx + slot - p.e(.3)), int32(y + hdrH)}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, hf, mixc(pl.card, pl.text, .85))
		lx += slot
	}
}

// ---------------------------------------------------------------- dashboard sayfası
func (a *App) dashRows() [][]int {
	byRow := map[int][]int{}
	var rows []int
	for i, w := range a.cfg.Dash {
		if _, ok := byRow[w.Row]; !ok {
			rows = append(rows, w.Row)
		}
		byRow[w.Row] = append(byRow[w.Row], i)
	}
	sort.Ints(rows)
	out := make([][]int, len(rows))
	for i, r := range rows {
		out[i] = byRow[r]
	}
	return out
}

// dashRowsVis: panelde gizlenen bilgisayarlara ait kutular çıkarılmış satırlar.
func (a *App) dashRowsVis() [][]int {
	var out [][]int
	for _, row := range a.dashRows() {
		var r []int
		for _, wi := range row {
			vis := len(a.cfg.Dash[wi].Keys) == 0
			for _, k := range a.cfg.Dash[wi].Keys {
				if s := a.cfg.SrcOf(k); s == nil || !s.NoPanel {
					vis = true
				}
			}
			if vis {
				r = append(r, wi)
			}
		}
		out = append(out, r) // satır boş kalsa da sırası korunur (yükseklik ayarı kaymasın)
	}
	return out
}

func (a *App) rowWeight(i int) float64 {
	if i < len(a.cfg.DashRowH) && a.cfg.DashRowH[i] > 0 {
		return a.cfg.DashRowH[i]
	}
	return 1
}

func (a *App) drawDash(p *painter, w, top int) int {
	cfg := a.cfg
	pl := p.p
	note := func(s string) int {
		p.text(s, rect{int32(p.e(2)), int32(top + p.e(3)), int32(w - p.e(2)), int32(top + p.e(16))}, dtCenter|dtWordBreak, a.fn.normal, pl.mute)
		return 0
	}
	if len(cfg.Sources) == 0 {
		return note("Henüz bir LibreHardwareMonitor adresi yok.\n\n\"Düzenle\" → \"Bilgisayarlar\" bölümünden adres ekle.")
	}
	sn := a.snapshot()
	if sn == nil {
		return note("Bağlanılıyor…")
	}
	if len(cfg.Dash) == 0 {
		a.autoDash()
	}
	if len(cfg.Dash) == 0 {
		return note("Dashboard boş.\n\n\"Düzenle\" → \"Gizle / Adlandır\" listesinde bir sensörün yanındaki \"+\" düğmesiyle kadran, grafik veya sayı kutusu ekle.")
	}
	rows := a.dashRowsVis()
	m := p.e(.5)
	gap := m
	var sumW float64
	for i := range rows {
		sumW += a.rowWeight(i)
	}
	avail := float64(a.bbH-top-2*m-gap*(len(rows)-1)) - 0
	minH := p.e(7)
	origin := top - a.scrollY
	y := origin + m
	for ri, row := range rows {
		rh := int(avail * a.rowWeight(ri) / sumW)
		if rh < minH {
			rh = minH
		}
		var sw float64
		for _, wi := range row {
			sw += cfg.Dash[wi].W
		}
		availW := float64(w - 2*m - gap*(len(row)-1))
		x := float64(m)
		for _, wi := range row {
			wg := cfg.Dash[wi]
			ww := availW * wg.W / sw
			r := rect{int32(x), int32(y), int32(x + ww), int32(y + rh)}
			x += ww + float64(gap)
			if y+rh < top || y > a.bbH {
				continue
			}
			col := widgetColor(wg, wi)
			var n *Node
			if len(wg.Keys) > 0 {
				n = sn.idx[wg.Keys[0]]
			}
			switch wg.Type {
			case "gauge":
				a.drawGauge(p, r, wg, n, col)
			case "number":
				a.drawNumber(p, r, wg, n, col)
			case "graph":
				a.drawGraph(p, r, wg, sn, wi, false)
			case "multi":
				a.drawGraph(p, r, wg, sn, wi, true)
			}
		}
		y += rh + gap
	}
	return y - origin
}

// ---------------------------------------------------------------- ekleme / otomatik kurulum
func (a *App) addWidget(typ, key string) {
	cfg := a.cfg
	grp := func(t string) int {
		if t == "graph" || t == "multi" {
			return 1
		}
		return 0
	}
	row, maxRow, found := 0, -1, false
	for _, w := range cfg.Dash {
		if w.Row > maxRow {
			maxRow = w.Row
		}
		if grp(w.Type) == grp(typ) {
			row, found = w.Row, true
		}
	}
	if !found {
		row = maxRow + 1
	}
	cfg.Dash = append(cfg.Dash, Widget{Type: typ, Keys: []string{key}, Row: row, W: 1})
	sort.SliceStable(cfg.Dash, func(i, j int) bool { return cfg.Dash[i].Row < cfg.Dash[j].Row })
	a.touch()
	a.flash("Dashboard'a eklendi ✓", true)
}

func (a *App) widgetMenu(key string) {
	m := call(pCreatePopupMenu)
	defer call(pDestroyMenu, m)
	add := func(id int, t string) {
		call(pAppendMenuW, m, 0, uintptr(id), uintptr(unsafe.Pointer(u16p(t))))
	}
	add(1, "Dashboard'a kadran olarak ekle")
	add(2, "Dashboard'a büyük sayı olarak ekle")
	add(3, "Dashboard'a çizgi grafik olarak ekle")
	add(4, "Yeni çoklu grafik oluştur")
	call(pAppendMenuW, m, 0x800, 0, 0)
	add(5, "Görev çubuğuna sayı olarak ekle")
	if a.inLog(key) {
		add(7, "Kayıttan çıkar (CSV)")
	} else {
		add(7, "Kayda ekle (CSV)")
	}
	var multis []int
	for i, w := range a.cfg.Dash {
		if w.Type == "multi" {
			multis = append(multis, i)
		}
	}
	if len(multis) > 0 {
		call(pAppendMenuW, m, 0x800, 0, 0)
		for j, wi := range multis {
			t := a.cfg.Dash[wi].Title
			if t == "" {
				t = "Çoklu grafik " + itoa(j+1)
			}
			add(10+j, "Çoklu grafiğe ekle: "+t)
		}
	}
	var pt point
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForegroundWnd, a.hwnd)
	id := int(call(pTrackPopupMenu, m, 0x102, i32(int(pt.x)), i32(int(pt.y)), 0, a.hwnd, 0))
	switch {
	case id == 1:
		a.addWidget("gauge", key)
	case id == 2:
		a.addWidget("number", key)
	case id == 3:
		a.addWidget("graph", key)
	case id == 4:
		a.addWidget("multi", key)
	case id == 7:
		a.toggleLogKey(key)
	case id == 5:
		dup := false
		for _, k := range a.cfg.TbKeys {
			dup = dup || k == key
		}
		if dup {
			a.flash("Zaten görev çubuğunda var", false)
		} else {
			a.cfg.TbKeys = append(a.cfg.TbKeys, key)
			a.cfg.TbOn = true
			a.touch()
			a.tbRefresh()
			a.flash("Görev çubuğuna eklendi ✓", true)
		}
	case id >= 10 && id-10 < len(multis):
		w := &a.cfg.Dash[multis[id-10]]
		w.Keys = append(w.Keys, key)
		a.touch()
		a.flash("Çoklu grafiğe eklendi ✓", true)
	}
	a.invalidate()
}

// ilk geçişte makul bir dashboard kur (CPU, GPU, bellek, sıcaklıklar, fanlar)
func (a *App) autoDash() {
	sn := a.snapshot()
	if sn == nil || len(sn.machines) == 0 {
		return
	}
	var all []*Node
	var walk func(n *Node)
	walk = func(n *Node) {
		if n.SensorId != "" && len(n.Children) == 0 {
			all = append(all, n)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(sn.machines[0])
	kind := func(n *Node) string {
		p := strings.Split(strings.TrimPrefix(strings.ToLower(n.SensorId), "/"), "/")
		if len(p) >= 2 {
			return p[len(p)-2]
		}
		return ""
	}
	find := func(pred func(id, k string, n *Node) bool) *Node {
		for _, n := range all {
			if pred(strings.ToLower(n.SensorId), kind(n), n) {
				return n
			}
		}
		return nil
	}
	cpuL := find(func(id, k string, n *Node) bool {
		return strings.Contains(id, "cpu") && k == "load" && n.Text == "CPU Total"
	})
	if cpuL == nil {
		cpuL = find(func(id, k string, n *Node) bool { return strings.Contains(id, "cpu") && k == "load" })
	}
	gpuL := find(func(id, k string, n *Node) bool {
		return strings.HasPrefix(id, "/gpu") && k == "load" && n.Text == "GPU Core"
	})
	if gpuL == nil {
		gpuL = find(func(id, k string, n *Node) bool { return strings.HasPrefix(id, "/gpu") && k == "load" })
	}
	gpuM := find(func(id, k string, n *Node) bool {
		return strings.HasPrefix(id, "/gpu") && (n.Text == "GPU Memory Used" || n.Text == "D3D Dedicated Memory Used")
	})
	ramU := find(func(id, k string, n *Node) bool {
		return strings.HasPrefix(id, "/ram/") && k == "data" && n.Text == "Memory Used"
	})
	if ramU == nil {
		ramU = find(func(id, k string, n *Node) bool { return strings.HasPrefix(id, "/ram/") && k == "load" })
	}
	cpuT := find(func(id, k string, n *Node) bool {
		return strings.Contains(id, "cpu") && k == "temperature" && (strings.Contains(n.Text, "Package") || strings.Contains(n.Text, "Tctl") || strings.Contains(n.Text, "Average"))
	})
	if cpuT == nil {
		cpuT = find(func(id, k string, n *Node) bool { return strings.Contains(id, "cpu") && k == "temperature" })
	}
	gpuT := find(func(id, k string, n *Node) bool {
		return strings.HasPrefix(id, "/gpu") && k == "temperature" && n.Text == "GPU Core"
	})
	if gpuT == nil {
		gpuT = find(func(id, k string, n *Node) bool { return strings.HasPrefix(id, "/gpu") && k == "temperature" })
	}
	cpuW := find(func(id, k string, n *Node) bool {
		return strings.Contains(id, "cpu") && k == "power" && strings.Contains(n.Text, "Package")
	})
	var fans []*Node
	for _, n := range all {
		if kind(n) == "fan" && len(fans) < 5 {
			fans = append(fans, n)
		}
	}
	var ds []Widget
	add := func(n *Node, typ, title string, row int) {
		if n != nil {
			ds = append(ds, Widget{Type: typ, Keys: []string{n.key}, Title: title, Row: row, W: 1})
		}
	}
	add(cpuL, "gauge", "CPU", 0)
	add(gpuL, "gauge", "GPU", 0)
	add(gpuM, "gauge", "Gpu mem", 0)
	add(ramU, "gauge", "RAM", 0)
	if len(ds) == 0 {
		nn := 0
		for _, n := range all {
			if kind(n) == "load" && nn < 4 {
				add(n, "gauge", "", 0)
				nn++
			}
		}
	}
	add(cpuT, "gauge", "CPU TEMP", 1)
	add(gpuT, "gauge", "GPU TEMP", 1)
	for _, f := range fans {
		add(f, "gauge", strings.ToUpper(f.Text), 1)
	}
	add(cpuW, "gauge", "cpu w", 1)
	add(cpuT, "graph", "CPU TEMP", 2)
	add(gpuT, "graph", "GPU TEMP", 2)
	if len(fans) > 0 {
		w := Widget{Type: "multi", Title: "FAN", Row: 2, W: 3}
		for _, f := range fans {
			w.Keys = append(w.Keys, f.key)
		}
		ds = append(ds, w)
	} else if cpuL != nil {
		w := Widget{Type: "multi", Keys: []string{cpuL.key}, Title: "Yük", Row: 2, W: 2}
		if gpuL != nil {
			w.Keys = append(w.Keys, gpuL.key)
		}
		ds = append(ds, w)
	}
	if len(ds) > 0 {
		sort.SliceStable(ds, func(i, j int) bool { return ds[i].Row < ds[j].Row })
		a.cfg.Dash = ds
		a.cfg.DashRowH = []float64{3, 2, 3}
		a.touch()
	}
}

func (a *App) toggleDesign() {
	switch a.cfg.Design {
	case "cards":
		a.cfg.Design = "simple"
	case "simple":
		a.cfg.Design = "dash"
		if len(a.cfg.Dash) == 0 {
			a.autoDash()
		}
	default:
		a.cfg.Design = "cards"
	}
	a.scrollY = 0
	a.saveConfig()
	a.invalidate()
}

// ---------------------------------------------------------------- dashboard düzenleyici
func (f *flow) field(txt, placeholder string, wd int, active bool, click func()) {
	p, pl := f.p, f.p.p
	x, y := f.at(wd)
	r := rect{int32(x), int32(y), int32(x + wd), int32(y + f.rowH)}
	p.round(r, pl.card, pl.line, p.e(.5), true)
	if active {
		eh := p.e(1.4)
		f.a.placeEdit(f.a.edOv, rect{r.left + int32(p.e(.5)), int32(y + (f.rowH-eh)/2), r.right - int32(p.e(.5)), int32(y + (f.rowH+eh)/2)})
	} else if txt != "" {
		p.text(txt, rect{r.left + int32(p.e(.5)), r.top, r.right - int32(p.e(.4)), r.bottom}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, f.a.fn.small, pl.text)
	} else {
		p.text(placeholder, rect{r.left + int32(p.e(.5)), r.top, r.right - int32(p.e(.4)), r.bottom}, dtLeft|dtVCenter|dtSingleLine, f.a.fn.small, mixc(pl.card, pl.mute, .6))
	}
	f.a.addHit(r, func(int, int) { click() }).cur = 32513
}

func (a *App) ovActive(kind string, idx int) bool {
	return a.ov != nil && a.ov.kind == kind && a.ov.idx == idx
}

func (a *App) drawDashEditor(p *painter, w, top int, sn *snapshot) int {
	cfg := a.cfg
	pl := p.p
	pad := p.e(.8)
	origin := top - a.scrollY
	y := origin + p.e(.5)
	if len(cfg.Dash) == 0 {
		p.text("Dashboard boş. \"Gizle / Adlandır\" listesinde bir sensörün yanındaki \"+\" düğmesiyle ekle, ya da:", rect{int32(pad), int32(y), int32(w - pad), int32(y + p.e(3))}, dtLeft|dtWordBreak, a.fn.normal, pl.mute)
		f := newFlow(a, p, pad, y+p.e(3), w)
		f.btn("Otomatik kur (CPU, GPU, RAM…)", false, func() { a.autoDash(); a.invalidate() })
		return p.e(8)
	}
	rows := a.dashRows()
	// satır yükseklikleri
	f := newFlow(a, p, pad, y, 1<<20)
	f.label("Satır yükseklikleri:", pl.mute)
	for i := range rows {
		i := i
		f.label("Satır "+itoa(i+1), pl.text)
		f.btn("-", false, func() { a.setRowH(i, a.rowWeight(i)-.25) })
		f.label(strconv.FormatFloat(a.rowWeight(i), 'f', -1, 64), pl.text)
		f.btn("+", false, func() { a.setRowH(i, a.rowWeight(i)+.25) })
		f.sep()
	}
	f.btn("Otomatik kur", false, func() { a.autoDash(); a.invalidate() })
	y += f.rowH + p.e(1)
	rowOf := map[int]int{}
	for i, r := range rows {
		for _, wi := range r {
			rowOf[wi] = i
		}
	}
	blockH := p.e(5.4)
	for wi := range cfg.Dash {
		wi := wi
		wg := &cfg.Dash[wi]
		by := y + wi*blockH
		if by+blockH < top || by > a.bbH {
			continue
		}
		p.round(rect{int32(pad), int32(by), int32(w - pad), int32(by + blockH - p.e(.4))}, mixc(pl.bg, pl.card, 1), pl.line, p.e(.8), true)
		// 1. satır
		f1 := newFlow(a, p, pad+p.e(.6), by+p.e(.4), 1<<20)
		tn := map[string]string{"gauge": "Kadran", "number": "Büyük sayı", "graph": "Çizgi grafik", "multi": "Çoklu grafik"}[wg.Type]
		f1.btn(tn, true, func() {
			order := []string{"gauge", "number", "graph", "multi"}
			for i, t := range order {
				if t == wg.Type {
					wg.Type = order[(i+1)%4]
					break
				}
			}
			a.touch()
		})
		f1.field(wg.Title, "başlık (boşsa sensör adı)", p.e(14), a.ovActive("dtitle", wi), func() { a.beginOverlay("dtitle", "", wi, wg.Title) })
		names := []string{}
		for _, k := range wg.Keys {
			names = append(names, a.nodeName(sn.idx[k]))
		}
		lab := strings.Join(names, ", ")
		lx := f1.x + p.e(.3)
		rm := rect{int32(w - pad - p.e(2.6)), int32(f1.y), int32(w - pad - p.e(.6)), int32(f1.y + f1.rowH)}
		p.text(lab, rect{int32(lx), int32(f1.y), rm.left - int32(p.e(.5)), int32(f1.y + f1.rowH)}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, a.fn.small, pl.mute)
		p.round(rm, pl.card, pl.line, p.e(.5), true)
		p.text("×", rm, dtCenter|dtVCenter|dtSingleLine, a.fn.title, pl.hot)
		a.addHit(rm, func(int, int) {
			a.closeOverlay()
			cfg.Dash = append(cfg.Dash[:wi], cfg.Dash[wi+1:]...)
			a.touch()
			a.invalidate()
		})
		// 2. satır
		f2 := newFlow(a, p, pad+p.e(.6), by+p.e(.4)+f1.rowH+p.e(.5), 1<<20)
		sw := f2
		x, yy := sw.at(p.e(2.2))
		cr := rect{int32(x), int32(yy + p.e(.2)), int32(x + p.e(2.2)), int32(yy + f2.rowH - p.e(.2))}
		p.round(cr, widgetColor(*wg, wi), pl.line, p.e(.5), true)
		a.addHit(cr, func(int, int) { a.pickWidgetColor(wi) })
		f2.label("Satır", pl.mute)
		f2.btn("-", false, func() { a.moveRow(wi, -1) })
		f2.label(itoa(rowOf[wi]+1), pl.text)
		f2.btn("+", false, func() { a.moveRow(wi, 1) })
		f2.label("Genişlik", pl.mute)
		f2.btn("-", false, func() { wg.W = math.Max(.5, wg.W-.25); a.touch() })
		f2.label(strconv.FormatFloat(wg.W, 'f', -1, 64), pl.text)
		f2.btn("+", false, func() { wg.W = math.Min(6, wg.W+.25); a.touch() })
		mm := func(v float64) string {
			if v == 0 {
				return ""
			}
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
		f2.label("Min", pl.mute)
		f2.field(mm(wg.Min), "oto", p.e(5), a.ovActive("dmin", wi), func() { a.beginOverlay("dmin", "", wi, mm(wg.Min)) })
		f2.label("Max", pl.mute)
		f2.field(mm(wg.Max), "oto", p.e(5), a.ovActive("dmax", wi), func() { a.beginOverlay("dmax", "", wi, mm(wg.Max)) })
		f2.btn("▲", false, func() { a.swapWidget(wi, -1) })
		f2.btn("▼", false, func() { a.swapWidget(wi, 1) })
	}
	return y - origin + len(cfg.Dash)*blockH + p.e(1)
}

func (a *App) setRowH(i int, v float64) {
	cfg := a.cfg
	for len(cfg.DashRowH) <= i {
		cfg.DashRowH = append(cfg.DashRowH, 1)
	}
	cfg.DashRowH[i] = math.Max(.25, math.Min(6, v))
	a.touch()
}

func (a *App) moveRow(wi, d int) {
	cfg := a.cfg
	r := cfg.Dash[wi].Row + d
	if r < 0 {
		r = 0
	}
	cfg.Dash[wi].Row = r
	sort.SliceStable(cfg.Dash, func(i, j int) bool { return cfg.Dash[i].Row < cfg.Dash[j].Row })
	a.touch()
}

func (a *App) swapWidget(wi, d int) {
	cfg := a.cfg
	j := wi + d
	if j < 0 || j >= len(cfg.Dash) || cfg.Dash[j].Row != cfg.Dash[wi].Row {
		return
	}
	cfg.Dash[wi], cfg.Dash[j] = cfg.Dash[j], cfg.Dash[wi]
	a.touch()
}

func (a *App) pickWidgetColor(wi int) {
	wg := &a.cfg.Dash[wi]
	r, g, b := ParseHex(wg.Color)
	if wg.Color == "" {
		r, g, b = ParseHex(dashPalette[wi%len(dashPalette)])
	}
	cc := chooseColor{hwndOwner: a.hwnd, rgbResult: rgb(r, g, b), lpCustColors: uintptr(unsafe.Pointer(&custColors[0])), flags: 0x3}
	cc.lStructSize = uint32(unsafe.Sizeof(cc))
	if call(pChooseColorW, uintptr(unsafe.Pointer(&cc))) != 0 {
		c := cc.rgbResult
		wg.Color = "#" + hex2(uint8(c)) + hex2(uint8(c>>8)) + hex2(uint8(c>>16))
		a.touch()
		a.invalidate()
	}
}
