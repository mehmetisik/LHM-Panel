package main

import (
	"math"
	"strconv"
	"strings"
)

// Görev çubuğu arka planı ayarı (Config.TbBg ve Source.TbBg) şu biçimlerden biridir:
//
//	""             → devral: genel ayarda "Windows temasına göre", bilgisayarda "genel ayarı kullan"
//	"auto"         → Windows temasının rengi (koyu/açık)
//	"none"         → tamamen şeffaf
//	"#rrggbb"      → opak renk
//	"#rrggbb@NN"   → NN % opaklıkta renk (0–100); "auto@NN" de geçerli
type BgKind int

const (
	BgInherit BgKind = iota
	BgAuto
	BgColor
)

// ParseBg: ayarı çözer. col yalnızca BgColor için anlamlıdır (COLORREF: R | G<<8 | B<<16).
func ParseBg(spec string) (kind BgKind, col uint32, opa int) {
	spec = strings.TrimSpace(strings.ToLower(spec))
	if spec == "" {
		return BgInherit, 0, 100
	}
	if spec == "none" {
		return BgAuto, 0, 0
	}
	opa = 100
	if base, o, ok := strings.Cut(spec, "@"); ok {
		spec = base
		if v, err := strconv.Atoi(o); err == nil {
			opa = min(max(v, 0), 100)
		}
	}
	if strings.HasPrefix(spec, "#") && len(spec) == 7 {
		if _, err := strconv.ParseUint(spec[1:], 16, 32); err == nil {
			r, g, b := ParseHex(spec)
			return BgColor, colorRef(r, g, b), opa
		}
	}
	return BgAuto, 0, opa
}

// FormatBg: ParseBg'nin tersi (kısa biçim üretir).
func FormatBg(kind BgKind, col uint32, opa int) string {
	if kind == BgInherit {
		return ""
	}
	opa = min(max(opa, 0), 100)
	if opa == 0 {
		return "none"
	}
	s := "auto"
	if kind == BgColor {
		s = "#" + hexByte(uint8(col)) + hexByte(uint8(col>>8)) + hexByte(uint8(col>>16))
	}
	if opa < 100 {
		s += "@" + strconv.Itoa(opa)
	}
	return s
}

func colorRef(r, g, b uint8) uint32 { return uint32(r) | uint32(g)<<8 | uint32(b)<<16 }

func hexByte(v uint8) string {
	const d = "0123456789abcdef"
	return string([]byte{d[v>>4], d[v&15]})
}

// RelLum: WCAG göreli parlaklık (0 = siyah, 1 = beyaz).
func RelLum(c uint32) float64 {
	lin := func(v uint32) float64 {
		s := float64(v&255) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c) + 0.7152*lin(c>>8) + 0.0722*lin(c>>16)
}

// Contrast: WCAG kontrast oranı (1 … 21). Okunaklı yazı için ≥ 3 (kalın/büyük) – 4.5 (normal).
func Contrast(a, b uint32) float64 {
	la, lb := RelLum(a), RelLum(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// Blend: bg üzerine t oranında fg (t=0 → bg, t=1 → fg).
func Blend(bg, fg uint32, t float64) uint32 {
	t = math.Min(1, math.Max(0, t))
	ch := func(sh uint) uint32 {
		x, y := float64(bg>>sh&255), float64(fg>>sh&255)
		return uint32(math.Round(x+(y-x)*t)) << sh
	}
	return ch(0) | ch(8) | ch(16)
}

const (
	textLight = 0xffffff // beyaz
	textDark  = 0x1a1a1a // neredeyse siyah
)

// AutoText: arka plan üzerinde en okunaklı varsayılan yazı rengi (beyaz ya da koyu).
func AutoText(bg uint32) uint32 {
	if Contrast(textLight, bg) >= Contrast(textDark, bg) {
		return textLight
	}
	return textDark
}

// Readable: fg, bg üzerinde en az minRatio kontrasta sahipse olduğu gibi döner; değilse rengin
// tonunu koruyarak beyaza ya da siyaha doğru (hangisi daha çok kontrast veriyorsa) kaydırır.
func Readable(fg, bg uint32, minRatio float64) uint32 {
	if Contrast(fg, bg) >= minRatio {
		return fg
	}
	target := uint32(0x000000)
	if Contrast(0xffffff, bg) > Contrast(0x000000, bg) {
		target = 0xffffff
	}
	for t := 0.1; t < 1; t += 0.1 {
		if c := Blend(fg, target, t); Contrast(c, bg) >= minRatio {
			return c
		}
	}
	return target
}

// HaloFor: şeffaf arka planda yazının etrafına çizilecek hale rengi (yazının tersi).
func HaloFor(fg uint32) uint32 {
	if RelLum(fg) > 0.35 {
		return 0x000000
	}
	return 0xffffff
}
