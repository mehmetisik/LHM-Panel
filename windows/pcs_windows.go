//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"
)

// Bilgisayara özel ayarlar: anahtarlar "<kaynakID>|..." ile başlar. Her bilgisayarın ayarları
// ayar klasöründeki cihazlar\<adres>.json dosyasında tutulur ("@|" önekiyle, kaynak ID'sinden bağımsız).
// Bilgisayara bağlanılınca dosya okunup o oturumdaki ID'ye çevrilerek yüklenir; bağlantı kesilince,
// adres değişince ve her ayar kaydında dosya güncellenir.
const pcPH = "@|"

type pcData struct {
	Hidden       []string          `json:"hidden,omitempty"`
	Order        []string          `json:"order,omitempty"`
	HideTitles   []string          `json:"hideTitles,omitempty"`
	SimpleOrder  []string          `json:"simpleOrder,omitempty"`
	Renames      map[string]string `json:"renames,omitempty"`
	Sizes        map[string]Size   `json:"sizes,omitempty"`
	Pos          map[string]Pos    `json:"pos,omitempty"`
	Dash         []Widget          `json:"dash,omitempty"`
	TbKeys       []string          `json:"tbKeys,omitempty"`
	TbColor      map[string]string `json:"tbColor,omitempty"`
	TbLabel      map[string]string `json:"tbLabel,omitempty"`
	LogKeys      []string          `json:"logKeys,omitempty"`
	CardBg       map[string]string `json:"cardBg,omitempty"`
	CardKeepZero []string          `json:"cardKeepZero,omitempty"`
	NoPanel      bool              `json:"noPanel,omitempty"`
	NoTb         bool              `json:"noTb,omitempty"`
	TbBg         string            `json:"tbBg,omitempty"`
	Global       *pcGlobal         `json:"global,omitempty"`
}

// pcGlobal: bilgisayara bağlıyken yapılan genel görünüm ayarları. Tek bilgisayara bağlanılırken
// (başka bağlı bilgisayar yokken) bu ayarlar da geri yüklenir.
type pcGlobal struct {
	HideEmptyGroups bool      `json:"hideEmptyGroups"`
	ShowMinMax      bool      `json:"showMinMax"`
	Title           string    `json:"title"`
	Theme           string    `json:"theme"`
	Layout          string    `json:"layout"`
	Align           string    `json:"align"`
	Scale           float64   `json:"scale"`
	ShowBars        bool      `json:"showBars"`
	BarColor        string    `json:"barColor"`
	BarOpacity      float64   `json:"barOpacity"`
	BarHeat         bool      `json:"barHeat"`
	HideGrpAll      bool      `json:"hideGrpAll"`
	Design          string    `json:"design"`
	SimpleHw        bool      `json:"simpleHw"`
	DashRowH        []float64 `json:"dashRowH"`
	Guides          bool      `json:"guides"`
	HideBar         bool      `json:"hideBar"`
	TbOn            bool      `json:"tbOn"`
	TbUnit          bool      `json:"tbUnit"`
	TbMode          string    `json:"tbMode"`
	TbVert          bool      `json:"tbVert"`
	TbFX            int       `json:"tbFx"`
	TbFY            int       `json:"tbFy"`
	TbDX            int       `json:"tbDx"`
	GameOn          bool      `json:"gameOn"`
	GameCorner      int       `json:"gameCorner"`
	GameFree        bool      `json:"gameFree"`
	TbFont          int       `json:"tbFont"`
	GameFont        int       `json:"gameFont"`
	TbAlpha         int       `json:"tbAlpha"`
	GameAlpha       int       `json:"gameAlpha"`
	GameX           int       `json:"gameX"`
	GameY           int       `json:"gameY"`
	LogOn           bool      `json:"logOn"`
	TbBg            string    `json:"tbBg"`
	TbFill          bool      `json:"tbFill"`
	CardView        string    `json:"cardView,omitempty"`
}

