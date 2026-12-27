package main

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// "Kart" tasarımının veri tarafı: Android uygulamasındaki (android\index.html) kuralların aynısı.
// Sensörler bilgisayar başına düz liste halinde toplanır, kısa Türkçe etiket ve donanım türü alır.

type cSens struct {
	key, hw   string // sensörün ve donanımının anahtarı
	label     string
	text      string // LHM'deki asıl ad
	kind, typ string // cpu|gpu|ram|disk|net|mb|bat|psu|other ; temperature|load|throughput...
	num, unit string
	ratio     float64 // 0..1, yoksa -1
	lv        int     // 0 normal, 1 turuncu, 2 kırmızı
}
type cDev struct {
	id, name string
	off      bool // bağlantı yok: son bilinen değerler soluk gösterilir
	s        []cSens
}

var kindTab = []struct {
	re        *regexp.Regexp
	kind, pre string
}{
	{regexp.MustCompile(`cpu`), "cpu", "CPU"},
	{regexp.MustCompile(`gpu|nvidia|^ati$|radeon`), "gpu", "GPU"},
	{regexp.MustCompile(`^(ram|memory)`), "ram", "RAM"},
	{regexp.MustCompile(`^(ssd|hdd|nvme|storage|disk)`), "disk", "Disk"},
	{regexp.MustCompile(`^nic|network`), "net", "Ağ"},
	{regexp.MustCompile(`^(lpc|motherboard|mainboard|superio|chip|ec$)`), "mb", "Anakart"},
	{regexp.MustCompile(`^batt`), "bat", "Pil"},
	{regexp.MustCompile(`^psu`), "psu", "PSU"},
}

// "/intelcpu/0" -> "cpu", "CPU"
func hwKind(id string) (string, string) {
	p := strings.SplitN(strings.TrimPrefix(strings.ToLower(id), "/"), "/", 2)[0]
	for _, k := range kindTab {
		if k.re.MatchString(p) {
			return k.kind, k.pre
		}
	}
	return "other", ""
}

// "/ssd/0/throughput/54" -> "throughput"
func sensType(id string) string {
	p := strings.Split(strings.ToLower(id), "/")
	if len(p) > 2 {
		return p[len(p)-2]
	}
	return ""
}

var labTR = map[string]string{"Temperature": "Sıcaklık", "Package": "Paket", "Total": "Toplam", "Core": "Çekirdek", "Core Max": "Çekirdek en yüksek",
	"Core Average": "Çekirdek ort.", "Hot Spot": "Sıcak nokta", "Memory": "Bellek", "Memory Used": "Bellek kullanılan",
	"Memory Free": "Bellek boş", "Memory Total": "Bellek toplam", "Memory Junction": "Bellek bağlantı", "Used Space": "Doluluk",
	"Total Activity": "Etkinlik", "Read Activity": "Okuma etkinliği", "Write Activity": "Yazma etkinliği", "Read Rate": "Okuma",
	"Write Rate": "Yazma", "Upload Speed": "Yükleme", "Download Speed": "İndirme", "Data Uploaded": "Gönderilen",
	"Data Downloaded": "Alınan", "Free Space": "Boş alan", "Total Space": "Toplam alan", "Network Utilization": "Kullanım",
	"Life": "Ömür", "Data Read": "Okunan", "Data Written": "Yazılan", "Power On Hours": "Çalışma saati", "Power On Count": "Açılma sayısı",
	"Charge Level": "Şarj", "Core (Tctl/Tdie)": "Sıcaklık", "Core (Tctl)": "Sıcaklık", "Core (Tdie)": "Sıcaklık"}
var ramTR = map[string]string{"Memory": "", "Memory Used": "Kullanılan", "Memory Available": "Boş", "Virtual Memory": "Sanal",
	"Virtual Memory Used": "Sanal kullanılan", "Virtual Memory Available": "Sanal boş"}

