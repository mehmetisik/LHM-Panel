//go:build windows

package main

import (
	"strings"
)

// ---------------------------------------------------------------- araç çubuğu (düzenleme)
func (a *App) drawToolbar(p *painter, w, top int) int {
	cfg := a.cfg
	pl := p.p
	pad := p.e(.8)
	f := newFlow(a, p, pad, top+p.e(.5), w-2*pad)
	f.btn("Gizle / Adlandır", a.view == "tree", func() { a.setView("tree") })
	f.btn("Sensör sırası", a.view == "order", func() { a.setView("order") })
	f.btn("Dashboard", a.view == "dash", func() { a.setView("dash") })
	f.btn("Bilgisayarlar", a.view == "src", func() { a.setView("src") })
	if a.msg != "" {
		c := pl.ok
		if !a.msgOK {
			c = pl.hot
		}
		f.sep()
		f.label(a.msg, c)
	}
	f.nl()
	switch a.view {
	case "tree":
		f.label("Başlık", pl.mute)
		f.edit(a.edTitle, p.e(13))
		f.label("Ara", pl.mute)
		f.edit(a.edSearch, p.e(15))
		f.btn("Bulunanları göster", false, func() { a.bulk(true) })
		f.btn("Bulunanları gizle", false, func() { a.bulk(false) })
		f.nl()
		f.check("Boş grupları gizle", cfg.HideEmptyGroups, func() { cfg.HideEmptyGroups = !cfg.HideEmptyGroups; a.touch() })
		f.check("Min/Max göster", cfg.ShowMinMax, func() { cfg.ShowMinMax = !cfg.ShowMinMax; a.touch() })
		f.check("Değer çubuğu", cfg.ShowBars, func() { cfg.ShowBars = !cfg.ShowBars; a.touch() })
		// çubuk rengi
		r, g, b := ParseHex(cfg.BarColor)
		x, y := f.at(p.e(2.4))
		sw := rect{int32(x), int32(y + p.e(.2)), int32(x + p.e(2.4)), int32(y + f.rowH - p.e(.2))}
		p.round(sw, rgb(r, g, b), pl.line, p.e(.5), true)
		a.addHit(sw, func(int, int) { a.pickBarColor() })
		f.label("Yoğunluk", pl.mute)
		f.slider(cfg.BarOpacity, 8, 80, p.e(7), func(v float64) { cfg.BarOpacity = v })
		f.check("Isıya göre renk", cfg.BarHeat, func() { cfg.BarHeat = !cfg.BarHeat; a.touch() })
		f.check("Gizlenenleri listeden çıkar ("+itoa(len(cfg.Hidden))+")", cfg.EditHideOff, func() { cfg.EditHideOff = !cfg.EditHideOff; a.touch() })
		f.label("Yenileme", pl.mute)
		f.edit(a.edInterval, p.e(4))
		f.label("sn", pl.mute)
		f.sep()
		f.btn("Ayarları kopyala", false, func() {
			if a.setClipboardText(a.exportJSON()) {
				a.flash("Ayarlar panoya kopyalandı ✓", true)
			} else {
				a.flash("Pano açılamadı", false)
			}
		})
		f.btn("Panodan yükle", false, func() { a.importClipboard() })
		f.btn("Dosyaya kaydet…", false, func() { a.saveSettingsFile() })
		f.btn("Dosyadan yükle…", false, func() { a.loadSettingsFile() })
		f.btn("Tümünü sıfırla…", false, func() { a.resetAll() })
		f.nl()
		f.label("Kart tasarımı:", pl.mute)
		f.check("Simge", cfg.CardIcons, func() { cfg.CardIcons = !cfg.CardIcons; a.touch() })
		f.check("Geçmiş grafiği", cfg.CardSpark, func() { cfg.CardSpark = !cfg.CardSpark; a.touch() })
		f.check("0 olanları gizle", cfg.CardHideZero, func() { cfg.CardHideZero = !cfg.CardHideZero; a.touch() })
		if cfg.CardHideZero {
			f.btn("0 olsa da göster…", false, func() { a.keepZeroPopup() })
		}
		f.check("Ağda toplam veri", cfg.CardTotNet, func() { cfg.CardTotNet = !cfg.CardTotNet; a.touch() })
		f.check("Diskte toplam veri", cfg.CardTotDisk, func() { cfg.CardTotDisk = !cfg.CardTotDisk; a.touch() })
		f.label("Birim", pl.mute)
		for _, v := range totUnits {
			f.btn(v[1], cfg.CardTotUnit == v[0], func() { cfg.CardTotUnit = v[0]; a.touch(); a.invalidate() })
		}
		f.btn("Toplamları sıfırla…", false, func() { a.resetAllTot() })
	case "order":
		f.check("Donanım adını göster", cfg.SimpleHw, func() { cfg.SimpleHw = !cfg.SimpleHw; a.touch() })
		f.btn("Sıralamayı sıfırla", false, func() { cfg.SimpleOrder = []string{}; a.touch(); a.flash("Sıra sıfırlandı ✓", true) })
		f.label("Satırları ▲ ▼ ile ya da sol baştaki noktalı tutamaçtan sürükleyerek sırala (Kart ve Basit tasarımlarında ortaktır).", pl.mute)
	case "dash":
		f.label("Kadran, grafik ve sayı parçaları. Parça eklemek için \"Gizle / Adlandır\" listesinde sensör satırının yanındaki + düğmesini kullan.", pl.mute)
	case "src":
		f.btn("+ Bilgisayar ekle", false, func() { a.addSource() })
		f.btn("Bağlan / Yenile", false, func() { a.startFetch() })
		f.label("LHM'de Options → Remote Web Server → Run açık olmalı. Adres örn. 192.168.1.10:8085", pl.mute)
	}
	bottom := f.bottom() + p.e(.5)
	p.fill(rect{0, int32(bottom), int32(w), int32(bottom + 1)}, pl.line)
	return bottom + 1
}