func globalOf(c *Config) *pcGlobal {
	return &pcGlobal{c.HideEmptyGroups, c.ShowMinMax, c.Title, c.Theme, c.Layout, c.Align, c.Scale, c.ShowBars,
		c.BarColor, c.BarOpacity, c.BarHeat, c.HideGrpAll, c.Design, c.SimpleHw, append([]float64(nil), c.DashRowH...),
		c.Guides, c.HideBar, c.TbOn, c.TbUnit, c.TbMode, c.TbVert, c.TbFX, c.TbFY, c.TbDX, c.GameOn, c.GameCorner, c.GameFree, c.TbFont, c.GameFont, c.TbAlpha, c.GameAlpha, c.GameX, c.GameY, c.LogOn, c.TbBg, c.TbFill, c.CardView}
}

func (g *pcGlobal) applyTo(c *Config) {
	c.HideEmptyGroups, c.ShowMinMax, c.Title, c.Theme, c.Layout, c.Align, c.Scale, c.ShowBars = g.HideEmptyGroups, g.ShowMinMax, g.Title, g.Theme, g.Layout, g.Align, g.Scale, g.ShowBars
	c.BarColor, c.BarOpacity, c.BarHeat, c.HideGrpAll, c.Design, c.SimpleHw, c.DashRowH = g.BarColor, g.BarOpacity, g.BarHeat, g.HideGrpAll, g.Design, g.SimpleHw, g.DashRowH
	c.Guides, c.HideBar, c.TbOn, c.TbUnit, c.TbMode, c.TbVert, c.TbFX, c.TbFY, c.TbDX = g.Guides, g.HideBar, g.TbOn, g.TbUnit, g.TbMode, g.TbVert, g.TbFX, g.TbFY, g.TbDX
	c.GameOn, c.GameCorner, c.GameFree, c.TbFont, c.GameFont, c.TbAlpha, c.GameAlpha, c.GameX, c.GameY, c.LogOn = g.GameOn, g.GameCorner, g.GameFree, g.TbFont, g.GameFont, g.TbAlpha, g.GameAlpha, g.GameX, g.GameY, g.LogOn
	c.TbBg, c.TbFill = g.TbBg, g.TbFill
	if g.CardView != "" { // eski cihaz dosyalarında yok
		c.CardView = g.CardView
	}
}

func (a *App) machineName(addr string) string {
	if sn := a.snapshot(); sn != nil {
		for _, m := range sn.machines {
			if m.Addr == addr && strings.TrimSpace(m.Text) != "" {
				return m.Text
			}
		}
	}
	return ""
}

// ---------------------------------------------------------------- cihaz dosyaları
type devFile struct {
	Addr  string `json:"addr"`
	Name  string `json:"name"`
	Label string `json:"label,omitempty"`
	Data  pcData `json:"data"`
}

func (a *App) devDir() string { return filepath.Join(filepath.Dir(a.cfgPath), "cihazlar") }

func devSafe(addr string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(addr)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "bos"
	}
	return b.String()
}

func (a *App) devPath(addr string) string { return filepath.Join(a.devDir(), devSafe(addr)+".json") }

func (a *App) saveDev(addr, name string, d pcData) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return
	}
	b, err := json.MarshalIndent(devFile{Addr: addr, Name: name, Label: a.devLabel(addr), Data: d}, "", "  ")
	if err != nil {
		return
	}
	if a.devCache == nil {
		a.devCache = map[string]string{}
	}
	if a.devCache[addr] == string(b) {
		return
	}
	_ = os.MkdirAll(a.devDir(), 0o755)
	tmp := a.devPath(addr) + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil && os.Rename(tmp, a.devPath(addr)) == nil {
		a.devCache[addr] = string(b)
	}
}

func (a *App) loadDev(addr string) (pcData, bool) {
	var f devFile
	b, err := os.ReadFile(a.devPath(addr))
	if err != nil || json.Unmarshal(b, &f) != nil {
		return pcData{}, false
	}
	return f.Data, true
}

// persistDevices: bağlı her bilgisayarın ayarlarını kendi dosyasına yazar (değişmediyse yazmaz).
func (a *App) persistDevices() {
	for i, s := range a.cfg.Sources {
		if strings.TrimSpace(s.Addr) == "" {
			continue
		}
		if a.ov != nil && a.ov.kind == "addr" && a.ov.idx == i {
			continue // adres yazılırken yarım adrese dosya açma
		}
		name := a.lhmName(s.Addr)
		for _, e := range a.cfg.SavedPCs {
			if name == "" && e.Addr == strings.TrimSpace(s.Addr) {
				name = e.Name
			}
		}
		a.saveDev(s.Addr, name, a.extractPC(s, false))
	}
}

