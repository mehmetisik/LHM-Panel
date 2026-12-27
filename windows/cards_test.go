package main

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestTrackTot(t *testing.T) {
	const M, G = float64(1 << 20), float64(1 << 30)
	mb := func(r *totRec) float64 { return r.total() / M }
	near := func(name string, got, want, tol float64) {
		t.Helper()
		if math.Abs(got-want) > tol {
			t.Fatalf("%s: %v, beklenen %v", name, got, want)
		}
	}
	r := trackTot(nil, "net", 0, 5e6, 5*G, .1*G, true)
	near("başlangıç", mb(r), 0, 0)
	for n := int64(1); n <= 10; n++ {
		r = trackTot(r, "net", n*2000, M, 5*G, .1*G, true)
	}
	near("hız x süre", mb(r), 20, .01)
	r = trackTot(r, "net", r.At+3600000, 0, 8*G, .1*G, true)
	near("program kapalıyken 3 GB", mb(r), 3072, 103)
	b := mb(r)
	r = trackTot(r, "net", r.At+600000, 0, .5*G, .1*G, true)
	near("bilgisayar yeniden başladı", mb(r)-b, 512, 103)
	b = mb(r)
	r = trackTot(r, "net", r.At+2000, 0, 0, .1*G, true)
	r = trackTot(r, "net", r.At+2000, 0, 500*G, .1*G, true)
	near("sahte sıçrama", mb(r), b, .01)
	r = trackTot(nil, "disk", 0, 0, 13772*G, G, true)
	for n := int64(1); n <= 30; n++ {
		r = trackTot(r, "disk", n*2000, 500*M, 13772*G, G, true)
	}
	near("disk: geciken sayaç", mb(r), 30000, 1)
	r = trackTot(r, "disk", r.At+2000, 0, (13772+29)*G, G, true)
	near("disk: çift sayılmaz", mb(r), 30000, 1)
	r = trackTot(r, "disk", r.At+7200000, 0, (13772+129)*G, G, true)
	near("disk: kapalıyken 100 GB", (mb(r)-30000)/1024, 95, 10)
	r.reset(r.At + 5)
	near("sıfırlama", mb(r), 0, 0)
	r = trackTot(nil, "net", 0, 0, 0, 0, false)
	r = trackTot(r, "net", 2000, M, 0, 0, false)
	near("sayaçsız", mb(r), 2, .01)
}

func TestCardText(t *testing.T) {
	for _, c := range []struct {
		m int
		w string
	}{{0, "0 dk"}, {59, "59 dk"}, {60, "1 sa 0 dk"}, {312, "5 sa 12 dk"}, {1439, "23 sa 59 dk"}, {1440, "1 gün 0 sa"}, {1625, "1 gün 3 sa"}} {
		if g := durText(time.Duration(c.m) * time.Minute); g != c.w {
			t.Fatalf("%d: %q", c.m, g)
		}
	}
	const M = float64(1 << 20)
	for _, c := range [][3]string{{"auto", "1,50 GB"}, {"mb", "1536 MB"}, {"gb", "1,50 GB"}} {
		if g := totText(1536*M, c[0]); g != c[1] {
			t.Fatalf("%s: %q", c[0], g)
		}
	}
	if g := totText(2048*1024*M, "auto"); g != "2,00 TB" {
		t.Fatal(g)
	}
	for _, c := range [][5]string{{"CPU", "CPU", "cpu", "CPU Total", "CPU Toplam"}, {"Disk 2", "Disk", "disk", "Read Rate", "Disk 2 Okuma"},
		{"RAM", "RAM", "ram", "Memory", "RAM"}, {"Ethernet", "Ağ", "net", "Download Speed", "Ethernet İndirme"}, {"Nuvoton", "", "other", "Fan #1", "Nuvoton Fan #1"}} {
		if g := cardLabel(c[0], c[1], c[2], c[3]); g != c[4] {
			t.Fatalf("%v: %q", c, g)
		}
	}
	for _, c := range []struct {
		v float64
		u string
		w string
	}{{52.4, "°C", "52"}, {11.5, "MB/s", "11,5"}, {622, "KB/s", "622"}, {1.234, "V", "1,23"}, {1500, "RPM", "1500"}} {
		if g := fmtCard(c.v, c.u); g != c.w {
			t.Fatalf("%v: %q", c, g)
		}
	}
}

