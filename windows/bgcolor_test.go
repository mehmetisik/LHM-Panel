package main

import "testing"

func TestParseFormatBg(t *testing.T) {
	cases := []struct {
		in   string
		kind BgKind
		col  uint32
		opa  int
		out  string
	}{
		{"", BgInherit, 0, 100, ""},
		{"auto", BgAuto, 0, 100, "auto"},
		{"none", BgAuto, 0, 0, "none"},
		{"#ff0000", BgColor, 0x0000ff, 100, "#ff0000"},
		{"#1E3A8A@50", BgColor, colorRef(0x1e, 0x3a, 0x8a), 50, "#1e3a8a@50"},
		{"#ffffff@0", BgColor, 0xffffff, 0, "none"},
		{"auto@25", BgAuto, 0, 25, "auto@25"},
		{"#12345@40", BgAuto, 0, 40, "auto@40"}, // bozuk renk → tema rengi, opaklık korunur
		{"#00ff00@250", BgColor, 0x00ff00, 100, "#00ff00"},
	}
	for _, c := range cases {
		k, col, opa := ParseBg(c.in)
		if k != c.kind || opa != c.opa || (k == BgColor && col != c.col) {
			t.Errorf("ParseBg(%q) = %v %06x %d; beklenen %v %06x %d", c.in, k, col, opa, c.kind, c.col, c.opa)
		}
		if got := FormatBg(k, col, opa); got != c.out {
			t.Errorf("FormatBg(ParseBg(%q)) = %q; beklenen %q", c.in, got, c.out)
		}
	}
}

func TestContrastAndReadable(t *testing.T) {
	if c := Contrast(0xffffff, 0x000000); c < 20.9 || c > 21.1 {
		t.Fatalf("beyaz/siyah kontrastı %.2f", c)
	}
	if AutoText(0x202020) != textLight || AutoText(0xf3f3f3) != textDark {
		t.Fatal("AutoText koyu zeminde beyaz, açık zeminde koyu yazı seçmeli")
	}
	yellow := colorRef(0xff, 0xd6, 0x0a)
	white := uint32(0xffffff)
	if Contrast(yellow, white) >= 3 {
		t.Fatal("test varsayımı: sarı beyaz üzerinde okunaksız olmalı")
	}
	fixed := Readable(yellow, white, 3)
	if Contrast(fixed, white) < 3 {
		t.Fatalf("Readable sarıyı beyaz zeminde okunur yapmadı: %06x", fixed)
	}
	if r, g, b := fixed&255, fixed>>8&255, fixed>>16&255; !(r > b && g > b) {
		t.Fatalf("Readable rengin tonunu korumalı (sarımsı kalmalı): %06x", fixed)
	}
	// zaten okunaklı renk değişmemeli
	if Readable(yellow, 0x202020, 3) != yellow {
		t.Fatal("koyu zeminde sarı değiştirilmemeli")
	}
	// her palet renginde varsayılan yazı en az 4.5 kontrastlı olmalı
	for _, hx := range []string{"#202020", "#000000", "#f3f3f3", "#ffffff", "#1e3a8a", "#2563eb", "#0f766e", "#15803d", "#7f1d1d", "#c2410c", "#6d28d9", "#be185d"} {
		r, g, b := ParseHex(hx)
		bg := colorRef(r, g, b)
		if c := Contrast(AutoText(bg), bg); c < 4.5 {
			t.Errorf("%s üzerinde otomatik yazı kontrastı düşük: %.2f", hx, c)
		}
	}
	if HaloFor(0xffffff) != 0 || HaloFor(textDark) != 0xffffff {
		t.Fatal("hale yazının tersi renkte olmalı")
	}
}