// pre: görünen önek ("Disk 2"), def: türün asıl öneki ("Disk")
func cardLabel(pre, def, kind, text string) string {
	t := strings.TrimSpace(text)
	if r, ok := ramTR[t]; ok && kind == "ram" {
		t = r
	} else {
		if def != "" && len(t) > len(def) && strings.EqualFold(t[:len(def)+1], def+" ") {
			t = t[len(def)+1:]
		}
		if r, ok := labTR[t]; ok {
			t = r
		} else if n, ok := strings.CutPrefix(t, "Temperature #"); ok {
			t = "Sıcaklık #" + n
		} else if n, ok := strings.CutPrefix(t, "Voltage #"); ok {
			t = "Voltaj #" + n
		}
	}
	if l := strings.TrimSpace(pre + " " + t); l != "" {
		return l
	}
	return "?"
}

var binMul = map[string]float64{"B": 1, "KB": 1 << 10, "MB": 1 << 20, "GB": 1 << 30, "TB": 1 << 40}

func unitMul(u string) float64 { return binMul[strings.TrimSuffix(u, "/s")] }

func fmtCard(v float64, u string) string {
	d := 1
	switch {
	case u == "°C" || u == "%" || u == "RPM" || math.Abs(v) >= 100:
		d = 0
	case u == "V" && math.Abs(v) < 10:
		d = 2
	}
	return strings.Replace(strconv.FormatFloat(v, 'f', d, 64), ".", ",", 1)
}

func (s *cSens) setValue(n *Node) {
	s.ratio = -1
	v, u, ok := ParseVal(n.Value)
	if !ok {
		if s.num = strings.TrimSpace(n.Value); s.num == "" {
			s.num = "-"
		}
		return
	}
	s.num, s.unit = fmtCard(v, u), u
	if u == "RPM" {
		s.unit = "rpm"
	}
	if u == "%" || u == "°C" {
		s.ratio = math.Max(0, math.Min(1, v/100))
	} else if s.typ != "voltage" {
		if mv, mu, ok := ParseVal(n.Max); ok && mv > 0 {
			a, b := unitMul(u), unitMul(mu)
			if a == 0 || b == 0 {
				a, b = 1, 1
			}
			s.ratio = math.Max(0, math.Min(1, v*a/(mv*b)))
		}
	}
	if u == "°C" || (u == "%" && s.typ == "load" && (s.kind == "cpu" || s.kind == "gpu" || s.kind == "ram" || s.text == "Used Space")) {
		if v >= 85 {
			s.lv = 2
		} else if v >= 70 {
			s.lv = 1
		}
	}
}

func cut16(s string) string {
	if r := []rune(strings.TrimSpace(s)); len(r) > 16 {
		return string(r[:16])
	}
	return strings.TrimSpace(s)
}

// hwPrefixes: donanım anahtarı -> etiket öneki. Aynı türden birden fazla varsa numaralanır ("Disk 2").
// Gizli donanımlar da sayılır ki bir şey gizlenince numaralar kaymasın.
func hwPrefixes(cfg *Config, m *Node) map[string]string {
	type hw struct{ key, kind, pre string }
	var list []hw
	cnt := map[string]int{}
	var hasLeaf func(n *Node) bool
	hasLeaf = func(n *Node) bool {
		for _, c := range n.Children {
			if c.HardwareId == "" && (c.SensorId != "" || hasLeaf(c)) {
				return true
			}
		}
		return false
	}
	var walk func(n *Node)
	walk = func(n *Node) {
		for _, c := range n.Children {
			if c.HardwareId != "" && hasLeaf(c) {
				k, p := hwKind(c.HardwareId)
				if k == "net" || k == "other" {
					p = cut16(c.Text)
				}
				cnt[k]++
				list = append(list, hw{c.key, k, p})
			}
			walk(c)
		}
	}
	walk(m)
	out, idx := map[string]string{}, map[string]int{}
	for _, h := range list {
		idx[h.kind]++
		p := h.pre
		if h.kind != "net" && h.kind != "other" && cnt[h.kind] > 1 {
			p += " " + strconv.Itoa(idx[h.kind])
		}
		if r := strings.TrimSpace(cfg.Renames[h.key]); r != "" {
			p = r
		}
		out[h.key] = p
	}
	return out
}