func TestCardDevs(t *testing.T) {
	leaf := func(id, text, val, mx string) *Node { return &Node{SensorId: id, Text: text, Value: val, Max: mx} }
	grp := func(text string, c ...*Node) *Node { return &Node{Text: text, Children: c} }
	disk := func(id string) *Node {
		return &Node{HardwareId: id, Text: "Disk X", Children: []*Node{grp("Data", leaf(id+"/data/21", "Data Read", "13772,0 GB", "")), grp("Throughput", leaf(id+"/throughput/54", "Read Rate", "512,0 KB/s", "2,0 MB/s"))}}
	}
	m := &Node{Text: "PC", Addr: "10.0.0.2:8085", Children: []*Node{
		{HardwareId: "/intelcpu/0", Text: "Intel", Children: []*Node{grp("Load", leaf("/intelcpu/0/load/0", "CPU Total", "90,0 %", "95,0 %"))}}, disk("/ssd/0"), disk("/ssd/1")}}
	Annotate(m, "1|", "1|")
	cfg := DefaultConfig()
	cfg.Sources = []Source{{ID: "1", Addr: "10.0.0.2:8085"}}
	cfg.Hidden = []string{"1|/ssd/0"}
	cfg.SimpleOrder = []string{"1|/ssd/1/throughput/54"}
	cfg.Renames = map[string]string{"1|/ssd/1/data/21": "Toplam okunan"}
	cfg.Normalize()
	d := CardDevs(cfg, []*Node{m}, nil)
	if len(d) != 1 || len(d[0].s) != 3 {
		t.Fatalf("%+v", d)
	}
	s := d[0].s[0]
	if s.label != "Disk 2 Okuma" || s.ratio != .25 || s.num != "512" || !s.isFlow() {
		t.Fatalf("%+v", s)
	}
	cfg.Renames[s.key] = "Benim diskim"
	if x := CardDevs(cfg, []*Node{m}, nil)[0].s[0]; x.label != "Benim diskim" || !x.isFlow() || flowDir(x.kind, x.text) != "r" {
		t.Fatalf("adı değişen sensör: %+v", x)
	}
	if c := d[0].s[1]; c.label != "CPU Toplam" || c.lv != 2 {
		t.Fatalf("%+v", c)
	}
	if c, q, ok := flowCounter(m.Children[2], "disk", "r"); !ok || c != 13772*(1<<30) || q != 1<<30 {
		t.Fatal(c, q, ok)
	}
	if k := totKey(cfg, s.key); k != "10.0.0.2:8085|/ssd/1/throughput/54" {
		t.Fatal(k)
	}
	if o := CardDevs(cfg, []*Node{m}, map[string]bool{m.Addr: true}); !o[0].off || o[0].s[0].num != "—" {
		t.Fatalf("%+v", o)
	}
	if g := strings.Join(mergeOrder([]string{"a", "X", "b", "c"}, []string{"c", "a", "b"}), ""); g != "cXab" {
		t.Fatal(g)
	}
	ks := []string{"a", "b", "c", "d"}
	if g := strings.Join(moveNear(ks, "a", "c", true), "") + strings.Join(moveNear(ks, "d", "b", false), ""); g != "bcadadbc" {
		t.Fatal(g)
	}
}

func TestZeroHide(t *testing.T) {
	var z zeroHide
	n := int64(1e12)
	z.update("f", "900", n, zeroHoldOf("fan"), false)
	z.update("f", "0", n+4000, zeroHoldOf("fan"), false)
	if z.hide["f"] {
		t.Fatal("fan hemen gizlendi")
	}
	z.update("f", "0", n+6000, zeroHoldOf("fan"), false)
	z.update("c", "-", n, zeroHoldOf("control"), false)
	z.update("x", "—", n, zeroHold, false)
	if !z.hide["f"] || !z.hide["c"] || z.hide["x"] {
		t.Fatal(z.hide)
	}
}

func TestZeroNum(t *testing.T) {
	for s, want := range map[string]bool{"0": true, "0,0": true, "0,00": true, "-0,0": true, "0,1": false, "10": false, "100": false, "-": false, "—": false, "": false} {
		if isZeroNum(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
}
