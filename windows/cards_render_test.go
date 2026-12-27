//go:build windows

package main

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// cardsApp: pencere açmadan, bellekteki tampona çizen App. Ayar dosyası geçici klasördedir.
func cardsApp(t testing.TB, w, h int) (*App, *snapshot) {
	js := os.Getenv("LHM_JSON")
	if js == "" {
		t.Skip("LHM_JSON verilmedi (data.json yolu)")
	}
	a := &App{mode: "panel", brushes: map[uint32]uintptr{}, pens: map[uint32]uintptr{}, fontCache: map[[2]int]uintptr{}, pensW: map[[2]uint32]uintptr{}}
	a.cfg = DefaultConfig()
	a.cfg.Sources = []Source{{ID: "1", Addr: "10.0.0.1:8085"}, {ID: "2", Addr: "10.0.0.2:8085"}}
	if c := os.Getenv("LHM_CFG"); c != "" {
		b, err := os.ReadFile(c)
		if err != nil || json.Unmarshal(b, a.cfg) != nil {
			t.Fatal("LHM_CFG okunamadı")
		}
	}
	a.cfg.Normalize()
	a.cfg.Design = "cards"
	a.cfgPath = filepath.Join(t.TempDir(), "ayarlar.json")
	sn := &snapshot{when: time.Now(), errs: map[string]string{}, nSrc: len(a.cfg.Sources)}
	b, err := os.ReadFile(js)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range a.cfg.Sources {
		var root Node
		if err := json.Unmarshal(b, &root); err != nil {
			t.Fatal(err)
		}
		for _, m := range root.Children {
			Annotate(m, s.ID+"|", s.ID+"|")
			m.Addr, m.Text = s.Addr, "PC "+s.ID
			sn.machines = append(sn.machines, m)
		}
	}
	sn.idx = buildIndex(sn.machines)
	a.snap = sn
	a.bbDC = call(pCreateCompatibleDC, 0)
	a.bbBmp = a.makeDIB(a.bbDC, w, h)
	a.bbOld = call(pSelectObject, a.bbDC, a.bbBmp)
	a.bbW, a.bbH = w, h
	call(pSetBkMode, a.bbDC, transparent)
	a.cvData(sn)
	for k, r := range a.cv.tot {
		r.Start -= int64(len(k)%9) * 5 * 3600 * 1000
		r.Base = float64(len(k)) * 1.7e9
	}
	a.record(sn)
	for k, d := range a.hist {
		v := d[0]
		a.hist[k] = nil
		for i := 0; i < 90; i++ {
			a.hist[k] = append(a.hist[k], v*(1+.25*math.Sin(float64(i)/6+float64(len(k)))))
		}
	}
	return a, sn
}

func (a *App) renderTest() {
	a.render(a.bbW, a.bbH)
	call(pGdiFlush)
}

// tick: yeni veri gelmiş gibi; seçilen sensörlerin değeri değişir
func (a *App) tick(sn *snapshot, n int, set func(i int, n *Node)) *snapshot {
	i := 0
	for _, d := range a.cvDevs(sn) {
		for _, s := range d.s {
			set(i, sn.idx[s.key])
			i++
		}
	}
	nx := *sn
	nx.when = sn.when.Add(time.Duration(n) * time.Second)
	a.snap = &nx
	a.cvData(&nx)
	a.record(&nx)
	return &nx
}