// CardDevs: panelde gösterilecek (gizlenmemiş) sensörler, bilgisayar bilgisayar.
// Sıra "Basit" tasarımla ortaktır (cfg.SimpleOrder).
func CardDevs(cfg *Config, machines []*Node, off map[string]bool) []cDev {
	raw := buildIndex(machines) // Filter, verilen adları Text'e yazar; tür ve yön asıl addan bulunur
	pos := map[string]int{}
	for i, k := range cfg.SimpleOrder {
		pos[k] = i + 1
	}
	var out []cDev
	for _, m := range Filter(cfg, machines) {
		pre := hwPrefixes(cfg, raw[m.key])
		d := cDev{id: m.key, name: m.Text, off: off[m.Addr]}
		var walk func(n, hw *Node)
		walk = func(n, hw *Node) {
			for _, c := range n.Children {
				switch {
				case c.HardwareId != "":
					walk(c, c)
				case !isLeaf(c):
					walk(c, hw)
				case c.Value != "":
					s := cSens{key: c.key, text: raw[c.key].Text, kind: "other", typ: sensType(c.SensorId)}
					def, p := "", ""
					if hw != nil {
						s.hw, p = hw.key, pre[hw.key]
						s.kind, def = hwKind(hw.HardwareId)
					}
					if r := strings.TrimSpace(cfg.Renames[c.key]); r != "" {
						s.label = r
					} else {
						s.label = cardLabel(p, def, s.kind, c.Text)
					}
					s.setValue(c)
					if d.off {
						s.num, s.ratio, s.lv = "—", -1, 0
					}
					d.s = append(d.s, s)
				}
			}
		}
		walk(m, nil)
		sort.SliceStable(d.s, func(i, j int) bool {
			a, b := pos[d.s[i].key], pos[d.s[j].key]
			if a == 0 {
				a = 1 << 30
			}
			if b == 0 {
				b = 1 << 30
			}
			return a < b
		})
		if len(d.s) > 0 {
			out = append(out, d)
		}
	}
	return out
}

// zeroHide: değeri 0 olan sensörler gizlenir. Daha önce 0'dan farklıysa zeroHold kadar beklenir ki
// 0 ile küçük değerler arasında gidip gelen kartlar ekranı oynatıp durmasın. 0'dan çıkan hemen görünür.
type zeroHide struct {
	last map[string]int64 // 0'dan farklı görüldüğü son an (unix ms)
	hide map[string]bool
}

const zeroHold = 60_000

// zeroHoldOf: duran fan birkaç saniyede gizlenir; 0 çevresinde oynayan diğer değerler daha uzun bekler.
func zeroHoldOf(typ string) int64 {
	if typ == "fan" || typ == "control" {
		return 5_000
	}
	return zeroHold
}

// freeze: kart taşınırken gizlenenler değişmesin
func (z *zeroHide) update(key, num string, now, hold int64, freeze bool) {
	if z.last == nil {
		z.last, z.hide = map[string]int64{}, map[string]bool{}
	}
	zero := isZeroNum(num) || num == "-" // "-": donanım değer vermiyor (duran fan denetimi gibi)
	if !zero {
		z.last[key] = now
	}
	if !freeze {
		z.hide[key] = zero && now-z.last[key] >= hold
	}
}

// isZeroNum: ekranda "0", "0,0" gibi yazan değer ("-" ve "—" sıfır değildir)
func isZeroNum(s string) bool { return strings.Contains(s, "0") && strings.Trim(s, "0,.-") == "" }