// migrateDevices: eski sürümde ayar listesinde duran bilgisayar verilerini dosyalara taşır.
func (a *App) migrateDevices() {
	for i := range a.cfg.SavedPCs {
		e := &a.cfg.SavedPCs[i]
		if len(e.Data) == 0 {
			continue
		}
		var d pcData
		if json.Unmarshal(e.Data, &d) == nil {
			if _, ok := a.loadDev(e.Addr); !ok {
				a.saveDev(e.Addr, e.Name, d)
			}
		}
		e.Data = nil
	}
}

// ---------------------------------------------------------------- cihaz listesi
func (a *App) upsertSaved(addr, name string) bool {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return false
	}
	for i := range a.cfg.SavedPCs {
		e := &a.cfg.SavedPCs[i]
		if e.Addr == addr {
			if name != "" && e.Name != name {
				e.Name = name
				return true
			}
			return false
		}
	}
	a.cfg.SavedPCs = append(a.cfg.SavedPCs, SavedPC{Addr: addr, Name: name})
	return true
}

// rememberPCs: bağlı bilgisayarları (ve adlarını) cihaz listesine işler.
func (a *App) rememberPCs() {
	ch := false
	for i, s := range a.cfg.Sources {
		if a.ov != nil && a.ov.kind == "addr" && a.ov.idx == i {
			continue
		}
		if n := a.lhmName(s.Addr); n != "" && a.upsertSaved(s.Addr, n) { // yalnızca gerçekten yanıt veren cihazlar
			ch = true
		}
	}
	if ch {
		a.touch()
	}
}