// Kısmi çizim, baştan çizimle piksel piksel aynı olmalı.
func TestPartialDraw(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, theme := range []string{"dark", "light"} {
		for _, size := range [][2]int{{1902, 991}, {900, 620}} {
			for _, v := range cardViews {
				a, sn := cardsApp(t, size[0], size[1])
				a.cfg.Theme, a.cfg.CardView = theme, v[0]
				a.renderTest()
				for step := 0; step < 4; step++ {
					sn = a.tick(sn, 2, func(i int, n *Node) {
						if v, u, ok := ParseVal(n.Value); ok && i%3 == step%3 && v != 0 {
							n.Value = strings.Replace(strconv.FormatFloat(v*1.07+.3, 'f', 1, 64), ".", ",", 1) + " " + u
						}
					})
					if step == 2 {
						a.cfg.CardBg[a.cv.items[1].s.key] = "blue"
					}
					a.renderTest()
					keep, drawn := a.cv.keep, a.cv.drawn
					got := append([]uint32(nil), a.bits...)
					a.cv.frameOK = false
					a.renderTest()
					bad := 0
					for i := range got {
						if got[i]&0xffffff != a.bits[i]&0xffffff {
							bad++
						}
					}
					if bad > 0 {
						t.Fatalf("%s %v %s adım %d: %d piksel farklı", theme, size, v[0], step, bad)
					}
					if step == 3 {
						t.Logf("%s %v %s: kısmi=%v, çizilen %d / %d", theme, size, v[0], keep, drawn, len(a.cv.items))
						if !keep || drawn == 0 || drawn >= len(a.cv.items) {
							t.Fatal("kısmi çizim çalışmadı")
						}
					}
				}
				a.renderTest() // hiçbir şey değişmedi
				if a.cv.drawn != 0 {
					t.Fatal("değişmeyen öğe yeniden çizildi:", a.cv.drawn)
				}
				a.msg = "deneme" // geçici mesaj iz bırakmamalı
				a.renderTest()
				a.msg = ""
				a.renderTest()
				if a.cv.keep {
					t.Fatal("mesajdan sonra baştan çizilmeli")
				}
			}
		}
	}
}

// 0 olanlar gizlenir, 0'dan çıkınca gelir
func TestZeroCards(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a, sn := cardsApp(t, 1902, 991)
	a.cfg.CardHideZero = false
	a.renderTest()
	all, zero := len(a.cv.items), ""
	for _, it := range a.cv.items {
		if isZeroNum(it.s.num) {
			zero = it.s.key
		}
	}
	a.cfg.CardHideZero = true
	a.renderTest()
	has := func() bool {
		for _, k := range a.cv.items {
			if k.s.key == zero {
				return true
			}
		}
		return false
	}
	t.Logf("hepsi %d, 0 gizliyken %d", all, len(a.cv.items))
	if zero == "" || has() || len(a.cv.items) >= all {
		t.Fatal("0 gizlenmedi")
	}
	_, u, _ := ParseVal(sn.idx[zero].Value)
	val := func(s string, sec int) {
		sn = a.tick(sn, sec, func(_ int, n *Node) {
			if n == sn.idx[zero] {
				n.Value = s + " " + u
			}
		})
		a.renderTest()
	}
	val("7,0", 2)
	if !has() {
		t.Fatal("değer gelince görünmeli")
	}
	val("0,0", 2)
	if !has() {
		t.Fatal("hemen gizlenmemeli")
	}
	val("0,0", 61)
	if has() {
		t.Fatal("bir dakika sonra gizlenmeli")
	}
	// "0 olsa da göster": gizlenenler menüsünden seçilince görünür, yeniden seçilince gizlenir
	pick := func() {
		call(pDestroyMenu, a.keepZeroMenu())
		for i, k := range a.cv.keepK {
			if k == zero {
				a.cardMenuPick(740 + i)
				a.renderTest()
				return
			}
		}
		t.Fatal("sensör menüde yok")
	}
	pick()
	if !has() {
		t.Fatal("0 olsa da görünmeli")
	}
	src := a.cfg.Sources[0]
	for _, s := range a.cfg.Sources {
		if strings.HasPrefix(zero, s.ID+"|") {
			src = s
		}
	}
	if d := a.extractPC(src, false); len(d.CardKeepZero) != 1 {
		t.Fatal("cihaz dosyasına yazılmadı", d.CardKeepZero)
	}
	pick()
	if has() {
		t.Fatal("seçim kalkınca gizlenmeli")
	}
}