// ---------------------------------------------------------------- gövde
func (a *App) drawEditBody(p *painter, w, top int) int {
	sn := a.snapshot()
	pl := p.p
	if sn == nil || (a.view != "src" && len(sn.machines) == 0) {
		msg := "Bağlı bilgisayar yok. \"Bilgisayarlar\" bölümünden adres ekle."
		if len(a.cfg.Sources) > 0 && sn == nil {
			msg = "Bağlanılıyor…"
		}
		if a.view == "src" {
			return a.drawSources(p, w, top, sn)
		}
		p.text(msg, rect{int32(p.e(1)), int32(top + p.e(1)), int32(w - p.e(1)), int32(top + p.e(4))}, dtLeft|dtWordBreak, a.fn.normal, pl.mute)
		return 0
	}
	switch a.view {
	case "order":
		return a.drawOrder(p, w, top, sn)
	case "src":
		return a.drawSources(p, w, top, sn)
	case "dash":
		return a.drawDashEditor(p, w, top, sn)
	}
	return a.drawTree(p, w, top, sn)
}

// ---------------------------------------------------------------- ağaç
type trow struct {
	n    *Node
	lvl  int
	kids bool
}

func (a *App) isOpen(n *Node, lvl int) bool {
	if a.q != "" {
		return true
	}
	if v, ok := a.open[n.key]; ok {
		return v
	}
	return lvl < 2
}

func (a *App) treeRows(sn *snapshot) []trow {
	cfg := a.cfg
	hid := map[string]bool{}
	for _, k := range cfg.Hidden {
		hid[k] = true
	}
	var walk func(n *Node, lvl int) ([]trow, bool, bool)
	walk = func(n *Node, lvl int) ([]trow, bool, bool) {
		var kids []trow
		allGone, anyMatch := true, false
		for _, c := range n.Children {
			r, g, m := walk(c, lvl+1)
			if !g {
				allGone = false
			}
			if len(r) > 0 && m {
				anyMatch = true
			}
			kids = append(kids, r...)
		}
		gone := cfg.EditHideOff && (hid[n.key] || (len(n.Children) > 0 && allGone))
		match := a.q == "" || strings.Contains(strings.ToLower(n.Text+" "+cfg.Renames[n.key]), a.q) || anyMatch
		if gone || !match {
			return nil, gone, match
		}
		rows := []trow{{n, lvl, len(n.Children) > 0}}
		if len(n.Children) > 0 && a.isOpen(n, lvl) {
			rows = append(rows, kids...)
		}
		return rows, false, match
	}
	var out []trow
	for _, m := range sn.machines {
		r, _, _ := walk(m, 1)
		out = append(out, r...)
	}
	return out
}