// mergeOrder: all içinde part'taki anahtarların durduğu yerlere part'ı yeni sırasıyla koyar; diğerleri yerinde kalır.
func mergeOrder(all, part []string) []string {
	in := map[string]bool{}
	for _, k := range part {
		in[k] = true
	}
	out, i := make([]string, 0, len(all)), 0
	for _, k := range all {
		if in[k] && i < len(part) {
			k = part[i]
			i++
		}
		out = append(out, k)
	}
	return out
}

// moveNear: key'i listeden alıp to'nun önüne / arkasına koyar.
func moveNear(ks []string, key, to string, after bool) []string {
	if key == to {
		return ks
	}
	var out []string
	for _, k := range ks {
		if k == key {
			continue
		}
		if k == to && !after {
			out = append(out, key)
		}
		out = append(out, k)
		if k == to && after {
			out = append(out, key)
		}
	}
	return out
}

// ---------------------------------------------------------------- toplam veri (ağ ve disk)
// Kullanıcı sıfırlayana kadar birikir. Ara değer hız x süre ile bulunur; ağda LHM'nin 0,1 GB adımlı
// sayacının izin verdiği aralıkta tutulur. Disk sayacı 1 GB adımlı, gecikmeli ve birimi (1000/1024)
// belirsizdir; yalnızca alt sınır olarak kullanılır (program kapalıyken okunan/yazılan veriyi tamamlar).
type totRec struct {
	Kind  string  `json:"n"` // net | disk
	Start int64   `json:"s"` // sayımın başladığı an (unix ms)
	Base  float64 `json:"b"` // kesinleşen bayt
	Inc   float64 `json:"i"` // Cnt0'dan beri geçen bayt
	Has   bool    `json:"h"` // sayaç var mı
	Cnt0  float64 `json:"c"`
	Cnt   float64 `json:"l"`
	CntAt int64   `json:"lt"`
	At    int64   `json:"t"`
}

func (r *totRec) total() float64 { return r.Base + r.Inc }
func (r *totRec) reset(now int64) {
	r.Start, r.Base, r.Inc, r.Cnt0, r.CntAt, r.At = now, 0, 0, r.Cnt, now, now
}

// bps: bayt/sn, c: sayaç (bayt; has=false ise yok), q: sayacın hassasiyeti (bayt)
func trackTot(r *totRec, kind string, now int64, bps, c, q float64, has bool) *totRec {
	if r == nil {
		return &totRec{Kind: kind, Start: now, Has: has, Cnt0: c, Cnt: c, CntAt: now, At: now}
	}
	dt, disk := math.Max(0, float64(now-r.At)/1000), kind == "disk"
	if has {
		rate := 1.25e9 // bundan hızlı artış gerçek trafik değildir (ağ 10 Gbit/sn, disk 15 GB/sn)
		if disk {
			rate = 1.5e10
		}
		most := rate*math.Max(0, float64(now-r.CntAt)/1000) + 2*q
		rebase := func(c0 float64) { r.Base, r.Inc, r.Cnt0 = r.Base+r.Inc, 0, c0 }
		switch {
		case !r.Has:
			rebase(c)
		case c < r.Cnt: // bilgisayar yeniden başladı
			if !disk && c <= most {
				rebase(0)
			} else {
				rebase(c)
			}
		case c-r.Cnt > most:
			rebase(c)
		}
		if c != r.Cnt {
			r.CntAt = now
		}
		r.Cnt, r.Has = c, true
	}
	if dt <= 90 { // daha uzun aralıkta anlık hız yanıltır; sayaç kullanılır
		r.Inc += bps * dt
	}
	if has {
		d := c - r.Cnt0
		if disk {
			r.Inc = math.Max(r.Inc, d*.93-q)
		} else {
			r.Inc = math.Min(math.Max(r.Inc, math.Max(0, d-q)), d+q)
		}
	}
	r.At = now
	return r
}

