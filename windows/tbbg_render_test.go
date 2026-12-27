//go:build windows

package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

// Görsel kontrol: LHM_RENDER_OUT=<klasör> ile çalıştırılınca görev çubuğu kutusunu farklı arka plan
// ayarlarıyla çizip, koyu görev çubuğu ve renkli duvar kâğıdı üzerine bindirilmiş PNG'ler üretir.
// Normal "go test" sırasında atlanır (ekranda kısa süre pencere açar).
func TestTbRenderVisual(t *testing.T) {
	out := os.Getenv("LHM_RENDER_OUT")
	if out == "" {
		t.Skip("LHM_RENDER_OUT verilmedi")
	}
	// Pencereyi oluşturan iş parçacığı değişirse Windows çağrıları kilitlenir (uygulamada init yapıyor).
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a := &App{brushes: map[uint32]uintptr{}, pens: map[uint32]uintptr{}, fontCache: map[[2]int]uintptr{}, pensW: map[[2]uint32]uintptr{}}
	a.cfg = DefaultConfig()
	a.cfg.Normalize()
	a.cfg.Sources = []Source{{ID: "1", Addr: "192.168.1.11"}, {ID: "2", Addr: "192.168.1.15"}}
	a.cfg.TbKeys = []string{"1|cpu", "1|gpu", "2|cpu", "2|ram"}
	a.cfg.TbOn = true

	type scen struct {
		name   string
		global string
		pc2    string
		colors map[string]string
		labels bool
	}
	scens := []scen{
		{name: "1-otomatik", global: ""},
		{name: "2-tamamen-seffaf", global: "none"},
		{name: "3-seffaf-ve-pc2-bordo", global: "none", pc2: "#7f1d1d"},
		{name: "4-beyaz-zemin-sari-yazi-duzeltilir", global: "#ffffff", colors: map[string]string{"1|cpu": "#ffd60a", "2|cpu": "#34d058"}},
		{name: "5-lacivert-yarisaydam-pc2-yesil", global: "#1e3a8a@50", pc2: "#15803d", labels: true},
		{name: "6-acik-zemin-koyu-mavi-yazi", global: "#f3f3f3", colors: map[string]string{"1|gpu": "#2f5bea", "2|ram": "#ff6ec7"}, labels: true},
	}
	a.tbCreate()
	if a.tb.hwnd == 0 {
		t.Fatal("pencere oluşturulamadı")
	}
	defer a.tbDestroy()
	for _, s := range scens {
		a.cfg.TbBg, a.cfg.Sources[1].TbBg = s.global, s.pc2
		a.cfg.TbColor = map[string]string{}
		for k, v := range s.colors {
			a.cfg.TbColor[k] = v
		}
		a.cfg.TbLabel = map[string]string{}
		if s.labels {
			a.cfg.TbLabel = map[string]string{"1|cpu": "CPU", "1|gpu": "GPU", "2|cpu": "Mini CPU", "2|ram": "RAM"}
		}
		a.tb.texts = []string{"45", "67", "52", "38"}
		a.tbPlace()
		a.tbRender()
		g := &a.tb.gfx
		if g.w == 0 || len(g.px) != g.w*g.h {
			t.Fatalf("%s: tampon yok", s.name)
		}
		// fare tıklaması için kutunun içinde alfa hiçbir yerde 0 olmamalı (köşeler hariç)
		for y := g.h / 3; y < g.h*2/3; y++ {
			for x := 0; x < g.w; x++ {
				if g.px[y*g.w+x]>>24 == 0 {
					t.Fatalf("%s: (%d,%d) tamamen şeffaf → tıklama arkaya geçer", s.name, x, y)
				}
			}
		}
		cst := float64(alpha255(a.cfg.TbAlpha, tbAlphaDef)) / 255
		scale := 3 // küçük kutuyu rahat görmek için büyüt
		pad := 10
		img := image.NewRGBA(image.Rect(0, 0, (g.w+pad*2)*2*scale, (g.h+pad*2)*scale))
		for half := 0; half < 2; half++ {
			for yy := 0; yy < g.h+pad*2; yy++ {
				for xx := 0; xx < g.w+pad*2; xx++ {
					// sol: koyu görev çubuğu, sağ: renkli duvar kâğıdı
					ur, ug, ub := 0x20, 0x20, 0x20
					if half == 1 {
						ur, ug, ub = 255*xx/(g.w+pad*2), 180, 255-255*yy/(g.h+pad*2)
						if (xx/6+yy/6)%2 == 0 {
							ur, ug, ub = 240, 240, 230
						}
					}
					r, gg, b := float64(ur), float64(ug), float64(ub)
					x, y := xx-pad, yy-pad
					if x >= 0 && y >= 0 && x < g.w && y < g.h {
						p := g.px[y*g.w+x]
						al := float64(p>>24) / 255 * cst
						r = float64(p>>16&255)*cst + r*(1-al)
						gg = float64(p>>8&255)*cst + gg*(1-al)
						b = float64(p&255)*cst + b*(1-al)
					}
					c := color.RGBA{uint8(r), uint8(gg), uint8(b), 255}
					for sy := 0; sy < scale; sy++ {
						for sx := 0; sx < scale; sx++ {
							img.Set((half*(g.w+pad*2)+xx)*scale+sx, yy*scale+sy, c)
						}
					}
				}
			}
		}
		f, err := os.Create(filepath.Join(out, s.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, img)
		f.Close()
	}
}

// Gerçek ekran görüntüsü: kutu görev çubuğunda + arka plan seçici açıkken o bölgenin görüntüsü.
func TestTbBgPickerScreenshot(t *testing.T) {
	out := os.Getenv("LHM_RENDER_OUT")
	if out == "" {
		t.Skip("LHM_RENDER_OUT verilmedi")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pPeek := user32.NewProc("PeekMessageW")
	pump := func(ms int) {
		end := time.Now().Add(time.Duration(ms) * time.Millisecond)
		for time.Now().Before(end) {
			var m msgT
			for call(pPeek, uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1) != 0 {
				call(pTranslateMessage, uintptr(unsafe.Pointer(&m)))
				call(pDispatchMessageW, uintptr(unsafe.Pointer(&m)))
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	a := &App{brushes: map[uint32]uintptr{}, pens: map[uint32]uintptr{}, fontCache: map[[2]int]uintptr{}, pensW: map[[2]uint32]uintptr{}}
	a.cfg = DefaultConfig()
	a.cfg.Normalize()
	a.cfg.Sources = []Source{{ID: "1", Addr: "192.168.1.11"}, {ID: "2", Addr: "192.168.1.15", TbBg: "#7f1d1d@75"}}
	a.cfg.TbKeys = []string{"1|cpu", "1|gpu", "2|cpu", "2|ram"}
	a.cfg.TbOn, a.cfg.TbBg = true, "none"
	a.tbCreate()
	defer a.tbDestroy()
	a.tb.texts = []string{"45", "67", "52", "38"}
	a.tbPlace()
	a.tbRender()
	a.tbBgPicker(2, "2", "Arka plan — MiniPc")
	defer a.bgPalClose()
	pump(600)
	var pr rect
	call(pGetWindowRect, a.bgPal.hwnd, uintptr(unsafe.Pointer(&pr)))
	tbr := rect{int32(a.tb.x), int32(a.tb.y), int32(a.tb.x + a.tb.w), int32(a.tb.y + a.tb.h)}
	u := rect{min(pr.left, tbr.left) - 12, min(pr.top, tbr.top) - 12, max(pr.right, tbr.right) + 12, max(pr.bottom, tbr.bottom) + 12}
	w, h := int(u.right-u.left), int(u.bottom-u.top)
	scr := call(pGetDC, 0)
	mdc := call(pCreateCompatibleDC, scr)
	bi := bmpInfo{size: 40, width: int32(w), height: int32(-h), planes: 1, bitCount: 32}
	var bits uintptr
	bmp := call(pCreateDIBSection, scr, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	old := call(pSelectObject, mdc, bmp)
	call(pBitBlt, mdc, 0, 0, uintptr(w), uintptr(h), scr, i32(int(u.left)), i32(int(u.top)), 0x00CC0020|0x40000000) // SRCCOPY|CAPTUREBLT
	call(pGdiFlush)
	px := unsafe.Slice((*uint32)(unsafe.Add(unsafe.Pointer(nil), bits)), w*h)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, p := range px {
		img.Set(i%w, i/w, color.RGBA{uint8(p >> 16), uint8(p >> 8), uint8(p), 255})
	}
	call(pSelectObject, mdc, old)
	call(pDeleteObject, bmp)
	call(pDeleteDC, mdc)
	call(pReleaseDC, 0, scr)
	f, err := os.Create(filepath.Join(out, "7-ekran-secici-ve-kutu.png"))
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, img)
	f.Close()
}