func (a *App) setHidden(key string, hide bool) {
	cfg := a.cfg
	out := cfg.Hidden[:0]
	for _, k := range cfg.Hidden {
		if k != key {
			out = append(out, k)
		}
	}
	cfg.Hidden = out
	if hide {
		cfg.Hidden = append(cfg.Hidden, key)
	}
	a.touch()
}

func (a *App) bulk(show bool) {
	if a.q == "" {
		a.flash("Önce arama kutusuna bir şey yaz", false)
		return
	}
	sn := a.snapshot()
	if sn == nil {
		return
	}
	n := 0
	var walk func(x *Node)
	walk = func(x *Node) {
		if len(x.Children) == 0 && strings.Contains(strings.ToLower(x.Text+" "+a.cfg.Renames[x.key]), a.q) {
			a.setHidden(x.key, !show)
			n++
		}
		for _, c := range x.Children {
			walk(c)
		}
	}
	for _, m := range sn.machines {
		walk(m)
	}
	if n == 0 {
		a.flash("Eşleşen sensör yok", false)
		return
	}
	word := "gizlendi"
	if show {
		word = "gösterildi"
	}
	a.flash(itoa(n)+" sensör "+word, true)
}

func (a *App) drawTree(p *painter, w, top int, sn *snapshot) int {
	cfg := a.cfg
	pl := p.p
	rows := a.treeRows(sn)
	rh := p.e(2.1)
	pad := p.e(.8)
	origin := top - a.scrollY
	hid := map[string]bool{}
	for _, k := range cfg.Hidden {
		hid[k] = true
	}
	renW, valW := p.e(13), p.e(8)
	if w < p.e(55) {
		renW, valW = p.e(9), p.e(6)
	}
	if len(rows) == 0 {
		p.text("Eşleşen satır yok.", rect{int32(pad), int32(top + p.e(1)), int32(w - pad), int32(top + p.e(3))}, dtLeft|dtVCenter|dtSingleLine, a.fn.normal, pl.mute)
		return 0
	}
	for i, r := range rows {
		y := origin + i*rh
		if y+rh < top || y > a.bbH {
			continue
		}
		n := r.n
		key := n.key
		off := hid[key]
		x := pad + (r.lvl-1)*p.e(1.5)
		cy := y + rh/2
		if r.kids {
			twr := rect{int32(x), int32(y), int32(x + p.e(1.3)), int32(y + rh)}
			if a.isOpen(n, r.lvl) {
				p.tri(x+p.e(.6), cy, p.e(.35), 1, pl.mute)
			} else {
				p.tri(x+p.e(.6), cy, p.e(.35), 3, pl.mute)
			}
			lvl := r.lvl
			a.addHit(twr, func(int, int) { a.open[key] = !a.isOpen(n, lvl); a.invalidate() })
		}
		bs := p.e(1.15)
		cbr := rect{int32(x + p.e(1.4)), int32(cy - bs/2), int32(x + p.e(1.4) + bs), int32(cy - bs/2 + bs)}
		p.checkbox(cbr, !off)
		hr := cbr
		hr.left, hr.right, hr.top, hr.bottom = hr.left-int32(p.e(.2)), hr.right+int32(p.e(.2)), int32(y), int32(y+rh)
		a.addHit(hr, func(int, int) { a.setHidden(key, !hid[key]); a.invalidate() })
		// sağ taraf
		rx := w - pad - p.e(.6)
		val := n.Value
		p.text(val, rect{int32(rx - valW), int32(y), int32(rx), int32(y + rh)}, dtRight|dtVCenter|dtSingleLine|dtEndEllipsis, a.fn.small, pl.mute)
		rx -= valW + p.e(.5)
		if !r.kids && n.SensorId != "" {
			pb := rect{int32(rx - p.e(1.7)), int32(y + p.e(.2)), int32(rx), int32(y + rh - p.e(.2))}
			p.round(pb, pl.card, pl.acc, p.e(.5), true)
			p.text("+", pb, dtCenter|dtVCenter|dtSingleLine, a.fn.bold, pl.acc)
			a.addHit(pb, func(int, int) { a.widgetMenu(key) })
			rx -= p.e(2.2)
		}
		rb := rect{int32(rx - renW), int32(y + p.e(.2)), int32(rx), int32(y + rh - p.e(.2))}
		p.round(rb, pl.card, pl.line, p.e(.5), true)
		ph := "yeni ad"
		if r.lvl == 1 {
			ph = "bilgisayar adı"
		}
		editing := a.ov != nil && a.ov.kind == "ren" && a.ov.key == key
		if editing {
			eh := p.e(1.4)
			a.placeEdit(a.edOv, rect{rb.left + int32(p.e(.5)), int32(cy - eh/2), rb.right - int32(p.e(.5)), int32(cy + eh/2)})
		} else if rn := cfg.Renames[key]; rn != "" {
			p.text(rn, rect{rb.left + int32(p.e(.5)), rb.top, rb.right - int32(p.e(.4)), rb.bottom}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, a.fn.small, pl.text)
		} else {
			p.text(ph, rect{rb.left + int32(p.e(.5)), rb.top, rb.right - int32(p.e(.4)), rb.bottom}, dtLeft|dtVCenter|dtSingleLine, a.fn.small, mixc(pl.card, pl.mute, .6))
		}
		a.addHit(rb, func(int, int) { a.beginOverlay("ren", key, 0, cfg.Renames[key]) }).cur = 32513 // I-beam
		rx -= renW + p.e(.6)
		nx := int(cbr.right) + p.e(.6)
		col := pl.text
		if off {
			col = pl.mute
		}
		if rx > nx {
			nw := p.measure(n.Text, a.fn.normal)
			p.text(n.Text, rect{int32(nx), int32(y), int32(rx), int32(y + rh)}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, a.fn.normal, col)
			if r.lvl == 1 && n.Addr != "" && nx+nw+p.e(.6) < rx {
				p.text("("+n.Addr+")", rect{int32(nx + nw + p.e(.5)), int32(y), int32(rx), int32(y + rh)}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, a.fn.small, pl.mute)
			}
		}
		p.fill(rect{int32(pad), int32(y + rh - 1), int32(w - pad), int32(y + rh)}, mixc(pl.bg, pl.line, .55))
	}
	return len(rows)*rh + p.e(1)
}