func (a *App) isConnected(addr string) bool {
	for _, s := range a.cfg.Sources {
		if strings.EqualFold(strings.TrimSpace(s.Addr), strings.TrimSpace(addr)) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- ayarları çıkar / yükle
// extractPC: kaynağın ayarlarını "@|" öneki ile toplar; remove=true ise canlı yapılandırmadan siler.
func (a *App) extractPC(s Source, remove bool) pcData {
	cfg := a.cfg
	pre := s.ID + "|"
	ph := func(k string) string { return pcPH + strings.TrimPrefix(k, pre) }
	var d pcData
	split := func(in []string) (kept, taken []string) {
		for _, k := range in {
			if strings.HasPrefix(k, pre) {
				taken = append(taken, ph(k))
			} else {
				kept = append(kept, k)
			}
		}
		if kept == nil {
			kept = []string{}
		}
		return
	}
	d.NoPanel, d.NoTb, d.TbBg = s.NoPanel, s.NoTb, s.TbBg
	var k1, k2, k3, k4, k5, k6 []string
	k6, d.LogKeys = split(cfg.LogKeys)
	d.Global = globalOf(cfg)
	k1, d.Hidden = split(cfg.Hidden)
	k2, d.Order = split(cfg.Order)
	k3, d.HideTitles = split(cfg.HideTitles)
	k4, d.SimpleOrder = split(cfg.SimpleOrder)
	k5, d.TbKeys = split(cfg.TbKeys)
	if remove {
		cfg.Hidden, cfg.Order, cfg.HideTitles, cfg.SimpleOrder, cfg.TbKeys, cfg.LogKeys = k1, k2, k3, k4, k5, k6
	}
	for k, v := range cfg.Renames {
		if strings.HasPrefix(k, pre) {
			if d.Renames == nil {
				d.Renames = map[string]string{}
			}
			d.Renames[ph(k)] = v
			if remove {
				delete(cfg.Renames, k)
			}
		}
	}
	for k, v := range cfg.TbColor {
		if strings.HasPrefix(k, pre) {
			if d.TbColor == nil {
				d.TbColor = map[string]string{}
			}
			d.TbColor[ph(k)] = v
			if remove {
				delete(cfg.TbColor, k)
			}
		}
	}
	for k, v := range cfg.CardBg {
		if strings.HasPrefix(k, pre) {
			if d.CardBg == nil {
				d.CardBg = map[string]string{}
			}
			d.CardBg[ph(k)] = v
			if remove {
				delete(cfg.CardBg, k)
			}
		}
	}
	for k, v := range cfg.CardKeepZero {
		if v && strings.HasPrefix(k, pre) {
			d.CardKeepZero = append(d.CardKeepZero, ph(k))
			if remove {
				delete(cfg.CardKeepZero, k)
			}
		}
	}
	for k, v := range cfg.TbLabel {
		if strings.HasPrefix(k, pre) {
			if d.TbLabel == nil {
				d.TbLabel = map[string]string{}
			}
			d.TbLabel[ph(k)] = v
			if remove {
				delete(cfg.TbLabel, k)
			}
		}
	}
	for k, v := range cfg.Sizes {
		if strings.HasPrefix(k, pre) {
			if d.Sizes == nil {
				d.Sizes = map[string]Size{}
			}
			d.Sizes[ph(k)] = v
			if remove {
				delete(cfg.Sizes, k)
			}
		}
	}
	for k, v := range cfg.Pos {
		if strings.HasPrefix(k, pre) {
			if d.Pos == nil {
				d.Pos = map[string]Pos{}
			}
			d.Pos[ph(k)] = v
			if remove {
				delete(cfg.Pos, k)
			}
		}
	}
	var keepW []Widget
	for _, w := range cfg.Dash {
		all := len(w.Keys) > 0
		for _, k := range w.Keys {
			all = all && strings.HasPrefix(k, pre)
		}
		if all {
			nw := w
			nw.Keys = nil
			for _, k := range w.Keys {
				nw.Keys = append(nw.Keys, ph(k))
			}
			d.Dash = append(d.Dash, nw)
		} else {
			keepW = append(keepW, w)
		}
	}
	if remove {
		cfg.Dash = keepW
	}
	return d
}

// restorePC: dosyadaki ayarları verilen kaynak ID'sine yükler (önce o ID'ye ait eski kalıntıları siler).
func (a *App) restorePC(d pcData, id string) {
	cfg := a.cfg
	a.extractPC(Source{ID: id}, true) // bu ID'ye ait bayat anahtarlar temizlensin
	pre := id + "|"
	rp := func(k string) string { return pre + strings.TrimPrefix(k, pcPH) }
	add := func(dst []string, src []string) []string {
		have := map[string]bool{}
		for _, k := range dst {
			have[k] = true
		}
		for _, k := range src {
			if nk := rp(k); !have[nk] {
				dst = append(dst, nk)
			}
		}
		return dst
	}
	cfg.Hidden = add(cfg.Hidden, d.Hidden)
	cfg.Order = add(cfg.Order, d.Order)
	cfg.HideTitles = add(cfg.HideTitles, d.HideTitles)
	cfg.SimpleOrder = add(cfg.SimpleOrder, d.SimpleOrder)
	cfg.TbKeys = add(cfg.TbKeys, d.TbKeys)
	cfg.LogKeys = add(cfg.LogKeys, d.LogKeys)
	for i := range cfg.Sources {
		if cfg.Sources[i].ID == id {
			cfg.Sources[i].NoPanel, cfg.Sources[i].NoTb, cfg.Sources[i].TbBg = d.NoPanel, d.NoTb, d.TbBg
		}
	}
	if d.Global != nil && len(cfg.Sources) <= 1 { // tek bağlı cihaz: görünüm ayarları da onunki olsun
		d.Global.applyTo(cfg)
		cfg.Normalize()
	}
	for k, v := range d.Renames {
		cfg.Renames[rp(k)] = v
	}
	for k, v := range d.TbColor {
		cfg.TbColor[rp(k)] = v
	}
	for k, v := range d.CardBg {
		cfg.CardBg[rp(k)] = v
	}
	for _, k := range d.CardKeepZero {
		cfg.CardKeepZero[rp(k)] = true
	}
	for k, v := range d.TbLabel {
		cfg.TbLabel[rp(k)] = v
	}
	for k, v := range d.Sizes {
		cfg.Sizes[rp(k)] = v
	}
	for k, v := range d.Pos {
		cfg.Pos[rp(k)] = v
	}
	for _, w := range d.Dash {
		nw := w
		nw.Keys = nil
		for _, k := range w.Keys {
			nw.Keys = append(nw.Keys, rp(k))
		}
		cfg.Dash = append(cfg.Dash, nw)
	}
}

// stashSource: bilgisayarın bağlantısı kesilirken ayarlarını dosyasına yazar ve canlı yapılandırmadan çıkarır.
func (a *App) stashSource(s Source) {
	d := a.extractPC(s, true)
	addr := strings.TrimSpace(s.Addr)
	if addr == "" {
		return
	}
	name := a.lhmName(addr)
	a.devCache = nil
	a.saveDev(addr, name, d)
	a.upsertSaved(addr, name)
	_, ok := a.loadDev(addr)
	logNote(fmt.Sprintf("cihaz kaydedildi %s (id %s): %s dosya=%v", addr, s.ID, d.summary(), ok))
}

func (d *pcData) summary() string {
	des := "-"
	if d.Global != nil {
		des = d.Global.Design
	}
	return fmt.Sprintf("gizli=%d ad=%d sıra=%d basit=%d konum=%d boyut=%d dash=%d görevçubuğu=%d tasarım=%s",
		len(d.Hidden), len(d.Renames), len(d.Order), len(d.SimpleOrder), len(d.Pos), len(d.Sizes), len(d.Dash), len(d.TbKeys), des)
}

func (a *App) freeID() string {
	used := map[string]bool{}
	for _, s := range a.cfg.Sources {
		used[s.ID] = true
	}
	n := 1
	for used[itoa(n)] {
		n++
	}
	return itoa(n)
}

// addSaved: cihaz listesinden tek tıkla bağlanır; o cihazın kayıtlı ayarları geri gelir.
func (a *App) addSaved(addr string) {
	if a.isConnected(addr) {
		a.flash("Bu cihaz zaten bağlı", false)
		return
	}
	id := a.freeID()
	a.cfg.Sources = append(a.cfg.Sources, Source{ID: id, Addr: addr})
	if d, ok := a.loadDev(addr); ok {
		a.restorePC(d, id)
		logNote(fmt.Sprintf("cihaz yüklendi %s (id %s): %s", addr, id, d.summary()))
	} else {
		a.restorePC(pcData{}, id)
		logNote(fmt.Sprintf("cihaz bağlandı %s (id %s): kayıtlı dosya YOK (%s)", addr, id, a.devPath(addr)))
	}
	a.view = "src"
	a.afterDeviceSwitch()
	a.flash("Bağlandı — bu cihazın ayarları yüklendi ✓", true)
}

// forgetSaved: cihazı listeden ve ayar dosyasını diskten siler (bağlıysa dokunmaz).
func (a *App) forgetSaved(addr string) {
	if a.isConnected(addr) {
		a.flash("Bağlı cihaz silinemez — önce × ile bağlantıyı kes", false)
		return
	}
	out := a.cfg.SavedPCs[:0:0]
	for _, e := range a.cfg.SavedPCs {
		if e.Addr != addr {
			out = append(out, e)
		}
	}
	a.cfg.SavedPCs = out
	_ = os.Remove(a.devPath(addr))
	delete(a.devCache, addr)
	a.moveTot(addr, "")
	a.touch()
	a.invalidate()
}

// switchSourceAddr: bir satırın adresi değiştirildiğinde eski cihazın ayarlarını dosyasına yazar,
// yeni cihazın dosyadaki ayarlarını yükler. Aynı adres zaten bağlıysa yinelenen satırı kaldırır.
func (a *App) switchSourceAddr(idx int, from string) {
	if idx < 0 || idx >= len(a.cfg.Sources) {
		return
	}
	src := &a.cfg.Sources[idx]
	to := strings.TrimSpace(src.Addr)
	from = strings.TrimSpace(from)
	if to == "" || to == from {
		return
	}
	for j, o := range a.cfg.Sources {
		if j != idx && strings.EqualFold(strings.TrimSpace(o.Addr), to) {
			// aynı cihaz iki kez eklenmez
			if from != "" {
				src.Addr = from
			} else {
				a.cfg.Sources = append(a.cfg.Sources[:idx], a.cfg.Sources[idx+1:]...)
			}
			a.flash("Bu cihaz zaten ekli", false)
			return
		}
	}
	if from != "" {
		old := *src
		old.Addr = from
		a.stashSource(old)
	}
	if d, ok := a.loadDev(to); ok {
		a.restorePC(d, src.ID)
	} else {
		a.restorePC(pcData{}, src.ID)
	}
	a.upsertSaved(to, "")
	a.afterDeviceSwitch()
}

// afterDeviceSwitch: cihaz ayarları yüklendikten sonra pencereyi ve yan pencereleri günceller.
func (a *App) afterDeviceSwitch() {
	a.devCache = nil // dosyalar bir sonraki kayıtta kesin yazılsın
	a.saveConfig()
	a.mu.Lock()
	a.snap = nil
	a.mu.Unlock()
	a.scrollY = 0
	call(pSetWindowTextW, a.hwnd, uintptr(unsafe.Pointer(u16p(a.title()))))
	a.syncEdits()
	a.tbRefresh()
	a.gameRefresh()
	a.startFetch()
	a.invalidate()
}

// ---------------------------------------------------------------- çevrimiçi durumu
const wmProbe = 0x8004

func (a *App) probeDevices() {
	if time.Since(a.probeAt) < 8*time.Second || !atomic.CompareAndSwapInt32(&a.probing, 0, 1) {
		return
	}
	a.probeAt = time.Now()
	var addrs []string
	for _, e := range a.cfg.SavedPCs {
		if !a.isConnected(e.Addr) {
			addrs = append(addrs, e.Addr)
		}
	}
	hwnd := a.hwnd
	go func() {
		defer atomic.StoreInt32(&a.probing, 0)
		defer func() { _ = recover() }()
		res := map[string]bool{}
		for _, ad := range addrs {
			resp, err := probeClient.Get(BaseURL(ad) + "/data.json")
			if err == nil {
				res[ad] = resp.StatusCode == 200
				resp.Body.Close()
			} else {
				res[ad] = false
			}
		}
		a.mu.Lock()
		a.online = res
		a.mu.Unlock()
		call(pPostMessageW, hwnd, wmProbe, 0, 0)
	}()
}

func (a *App) isOnline(addr string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.online[addr]
}

// onlineKnown: durum kontrolü yapılmış mı, sonucu ne.
func (a *App) onlineKnown(addr string) (bool, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	v, ok := a.online[addr]
	return v, ok
}

// changeDevAddr: aynı bilgisayarın IP/adresi değişince adresi günceller; ayarlar ve (bağlıysa) bağlantı aynen kalır.
func (a *App) changeDevAddr(old string) {
	old = strings.TrimSpace(old)
	name := ""
	for _, e := range a.cfg.SavedPCs {
		if e.Addr == old {
			name = e.Name
		}
	}
	label := "Bu bilgisayarın yeni adresi (IP veya IP:port).\nAyarları aynen korunur."
	if name != "" {
		label = name + " — yeni adres (IP veya IP:port).\nAyarları aynen korunur."
	}
	nw, ok := a.prompt("IP değiştir", label, old)
	nw = strings.TrimSpace(nw)
	if !ok || nw == "" || strings.EqualFold(nw, old) {
		return
	}
	if !strings.Contains(nw, ":") && !strings.Contains(old, "://") {
		if _, port, found := strings.Cut(old, ":"); found {
			nw += ":" + port // port yazılmadıysa eskisini koru
		}
	}
	for _, e := range a.cfg.SavedPCs {
		if strings.EqualFold(e.Addr, nw) {
			a.box("Bu adres zaten listede başka bir cihaz olarak var:\n"+nw+"\n\nÖnce o kaydı × ile sil, sonra tekrar dene.", 0x30)
			return
		}
	}
	// bağlıysa ayarları güncel haliyle dosyaya yaz, sonra adresi değiştir (kaynak ID'si ve anahtarlar aynı kalır)
	a.persistDevices()
	for i := range a.cfg.Sources {
		if strings.EqualFold(strings.TrimSpace(a.cfg.Sources[i].Addr), old) {
			a.cfg.Sources[i].Addr = nw
		}
	}
	for i := range a.cfg.SavedPCs {
		if a.cfg.SavedPCs[i].Addr == old {
			a.cfg.SavedPCs[i].Addr = nw
		}
	}
	if _, err := os.Stat(a.devPath(old)); err == nil {
		_ = os.Remove(a.devPath(nw))
		_ = os.Rename(a.devPath(old), a.devPath(nw))
	}
	if d, ok := a.loadDev(nw); ok { // dosyanın içindeki adres de yenilensin
		a.devCache = nil
		a.saveDev(nw, name, d)
	}
	a.mu.Lock()
	delete(a.online, old)
	a.mu.Unlock()
	a.probeAt = time.Time{}
	a.moveTot(old, nw)
	logNote("cihaz adresi değişti: " + old + " → " + nw)
	a.saveConfig()
	a.startFetch()
	a.invalidate()
	a.flash("Adres güncellendi: "+nw+" — ayarlar korundu", true)
}

// ---------------------------------------------------------------- kullanıcının verdiği cihaz adı
func (a *App) devLabel(addr string) string {
	addr = strings.TrimSpace(addr)
	for _, e := range a.cfg.SavedPCs {
		if strings.EqualFold(e.Addr, addr) {
			return strings.TrimSpace(e.Label)
		}
	}
	return ""
}

// lhmName: LHM'nin bildirdiği asıl bilgisayar adı (kullanıcı adı uygulanmadan önceki).
func (a *App) lhmName(addr string) string {
	if n := a.origName[addr]; n != "" {
		return n
	}
	return a.machineName(addr)
}

// applyLabels: yeni gelen verideki bilgisayar adlarını kullanıcının verdiği adlarla değiştirir.
// Böylece panel, görev çubuğu balonu, oyun göstergesi ve listeler hep aynı adı gösterir;
// Windows yeniden kurulup bilgisayar adı değişse bile görünen ad ve ayarlar aynı kalır.
func (a *App) applyLabels(sn *snapshot) {
	if sn == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.origName == nil {
		a.origName = map[string]string{}
	}
	for _, m := range sn.machines {
		if m.labeled {
			continue
		}
		a.origName[m.Addr] = m.Text
		if l := a.devLabel(m.Addr); l != "" {
			m.Text = l
		}
		m.labeled = true
	}
}

// renameDev: listedeki cihaza ad verir (boş = LHM'nin adına dön).
func (a *App) renameDev(addr string) {
	cur := a.devLabel(addr)
	orig := a.lhmName(addr)
	if cur == "" {
		cur = orig
	}
	lbl := "Bu bilgisayar için ad (her yerde bu ad görünür).\nBoş bırakırsan LHM'deki ada döner."
	if orig != "" {
		lbl = "Bu bilgisayar için ad (her yerde bu ad görünür).\nLHM'deki adı: " + orig + "  —  boş bırakırsan bu ada döner."
	}
	nw, ok := a.prompt("Bilgisayar adı", lbl, cur)
	if !ok {
		return
	}
	nw = strings.TrimSpace(nw)
	if nw == orig {
		nw = ""
	}
	for i := range a.cfg.SavedPCs {
		if strings.EqualFold(a.cfg.SavedPCs[i].Addr, strings.TrimSpace(addr)) {
			a.cfg.SavedPCs[i].Label = nw
		}
	}
	// bağlıysa şu anki veride ve eski "Adlandır" kaydında da uygula
	if sn := a.snapshot(); sn != nil {
		a.mu.Lock()
		for _, m := range sn.machines {
			if strings.EqualFold(m.Addr, strings.TrimSpace(addr)) {
				delete(a.cfg.Renames, m.key)
				if nw != "" {
					m.Text = nw
				} else if o := a.origName[m.Addr]; o != "" {
					m.Text = o
				}
			}
		}
		a.mu.Unlock()
	}
	a.devCache = nil
	logNote("cihaz adı: " + addr + " → " + nw)
	a.saveConfig()
	a.tbRefresh()
	a.gameTick()
	a.invalidate()
	if nw == "" {
		a.flash("Ad kaldırıldı — LHM'deki ad kullanılıyor", true)
	} else {
		a.flash("Bilgisayar adı: "+nw, true)
	}
}