func flowDir(kind, text string) string {
	t := strings.ToLower(text)
	switch {
	case kind == "net" && strings.Contains(t, "download"):
		return "d"
	case kind == "net" && strings.Contains(t, "upload"):
		return "u"
	case kind == "disk" && strings.Contains(t, "read"):
		return "r"
	case kind == "disk" && (strings.Contains(t, "write") || strings.Contains(t, "written")):
		return "w"
	}
	return ""
}

func (s *cSens) isFlow() bool {
	return s.typ == "throughput" && flowDir(s.kind, s.text) != ""
}

// flowCounter: donanımın aynı yöndeki "Data ..." sayacı
func flowCounter(hw *Node, kind, dir string) (c, q float64, ok bool) {
	var walk func(n *Node)
	walk = func(n *Node) {
		for _, x := range n.Children {
			if x.HardwareId != "" {
				continue
			}
			if v, u, good := ParseVal(x.Value); good && sensType(x.SensorId) == "data" && flowDir(kind, x.Text) == dir && unitMul(u) > 0 {
				c, q, ok = v*unitMul(u), .1*unitMul(u), true
				if kind == "disk" {
					q = unitMul(u)
				}
			}
			walk(x)
		}
	}
	if hw != nil {
		walk(hw)
	}
	return
}

// totKey: kaynak ID'si değişebildiği için kayıtlar adresle tutulur ("192.168.1.10:8085|/nic/...").
func totKey(cfg *Config, key string) string {
	s := cfg.SrcOf(key)
	if s == nil {
		return key
	}
	_, rest, _ := strings.Cut(key, "|")
	return strings.ToLower(strings.TrimSpace(s.Addr)) + "|" + rest
}

func totText(v float64, unit string) string {
	mb, gb := v/(1<<20), v/(1<<30)
	if unit == "mb" || (unit != "gb" && mb < 1000) {
		if mb < 100 {
			return strings.Replace(strconv.FormatFloat(mb, 'f', 1, 64), ".", ",", 1) + " MB"
		}
		return strconv.FormatFloat(mb, 'f', 0, 64) + " MB"
	}
	un := " GB"
	if unit != "gb" && gb >= 1000 {
		gb, un = gb/1024, " TB"
	}
	d := 2
	if gb >= 100 {
		d = 1
	}
	return strings.Replace(strconv.FormatFloat(gb, 'f', d, 64), ".", ",", 1) + un
}

// "35 dk", "5 sa 12 dk", 24 saatten sonra "1 gün 3 sa"
func durText(d time.Duration) string {
	m := int(math.Max(0, d.Minutes()))
	h := m / 60
	switch {
	case h >= 24:
		return strconv.Itoa(h/24) + " gün " + strconv.Itoa(h%24) + " sa"
	case h > 0:
		return strconv.Itoa(h) + " sa " + strconv.Itoa(m%60) + " dk"
	}
	return strconv.Itoa(m) + " dk"
}

// ---------------------------------------------------------------- kart arka plan renkleri
var cardBgs = []struct{ id, name, dark, light string }{
	{"", "Varsayılan", "", ""}, {"blue", "Mavi", "#1B2A40", "#DCE9FB"}, {"green", "Yeşil", "#183026", "#DAF1E4"},
	{"purple", "Mor", "#2A2040", "#E8E0F8"}, {"teal", "Turkuaz", "#15313A", "#D6EFF4"}, {"olive", "Zeytin", "#2C2B1B", "#F1EFD6"},
	{"plum", "Erik", "#30202E", "#F6E0F0"}, {"slate", "Gri", "#262C36", "#E2E6EC"},
}

func buildIndex(machines []*Node) map[string]*Node {
	idx := map[string]*Node{}
	var walk func(n *Node)
	walk = func(n *Node) {
		idx[n.key] = n
		for _, c := range n.Children {
			walk(c)
		}
	}
	for _, m := range machines {
		walk(m)
	}
	return idx
}