// ---------------------------------------------------------------- basit tasarım sırası
func (a *App) setSimpleOrder(keys []string) {
	cfg := a.cfg
	in := map[string]bool{}
	for _, k := range keys {
		in[k] = true
	}
	out := append([]string{}, keys...)
	for _, k := range cfg.SimpleOrder {
		if !in[k] {
			out = append(out, k)
		}
	}
	cfg.SimpleOrder = out
}

func moveKey(ks []string, from, to int) []string {
	if from < 0 || from >= len(ks) || to < 0 || to >= len(ks) || from == to {
		return ks
	}
	k := ks[from]
	out := append([]string{}, ks[:from]...)
	out = append(out, ks[from+1:]...)
	out = append(out[:to], append([]string{k}, out[to:]...)...)
	return out
}

func (a *App) drawOrder(p *painter, w, top int, sn *snapshot) int {
	cfg := a.cfg
	pl := p.p
	items := SimpleItems(cfg, Filter(cfg, sn.machines))
	rh := p.e(2.1)
	pad := p.e(.8)
	origin := top - a.scrollY
	if len(items) == 0 {
		p.text("Gösterilecek sensör yok.", rect{int32(pad), int32(top + p.e(1)), int32(w - pad), int32(top + p.e(3))}, dtLeft|dtVCenter|dtSingleLine, a.fn.normal, pl.mute)
		return 0
	}
	keys := make([]string, len(items))
	for i, it := range items {
		keys[i] = it.Key
	}
	for i, it := range items {
		y := origin + i*rh
		if y+rh < top || y > a.bbH {
			continue
		}
		cy := y + rh/2
		// tutamaç (noktalar)
		gx := pad + p.e(.3)
		for dx := 0; dx < 2; dx++ {
			for dy := -1; dy <= 1; dy++ {
				px, py := gx+dx*p.e(.45), cy+dy*p.e(.45)
				p.fill(rect{int32(px), int32(py - 1), int32(px + 3), int32(py + 2)}, pl.mute)
			}
		}
		grip := rect{int32(pad), int32(y), int32(pad + p.e(1.6)), int32(y + rh)}
		idx := i
		gh := a.addHit(grip, func(mx, my int) {
			cur := idx
			a.drag = &dragState{
				move: func(x, yy int) {
					to := (yy - (a.listTop() - a.scrollY)) / rh
					ks := make([]string, 0, len(keys))
					for _, it2 := range SimpleItems(cfg, Filter(cfg, sn.machines)) {
						ks = append(ks, it2.Key)
					}
					if to < 0 {
						to = 0
					}
					if to >= len(ks) {
						to = len(ks) - 1
					}
					if to != cur {
						a.setSimpleOrder(moveKey(ks, cur, to))
						cur = to
						a.invalidate()
					}
				},
				up: func() { a.touch() },
			}
		})
		gh.cur = 32646
		// ▲ ▼
		bsz := p.e(1.6)
		rx := w - pad
		down := rect{int32(rx - bsz), int32(cy - bsz/2), int32(rx), int32(cy + bsz/2)}
		up := rect{int32(rx - 2*bsz - p.e(.3)), int32(cy - bsz/2), int32(rx - bsz - p.e(.3)), int32(cy + bsz/2)}
		for j, b := range []rect{up, down} {
			p.round(b, pl.card, pl.line, p.e(.4), true)
			p.tri(int(b.left+b.right)/2, cy, p.e(.35), j, pl.text)
			to := i - 1
			if j == 1 {
				to = i + 1
			}
			from := i
			a.addHit(b, func(int, int) {
				if to >= 0 && to < len(keys) {
					a.setSimpleOrder(moveKey(keys, from, to))
					a.touch()
					a.invalidate()
				}
			})
		}
		rx = int(up.left) - p.e(.8)
		vw := p.e(8)
		p.text(it.Row.Value, rect{int32(rx - vw), int32(y), int32(rx), int32(y + rh)}, dtRight|dtVCenter|dtSingleLine|dtEndEllipsis, a.fn.small, pl.mute)
		rx -= vw + p.e(.5)
		nx := pad + p.e(2)
		if it.Row.Pre != "" {
			pre := it.Row.Pre + " · "
			pw := p.measure(pre, a.fn.small)
			p.text(pre, rect{int32(nx), int32(y), int32(nx + pw), int32(y + rh)}, dtLeft|dtVCenter|dtSingleLine, a.fn.small, pl.mute)
			nx += pw
		}
		if rx > nx {
			p.text(it.Row.Text, rect{int32(nx), int32(y), int32(rx), int32(y + rh)}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, a.fn.normal, pl.text)
		}
		p.fill(rect{int32(pad), int32(y + rh - 1), int32(w - pad), int32(y + rh)}, mixc(pl.bg, pl.line, .55))
	}
	return len(items)*rh + p.e(1)
}