func TestAutoBackup(t *testing.T) {
	a, _ := cardsApp(t, 900, 620)
	a.cfg.CardBg["1|/x"] = "blue"
	_ = os.MkdirAll(a.bakDir(), 0o755)
	for i := 10; i < 30; i++ {
		_ = os.WriteFile(filepath.Join(a.bakDir(), "otomatik-2020-01-"+itoa(i)+".txt"), []byte("{}"), 0o644)
	}
	a.autoBackup()
	l := a.autoBackups()
	if len(l) != autoKeep {
		t.Fatal("yedek sayısı", len(l))
	}
	raw, err := os.ReadFile(l[len(l)-1])
	if err != nil {
		t.Fatal(err)
	}
	var bf backupFile
	nc := DefaultConfig()
	if json.Unmarshal(raw, &bf) != nil || bf.Kind != "tum" || json.Unmarshal(bf.Config, nc) != nil {
		t.Fatal("yedek okunamadı")
	}
	if nc.CardBg["1|/x"] != "blue" || len(nc.Sources) != len(a.cfg.Sources) || len(bf.Totals) != len(a.cv.tot) || len(bf.Totals) == 0 {
		t.Fatal("yedek eksik")
	}
	want := len(bf.Totals)
	a.cv.tot = map[string]*totRec{}
	a.restoreTotals(bf.Totals)
	a.cv.tot = nil
	if a.loadTot(); len(a.cv.tot) != want {
		t.Fatal("toplamlar geri gelmedi")
	}
}

