//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

// "Kart" tasarımı: Android uygulamasının dört görünümü (Kart / Liste / Halka / Sütun).
// Yerleşim kuralları android\index.html'deki buildGrid / buildList / buildCols ile aynıdır.

var cardViews = [][2]string{{"cards", "Kart"}, {"list", "Liste"}, {"rings", "Halka"}, {"cols", "Sütun"}}

const sparkN = 90 // geçmiş çizgisindeki ölçüm sayısı

// ekrandaki bir öğe; metrikler yerleşimde hesaplanır
type cvItem struct {
	s          cSens
	dev        string
	off        bool
	x, y, w, h int // ekran koordinatı
	pad, lf    float64
	vf, bh     float64
	stack      bool // dar sütun: ad üstte, değer altta
	last       bool
}
type cvDragT struct {
	it     cvItem
	dx, dy int
	to     string
	after  bool
	mark   rect
}
type cvState struct {
	items []cvItem
	drag  *cvDragT
	swap  string             // yer değiştirme modunda işaretli sensör
	caps  map[string]int     // değerin gördüğü en uzun hali: yazı boyutu her yenilemede oynamasın
	last  map[string][]*Node // adres -> son bilinen veri (bağlantı kopunca soluk gösterilir)
	icons map[string][]uint8
	tot   map[string]*totRec
	totAt time.Time
	zero  zeroHide
	keepK []string // açık "0 olsa da göster" menüsündeki sensörler

	// Kısmi çizim: tampondaki son kare hâlâ geçerliyse yalnızca değişen öğeler yeniden çizilir.
	keep    bool // bu çizimde önceki kare korunuyor
	frameOK bool
	frame   cvFrame
	sigs    []cvSig
	drawn   int // son karede çizilen öğe sayısı
}

// cvFrame: değişince bütün alanın yeniden çizilmesini gerektiren her şey
type cvFrame struct {
	view, heads, unit         string
	w, h, top, total, scroll  int
	pal                       palette
	em                        float64
	bars, icons, spark, light bool
}

// cvSig: bir öğenin görünüşünü belirleyen her şey
type cvSig struct {
	it           cvItem
	bg, tot, dur string
	cap          int
	hist         uint64
	swap         bool
}

// ---------------------------------------------------------------- veri
func (a *App) cvDevs(sn *snapshot) []cDev {
	ms, off := append([]*Node(nil), sn.machines...), map[string]bool{}
	for _, ad := range sn.errAddrs {
		if l := a.cv.last[ad]; len(l) > 0 && a.isConnected(ad) {
			ms, off[ad] = append(ms, l...), true
		}
	}
	// kaynak sırası: kopan bilgisayar yerini kaybetmesin
	var sorted []*Node
	for _, s := range a.cfg.Sources {
		for _, m := range ms {
			if m.Addr == s.Addr {
				sorted = append(sorted, m)
			}
		}
	}
	return CardDevs(a.cfg, sorted, off)
}

// cvShown: cvDevs'in ekranda görünecek kısmı (0 olanlar gizliyse çıkarılır)
func (a *App) cvShown(sn *snapshot) []cDev {
	devs := a.cvDevs(sn)
	if !a.cfg.CardHideZero {
		return devs
	}
	var out []cDev
	for _, d := range devs {
		var s []cSens
		for _, x := range d.s {
			if !a.cv.zero.hide[x.key] || a.cfg.CardKeepZero[x.key] {
				s = append(s, x)
			}
		}
		if d.s = s; len(s) > 0 {
			out = append(out, d)
		}
	}
	return out
}

// cvData: her yeni veride çağrılır; son bilinen veriyi saklar ve toplamları işler.
func (a *App) cvData(sn *snapshot) {
	if sn == nil {
		return
	}
	if a.cv.last == nil {
		a.cv.last = map[string][]*Node{}
	}
	for _, s := range a.cfg.Sources {
		var ms []*Node
		for _, m := range sn.machines {
			if m.Addr == s.Addr {
				ms = append(ms, m)
			}
		}
		if len(ms) > 0 {
			a.cv.last[s.Addr] = ms
		}
	}
	a.loadTot()
	now := sn.when.UnixMilli()
	for _, d := range a.cvDevs(sn) {
		if d.off {
			continue
		}
		for i := range d.s {
			s := &d.s[i]
			a.cv.zero.update(s.key, s.num, now, zeroHoldOf(s.typ), a.cv.drag != nil || a.cv.swap != "")
			if !s.isFlow() {
				continue
			}
			n := sn.idx[s.key]
			if n == nil {
				continue
			}
			v, u, _ := ParseVal(n.Value)
			c, q, has := flowCounter(sn.idx[s.hw], s.kind, flowDir(s.kind, s.text))
			k := totKey(a.cfg, s.key)
			a.cv.tot[k] = trackTot(a.cv.tot[k], s.kind, now, v*unitMul(u), c, q, has)
		}
	}
	if time.Since(a.cv.totAt) > time.Minute {
		a.saveTot()
	}
}

func (a *App) totPath() string { return filepath.Join(filepath.Dir(a.cfgPath), "toplam.json") }
func (a *App) loadTot() {
	if a.cv.tot != nil {
		return
	}
	a.cv.tot = map[string]*totRec{}
	a.cv.totAt = time.Now()
	if b, err := os.ReadFile(a.totPath()); err == nil {
		_ = json.Unmarshal(b, &a.cv.tot)
	}
	for k, r := range a.cv.tot {
		if r == nil {
			delete(a.cv.tot, k)
		}
	}
}
func (a *App) saveTot() {
	a.cv.totAt = time.Now()
	if a.cv.tot == nil {
		return
	}
	if b, err := json.Marshal(a.cv.tot); err == nil {
		tmp := a.totPath() + ".tmp"
		if os.WriteFile(tmp, b, 0o644) == nil {
			_ = os.Rename(tmp, a.totPath())
		}
	}
}

// moveTot: bilgisayarın adresi değişince (to == "" ise silinince) toplam kayıtlarını taşır.
func (a *App) moveTot(from, to string) {
	a.loadTot()
	pre := strings.ToLower(strings.TrimSpace(from)) + "|"
	for k, r := range a.cv.tot {
		if strings.HasPrefix(k, pre) {
			delete(a.cv.tot, k)
			if to != "" {
				a.cv.tot[strings.ToLower(strings.TrimSpace(to))+"|"+k[len(pre):]] = r
			}
		}
	}
	a.saveTot()
}