func (a *App) listTop() int { return int(a.clip.top) }

// ---------------------------------------------------------------- bilgisayarlar
func (a *App) drawSources(p *painter, w, top int, sn *snapshot) int {
	cfg := a.cfg
	pl := p.p
	rh := p.e(2.5)
	pad := p.e(.8)
	origin := top - a.scrollY
	off := 0
	if len(cfg.Sources) == 0 {
		p.text("Henüz bilgisayar yok. \"+ Bilgisayar ekle\" ile LibreHardwareMonitor adresini gir.", rect{int32(pad), int32(top + p.e(1)), int32(w - pad), int32(top + p.e(5))}, dtLeft|dtWordBreak, a.fn.normal, pl.mute)
		off = p.e(5)
	}
	for i, s := range cfg.Sources {
		y := origin + off + i*rh
		if y+rh < top || y > a.bbH {
			continue
		}
		cy := y + rh/2
		idx := i
		rem := rect{int32(w - pad - p.e(2)), int32(cy - p.e(1)), int32(w - pad), int32(cy + p.e(1))}
		p.round(rem, pl.card, pl.line, p.e(.5), true)
		p.text("×", rem, dtCenter|dtVCenter|dtSingleLine, a.fn.title, pl.hot)
		a.addHit(rem, func(int, int) { a.removeSource(idx) })
		cx := rem.left - int32(p.e(.6))
		// durum
		st, sc := "", pl.mute
		if sn != nil && strings.TrimSpace(s.Addr) != "" {
			if e, bad := sn.errs[s.Addr]; bad {
				st, sc = e, pl.hot
			} else {
				st, sc = "Bağlı", pl.ok
			}
		}
		stW := p.e(16)
		if w < p.e(70) {
			stW = p.e(7)
		}
		sr := rect{cx - int32(stW), int32(y), cx, int32(y + rh)}
		p.text(st, sr, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, a.fn.small, sc)
		// adres kutusu
		ar := rect{int32(pad), int32(cy - p.e(1)), sr.left - int32(p.e(.6)), int32(cy + p.e(1))}
		p.round(ar, pl.card, pl.line, p.e(.6), true)
		if a.ov != nil && a.ov.kind == "addr" && a.ov.idx == i {
			eh := p.e(1.4)
			a.placeEdit(a.edOv, rect{ar.left + int32(p.e(.6)), int32(cy - eh/2), ar.right - int32(p.e(.6)), int32(cy + eh/2)})
		} else {
			txt, col := s.Addr, pl.text
			if txt == "" {
				txt, col = "192.168.1.10:8085", mixc(pl.card, pl.mute, .6)
			}
			p.text(txt, rect{ar.left + int32(p.e(.6)), ar.top, ar.right - int32(p.e(.4)), ar.bottom}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, a.fn.normal, col)
		}
		a.addHit(ar, func(int, int) { a.beginOverlay("addr", "", idx, cfg.Sources[idx].Addr) }).cur = 32513
	}
	// cihaz listesi: eklenmiş tüm cihazlar (bağlı olanlar "bağlı" görünür, tekrar eklenmez)
	h := off + len(cfg.Sources)*rh + p.e(1)
	if devs := cfg.SavedPCs; len(devs) > 0 {
		hy := origin + h
		p.text("Cihazlar — tıkla: bağlan, o cihazın ayarları geri gelir (birden fazlasına bağlanabilirsin)", rect{int32(pad), int32(hy), int32(w - pad), int32(hy + rh)}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, a.fn.small, pl.mute)
		h += rh
		for _, sv := range devs {
			sv := sv
			conn := a.isConnected(sv.Addr)
			y := origin + h
			h += rh
			if y+rh < top || y > a.bbH {
				continue
			}
			cy := y + rh/2
			x0 := w - pad
			if !conn { // bağlı olmayan cihaz silinebilir
				fr := rect{int32(x0 - p.e(2)), int32(cy - p.e(1)), int32(x0), int32(cy + p.e(1))}
				p.round(fr, pl.card, pl.line, p.e(.5), true)
				p.text("×", fr, dtCenter|dtVCenter|dtSingleLine, a.fn.title, pl.hot)
				a.addHit(fr, func(int, int) { a.forgetSaved(sv.Addr) })
				x0 = int(fr.left) - p.e(.6)
			}
			br := rect{int32(x0 - p.e(8.5)), int32(cy - p.e(1)), int32(x0), int32(cy + p.e(1))}
			_, probed := a.onlineKnown(sv.Addr)
			up := a.isOnline(sv.Addr)
			var lblCol uint32
			var txt string
			dotCol := pl.mute
			switch {
			case conn:
				lblCol, txt, dotCol = pl.hot, "Bağlantıyı kes", pl.ok
			case probed && !up:
				lblCol, txt = pl.mute, "Ağda yok"
			default:
				lblCol, txt, dotCol = pl.ok, "Bağlan", pl.ok
				if !probed {
					dotCol = pl.mute
				}
			}
			p.round(br, pl.card, lblCol, p.e(.5), true)
			p.text(txt, br, dtCenter|dtVCenter|dtSingleLine, a.fn.normal, lblCol)
			p.text("●", rect{int32(pad), int32(y), int32(pad + p.e(1.4)), int32(y + rh)}, dtLeft|dtVCenter|dtSingleLine, a.fn.normal, dotCol)
			label := sv.Addr
			switch {
			case sv.Label != "" && sv.Name != "" && sv.Label != sv.Name:
				label = sv.Label + "   " + sv.Addr + "   (LHM: " + sv.Name + ")"
			case sv.Label != "":
				label = sv.Label + "   " + sv.Addr
			case sv.Name != "":
				label = sv.Name + "   " + sv.Addr
			}
			ipr := rect{br.left - int32(p.e(.6)+p.e(7.5)), int32(cy - p.e(1)), br.left - int32(p.e(.6)), int32(cy + p.e(1))}
			p.round(ipr, pl.card, pl.line, p.e(.5), true)
			p.text("IP değiştir", ipr, dtCenter|dtVCenter|dtSingleLine, a.fn.small, pl.text)
			a.addHit(ipr, func(int, int) { a.changeDevAddr(sv.Addr) })
			nmr := rect{ipr.left - int32(p.e(.6)+p.e(7.5)), ipr.top, ipr.left - int32(p.e(.6)), ipr.bottom}
			p.round(nmr, pl.card, pl.line, p.e(.5), true)
			p.text("Ad değiştir", nmr, dtCenter|dtVCenter|dtSingleLine, a.fn.small, pl.text)
			a.addHit(nmr, func(int, int) { a.renameDev(sv.Addr) })
			left := nmr.left
			// görünürlük: panelde / görev çubuğunda (yalnızca bağlı cihazlar için)
			if conn {
				si := -1
				for j, s := range cfg.Sources {
					if strings.EqualFold(strings.TrimSpace(s.Addr), strings.TrimSpace(sv.Addr)) {
						si = j
						break
					}
				}
				if si >= 0 {
					s := cfg.Sources[si]
					chip := func(right int32, label string, on bool, fn func()) int32 {
						cw := int32(p.e(6.2))
						r := rect{right - cw, nmr.top, right, nmr.bottom}
						col, mark := pl.mute, "☐ "
						if on {
							col, mark = pl.ok, "☑ "
						}
						p.round(r, pl.card, col, p.e(.5), true)
						p.text(mark+label, r, dtCenter|dtVCenter|dtSingleLine, a.fn.small, col)
						a.addHit(r, func(int, int) { fn() })
						return r.left
					}
					cx := left - int32(p.e(.6))
					cx = chip(cx, "Görev ç.", !s.NoTb, func() { a.setSrcVis(si, false) })
					left = chip(cx-int32(p.e(.6)), "Panel", !s.NoPanel, func() { a.setSrcVis(si, true) })
				}
			}
			lr := rect{int32(pad + p.e(1.6)), int32(y), left - int32(p.e(.6)), int32(y + rh)}
			p.text(label, lr, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, a.fn.normal, pl.text)
			if conn {
				a.addHit(br, func(int, int) { a.disconnectAddr(sv.Addr) })
			} else {
				a.addHit(br, func(int, int) { a.addSaved(sv.Addr) })
				a.addHit(lr, func(int, int) { a.addSaved(sv.Addr) })
			}
		}
		h += p.e(1)
	}
	return h
}
