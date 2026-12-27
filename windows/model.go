package main

import (
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- ayarlar
// Alan adları tarayıcı sürümünün "Metin olarak" dışa aktarımıyla aynıdır.
// SavedPC: daha önce eklenmiş bilgisayarın adresi, adı ve (çıkarıldıysa) ona özel ayarları.
type SavedPC struct {
	Addr  string          `json:"addr"`
	Name  string          `json:"name"`            // LHM'nin bildirdiği bilgisayar adı
	Label string          `json:"label,omitempty"` // kullanıcının verdiği ad (varsa her yerde bu görünür)
	Data  json.RawMessage `json:"data,omitempty"`
}

type Source struct {
	ID      string `json:"id"`
	Addr    string `json:"addr"`
	NoPanel bool   `json:"noPanel,omitempty"` // panelde gösterme
	NoTb    bool   `json:"noTb,omitempty"`    // görev çubuğunda / oyun göstergesinde gösterme
	TbBg    string `json:"tbBg,omitempty"`    // bu bilgisayarın görev çubuğu arka planı ("" = genel ayar; biçim: ParseBg)
}

// SrcOf: "<id>|..." anahtarının kaynağı.
func (c *Config) SrcOf(key string) *Source {
	id, _, ok := strings.Cut(key, "|")
	if !ok {
		return nil
	}
	for i := range c.Sources {
		if c.Sources[i].ID == id {
			return &c.Sources[i]
		}
	}
	return nil
}

func (c *Config) addrHidden(addr string) bool {
	for _, s := range c.Sources {
		if s.NoPanel && strings.EqualFold(strings.TrimSpace(s.Addr), strings.TrimSpace(addr)) {
			return true
		}
	}
	return false
}

type Size struct {
	W float64 `json:"w"`
	H float64 `json:"h"`
}
type Pos struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type WinState struct {
	X, Y, W, H int
}
type Config struct {
	Sources         []Source                   `json:"sources"`
	Addr            string                     `json:"addr,omitempty"`
	Hidden          []string                   `json:"hidden"`
	Renames         map[string]string          `json:"renames"`
	HideEmptyGroups bool                       `json:"hideEmptyGroups"`
	ShowMinMax      bool                       `json:"showMinMax"`
	Interval        float64                    `json:"interval"`
	Title           string                     `json:"title"`
	Theme           string                     `json:"theme"`
	Layout          string                     `json:"layout"`
	Align           string                     `json:"align"`
	Scale           float64                    `json:"scale"`
	ShowBars        bool                       `json:"showBars"`
	BarColor        string                     `json:"barColor"`
	BarOpacity      float64                    `json:"barOpacity"`
	BarHeat         bool                       `json:"barHeat"`
	HideGrpAll      bool                       `json:"hideGrpAll"`
	HideTitles      []string                   `json:"hideTitles"`
	Design          string                     `json:"design"`
	SimpleOrder     []string                   `json:"simpleOrder"`
	SimpleHw        bool                       `json:"simpleHw"`
	Order           []string                   `json:"order"`
	Dash            []Widget                   `json:"dash"`
	DashRowH        []float64                  `json:"dashRowH"`
	Guides          bool                       `json:"guides"`
	HideBar         bool                       `json:"hideBar"`
	EditHideOff     bool                       `json:"editHideOff"`
	Sizes           map[string]Size            `json:"sizes"`
	Pos             map[string]Pos             `json:"pos"`
	Topmost         bool                       `json:"topmost"`
	Frameless       bool                       `json:"frameless"`
	TbOn            bool                       `json:"tbOn"`
	TbKey           string                     `json:"tbKey"`
	TbKeys          []string                   `json:"tbKeys"`
	TbColor         map[string]string          `json:"tbColor"`
	TbLabel         map[string]string          `json:"tbLabel"`
	TbMode          string                     `json:"tbMode"`
	TbVert          bool                       `json:"tbVert"`
	TbFill          bool                       `json:"tbFill"` // görev çubuğunu üstten alta boşluksuz doldur
	AutoRestart     bool                       `json:"autoRestart"`
	TbFX            int                        `json:"tbFx"`
	TbFY            int                        `json:"tbFy"`
	SavedPCs        []SavedPC                  `json:"savedPcs"`
	LogOn           bool                       `json:"logOn"`
	LogKeys         []string                   `json:"logKeys"`
	Profiles        map[string]json.RawMessage `json:"profiles"`
	GameOn          bool                       `json:"gameOn"`
	GameCorner      int                        `json:"gameCorner"`
	GameFree        bool                       `json:"gameFree"`
	TbFont          int                        `json:"tbFont"`    // % yazı boyutu, 0 = 100
	GameFont        int                        `json:"gameFont"`  // % yazı boyutu, 0 = 100
	TbAlpha         int                        `json:"tbAlpha"`   // % opaklık, 0 = varsayılan
	TbBg            string                     `json:"tbBg"`      // görev çubuğu arka planı ("" = Windows temasına göre; biçim: ParseBg)
	GameAlpha       int                        `json:"gameAlpha"` // % opaklık, 0 = varsayılan
	GameX           int                        `json:"gameX"`
	GameY           int                        `json:"gameY"`
	TbUnit          bool                       `json:"tbUnit"`
	TbDX            int                        `json:"tbDx"`
	Win             *WinState                  `json:"win,omitempty"`
	// "Kart" tasarımı (Android uygulamasının görünümleri). Layout, Order, Sizes, Pos, HideTitles ve Guides
	// artık bu programda kullanılmaz; web sürümüyle ayar alışverişi bozulmasın diye durur.
	CardView    string            `json:"cardView"` // cards | list | rings | cols
	CardIcons   bool              `json:"cardIcons"`
	CardSpark   bool              `json:"cardSpark"`
	CardTotNet  bool              `json:"cardTotNet"`
	CardTotDisk bool              `json:"cardTotDisk"`
	CardTotUnit string            `json:"cardTotUnit"` // auto | mb | gb
	CardBg      map[string]string `json:"cardBg"`      // sensör anahtarı -> renk adı (cardBgs)
	// değeri 0 olan kartları gizle (zeroHide)
	CardHideZero bool            `json:"cardHideZero"`
	CardKeepZero map[string]bool `json:"cardKeepZero"` // 0 olsa da gösterilecek sensörler
}

func DefaultConfig() *Config {
	return &Config{HideEmptyGroups: true, ShowMinMax: true, Interval: 2, Title: "Sistem Durumu",
		Layout: "grid", Align: "left", Scale: 1, ShowBars: true, BarColor: "#4fa3ff", BarOpacity: 30,
		SimpleHw: true, Design: "cards", Guides: true, AutoRestart: true,
		CardView: "cards", CardIcons: true, CardSpark: true, CardTotNet: true, CardTotDisk: true, CardTotUnit: "auto", CardHideZero: true}
}

func (c *Config) Normalize() {
	if c.Addr != "" && len(c.Sources) == 0 {
		c.Sources = []Source{{ID: "1", Addr: c.Addr}}
	}
	c.Addr = ""
	if c.TbKey != "" && len(c.TbKeys) == 0 {
		c.TbKeys = []string{c.TbKey}
	}
	c.TbKey = ""
	if c.Profiles == nil {
		c.Profiles = map[string]json.RawMessage{}
	}
	if c.GameCorner < 0 || c.GameCorner > 3 {
		c.GameCorner = 1
	}
	if c.TbLabel == nil {
		c.TbLabel = map[string]string{}
	}
	if c.TbColor == nil {
		c.TbColor = map[string]string{}
	}
	if c.Scale < 0.6 || c.Scale > 3 || math.IsNaN(c.Scale) {
		c.Scale = math.Min(3, math.Max(0.6, c.Scale))
		if c.Scale == 0 || math.IsNaN(c.Scale) {
			c.Scale = 1
		}
	}
	if c.Interval < 1 {
		c.Interval = 1
	}
	if c.Interval > 60 {
		c.Interval = 60
	}
	if c.BarOpacity < 5 || c.BarOpacity > 100 {
		c.BarOpacity = 30
	}
	if c.BarColor == "" {
		c.BarColor = "#4fa3ff"
	}
	if c.Design != "simple" && c.Design != "dash" {
		c.Design = "cards"
	}
	switch c.CardView {
	case "list", "rings", "cols":
	default:
		c.CardView = "cards"
	}
	if c.CardTotUnit != "mb" && c.CardTotUnit != "gb" {
		c.CardTotUnit = "auto"
	}
	if c.CardBg == nil {
		c.CardBg = map[string]string{}
	}
	if c.CardKeepZero == nil {
		c.CardKeepZero = map[string]bool{}
	}
	if c.Dash == nil {
		c.Dash = []Widget{}
	}
	for i := range c.Dash {
		w := &c.Dash[i]
		switch w.Type {
		case "gauge", "number", "graph", "multi":
		default:
			w.Type = "gauge"
		}
		if w.W <= 0 {
			w.W = 1
		}
		if w.Row < 0 {
			w.Row = 0
		}
	}

	switch c.Layout {
	case "stack", "free":
	default:
		c.Layout = "grid"
	}
	switch c.Align {
	case "center", "right":
	default:
		c.Align = "left"
	}
	if c.Sources == nil {
		c.Sources = []Source{}
	}
	if c.Hidden == nil {
		c.Hidden = []string{}
	}
	if c.HideTitles == nil {
		c.HideTitles = []string{}
	}
	if c.SimpleOrder == nil {
		c.SimpleOrder = []string{}
	}
	if c.Order == nil {
		c.Order = []string{}
	}
	if c.Renames == nil {
		c.Renames = map[string]string{}
	}
	if c.Sizes == nil {
		c.Sizes = map[string]Size{}
	}
	if c.Pos == nil {
		c.Pos = map[string]Pos{}
	}
	for i := range c.Sources {
		if c.Sources[i].ID == "" {
			c.Sources[i].ID = strconv.Itoa(i + 1)
		}
	}
}

func (c *Config) Light() bool { return c.Theme == "light" }

// ---------------------------------------------------------------- LHM verisi
type Node struct {
	Text       string  `json:"Text"`
	Value      string  `json:"Value"`
	Min        string  `json:"Min"`
	Max        string  `json:"Max"`
	SensorId   string  `json:"SensorId"`
	HardwareId string  `json:"HardwareId"`
	Children   []*Node `json:"Children"`
	key        string
	Addr       string `json:"-"`
	labeled    bool   // kullanıcının verdiği ad uygulandı mı
}

func isLeaf(n *Node) bool { return len(n.Children) == 0 }

// Anahtarlar tarayıcı sürümüyle birebir aynıdır (ayarlar uyumlu kalsın diye).
func Annotate(n *Node, pk, px string) {
	switch {
	case n.SensorId != "":
		n.key = px + n.SensorId
	case n.HardwareId != "":
		n.key = px + n.HardwareId
	default:
		n.key = pk + "/" + n.Text
	}
	for _, c := range n.Children {
		Annotate(c, n.key, px)
	}
}

// ---------------------------------------------------------------- görünüm modeli
type Row struct {
	Text, Value, Min, Max, Pre string
}
type view struct {
	cfg    *Config
	hidden map[string]bool
}

func newView(cfg *Config) *view {
	v := &view{cfg: cfg, hidden: map[string]bool{}}
	for _, k := range cfg.Hidden {
		v.hidden[k] = true
	}
	return v
}

func (v *view) filt(n *Node, depth int) *Node {
	if v.hidden[n.key] {
		return nil
	}
	o := *n
	if r := strings.TrimSpace(v.cfg.Renames[n.key]); r != "" {
		o.Text = r
	}
	o.Children = nil
	for _, c := range n.Children {
		if f := v.filt(c, depth+1); f != nil {
			o.Children = append(o.Children, f)
		}
	}
	if len(n.Children) > 0 && len(o.Children) == 0 && v.cfg.HideEmptyGroups && depth > 0 {
		return nil
	}
	return &o
}

// Süzülmüş bilgisayar listesi (hidden + renames uygulanmış)
func Filter(cfg *Config, machines []*Node) []*Node {
	v := newView(cfg)
	var out []*Node
	for _, m := range machines {
		if cfg.addrHidden(m.Addr) {
			continue
		}
		if f := v.filt(m, 1); f != nil {
			out = append(out, f)
		}
	}
	return out
}

func rowOf(g *Node, pre string) Row {
	return Row{Text: g.Text, Value: g.Value, Min: g.Min, Max: g.Max, Pre: pre}
}

type SimpleItem struct {
	Key string
	Row Row
}

func SimpleItems(cfg *Config, machines []*Node) []SimpleItem {
	multi := len(cfg.Sources) > 1
	var items []SimpleItem
	for _, m := range machines {
		var visit func(n *Node, hw string)
		visit = func(n *Node, hw string) {
			for _, c := range n.Children {
				switch {
				case c.HardwareId != "":
					visit(c, c.Text)
				case isLeaf(c) && c.Value != "":
					pre := ""
					if cfg.SimpleHw {
						var parts []string
						if multi {
							parts = append(parts, m.Text)
						}
						if hw != "" {
							parts = append(parts, hw)
						}
						pre = strings.Join(parts, " / ")
					}
					items = append(items, SimpleItem{c.key, rowOf(c, pre)})
				case !isLeaf(c):
					visit(c, hw)
				}
			}
		}
		visit(m, "")
	}
	idx := func(k string) int {
		for i, o := range cfg.SimpleOrder {
			if o == k {
				return i
			}
		}
		return 1 << 30
	}
	sort.SliceStable(items, func(a, b int) bool { return idx(items[a].Key) < idx(items[b].Key) })
	return items
}

// ---------------------------------------------------------------- değer ayrıştırma
var numRe = regexp.MustCompile(`^\s*(-?[\d.,]+)\s*(.*)$`)

func parseLeadingFloat(s string) (float64, bool) {
	s = strings.ReplaceAll(s, ",", ".")
	for len(s) > 0 {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f, true
		}
		s = s[:len(s)-1]
	}
	return 0, false
}