// totOf: kartta toplam gösterilecekse kaydı döndürür.
func (a *App) totOf(s *cSens) *totRec {
	if a.cfg.CardView != "cards" || !s.isFlow() || (s.kind == "net" && !a.cfg.CardTotNet) || (s.kind == "disk" && !a.cfg.CardTotDisk) {
		return nil
	}
	return a.cv.tot[totKey(a.cfg, s.key)]
}

func (a *App) resetTot(key string) {
	r := a.cv.tot[totKey(a.cfg, key)]
	if r == nil {
		return
	}
	if a.ask("Bu kartın toplamı sıfırlansın mı?\n\n" + durText(time.Since(time.UnixMilli(r.Start))) + " içinde " + totText(r.total(), a.cfg.CardTotUnit)) {
		r.reset(time.Now().UnixMilli())
		a.saveTot()
		a.invalidate()
	}
}
func (a *App) resetAllTot() {
	if len(a.cv.tot) == 0 || !a.ask("Bütün ağ ve disk toplamları sıfırlansın mı?") {
		return
	}
	for _, r := range a.cv.tot {
		r.reset(time.Now().UnixMilli())
	}
	a.saveTot()
	a.flash("Toplamlar sıfırlandı ✓", true)
}

// ---------------------------------------------------------------- piksel çizimi (kenar yumuşatmalı)
func (a *App) pxClip() (x0, y0, x1, y1 int, ok bool) {
	if len(a.bits) == 0 || len(a.bits) != a.bbW*a.bbH {
		return
	}
	x0, y0, x1, y1 = 0, 0, a.bbW, a.bbH
	if a.clipOn {
		x0, y0 = max(x0, int(a.clip.left)), max(y0, int(a.clip.top))
		x1, y1 = min(x1, int(a.clip.right)), min(y1, int(a.clip.bottom))
	}
	return x0, y0, x1, y1, true
}

func blendPx(dst *uint32, col uint32, cov float64) {
	if cov <= 0 {
		return
	}
	r, g, b := rgbOf(col)
	if cov >= 1 {
		*dst = uint32(r)<<16 | uint32(g)<<8 | uint32(b)
		return
	}
	f := func(d uint32, s uint8) uint32 { return uint32(float64(d) + (float64(s)-float64(d))*cov + .5) }
	*dst = f(*dst>>16&255, r)<<16 | f(*dst>>8&255, g)<<8 | f(*dst&255, b)
}

// roundAA: köşeleri yumuşatılmış dolu dikdörtgen. cutX > 0 ise şeklin yalnızca cutX'e kadar olan kısmı çizilir.
func (p *painter) roundAA(r rect, rad float64, col uint32, cutX int) {
	a := p.a
	cx0, cy0, cx1, cy1, ok := a.pxClip()
	if !ok {
		if cutX > 0 {
			r.right = min(r.right, int32(cutX))
		}
		if r.right > r.left {
			p.round(r, col, 0, int(rad*2), false)
		}
		return
	}
	call(pGdiFlush)
	x0, y0, x1, y1 := int(r.left), int(r.top), int(r.right), int(r.bottom)
	rad = math.Min(rad, math.Min(float64(x1-x0), float64(y1-y0))/2)
	if cutX > 0 {
		cx1 = min(cx1, cutX)
	}
	cr, cg, cb := rgbOf(col)
	nat := uint32(cr)<<16 | uint32(cg)<<8 | uint32(cb)
	edge := int(math.Ceil(rad))
	var line []uint32 // dolu satır: piksel piksel yazmak yerine kopyalanır
	for y := max(y0, cy0); y < min(y1, cy1); y++ {
		row := a.bits[y*a.bbW : (y+1)*a.bbW]
		fy, dy := float64(y)+.5, 0.0
		if t := float64(y0) + rad - fy; t > 0 {
			dy = t
		} else if t := fy - (float64(y1) - rad); t > 0 {
			dy = t
		}
		e := 0
		if dy > 0 {
			e = edge
		}
		if l, r := max(x0+e, cx0), min(x1-e, cx1); r > l {
			if len(line) < r-l {
				line = make([]uint32, r-l)
				for i := range line {
					line[i] = nat
				}
			}
			copy(row[l:r], line)
		}
		for i := 0; i < e; i++ {
			cov := clamp01(rad - math.Hypot(rad-float64(i)-.5, dy) + .5)
			if x := x0 + i; x >= cx0 && x < cx1 {
				blendPx(&row[x], col, cov)
			}
			if x := x1 - 1 - i; x >= cx0 && x < cx1 && x1-1-i >= x0+e {
				blendPx(&row[x], col, cov)
			}
		}
	}
}

func (p *painter) ringFrame(r rect, col uint32) { // seçili / hedef öğe çerçevesi
	for i := int32(0); i < 2; i++ {
		p.frame(rect{r.left + i, r.top + i, r.right - i, r.bottom - i}, col, p.e(1.6))
	}
}