func TestCardsRender(t *testing.T) {
	out := os.Getenv("LHM_RENDER_OUT")
	if out == "" {
		t.Skip("LHM_RENDER_OUT verilmedi")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	save := func(a *App, name string) {
		a.renderTest()
		img := image.NewRGBA(image.Rect(0, 0, a.bbW, a.bbH))
		for i, p := range a.bits {
			img.Set(i%a.bbW, i/a.bbW, color.RGBA{uint8(p >> 16), uint8(p >> 8), uint8(p), 255})
		}
		f, err := os.Create(filepath.Join(out, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_ = png.Encode(f, img)
		t.Logf("%s: %d öğe, içerik %d / %d", name, len(a.cv.items), a.contentH, a.viewH)
	}
	a, sn := cardsApp(t, 1902, 991)
	for _, v := range cardViews {
		a.cfg.CardView = v[0]
		save(a, "win-"+v[0])
	}
	// küçük pencere, açık tema, renkli kart, kopuk bilgisayar, sürükleme
	b, _ := cardsApp(t, 900, 620)
	b.cfg.Theme = "light"
	dv := b.cvDevs(sn)
	b.cfg.CardBg[dv[0].s[0].key] = "blue"
	b.cfg.CardBg[dv[0].s[1].key] = "green"
	if len(b.cfg.Sources) > 1 {
		ad := b.cfg.Sources[1].Addr
		b.snap.errAddrs, b.snap.errs[ad] = []string{ad}, "yok"
		b.snap.machines = b.snap.machines[:1]
	}
	save(b, "win-kucuk-acik")
	// sürükle-bırak: ilk kartı üçüncünün arkasına
	it, to := b.cv.items[0], b.cv.items[2]
	before := b.devKeys(it.dev)
	if b.cvAt(to.x+5, to.y+5) == nil {
		t.Fatal("sağ tık kartı bulamadı")
	}
	d := &cvDragT{it: it, dx: to.x - it.x + 30, dy: to.y - it.y + 10}
	b.cvTarget(d, to.x+to.w-4, to.y+to.h-4)
	if d.to != to.s.key || !d.after {
		t.Fatalf("hedef %+v", d)
	}
	b.cv.drag = d
	save(b, "win-surukle")
	b.cv.drag = nil
	b.setDevOrder(moveNear(before, it.s.key, d.to, d.after))
	b.renderTest()
	if after := b.devKeys(it.dev); after[0] != before[1] || after[1] != before[2] || after[2] != before[0] {
		t.Fatalf("sıra %v", after[:3])
	}
	// yer değiştirme
	ks := b.devKeys(it.dev)
	b.cv.swap = ks[0]
	b.cvDown(b.cv.items[3], 0, 0)
	b.renderTest()
	if n := b.devKeys(it.dev); n[0] != ks[3] || n[3] != ks[0] {
		t.Fatal("yer değiştirme")
	}
	// toplamlar dosyaya yazılıp geri okunur
	b.saveTot()
	n := len(b.cv.tot)
	b.cv.tot = nil
	b.loadTot()
	if n == 0 || len(b.cv.tot) != n {
		t.Fatal("toplam dosyası", n, len(b.cv.tot))
	}
}

func BenchmarkCards(b *testing.B) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a, _ := cardsApp(b, 1902, 991)
	for _, v := range cardViews {
		b.Run(v[0], func(b *testing.B) {
			a.cfg.CardView = v[0]
			for i := 0; i < b.N; i++ {
				a.cv.frameOK = false // baştan çizim
				a.renderTest()
			}
		})
	}
}

// TestReplay: LHM_SEQ klasöründeki kaydedilmiş gerçek verileri (<sıra>-<kaynak>.json) sırayla oynatır;
// her adımda kısmi ve baştan çizimi art arda ölçer ve sonucun aynı olduğuna bakar.
func TestReplay(t *testing.T) {
	dir := os.Getenv("LHM_SEQ")
	if dir == "" {
		t.Skip("LHM_SEQ verilmedi")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, v := range cardViews {
		a, sn := cardsApp(t, 1902, 991)
		a.cfg.CardView, a.hist, a.cv.zero, a.cv.last = v[0], nil, zeroHide{}, nil
		var part, full time.Duration
		n, drawn, shown := 0, 0, 0
		for round := 0; round < 2; round++ { // ilk turda geçmiş çizgileri dolar
			for i := 0; i < 60; i++ {
				nx := &snapshot{when: sn.when.Add(2 * time.Second), errs: map[string]string{}, nSrc: sn.nSrc}
				for si, s := range a.cfg.Sources {
					b, err := os.ReadFile(filepath.Join(dir, itoa(i)+"-"+itoa(si)+".json"))
					var root Node
					if err != nil || json.Unmarshal(b, &root) != nil {
						nx.errs[s.Addr] = "yok"
						nx.errAddrs = append(nx.errAddrs, s.Addr)
						continue
					}
					for _, m := range root.Children {
						Annotate(m, s.ID+"|", s.ID+"|")
						m.Addr = s.Addr
						nx.machines = append(nx.machines, m)
					}
				}
				nx.idx = buildIndex(nx.machines)
				sn, a.snap = nx, nx
				a.cvData(nx)
				a.record(nx)
				t0 := time.Now()
				a.renderTest()
				t1 := time.Now()
				keep, d := a.cv.keep, a.cv.drawn
				got := append([]uint32(nil), a.bits...)
				a.cv.frameOK = false
				t2 := time.Now()
				a.renderTest()
				t3 := time.Now()
				for i := range got {
					if got[i]&0xffffff != a.bits[i]&0xffffff {
						t.Fatal("kısmi çizim farklı", v[0], i)
					}
				}
				if round == 1 && keep {
					n++
					part, full = part+t1.Sub(t0), full+t3.Sub(t2)
					drawn, shown = drawn+d, shown+len(a.cv.items)
				}
			}
		}
		if n == 0 {
			t.Fatal("hiç kısmi çizim olmadı")
		}
		k := float64(n) * 1e6
		t.Logf("%-6s kısmi %.1f ms (%d/%d kart), baştan %.1f ms, adım %d", v[0], float64(part)/k, drawn/n, shown/n, float64(full)/k, n)
	}
}