// Çubuk doluluk oranı (0..1). Tarayıcı sürümüyle aynı kurallar.
func BarRatio(value, max string) (float64, bool) {
	m := numRe.FindStringSubmatch(value)
	if m == nil {
		return 0, false
	}
	v, ok := parseLeadingFloat(m[1])
	if !ok {
		return 0, false
	}
	u := strings.TrimSpace(m[2])
	if u == "V" || u == "A" {
		return 0, false
	}
	var r float64
	if strings.HasPrefix(u, "%") || strings.HasPrefix(u, "°C") {
		r = v / 100
	} else {
		mm := numRe.FindStringSubmatch(max)
		if mm == nil {
			return 0, false
		}
		mx, ok := parseLeadingFloat(mm[1])
		if !ok || !(mx > 0) {
			return 0, false
		}
		r = v / mx
	}
	return math.Max(0, math.Min(1, r)), true
}

// 0 = normal, 1 = sıcak (>=70), 2 = çok sıcak (>=85)
func TempLevel(value string) int {
	m := numRe.FindStringSubmatch(value)
	if m == nil || !strings.HasPrefix(strings.TrimSpace(m[2]), "°C") {
		return 0
	}
	v, ok := parseLeadingFloat(m[1])
	if !ok {
		return 0
	}
	if v >= 85 {
		return 2
	}
	if v >= 70 {
		return 1
	}
	return 0
}