// drawSpark: geçmiş değerlerinin ince, soluk çizgisi (kartın alt %55'i)
func (p *painter) drawSpark(it *cvItem, col uint32, alpha float64) {
	a := p.a
	d := a.hist[it.s.key]
	if len(d) > sparkN {
		d = d[len(d)-sparkN:]
	}
	cx0, cy0, cx1, cy1, ok := a.pxClip()
	if len(d) < 2 || !ok {
		return
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, v := range d {
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	mn := math.Max(math.Abs(hi)*.2, .5) // küçük oynamalar dev dalga gibi görünmesin
	switch it.s.unit {
	case "°C":
		mn = 8
	case "%":
		mn = 20
	}
	if hi-lo < mn {
		m := (hi + lo) / 2
		lo, hi = m-mn/2, m+mn/2
	}
	h := float64(it.h) * .55
	y0 := float64(it.y+it.h) - h
	step := float64(it.w) / (sparkN - 1)
	right := float64(it.x + it.w)
	at := func(x float64) float64 { // ekran x'i -> çizginin y'si
		f := float64(len(d)-1) - (right-x)/step
		f = max(0, min(float64(len(d)-1), f))
		i := min(int(f), len(d)-2)
		v := d[i] + (d[i+1]-d[i])*(f-float64(i))
		return y0 + h*(.96-(v-lo)/(hi-lo)*.88)
	}
	call(pGdiFlush)
	hw := math.Max(.75, p.em/14*.75)
	inset := p.e(.25)
	xs := int(math.Ceil(right - float64(len(d)-1)*step))
	x := max(xs, it.x+inset, cx0)
	for next := at(float64(x)); x < min(it.x+it.w-inset, cx1); x++ {
		ya, yb := next, at(float64(x)+1)
		next = yb
		if ya > yb {
			ya, yb = yb, ya
		}
		ya, yb = ya-hw, yb+hw
		for y := max(int(ya), cy0, it.y); y <= min(int(yb), cy1-1, it.y+it.h-1); y++ {
			cov := min(yb, float64(y)+1) - max(ya, float64(y))
			blendPx(&a.bits[y*a.bbW+x], col, min(1, cov)*alpha)
		}
	}
}

// ---------------------------------------------------------------- donanım simgeleri (24x24 çizgi)
func iconLines(kind string) [][]float64 {
	var out [][]float64
	ln := func(pts ...float64) { out = append(out, pts) }
	box := func(x, y, w, h float64) { ln(x, y, x+w, y, x+w, y+h, x, y+h, x, y) }
	circ := func(cx, cy, rx, ry float64) {
		var c []float64
		for i := 0; i <= 28; i++ {
			t := float64(i) / 28 * 2 * math.Pi
			c = append(c, cx+rx*math.Cos(t), cy+ry*math.Sin(t))
		}
		ln(c...)
	}
	switch kind {
	case "cpu":
		box(6, 6, 12, 12)
		box(9.5, 9.5, 5, 5)
		for _, v := range []float64{9, 15} {
			ln(v, 2, v, 6)
			ln(v, 18, v, 22)
			ln(2, v, 6, v)
			ln(18, v, 22, v)
		}
	case "gpu":
		box(2, 6, 20, 11)
		circ(9, 11.5, 3, 3)
		ln(15, 10, 19, 10)
		ln(15, 13, 19, 13)
		ln(5, 17, 5, 20)
	case "ram":
		box(2, 6, 20, 10)
		for _, v := range []float64{6, 10, 14, 18} {
			ln(v, 9.5, v, 12.5)
		}
		for _, v := range []float64{5, 9, 15, 19} {
			ln(v, 16, v, 19)
		}
	case "disk":
		box(4, 3, 16, 18)
		circ(12, 10, 4, 4)
		ln(12, 10, 12.01, 10)
		ln(8, 17.5, 11, 17.5)
	case "net":
		circ(12, 12, 9, 9)
		circ(12, 12, 3.8, 9)
		ln(3, 12, 21, 12)
	case "mb":
		box(3, 3, 18, 18)
		box(7, 7, 6, 6)
		ln(17, 7, 17, 10)
		ln(17, 13, 17, 17)
		ln(7, 17, 13, 17)
	case "bat":
		box(2, 7, 18, 10)
		ln(22, 10.5, 22, 13.5)
		ln(5.5, 10, 5.5, 14)
		ln(9, 10, 9, 14)
	case "psu":
		ln(13, 2, 5, 13, 11, 13, 10, 22, 18, 11, 12, 11, 13, 2)
	}
	return out
}

func (p *painter) icon(kind string, x, y, sz int, col uint32) {
	a := p.a
	cx0, cy0, cx1, cy1, ok := a.pxClip()
	if !ok || sz < 8 {
		return
	}
	key := kind + itoa(sz)
	m := a.cv.icons[key]
	if m == nil {
		m = make([]uint8, sz*sz)
		k := float64(sz) / 24
		for _, l := range iconLines(kind) {
			for i := 0; i+3 < len(l); i += 2 {
				ax, ay, bx, by := l[i]*k, l[i+1]*k, l[i+2]*k, l[i+3]*k
				r := .9 * k
				for yy := max(0, int(math.Min(ay, by)-r-1)); yy <= min(sz-1, int(math.Max(ay, by)+r+1)); yy++ {
					for xx := max(0, int(math.Min(ax, bx)-r-1)); xx <= min(sz-1, int(math.Max(ax, bx)+r+1)); xx++ {
						fx, fy := float64(xx)+.5, float64(yy)+.5
						t := 0.0
						if dd := (bx-ax)*(bx-ax) + (by-ay)*(by-ay); dd > 0 {
							t = clamp01(((fx-ax)*(bx-ax) + (fy-ay)*(by-ay)) / dd)
						}
						if c := uint8(255 * clamp01(r-math.Hypot(fx-ax-t*(bx-ax), fy-ay-t*(by-ay))+.5)); c > m[yy*sz+xx] {
							m[yy*sz+xx] = c
						}
					}
				}
			}
		}
		if a.cv.icons == nil || len(a.cv.icons) > 80 {
			a.cv.icons = map[string][]uint8{}
		}
		a.cv.icons[key] = m
	}
	call(pGdiFlush)
	for yy := max(0, cy0-y); yy < min(sz, cy1-y); yy++ {
		for xx := max(0, cx0-x); xx < min(sz, cx1-x); xx++ {
			if c := m[yy*sz+xx]; c > 0 {
				blendPx(&a.bits[(y+yy)*a.bbW+x+xx], col, float64(c)/255)
			}
		}
	}
}

// ---------------------------------------------------------------- yerleşim
func clampF(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// verilen genişliğe sığan en büyük yazı boyutu (rakam ≈ 0,6em; birim us oranında küçük)
func fitW(w float64, chars, uchars int, us float64) float64 {
	return w / (.6*float64(chars) + .58*us*float64(uchars) + .15)
}

func (a *App) capOf(s *cSens) int {
	base := 2
	switch s.unit {
	case "%":
		base = 3
	case "rpm":
		base = 4
	}
	if a.cv.caps == nil || len(a.cv.caps) > 4000 {
		a.cv.caps = map[string]int{}
	}
	c := max(len([]rune(s.num)), base, a.cv.caps[s.key])
	a.cv.caps[s.key] = c
	return c
}

func (a *App) cvLayout(p *painter, devs []cDev, w, h, y0 int) (items []cvItem, heads []rect, total int) {
	u := p.em / 14 // ekran ölçeği x yazı boyutu
	W, H := float64(w), float64(h-y0)
	P, G, SG, LH := 8*u, 8*u, 10*u, 0.0
	if len(devs) > 1 {
		LH = 24 * u
	}
	nd, N, maxN := float64(len(devs)), 0, 0
	for _, d := range devs {
		N += len(d.s)
		maxN = max(maxN, len(d.s))
	}
	add := func(d *cDev, s cSens, x, y, iw, ih float64) *cvItem {
		x1, y1 := int(math.Round(x+iw)), int(math.Round(y+ih))
		it := cvItem{s: s, dev: d.id, off: d.off, x: int(math.Round(x)), y: int(math.Round(y))}
		it.w, it.h = x1-it.x, y1-it.y
		items = append(items, it)
		return &items[len(items)-1]
	}
	head := func(y float64) {
		heads = append(heads, rect{int32(P), int32(y), int32(W - P), int32(y + LH)})
	}
	y := float64(y0) + P
	switch a.cfg.CardView {
	case "list":
		g, sg := 4*u, 12*u
		rh := math.Max((H-2*P-nd*LH-(nd-1)*sg-(float64(N)-nd)*g)/float64(N), 38*u)
		vf := math.Min(rh*.55, 150*u)
		for di := range devs {
			d := &devs[di]
			if LH > 0 {
				head(y)
			}
			y += LH
			for _, s := range d.s {
				it := add(d, s, P, y, W-2*P, rh)
				it.vf, it.lf, it.pad = vf, clampF(math.Min(rh*.26, vf*.5), 12*u, 30*u), clampF(rh*.25, 12*u, 26*u)
				y += rh + g
			}
			y += sg - g
		}
		return items, heads, int(y - sg + P)
	case "cols":
		cw, ch := (W-2*P-(nd-1)*G)/nd, H-2*P
		ip, lh := 10*u, 26*u
		stack, bottom := cw < 230*u, 0.0
		for di := range devs {
			d := &devs[di]
			n := float64(len(d.s))
			mn := 32 * u
			if stack {
				mn = 46 * u
			}
			rh := math.Max((ch-2*ip-lh)/n, mn)
			x := P + float64(di)*(cw+G)
			heads = append(heads, rect{int32(x), int32(y), int32(x + cw), int32(y + math.Max(ch, 2*ip+lh+rh*n))})
			bottom = math.Max(bottom, y+math.Max(ch, 2*ip+lh+rh*n))
			for i, s := range d.s {
				it := add(d, s, x+ip, y+ip+lh+float64(i)*rh, cw-2*ip, rh)
				it.stack, it.last = stack, i == len(d.s)-1
				if stack {
					it.lf = clampF(rh*.2, 10*u, 15*u)
					it.vf = rh - it.lf*1.3 - 8*u
				} else {
					it.vf = math.Min(rh*.6, 120*u)
					it.lf = clampF(math.Min(rh*.3, it.vf*.55), 11*u, 22*u)
				}
			}
		}
		return items, heads, int(bottom + P)
	}
	// kart / halka: sütun sayısı, yazıları en büyük yapan değere göre seçilir
	rings := a.cfg.CardView == "rings"
	minW, minH := 140*u, 64*u
	if rings {
		minW, minH = 110*u, 110*u
	}
	bc, bth, bsc := 1, 0.0, -1.0
	for c := 1; c <= maxN; c++ {
		rows := 0
		for _, d := range devs {
			rows += (len(d.s) + c - 1) / c
		}
		th := (H - 2*P - nd*LH - (nd-1)*SG - (float64(rows)-nd)*G) / float64(rows)
		tw := (W - 2*P - float64(c-1)*G) / float64(c)
		if c > 1 && tw < minW {
			break
		}
		sc := math.Min(th*.42, tw*.35)
		if rings {
			sc = math.Min(tw*.9, th*.75)
		}
		if bsc < 0 || sc > bsc*1.02 || (th < minH && th > bth) { // sığmıyorsa daha çok sütun daha az kaydırma demek
			bc, bth, bsc = c, th, sc
		}
	}
	th := math.Max(bth, minH)
	for di := range devs {
		d := &devs[di]
		if LH > 0 {
			head(y)
		}
		y += LH
		for r := 0; r < len(d.s); r += bc {
			row := d.s[r:min(r+bc, len(d.s))]
			tw := (W - 2*P - float64(len(row)-1)*G) / float64(len(row))
			if r > 0 && len(row) < bc && float64(len(row))*2 < float64(bc) { // yarısı bile dolmayan son satır dev kart olmasın
				tw = (W - 2*P - float64(bc-1)*G) / float64(bc)
			}
			for j, s := range row {
				it := add(d, s, P+float64(j)*(tw+G), y, tw, th)
				it.pad, it.lf, it.bh = clampF(th*.08, 6*u, 18*u), clampF(th*.11, 12*u, 22*u), clampF(th*.03, 3*u, 6*u)
			}
			y += th + G
		}
		y += SG - G
	}
	return items, heads, int(y - SG + P)
}

// ---------------------------------------------------------------- öğe çizimi
type cvCols struct{ bg, card, track, text, lab, mute, acc uint32 }

func (a *App) cvCols(p *painter, it *cvItem) cvCols {
	pl := p.p
	c := cvCols{pl.bg, pl.card, rgb(0x26, 0x2c, 0x34), pl.text, mixc(pl.card, pl.text, .82), pl.mute, pl.acc}
	if a.cfg.Light() {
		c.track = rgb(0xe3, 0xe7, 0xee)
	}
	if id := a.cfg.CardBg[it.s.key]; id != "" {
		for _, b := range cardBgs {
			if b.id == id {
				h := b.dark
				if a.cfg.Light() {
					h = b.light
				}
				c.card = rgb(ParseHex(h))
			}
		}
	}
	switch it.s.lv {
	case 1:
		c.text, c.acc = pl.warm, pl.warm
	case 2:
		c.text, c.acc = pl.hot, pl.hot
	}
	if it.off {
		for _, x := range []*uint32{&c.card, &c.track, &c.text, &c.lab, &c.mute, &c.acc} {
			*x = mixc(c.bg, *x, .45)
		}
	}
	return c
}

// textBase: yazıyı taban çizgisine göre yazar (Segoe UI: yükselti 1,079 em)
func (p *painter) textBase(s string, x, base, px, weight int, col uint32) int {
	f := p.a.fontPx(px, weight)
	top := base - int(math.Round(1.079*float64(max(px, 7))))
	w := p.measure(s, f)
	p.text(s, rect{int32(x), int32(top), int32(x + w + px), int32(top + 2*px)}, dtLeft|dtSingleLine|0x100, f, col) // DT_NOCLIP
	return w
}

// value: sayı + birim; align 0 sol, 1 orta, 2 sağ (x: hizalama noktası, cy: rakamların dikey ortası)
func (p *painter) value(s *cSens, x, cy, fs, us float64, align int, c *cvCols) {
	px, upx := int(math.Round(fs)), int(math.Round(fs*us))
	if align != 0 {
		w := float64(p.measure(s.num, p.a.fontPx(px, 600)))
		if s.unit != "" {
			w += fs*.06 + float64(p.measure(s.unit, p.a.fontPx(upx, 500)))
		}
		if align == 1 {
			w /= 2
		}
		x -= w
	}
	base := int(math.Round(cy + fs*.35))
	n := p.textBase(s.num, int(math.Round(x)), base, px, 600, c.text)
	p.textBase(s.unit, int(math.Round(x+fs*.06))+n, base, upx, 500, c.mute)
}

// totTexts: kartta yazan toplam ve geçen süre (toplam gösterilmiyorsa boş)
func (a *App) totTexts(s *cSens) (tot, dur string) {
	if t := a.totOf(s); t != nil {
		return totText(t.total(), a.cfg.CardTotUnit), durText(time.Since(time.UnixMilli(t.Start)))
	}
	return
}

func (a *App) cvSigOf(it *cvItem) cvSig {
	g := cvSig{it: *it, bg: a.cfg.CardBg[it.s.key], cap: a.capOf(&it.s), swap: a.cv.swap == it.s.key}
	g.tot, g.dur = a.totTexts(&it.s)
	if a.cfg.CardSpark && !it.off {
		d := a.hist[it.s.key]
		if len(d) > sparkN {
			d = d[len(d)-sparkN:]
		}
		g.hist = 14695981039346656037 + uint64(len(d))
		for _, v := range d {
			g.hist = (g.hist ^ math.Float64bits(v)) * 1099511628211
			g.hist ^= g.hist >> 29
		}
	}
	return g
}

// cvBreak: önceki kare korunamıyor; panel alanını temizler
func (a *App) cvBreak(p *painter, w, top int) {
	if a.cv.keep {
		a.cv.keep = false
		p.fill(rect{0, int32(top), int32(w), int32(a.bbH)}, p.p.bg)
	}
}

// clipTo: f'nin çizimini r ile sınırlar (kısmi çizimde komşu karta taşma olmasın)
func (p *painter) clipTo(r rect, f func()) {
	a := p.a
	old, oldOn := a.clip, a.clipOn
	if !oldOn {
		old = rect{0, 0, int32(a.bbW), int32(a.bbH)}
	}
	call(pSaveDC, p.dc)
	call(pIntersectClipRect, p.dc, i32(int(r.left)), i32(int(r.top)), i32(int(r.right)), i32(int(r.bottom)))
	a.clip, a.clipOn = rect{max(old.left, r.left), max(old.top, r.top), min(old.right, r.right), min(old.bottom, r.bottom)}, true
	f()
	a.clip, a.clipOn = old, oldOn
	call(pRestoreDC, p.dc, ^uintptr(0))
}

func (a *App) drawItem(p *painter, it *cvItem) {
	s, c, u := &it.s, a.cvCols(p, it), p.em/14
	cap, uc := a.capOf(s), len([]rune(s.unit))
	x, y, w, h := float64(it.x), float64(it.y), float64(it.w), float64(it.h)
	r := rect{int32(it.x), int32(it.y), int32(it.x + it.w), int32(it.y + it.h)}
	lab := func(txt string, x, y, w, h, px float64, fl uintptr, col uint32) {
		p.text(txt, rect{int32(x), int32(y), int32(x + w), int32(y + h)}, fl|dtVCenter|dtSingleLine|dtEndEllipsis, a.fontPx(int(math.Round(px)), 400), col)
	}
	spark := func() {
		if a.cfg.CardSpark && !it.off {
			al := .45
			if a.cfg.CardView == "list" || a.cfg.CardView == "cols" {
				al = .22 // basık satırda çizgi yazının arkasından geçer
			}
			p.drawSpark(it, c.acc, al)
		}
	}
	bar := a.cfg.ShowBars && s.ratio >= 0
	switch a.cfg.CardView {
	case "list":
		p.roundAA(r, 10*u, c.card, 0)
		if bar && s.ratio > 0 {
			p.roundAA(r, 10*u, mixc(c.card, c.acc, .16), it.x+int(math.Round(w*s.ratio)))
		}
		spark()
		fs := clampF(math.Min(it.vf, fitW(w*.45, cap, uc, .5)), 11*u, 1e9)
		lab(s.label, x+it.pad, y, w*.5-it.pad, h, it.lf, dtLeft, c.lab)
		p.value(s, x+w-it.pad, y+h/2, fs, .5, 2, &c)
	case "cols":
		if a.cfg.CardBg[s.key] != "" {
			p.roundAA(r, 6*u, c.card, 0)
		}
		spark()
		if it.stack {
			fs := clampF(math.Min(it.vf, fitW(w, cap, uc, .45)), 10*u, 1e9)
			top := y + (h-it.lf*1.3-fs)/2
			lab(s.label, x, top, w, it.lf*1.3, it.lf, dtLeft, c.lab)
			p.value(s, x, top+it.lf*1.3+fs/2, fs, .45, 0, &c)
		} else {
			fs := clampF(math.Min(it.vf, fitW(w*.5, cap, uc, .45)), 10*u, 1e9)
			lab(s.label, x+4*u, y, w*.5-4*u, h, it.lf, dtLeft, c.lab)
			p.value(s, x+w-4*u, y+h/2, fs, .45, 2, &c)
		}
		if !it.last {
			p.fill(rect{r.left, r.bottom - 1, r.right, r.bottom}, mixc(c.bg, p.p.line, .9))
		}
	case "rings":
		p.roundAA(r, 14*u, c.card, 0)
		spark()
		D := math.Max(40*u, math.Min(w-2*it.pad, h-2*it.pad-it.lf*1.4-6*u))
		top := y + (h-D-6*u-it.lf*1.4)/2
		cx, cy := x+w/2, top+D/2
		p.arcAA(cx, cy, D*.46, D*.08, -90, 360, c.track, 1)
		if s.ratio > .004 {
			p.arcAA(cx, cy, D*.46, D*.08, -90, 360*s.ratio, c.acc, 1)
		}
		p.value(s, cx, cy, math.Min(D*.28, fitW(D*.64, cap, uc, .45)), .45, 1, &c)
		lab(s.label, x+it.pad, top+D+6*u, w-2*it.pad, it.lf*1.4, it.lf, dtCenter, c.lab)
	default:
		p.roundAA(r, 12*u, c.card, 0)
		spark()
		ix, iw := x+it.pad*1.2, w-2.4*it.pad
		ic := 0.0
		if a.cfg.CardIcons && s.kind != "other" {
			ic = clampF(math.Min(h, w)*.17, 14*u, 48*u)
		}
		lr := math.Max(it.lf*1.35, ic)
		ty := y + it.pad
		lw := iw
		if ic > 0 {
			ik := c.mute
			if s.lv > 0 {
				ik = c.acc
			}
			p.icon(s.kind, int(ix+iw-ic), int(ty+(lr-ic)/2), int(ic), ik)
			lw -= ic + 6*u
		}
		lab(s.label, ix, ty, lw, lr, it.lf, dtLeft, c.mute)
		by := y + h - it.pad - it.bh
		if bar {
			br := rect{int32(ix), int32(by), int32(ix + iw), int32(math.Round(by + it.bh))}
			p.roundAA(br, it.bh/2, c.track, 0)
			if s.ratio > 0 {
				p.roundAA(br, it.bh/2, c.acc, int(ix+iw*s.ratio))
			}
		}
		// değer alanı: etiketle çubuk arası
		v0, v1 := ty+lr, by-3*u
		fsH, vw, fill := v1-v0, iw, 1.15
		if tt, dur := a.totTexts(s); tt != "" {
			// geçen süre + toplam: değerin altında, kart çok basıksa sağında (dar kartta yazı küçülür)
			df := clampF(iw/12, 10*u, it.lf)
			side := fsH-df*1.3 < 20*u
			f, fb := a.fontPx(int(math.Round(df)), 400), a.fontPx(int(math.Round(df)), 600)
			tw := float64(p.measure(tt, fb))
			lc := c.mute
			if side {
				dw := float64(p.measure(dur, f))
				full := iw > df*24
				rx := ix + iw - tw
				p.text(tt, rect{int32(rx), int32(v0), int32(ix + iw + 2), int32(v1)}, dtLeft|dtVCenter|dtSingleLine, fb, c.lab)
				if full {
					p.text(dur, rect{int32(rx - dw - df*.5), int32(v0), int32(rx), int32(v1)}, dtLeft|dtVCenter|dtSingleLine, f, lc)
					tw += dw + df*.5
				}
				vw -= tw + 6*u
			} else {
				dh := df * 1.3
				dw := math.Min(float64(p.measure(dur, f)), iw-tw-df*.5)
				p.text(dur, rect{int32(ix), int32(v1 - dh), int32(ix + dw + 2), int32(v1)}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, f, lc)
				p.text(tt, rect{int32(ix + dw + df*.5), int32(v1 - dh), int32(ix + iw + 4), int32(v1)}, dtLeft|dtVCenter|dtSingleLine, fb, c.lab)
				v1 -= dh
				fsH, fill = v1-v0, 1.05
				v1 -= 3 * u
			}
		}
		fs := clampF(math.Min(fsH*fill, fitW(vw, cap, uc, .4)), 10*u, 220*u)
		p.value(s, ix, (v0+v1)/2, fs, .4, 0, &c)
	}
}

// ---------------------------------------------------------------- panel
func (a *App) drawCards(p *painter, w, top int, sn *snapshot, warnH int) int {
	devs := a.cvShown(sn)
	a.cv.items = a.cv.items[:0]
	if len(devs) == 0 {
		return -1
	}
	pl := p.p
	items, heads, total := a.cvLayout(p, devs, w, a.bbH-top, warnH)
	origin := top - a.scrollY
	u := p.em / 14
	cfg, dr := a.cfg, a.cv.drag
	fr := cvFrame{view: cfg.CardView, unit: cfg.CardTotUnit, w: w, h: a.bbH, top: top, total: total, scroll: a.scrollY,
		pal: pl, em: p.em, bars: cfg.ShowBars, icons: cfg.CardIcons, spark: cfg.CardSpark, light: cfg.Light()}
	for i, hr := range heads {
		fr.heads += fmt.Sprint(devs[i].id, devs[i].name, devs[i].off, hr, "|")
	}
	whole := dr == nil && a.cv.swap == "" && a.msg == "" // üstte geçici bir şey yok
	if !whole || fr != a.cv.frame {
		a.cvBreak(p, w, top)
	}
	old := a.cv.sigs
	if !a.cv.keep {
		old = nil
	}
	sigs := make([]cvSig, 0, len(items))
	a.cv.drawn = 0
	for i, hr := range heads {
		if a.cv.keep {
			break
		}
		hr.top, hr.bottom = hr.top+int32(origin), hr.bottom+int32(origin)
		name, col := devs[i].name, pl.mute
		dot := pl.ok
		if devs[i].off {
			name, dot = name+" · bağlantı yok", pl.hot
		}
		if a.cfg.CardView == "cols" {
			cc := pl.card
			if devs[i].off {
				cc = mixc(pl.bg, cc, .45)
			}
			p.roundAA(hr, 12*u, cc, 0)
			hr.left, hr.top, hr.right = hr.left+int32(10*u), hr.top+int32(10*u), hr.right-int32(10*u)
			hr.bottom = hr.top + int32(20*u)
		}
		d := int32(math.Round(8 * u))
		cy := (hr.top + hr.bottom) / 2
		p.roundAA(rect{hr.left, cy - d/2, hr.left + d, cy - d/2 + d}, float64(d)/2, dot, 0)
		hr.left += d + int32(6*u)
		p.text(name, hr, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, a.fontPx(int(math.Round(13*u)), 600), col)
	}
	for i := range items {
		it := &items[i]
		it.y += origin
		a.cv.items = append(a.cv.items, *it)
		sigs = append(sigs, a.cvSigOf(it))
		if it.y+it.h < top || it.y > a.bbH {
			continue
		}
		if dr != nil && dr.it.s.key == it.s.key { // sürüklenen kartın eski yeri boş çerçeve
			p.frame(rect{int32(it.x), int32(it.y), int32(it.x + it.w), int32(it.y + it.h)}, pl.line, p.e(1.6))
			continue
		}
		r := rect{int32(it.x), int32(it.y), int32(it.x + it.w), int32(it.y + it.h)}
		if i >= len(old) || old[i] != sigs[i] {
			a.cv.drawn++
			p.clipTo(r, func() {
				if a.cv.keep { // eski halini sil
					bg := pl.bg
					if cfg.CardView == "cols" {
						if bg = pl.card; it.off {
							bg = mixc(pl.bg, bg, .45)
						}
					}
					p.fill(r, bg)
				}
				a.drawItem(p, it)
				if a.cv.swap == it.s.key {
					p.ringFrame(r, pl.acc)
				}
			})
		}
		cp := *it
		a.addHit(r, func(mx, my int) { a.cvDown(cp, mx, my) })
	}
	a.cv.frame, a.cv.sigs, a.cv.frameOK = fr, sigs, whole
	if dr != nil {
		if dr.to != "" {
			p.roundAA(dr.mark, 2*u, pl.acc, 0)
		}
		g := dr.it
		g.x, g.y = g.x+dr.dx, g.y+dr.dy
		if a.cfg.CardView == "cols" {
			p.roundAA(rect{int32(g.x - 4), int32(g.y), int32(g.x + g.w + 4), int32(g.y + g.h)}, 8*u, mixc(pl.card, pl.text, .12), 0)
		}
		a.drawItem(p, &g)
		p.ringFrame(rect{int32(g.x), int32(g.y), int32(g.x + g.w), int32(g.y + g.h)}, pl.acc)
	}
	msg := a.msg
	if a.cv.swap != "" {
		msg = "Yerini değiştireceğiniz karta tıklayın (vazgeçmek için Esc)"
	}
	if msg != "" {
		tw := p.measure(msg, a.fn.normal)
		x, y := (w-tw)/2, a.bbH-p.e(3.4)
		p.roundAA(rect{int32(x - p.e(1.2)), int32(y), int32(x + tw + p.e(1.2)), int32(y + p.e(2.4))}, float64(p.e(1.2)), mixc(pl.card, pl.acc, .3), 0)
		p.text(msg, rect{int32(x), int32(y), int32(x + tw + 4), int32(y + p.e(2.4))}, dtLeft|dtVCenter|dtSingleLine, a.fn.normal, pl.text)
	}
	return total
}

// ---------------------------------------------------------------- fare: taşıma, yer değiştirme, sağ tık
func (a *App) devKeys(dev string) []string {
	var ks []string
	for _, it := range a.cv.items {
		if it.dev == dev {
			ks = append(ks, it.s.key)
		}
	}
	return ks
}

func (a *App) setDevOrder(ks []string) {
	sn := a.snapshot()
	if sn == nil {
		return
	}
	var all []string
	for _, it := range SimpleItems(a.cfg, Filter(a.cfg, sn.machines)) {
		all = append(all, it.Key)
	}
	m := mergeOrder(all, ks)
	in := map[string]bool{}
	for _, k := range m {
		in[k] = true
	}
	for _, k := range ks { // bağlantısı kopuk bilgisayarın sensörleri
		if !in[k] {
			m = append(m, k)
		}
	}
	a.setSimpleOrder(m)
	a.touch()
}

func (a *App) cvDown(it cvItem, mx, my int) {
	if sw := a.cv.swap; sw != "" {
		a.cv.swap = ""
		ks := a.devKeys(it.dev)
		i, j := -1, -1
		for n, k := range ks {
			if k == sw {
				i = n
			}
			if k == it.s.key {
				j = n
			}
		}
		if i >= 0 && j >= 0 && i != j {
			ks[i], ks[j] = ks[j], ks[i]
			a.setDevOrder(ks)
		}
		a.invalidate()
		return
	}
	scr0 := a.scrollY
	a.drag = &dragState{
		move: func(x, y int) {
			if a.cv.drag == nil {
				if absInt(x-mx) < 5 && absInt(y-my) < 5 {
					return
				}
				a.cv.drag = &cvDragT{it: it}
			}
			d := a.cv.drag
			d.dx, d.dy = x-mx, y-my
			a.cvTarget(d, x, y)
			a.invalidate()
		},
		up: func() {
			d := a.cv.drag
			a.cv.drag = nil
			if d != nil && d.to != "" && a.scrollY == scr0 {
				a.setDevOrder(moveNear(a.devKeys(it.dev), it.s.key, d.to, d.after))
			}
			a.invalidate()
		},
	}
}

// cvTarget: imlece en yakın öğe; ilk yarısındaysa önüne, ikinci yarısındaysa arkasına konur.
func (a *App) cvTarget(d *cvDragT, x, y int) {
	d.to = ""
	var best *cvItem
	bd := 80 * 80
	for i := range a.cv.items {
		o := &a.cv.items[i]
		if o.dev != d.it.dev || o.s.key == d.it.s.key {
			continue
		}
		dx := max(o.x-x, x-(o.x+o.w), 0)
		dy := max(o.y-y, y-(o.y+o.h), 0)
		if v := dx*dx + dy*dy; v < bd {
			bd, best = v, o
		}
	}
	if best == nil {
		return
	}
	hz := false // aynı satırda başka öğe varsa sola/sağa, yoksa üste/alta
	for i := range a.cv.items {
		o := &a.cv.items[i]
		hz = hz || (o.dev == best.dev && o.s.key != best.s.key && absInt(o.y-best.y) < 3)
	}
	d.to = best.s.key
	if hz {
		d.after = x > best.x+best.w/2
		px := best.x - 6
		if d.after {
			px = best.x + best.w + 2
		}
		d.mark = rect{int32(px), int32(best.y), int32(px + 4), int32(best.y + best.h)}
		return
	}
	d.after = y > best.y+best.h/2
	py := best.y - 4
	if d.after {
		py = best.y + best.h
	}
	d.mark = rect{int32(best.x), int32(py), int32(best.x + best.w), int32(py + 4)}
}

func (a *App) cvAt(x, y int) *cvItem {
	if a.mode != "panel" || a.cfg.Design != "cards" || y < a.bbH-a.viewH {
		return nil
	}
	for i := range a.cv.items {
		it := &a.cv.items[i]
		if x >= it.x && x < it.x+it.w && y >= it.y && y < it.y+it.h {
			return it
		}
	}
	return nil
}

func (a *App) setCardView(v string) {
	a.cfg.CardView = v
	a.scrollY = 0
	a.touch()
	a.invalidate()
}
func (a *App) nextCardView() {
	for i, v := range cardViews {
		if v[0] == a.cfg.CardView {
			a.setCardView(cardViews[(i+1)%len(cardViews)][0])
			return
		}
	}
}

func menuAdd(m, fl uintptr, id int, t string) {
	call(pAppendMenuW, m, fl, uintptr(id), uintptr(unsafe.Pointer(u16p(t))))
}
func checked(on bool) uintptr {
	if on {
		return 8
	}
	return 0
}

// cardMenu: karta sağ tık
func (a *App) cardMenu(it cvItem) {
	key := it.s.key
	m, cm := call(pCreatePopupMenu), call(pCreatePopupMenu)
	defer call(pDestroyMenu, m)
	menuAdd(m, 1|2, 0, it.s.label) // GRAYED|DISABLED: başlık
	call(pAppendMenuW, m, 0x800, 0, 0)
	menuAdd(m, 0, 1, "Başka kartla yer değiştir")
	for i, b := range cardBgs {
		menuAdd(cm, checked(a.cfg.CardBg[key] == b.id), 20+i, b.name)
	}
	call(pAppendMenuW, m, 0x10, cm, uintptr(unsafe.Pointer(u16p("Arka plan rengi"))))
	menuAdd(m, 0, 2, "Yeniden adlandır…")
	menuAdd(m, 0, 3, "Bu sensörü gizle")
	if a.cfg.CardHideZero {
		menuAdd(m, checked(a.cfg.CardKeepZero[key]), 6, "0 olsa da göster")
	}
	if a.totOf(&it.s) != nil {
		menuAdd(m, 0, 4, "Toplamı sıfırla…")
	}
	call(pAppendMenuW, m, 0x800, 0, 0)
	menuAdd(m, 0, 5, "Program menüsü…")
	var pt point
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForegroundWnd, a.hwnd)
	id := int(call(pTrackPopupMenu, m, 0x102, i32(int(pt.x)), i32(int(pt.y)), 0, a.hwnd, 0))
	switch {
	case id == 1:
		a.cv.swap = key
	case id == 2:
		if t, ok := a.prompt("Yeniden adlandır", "Kartta görünecek ad (boş bırakırsan asıl adına döner):", it.s.label); ok {
			if t = strings.TrimSpace(t); t == "" {
				delete(a.cfg.Renames, key)
			} else if t != it.s.label {
				a.cfg.Renames[key] = t
			}
			a.touch()
		}
	case id == 3:
		a.setHidden(key, true)
		a.flash("Gizlendi. Geri getirmek için: Düzenle → Gizle / Adlandır", true)
	case id == 4:
		a.resetTot(key)
	case id == 5:
		a.menu()
	case id == 6:
		a.toggleKeepZero(key)
	case id >= 20 && id < 20+len(cardBgs):
		if b := cardBgs[id-20].id; b == "" {
			delete(a.cfg.CardBg, key)
		} else {
			a.cfg.CardBg[key] = b
		}
		a.touch()
	}
	a.invalidate()
}

func (a *App) toggleKeepZero(key string) {
	if a.cfg.CardKeepZero[key] {
		delete(a.cfg.CardKeepZero, key)
	} else {
		a.cfg.CardKeepZero[key] = true
	}
	a.touch()
	a.invalidate()
}

// keepZeroMenu: şu anda 0 olduğu için gizlenenler ve 0 olsa da gösterilmesi istenenler (740-939)
func (a *App) keepZeroMenu() uintptr {
	m := call(pCreatePopupMenu)
	a.cv.keepK = nil
	if sn := a.snapshot(); sn != nil {
		for _, d := range a.cvDevs(sn) {
			first := true
			for _, s := range d.s {
				on := a.cfg.CardKeepZero[s.key]
				if len(a.cv.keepK) >= 200 || (!on && !a.cv.zero.hide[s.key]) {
					continue
				}
				if first {
					if len(a.cv.keepK) > 0 {
						call(pAppendMenuW, m, 0x800, 0, 0)
					}
					menuAdd(m, 1|2, 0, d.name)
					first = false
				}
				menuAdd(m, checked(on), 740+len(a.cv.keepK), strings.TrimSpace(s.label+"   "+s.num+" "+s.unit))
				a.cv.keepK = append(a.cv.keepK, s.key)
			}
		}
	}
	if len(a.cv.keepK) == 0 {
		menuAdd(m, 1|2, 0, "Şu anda 0 olduğu için gizlenen yok")
	}
	return m
}

// keepZeroPopup: düzenleme ekranındaki düğme
func (a *App) keepZeroPopup() {
	m := a.keepZeroMenu()
	defer call(pDestroyMenu, m)
	var pt point
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForegroundWnd, a.hwnd)
	if id := int(call(pTrackPopupMenu, m, 0x102, i32(int(pt.x)), i32(int(pt.y)), 0, a.hwnd, 0)); id != 0 {
		a.cardMenuPick(id)
	}
}

// cardSubMenu / cardMenuPick: program menüsündeki "Kart tasarımı" bölümü (700-939)
func (a *App) cardSubMenu() uintptr {
	cfg, m := a.cfg, call(pCreatePopupMenu)
	for i, v := range cardViews {
		menuAdd(m, checked(cfg.Design == "cards" && cfg.CardView == v[0]), 700+i, "Görünüm: "+v[1])
	}
	call(pAppendMenuW, m, 0x800, 0, 0)
	menuAdd(m, checked(cfg.CardIcons), 710, "Donanım simgesi")
	menuAdd(m, checked(cfg.CardSpark), 711, "Geçmiş grafiği")
	menuAdd(m, checked(cfg.CardHideZero), 714, "Değeri 0 olanları gizle")
	if cfg.CardHideZero {
		call(pAppendMenuW, m, 0x10, a.keepZeroMenu(), uintptr(unsafe.Pointer(u16p("0 olsa da göster"))))
	}
	menuAdd(m, checked(cfg.CardTotNet), 712, "Ağ kartlarında toplam veri")
	menuAdd(m, checked(cfg.CardTotDisk), 713, "Disk kartlarında toplam veri")
	call(pAppendMenuW, m, 0x800, 0, 0)
	for i, v := range totUnits {
		menuAdd(m, checked(cfg.CardTotUnit == v[0]), 720+i, "Toplamın birimi: "+v[1])
	}
	menuAdd(m, 0, 730, "Tüm toplamları sıfırla…")
	return m
}

var totUnits = [][2]string{{"auto", "Otomatik"}, {"mb", "MB"}, {"gb", "GB"}}

func (a *App) cardMenuPick(id int) bool {
	cfg := a.cfg
	switch {
	case id >= 700 && id < 700+len(cardViews):
		cfg.Design = "cards"
		a.setCardView(cardViews[id-700][0])
	case id == 710:
		cfg.CardIcons = !cfg.CardIcons
	case id == 711:
		cfg.CardSpark = !cfg.CardSpark
	case id == 712:
		cfg.CardTotNet = !cfg.CardTotNet
	case id == 713:
		cfg.CardTotDisk = !cfg.CardTotDisk
	case id == 714:
		cfg.CardHideZero = !cfg.CardHideZero
	case id >= 720 && id < 720+len(totUnits):
		cfg.CardTotUnit = totUnits[id-720][0]
	case id == 730:
		a.resetAllTot()
	case id >= 740 && id < 740+len(a.cv.keepK):
		a.toggleKeepZero(a.cv.keepK[id-740])
		return true
	default:
		return false
	}
	a.touch()
	a.invalidate()
	return true
}
