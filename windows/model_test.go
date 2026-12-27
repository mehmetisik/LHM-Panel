package main

import (
	"encoding/json"
	"os"
	"testing"
)

func load(t *testing.T, path, id string) *Node {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Skip("mock yok")
	}
	var root Node
	if err := json.Unmarshal(b, &root); err != nil {
		t.Fatal(err)
	}
	m := root.Children[0]
	Annotate(m, id+"|", id+"|")
	return m
}

func TestModel(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Sources = []Source{{ID: "1"}, {ID: "2"}}
	ms := []*Node{load(t, "/tmp/mock/data.json", "1"), load(t, "/tmp/mock/pc2/data.json", "2")}
	s := SimpleItems(cfg, Filter(cfg, ms))
	if len(s) != 9 {
		t.Fatalf("basit satır %d", len(s))
	}
	// gizleme + yeniden adlandırma tarayıcıdaki anahtarlarla çalışmalı
	cfg.Hidden = []string{"1|/amdcpu/0/load/1"}
	cfg.Renames = map[string]string{"1|/amdcpu/0/temperature/2": "CPU Sicaklik"}
	s = SimpleItems(cfg, Filter(cfg, ms))
	if len(s) != 8 || s[0].Row.Text != "CPU Sicaklik" {
		t.Fatalf("filtre hatalı: %d %v", len(s), s[0].Row.Text)
	}
	// sıralama
	cfg.SimpleOrder = []string{"2|/intelcpu/0/load/1"}
	s = SimpleItems(cfg, Filter(cfg, ms))
	if s[0].Key != "2|/intelcpu/0/load/1" {
		t.Fatalf("sıra hatalı %v", s[0].Key)
	}
	// çubuk oranları
	for _, c := range []struct {
		v, m string
		r    float64
		ok   bool
	}{{"72.5 °C", "88.0 °C", 0.725, true}, {"23,4 %", "", 0.234, true}, {"1500 RPM", "3000 RPM", 0.5, true}, {"1.2 V", "1.3 V", 0, false}, {"5 W", "", 0, false}} {
		r, ok := BarRatio(c.v, c.m)
		if ok != c.ok || (ok && (r < c.r-1e-9 || r > c.r+1e-9)) {
			t.Fatalf("BarRatio(%q,%q)=%v,%v", c.v, c.m, r, ok)
		}
	}
	if TempLevel("88.0 °C") != 2 || TempLevel("72 °C") != 1 || TempLevel("40 °C") != 0 || TempLevel("90 %") != 0 {
		t.Fatal("TempLevel")
	}
	if BaseURL("192.168.1.10:8085/") != "http://192.168.1.10:8085" || BaseURL("http://x:1/data.json") != "http://x:1" {
		t.Fatal("BaseURL")
	}
}

func TestBrowserExport(t *testing.T) {
	js := `{"sources":[{"id":"a1","addr":"10.0.0.2:8085"}],"hidden":["a1|/x"],"renames":{},"hideEmptyGroups":true,"showMinMax":false,"interval":3,"title":"Ev","layout":"free","align":"center","scale":1.3,"barOpacity":30,"design":"simple","pos":{"a1|/h":{"x":1.5,"y":2}},"sizes":{"a1|/h":{"w":30,"h":12}},"unknownField":5}`
	c := DefaultConfig()
	if err := json.Unmarshal([]byte(js), c); err != nil {
		t.Fatal(err)
	}
	c.Normalize()
	if c.Scale != 1.3 || c.ShowMinMax || c.Design != "simple" || c.Layout != "free" || c.Interval != 3 || c.Pos["a1|/h"].X != 1.5 || c.Sizes["a1|/h"].W != 30 || !c.ShowBars {
		t.Fatalf("%+v", c)
	}
}