func ParseHex(s string) (r, g, b uint8) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return 0x4f, 0xa3, 0xff
	}
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0x4f, 0xa3, 0xff
	}
	return uint8(n >> 16), uint8(n >> 8), uint8(n)
}

func HSL(h, s, l float64) (uint8, uint8, uint8) {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	f := func(v float64) uint8 { return uint8(math.Round((v + m) * 255)) }
	return f(r), f(g), f(b)
}

// Adres düzeltme: "192.168.1.10:8085" -> "http://192.168.1.10:8085"
func BaseURL(a string) string {
	a = strings.TrimSpace(a)
	a = strings.TrimRight(a, "/")
	if strings.HasSuffix(strings.ToLower(a), "/data.json") {
		a = a[:len(a)-len("/data.json")]
	}
	if !strings.HasPrefix(strings.ToLower(a), "http://") && !strings.HasPrefix(strings.ToLower(a), "https://") {
		a = "http://" + a
	}
	return a
}

// ---------------------------------------------------------------- dashboard
type Widget struct {
	Type  string   `json:"type"` // gauge | number | graph | multi
	Keys  []string `json:"keys"`
	Title string   `json:"title,omitempty"`
	Color string   `json:"color,omitempty"`
	Row   int      `json:"row"`
	W     float64  `json:"w"`
	Min   float64  `json:"min"`
	Max   float64  `json:"max"`
}

// "446,3 MB" -> 446.3, "MB"
func ParseVal(s string) (float64, string, bool) {
	m := numRe.FindStringSubmatch(s)
	if m == nil {
		return 0, "", false
	}
	v, ok := parseLeadingFloat(m[1])
	if !ok {
		return 0, "", false
	}
	return v, strings.TrimSpace(m[2]), true
}

// 1-2-5 dizisine yukarı yuvarla
func NiceMax(v float64) float64 {
	if !(v > 0) {
		return 100
	}
	p := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if v <= m*p {
			return m * p
		}
	}
	return 10 * p
}
