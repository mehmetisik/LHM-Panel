//go:build windows

// LHM Panel - tarayıcısız, yerel Windows uygulaması (yalnızca görüntüleme).
// Çizim doğrudan GDI ile yapılır; tarayıcı motoru kullanılmaz.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

// ---------------------------------------------------------------- Win32
var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	pRegisterClassExW   = user32.NewProc("RegisterClassExW")
	pCreateWindowExW    = user32.NewProc("CreateWindowExW")
	pDefWindowProcW     = user32.NewProc("DefWindowProcW")
	pShowWindow         = user32.NewProc("ShowWindow")
	pGetMessageW        = user32.NewProc("GetMessageW")
	pTranslateMessage   = user32.NewProc("TranslateMessage")
	pDispatchMessageW   = user32.NewProc("DispatchMessageW")
	pPostQuitMessage    = user32.NewProc("PostQuitMessage")
	pPostMessageW       = user32.NewProc("PostMessageW")
	pBeginPaint         = user32.NewProc("BeginPaint")
	pEndPaint           = user32.NewProc("EndPaint")
	pGetClientRect      = user32.NewProc("GetClientRect")
	pGetWindowRect      = user32.NewProc("GetWindowRect")
	pInvalidateRect     = user32.NewProc("InvalidateRect")
	pSetTimer           = user32.NewProc("SetTimer")
	pKillTimer          = user32.NewProc("KillTimer")
	pLoadCursorW        = user32.NewProc("LoadCursorW")
	pLoadIconW          = user32.NewProc("LoadIconW")
	pSetWindowTextW     = user32.NewProc("SetWindowTextW")
	pCreatePopupMenu    = user32.NewProc("CreatePopupMenu")
	pAppendMenuW        = user32.NewProc("AppendMenuW")
	pTrackPopupMenu     = user32.NewProc("TrackPopupMenu")
	pDestroyMenu        = user32.NewProc("DestroyMenu")
	pGetCursorPos       = user32.NewProc("GetCursorPos")
	pSetForegroundWnd   = user32.NewProc("SetForegroundWindow")
	pOpenClipboard      = user32.NewProc("OpenClipboard")
	pCloseClipboard     = user32.NewProc("CloseClipboard")
	pGetClipboardData   = user32.NewProc("GetClipboardData")
	pFillRect           = user32.NewProc("FillRect")
	pDrawTextW          = user32.NewProc("DrawTextW")
	pMessageBoxW        = user32.NewProc("MessageBoxW")
	pIsIconic           = user32.NewProc("IsIconic")
	pSetWindowLongPtrW  = user32.NewProc("SetWindowLongPtrW")
	pGetWindowLongPtrW  = user32.NewProc("GetWindowLongPtrW")
	pSetWindowPos       = user32.NewProc("SetWindowPos")
	pMonitorFromWindow  = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfoW    = user32.NewProc("GetMonitorInfoW")
	pGetSystemMetrics   = user32.NewProc("GetSystemMetrics")
	pGetDpiForWindow    = user32.NewProc("GetDpiForWindow")
	pSetDpiAwareCtx     = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetProcessDPIAware = user32.NewProc("SetProcessDPIAware")
	pGetKeyState        = user32.NewProc("GetKeyState")

	pCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	pSelectObject           = gdi32.NewProc("SelectObject")
	pDeleteObject           = gdi32.NewProc("DeleteObject")
	pDeleteDC               = gdi32.NewProc("DeleteDC")
	pBitBlt                 = gdi32.NewProc("BitBlt")
	pCreateSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	pCreatePen              = gdi32.NewProc("CreatePen")
	pGetStockObject         = gdi32.NewProc("GetStockObject")
	pCreateFontW            = gdi32.NewProc("CreateFontW")
	pSetBkMode              = gdi32.NewProc("SetBkMode")
	pSetTextColor           = gdi32.NewProc("SetTextColor")
	pRoundRect              = gdi32.NewProc("RoundRect")
	pEllipse                = gdi32.NewProc("Ellipse")
	pGetTextExtentPoint32W  = gdi32.NewProc("GetTextExtentPoint32W")
	pIntersectClipRect      = gdi32.NewProc("IntersectClipRect")
	pSaveDC                 = gdi32.NewProc("SaveDC")
	pRestoreDC              = gdi32.NewProc("RestoreDC")

	pSetFocus            = user32.NewProc("SetFocus")
	pSendMessageW        = user32.NewProc("SendMessageW")
	pSetCapture          = user32.NewProc("SetCapture")
	pReleaseCapture      = user32.NewProc("ReleaseCapture")
	pScreenToClient      = user32.NewProc("ScreenToClient")
	pSetCursor           = user32.NewProc("SetCursor")
	pGetWindowTextW      = user32.NewProc("GetWindowTextW")
	pGetWindowTextLength = user32.NewProc("GetWindowTextLengthW")
	pCallWindowProcW     = user32.NewProc("CallWindowProcW")
	pEmptyClipboard      = user32.NewProc("EmptyClipboard")
	pSetClipboardData    = user32.NewProc("SetClipboardData")
	pSetBkColor          = gdi32.NewProc("SetBkColor")
	pPolygon             = gdi32.NewProc("Polygon")
	pCreateDIBSection    = gdi32.NewProc("CreateDIBSection")
	pGdiFlush            = gdi32.NewProc("GdiFlush")
	pPolyline            = gdi32.NewProc("Polyline")
	pGlobalAlloc         = kernel32.NewProc("GlobalAlloc")
	comdlg32             = syscall.NewLazyDLL("comdlg32.dll")
	pChooseColorW        = comdlg32.NewProc("ChooseColorW")

	pGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	pGlobalLock       = kernel32.NewProc("GlobalLock")
	pGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	pShellExecuteW    = shell32.NewProc("ShellExecuteW")
)

type rect struct{ left, top, right, bottom int32 }
type point struct{ x, y int32 }
type sizeT struct{ cx, cy int32 }
type msgT struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	priv    uint32
}
type paintStruct struct {
	hdc        uintptr
	fErase     int32
	rcPaint    rect
	fRestore   int32
	fIncUpdate int32
	reserved   [32]byte
}
type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}
type monitorInfo struct {
	cbSize    uint32
	rcMonitor rect
	rcWork    rect
	dwFlags   uint32
}

const (
	wmCreate     = 0x0001
	wmDestroy    = 0x0002
	wmSize       = 0x0005
	wmPaint      = 0x000F
	wmEraseBkgnd = 0x0014
	wmKeyDown    = 0x0100
	wmChar       = 0x0102
	wmTimer      = 0x0113
	wmMouseWheel = 0x020A
	wmRButtonUp  = 0x0205
	wmDpiChanged = 0x02E0
	wmData       = 0x8001 // WM_APP+1: yeni veri geldi

	wsOverlappedWindow = 0x00CF0000
	wsPopup            = 0x80000000
	wsVisible          = 0x10000000
	swShow             = 5
	srcCopy            = 0x00CC0020
	transparent        = 1
	dtLeft, dtRight    = 0x0, 0x2
	dtCenter           = 0x1
	dtVCenter          = 0x4
	dtWordBreak        = 0x10
	dtSingleLine       = 0x20
	dtNoPrefix         = 0x800
	dtEndEllipsis      = 0x8000
	gwlStyle           = -16
)

// call: Windows API çağrısı. go:uintptrescapes, uintptr(unsafe.Pointer(&x)) ile verilen
// değişkenleri yığından heap'e taşır. Bu olmadan, Windows çağrı sırasında pencere
// fonksiyonumuzu geri çağırıp Go yığını büyüdüğünde (kopyalandığında) Windows eski,
// serbest kalmış yığın adresine yazıyordu → user32/gdi32 içinde 0xc0000005 çökmesi.
// (syscall.Proc.Call da aynı işareti taşır; ama araya bu sarmalayıcı girince etkisi kayboluyordu.)
//
//go:uintptrescapes
//go:noinline
func call(p *syscall.LazyProc, a ...uintptr) uintptr { r, _, _ := p.Call(a...); return r }
func u16p(s string) *uint16                          { p, _ := syscall.UTF16PtrFromString(s); return p }
func rgb(r, g, b uint8) uint32                       { return uint32(r) | uint32(g)<<8 | uint32(b)<<16 }
func i32(v int) uintptr                              { return uintptr(int32(v)) }

// ---------------------------------------------------------------- renkler
type palette struct{ bg, card, line, text, mute, acc, hot, warm, ok uint32 }

var darkPal = palette{rgb(0x0f, 0x12, 0x16), rgb(0x17, 0x1b, 0x21), rgb(0x26, 0x2c, 0x35), rgb(0xe6, 0xe9, 0xee), rgb(0x8a, 0x93, 0xa1), rgb(0x4f, 0xa3, 0xff), rgb(0xff, 0x6b, 0x5b), rgb(0xff, 0xb5, 0x47), rgb(0x4c, 0xd4, 0x86)}
var lightPal = palette{rgb(0xf4, 0xf6, 0xf9), rgb(0xff, 0xff, 0xff), rgb(0xdd, 0xe2, 0xea), rgb(0x1a, 0x1f, 0x27), rgb(0x6b, 0x74, 0x82), rgb(0x1f, 0x6f, 0xd1), rgb(0xd6, 0x3b, 0x2b), rgb(0xc2, 0x7a, 0x00), rgb(0x1d, 0x9a, 0x55)}

func mix(bg uint32, r, g, b uint8, a float64) uint32 {
	br, bgc, bb := uint8(bg), uint8(bg>>8), uint8(bg>>16)
	f := func(x, y uint8) uint8 { return uint8(math.Round(float64(x)*(1-a) + float64(y)*a)) }
	return rgb(f(br, r), f(bgc, g), f(bb, b))
}

// ---------------------------------------------------------------- uygulama durumu
type snapshot struct {
	machines []*Node
	errs     map[string]string
	errAddrs []string
	when     time.Time
	nSrc     int
	idx      map[string]*Node
}

type fonts struct {
	px                                          int
	normal, bold, small, pc, grp, title, header uintptr
}

type App struct {
	hwnd     uintptr
	cfg      *Config
	cfgPath  string
	mu       sync.Mutex
	snap     *snapshot
	busy     int32
	scrollY  int
	contentH int
	viewH    int
	fn       fonts
	brushes  map[uint32]uintptr
	pens     map[uint32]uintptr
	bbDC     uintptr
	bbBmp    uintptr
	bbOld    uintptr
	bbW, bbH int
	full     bool
	prevRect rect
	prevSty  uintptr
	cb       uintptr

	// arayüz durumu
	mode, view string // mode: panel|edit ; view: tree|order|src
	hits       []hit
	clip       rect
	clipOn     bool
	drag       *dragState
	origin     int
	cv         cvState // "Kart" tasarımı (cards_windows.go)
	q          string
	open       map[string]bool
	ov         *overlay
	ovFocus    bool
	noEn       bool
	msg        string
	msgOK      bool
	edTitle    uintptr
	edSearch   uintptr
	edInterval uintptr
	edOv       uintptr
	subOrig    uintptr
	edRect     map[uintptr]rect
	edShown    map[uintptr]bool
	edSeen     map[uintptr]bool
	edBrush    uintptr
	edBrushCol uint32
	pal        palette
	hist       map[string][]float64
	fontCache  map[[2]int]uintptr
	pensW      map[[2]uint32]uintptr
	bits       []uint32
	hidden     bool
	trayOn     bool
	taskbarMsg uint32
	tb         tbState
	dlg        dlgState
	ser        map[string]*histSeries
	lastSample time.Time
	lastLog    time.Time
	logSig     string
	scanning   int32
	scanRes    []foundLHM
	game       gameState
	hist2      histState
	bgPal      bgPalState // görev çubuğu arka plan seçicisi
	devCache   map[string]string
	probeAt    time.Time
	probing    int32
	online     map[string]bool
	origName   map[string]string
	bakDay     string // otomatik yedeğin alındığı gün
}

var app = &App{brushes: map[uint32]uintptr{}, pens: map[uint32]uintptr{}, mode: "panel", view: "tree", open: map[string]bool{}, edRect: map[uintptr]rect{}, edShown: map[uintptr]bool{}, edSeen: map[uintptr]bool{}, fontCache: map[[2]int]uintptr{}, pensW: map[[2]uint32]uintptr{}}

func init() { runtime.LockOSThread() }

func (a *App) dpi() int {
	if pGetDpiForWindow.Find() == nil && a.hwnd != 0 {
		if d := int(call(pGetDpiForWindow, a.hwnd)); d >= 48 {
			return d
		}
	}
	return 96
}
func (a *App) emPx() float64 { return 14 * a.cfg.Scale * float64(a.dpi()) / 96 }

func (a *App) brush(c uint32) uintptr {
	if b, ok := a.brushes[c]; ok {
		return b
	}
	if len(a.brushes) > 300 {
		for k, b := range a.brushes {
			call(pDeleteObject, b)
			delete(a.brushes, k)
		}
	}
	b := call(pCreateSolidBrush, uintptr(c))
	a.brushes[c] = b
	return b
}
func (a *App) pen(c uint32) uintptr {
	if p, ok := a.pens[c]; ok {
		return p
	}
	if len(a.pens) > 300 {
		for k, p := range a.pens {
			call(pDeleteObject, p)
			delete(a.pens, k)
		}
	}
	p := call(pCreatePen, 0, 1, uintptr(c))
	a.pens[c] = p
	return p
}

func (a *App) ensureFonts() {
	em := a.emPx()
	px := int(math.Round(em))
	if px == a.fn.px && a.fn.normal != 0 {
		return
	}
	for _, f := range []uintptr{a.fn.normal, a.fn.bold, a.fn.small, a.fn.pc, a.fn.grp, a.fn.title, a.fn.header} {
		if f != 0 {
			call(pDeleteObject, f)
		}
	}
	mk := func(scale float64, weight int) uintptr {
		h := -int(math.Round(em * scale))
		return call(pCreateFontW, i32(h), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16p("Segoe UI"))))
	}
	a.fn = fonts{px: px, normal: mk(1, 400), bold: mk(1, 700), small: mk(.86, 400), pc: mk(.82, 700), grp: mk(.82, 400), title: mk(1.07, 700), header: mk(1.2, 700)}
	for _, h := range []uintptr{a.edTitle, a.edSearch, a.edInterval, a.edOv} {
		if h != 0 {
			call(pSendMessageW, h, 0x0030, a.fn.normal, 1) // WM_SETFONT
		}
	}
}

// ---------------------------------------------------------------- ayar dosyası
func (a *App) loadConfig() {
	cfg := DefaultConfig()
	dir, _ := os.UserConfigDir()
	if dir == "" {
		dir = os.Getenv("APPDATA")
	}
	a.cfgPath = filepath.Join(dir, "LHM-Panel", "ayarlar.json")
	if b, err := os.ReadFile(a.cfgPath); err == nil {
		_ = json.Unmarshal(b, cfg)
	}
	cfg.Normalize()
	a.cfg = cfg
}
func (a *App) saveConfig() {
	_ = os.MkdirAll(filepath.Dir(a.cfgPath), 0o755)
	if b, err := json.MarshalIndent(a.cfg, "", "  "); err == nil {
		tmp := a.cfgPath + ".tmp"
		if os.WriteFile(tmp, b, 0o644) == nil {
			_ = os.Rename(tmp, a.cfgPath)
		}
	}
	a.persistDevices()
}

func (a *App) title() string {
	if t := strings.TrimSpace(a.cfg.Title); t != "" {
		return t
	}
	return "LHM Panel"
}

// ---------------------------------------------------------------- veri çekme
var httpc = &http.Client{
	Timeout: 4 * time.Second,
	Transport: &http.Transport{
		Proxy:               nil,
		MaxIdleConnsPerHost: 1,
		IdleConnTimeout:     20 * time.Second,
		DialContext:         (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
	},
}

func explain(err error) string {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "Zaman aşımı: LHM yanıt vermedi."
	}
	return "Ulaşılamadı. Adres/port, LHM'de Remote Web Server ve güvenlik duvarını kontrol et."
}

func fetchOne(s Source) ([]*Node, string) {
	resp, err := httpc.Get(BaseURL(s.Addr) + "/data.json")
	if err != nil {
		return nil, explain(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		extra := ""
		if resp.StatusCode == 401 {
			extra = " (LHM'de kimlik doğrulama açık; kapatman gerekiyor)"
		}
		return nil, fmt.Sprintf("LHM %d döndürdü%s", resp.StatusCode, extra)
	}
	// akış halinde çöz: yanıtın tamamını ayrıca belleğe kopyalamaz
	var root Node
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&root); err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			return nil, explain(err)
		}
		return nil, "LHM yanıtı okunamadı."
	}
	px := s.ID + "|"
	for _, m := range root.Children {
		Annotate(m, px, px)
		m.Addr = s.Addr
	}
	return root.Children, ""
}

func (a *App) startFetch() {
	var srcs []Source
	for _, s := range a.cfg.Sources {
		if strings.TrimSpace(s.Addr) != "" {
			srcs = append(srcs, s)
		}
	}
	if len(srcs) == 0 || !atomic.CompareAndSwapInt32(&a.busy, 0, 1) {
		return
	}
	hwnd := a.hwnd
	go func() {
		defer atomic.StoreInt32(&a.busy, 0)
		defer func() {
			if r := recover(); r != nil {
				logCrash("fetch", r, 0)
			}
		}()
		type res struct {
			ms  []*Node
			err string
		}
		out := make([]res, len(srcs))
		var wg sync.WaitGroup
		for i, s := range srcs {
			wg.Add(1)
			go func(i int, s Source) {
				defer wg.Done()
				defer func() {
					if r := recover(); r != nil {
						logCrash("fetchOne", r, 0)
						out[i] = res{nil, "Veri işlenemedi."}
					}
				}()
				ms, e := fetchOne(s)
				out[i] = res{ms, e}
			}(i, s)
		}
		wg.Wait()
		sn := &snapshot{when: time.Now(), errs: map[string]string{}, nSrc: len(srcs)}
		for i, s := range srcs {
			if out[i].err != "" {
				sn.errs[s.Addr] = out[i].err
				sn.errAddrs = append(sn.errAddrs, s.Addr)
			} else {
				sn.machines = append(sn.machines, out[i].ms...)
			}
		}
		sn.idx = buildIndex(sn.machines)
		a.mu.Lock()
		a.snap = sn
		a.mu.Unlock()
		call(pPostMessageW, hwnd, wmData, 0, 0)
	}()
}

func (a *App) snapshot() *snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.snap
}

// ---------------------------------------------------------------- çizim yardımcıları
type painter struct {
	a  *App
	dc uintptr
	p  palette
	em float64
}

func (p *painter) e(x float64) int { return int(math.Round(x * p.em)) }
func (p *painter) fill(r rect, c uint32) {
	call(pFillRect, p.dc, uintptr(unsafe.Pointer(&r)), p.a.brush(c))
}
func (p *painter) round(r rect, fillC, lineC uint32, rad int, border bool) {
	call(pSelectObject, p.dc, p.a.brush(fillC))
	if border {
		call(pSelectObject, p.dc, p.a.pen(lineC))
	} else {
		call(pSelectObject, p.dc, call(pGetStockObject, 8)) // NULL_PEN
	}
	call(pRoundRect, p.dc, uintptr(r.left), uintptr(r.top), uintptr(r.right), uintptr(r.bottom), uintptr(rad), uintptr(rad))
}
func (p *painter) text(s string, r rect, flags uintptr, font uintptr, color uint32) {
	if s == "" {
		return
	}
	u := utf16.Encode([]rune(s))
	call(pSelectObject, p.dc, font)
	call(pSetTextColor, p.dc, uintptr(color))
	call(pDrawTextW, p.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&r)), flags|dtNoPrefix)
}
func (p *painter) measure(s string, font uintptr) int {
	if s == "" {
		return 0
	}
	u := utf16.Encode([]rune(s))
	var sz sizeT
	call(pSelectObject, p.dc, font)
	call(pGetTextExtentPoint32W, p.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&sz)))
	return int(sz.cx)
}

// ---------------------------------------------------------------- satır çizimi
const rowEm = 1.85

func (p *painter) drawRow(row Row, x, y, w int, last bool, cardBg uint32) {
	cfg := p.a.cfg
	fn := &p.a.fn
	rh := p.e(rowEm)
	if cfg.ShowBars {
		if r, ok := BarRatio(row.Value, row.Max); ok {
			bw := int(math.Round(r * float64(w)))
			if bw > 1 {
				var cr, cg, cb uint8
				if cfg.BarHeat {
					cr, cg, cb = HSL(math.Round(120*(1-r)), .75, .48)
				} else {
					cr, cg, cb = ParseHex(cfg.BarColor)
				}
				col := mix(cardBg, cr, cg, cb, cfg.BarOpacity/100)
				p.round(rect{int32(x), int32(y + 1), int32(x + bw), int32(y + rh - 1)}, col, 0, p.e(.7), false)
			}
		}
	}
	pad := p.e(.35)
	right := x + w - pad
	if cfg.ShowMinMax && row.Min != "" && row.Max != "" {
		mm := row.Min + " / " + row.Max
		mw := p.measure(mm, fn.small)
		p.text(mm, rect{int32(right - mw), int32(y), int32(right), int32(y + rh)}, dtRight|dtVCenter|dtSingleLine, fn.small, p.p.mute)
		right -= mw + p.e(.45)
	}
	vc := p.p.text
	switch TempLevel(row.Value) {
	case 2:
		vc = p.p.hot
	case 1:
		vc = p.p.warm
	}
	vw := p.measure(row.Value, fn.bold)
	p.text(row.Value, rect{int32(right - vw), int32(y), int32(right), int32(y + rh)}, dtRight|dtVCenter|dtSingleLine, fn.bold, vc)
	right -= vw + p.e(.6)
	left := x + pad
	if row.Pre != "" {
		pre := row.Pre + " · "
		pw := p.measure(pre, fn.small)
		p.text(pre, rect{int32(left), int32(y), int32(left + pw), int32(y + rh)}, dtLeft|dtVCenter|dtSingleLine, fn.small, p.p.mute)
		left += pw
	}
	if right > left {
		p.text(row.Text, rect{int32(left), int32(y), int32(right), int32(y + rh)}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis, fn.normal, p.p.text)
	}
	if !last {
		p.fill(rect{int32(x), int32(y + rh - 1), int32(x + w), int32(y + rh)}, mix(cardBg, uint8(p.p.line), uint8(p.p.line>>8), uint8(p.p.line>>16), .6))
	}
}

// ---------------------------------------------------------------- sayfa

func (a *App) freeBackbuffer() {
	a.cv.frameOK = false
	if a.bbDC != 0 {
		call(pSelectObject, a.bbDC, a.bbOld)
		call(pDeleteObject, a.bbBmp)
		call(pDeleteDC, a.bbDC)
		a.bbDC, a.bbBmp, a.bbOld, a.bbW, a.bbH = 0, 0, 0, 0, 0
		a.bits = nil
	}
}
func (a *App) invalidate() { call(pInvalidateRect, a.hwnd, 0, 0) }
func (a *App) maxScroll() int {
	m := a.contentH - a.viewH
	if m < 0 {
		return 0
	}
	return m
}
func (a *App) scrollBy(d int) {
	n := a.scrollY + d
	if m := a.maxScroll(); n > m {
		n = m
	}
	if n < 0 {
		n = 0
	}
	if n != a.scrollY {
		a.scrollY = n
		a.invalidate()
	}
}

// ---------------------------------------------------------------- eylemler
func (a *App) setScale(s float64) {
	a.cfg.Scale = math.Round(math.Min(3, math.Max(0.6, s))*10) / 10
	a.saveConfig()
	a.invalidate()
}
func (a *App) setInterval() {
	call(pKillTimer, a.hwnd, 1)
	call(pSetTimer, a.hwnd, 1, uintptr(a.cfg.Interval*1000), 0)
}
func (a *App) toggleTopmost() {
	a.cfg.Topmost = !a.cfg.Topmost
	z := ^uintptr(1) // HWND_NOTOPMOST (-2)
	if a.cfg.Topmost {
		z = ^uintptr(0) // HWND_TOPMOST (-1)
	}
	call(pSetWindowPos, a.hwnd, z, 0, 0, 0, 0, 0x3)
	a.saveConfig()
}
func (a *App) toggleFullscreen() {
	if !a.full {
		call(pGetWindowRect, a.hwnd, uintptr(unsafe.Pointer(&a.prevRect)))
		a.prevSty = call(pGetWindowLongPtrW, a.hwnd, i32(gwlStyle))
		var mi monitorInfo
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		mon := call(pMonitorFromWindow, a.hwnd, 2)
		call(pGetMonitorInfoW, mon, uintptr(unsafe.Pointer(&mi)))
		call(pSetWindowLongPtrW, a.hwnd, i32(gwlStyle), uintptr(wsPopup|wsVisible))
		r := mi.rcMonitor
		call(pSetWindowPos, a.hwnd, 0, i32(int(r.left)), i32(int(r.top)), i32(int(r.right-r.left)), i32(int(r.bottom-r.top)), 0x24)
		a.full = true
	} else {
		call(pSetWindowLongPtrW, a.hwnd, i32(gwlStyle), a.prevSty)
		r := a.prevRect
		call(pSetWindowPos, a.hwnd, 0, i32(int(r.left)), i32(int(r.top)), i32(int(r.right-r.left)), i32(int(r.bottom-r.top)), 0x24)
		a.full = false
	}
	a.invalidate()
}

func (a *App) clipboardText() string {
	if call(pOpenClipboard, a.hwnd) == 0 {
		return ""
	}
	defer call(pCloseClipboard)
	h := call(pGetClipboardData, 13) // CF_UNICODETEXT
	if h == 0 {
		return ""
	}
	p := call(pGlobalLock, h)
	if p == 0 {
		return ""
	}
	defer call(pGlobalUnlock, h)
	var u []uint16
	for i := 0; i < 1<<20; i++ {
		c := *(*uint16)(unsafe.Add(unsafe.Pointer(nil), p+uintptr(i)*2)) //nolint
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

func (a *App) box(text string, icon uintptr) {
	call(pMessageBoxW, a.hwnd, uintptr(unsafe.Pointer(u16p(text))), uintptr(unsafe.Pointer(u16p("LHM Panel"))), icon)
}

// resetAll: tüm ayarları varsayılana döndürür; bilgisayar adresleri korunur.
func (a *App) resetAll() {
	if int(call(pMessageBoxW, a.hwnd, uintptr(unsafe.Pointer(u16p("Tüm ayarlar sıfırlansın mı?\n\nBütün cihazların ayarları (gizlenenler, adlandırmalar, yerleşim, dashboard, görev çubuğu değerleri), tasarım, tema, oyun göstergesi ve profiller silinir.\n\nBağlı bilgisayarlar ve cihaz listesindeki adresler korunur.\nGerekirse önce \"Ayarları dosyaya kaydet\" ile yedek al."))), uintptr(unsafe.Pointer(u16p("LHM Panel"))), 0x134)) != 6 { // YESNO|EXCLAMATION|DEFBUTTON2
		return
	}
	nc := DefaultConfig()
	for _, s := range a.cfg.Sources {
		nc.Sources = append(nc.Sources, Source{ID: s.ID, Addr: s.Addr})
	}
	nc.Win = a.cfg.Win
	for _, e := range a.cfg.SavedPCs {
		nc.SavedPCs = append(nc.SavedPCs, SavedPC{Addr: e.Addr, Name: e.Name})
		_ = os.Remove(a.devPath(e.Addr)) // cihaz ayar dosyaları da silinir
	}
	a.devCache = nil
	logNote("tüm ayarlar sıfırlandı")
	a.applyNewConfig(nc)
}

func (a *App) importClipboard() {
	t := strings.TrimSpace(strings.TrimPrefix(a.clipboardText(), "\ufeff"))
	if t == "" {
		a.box("Panoda metin yok.\n\nTarayıcı sürümünde Düzenle → \"Metin olarak\" → Kopyala yap, sonra tekrar dene.\nYa da LHM adresini kopyala (örn. 192.168.1.10:8085).", 0x30)
		return
	}
	nc := DefaultConfig()
	if strings.HasPrefix(t, "{") {
		if err := json.Unmarshal([]byte(t), nc); err != nil {
			a.box("Pano metni geçerli bir ayar değil:\n"+err.Error(), 0x10)
			return
		}
		nc.Normalize()
		if len(nc.Sources) == 0 {
			a.box("Bu ayarlarda hiç bilgisayar adresi yok.", 0x10)
			return
		}
		if nc.Theme == "" {
			nc.Theme = a.cfg.Theme
		}
	} else {
		*nc = *a.cfg
		var srcs []Source
		for _, tok := range strings.FieldsFunc(t, func(r rune) bool { return r == '\n' || r == '\r' || r == ' ' || r == ',' || r == ';' || r == '\t' }) {
			if strings.ContainsAny(tok, ".:") && len(tok) < 200 {
				srcs = append(srcs, Source{ID: fmt.Sprint(len(srcs) + 1), Addr: tok})
			}
		}
		if len(srcs) == 0 {
			a.box("Panodaki metin ne bir ayar ne de bir adres gibi görünüyor.", 0x10)
			return
		}
		nc.Sources = srcs
	}
	if int(call(pMessageBoxW, a.hwnd, uintptr(unsafe.Pointer(u16p(fmt.Sprintf("Panodaki ayarlar yüklensin mi? (%d bilgisayar)\n\nBu, o bilgisayarların şu anki kayıtlı ayarlarının ÜSTÜNE yazar.\nCihaz ayarları artık otomatik kaydedildiği için bilgisayar değiştirirken ayar yapıştırmana gerek yok.", len(nc.Sources))))), uintptr(unsafe.Pointer(u16p("LHM Panel"))), 0x34)) != 6 {
		return
	}
	// önce bağlı bilgisayarların ayarlarını kendi dosyalarına kaydet
	for _, s := range append([]Source(nil), a.cfg.Sources...) {
		a.stashSource(s)
	}
	// cihaz listesi, profiller ve uygulama ayarları korunur
	saved := a.cfg.SavedPCs
	for _, e := range nc.SavedPCs {
		dup := false
		for _, x := range saved {
			dup = dup || x.Addr == e.Addr
		}
		if !dup {
			saved = append(saved, SavedPC{Addr: e.Addr, Name: e.Name})
		}
	}
	nc.SavedPCs = saved
	if len(nc.Profiles) == 0 {
		nc.Profiles = a.cfg.Profiles
	}
	nc.AutoRestart, nc.Interval = a.cfg.AutoRestart, a.cfg.Interval
	nc.Topmost, nc.Win = a.cfg.Topmost, a.cfg.Win
	wasTop := a.cfg.Topmost
	a.cfg = nc
	if wasTop != nc.Topmost {
		a.cfg.Topmost = wasTop
	}
	for _, s := range a.cfg.Sources {
		a.upsertSaved(s.Addr, "")
	}
	a.devCache = nil
	logNote(fmt.Sprintf("panodan ayar yüklendi: %d bilgisayar", len(a.cfg.Sources)))
	a.saveConfig()
	a.mu.Lock()
	a.snap = nil
	a.mu.Unlock()
	a.scrollY = 0
	call(pSetWindowTextW, a.hwnd, uintptr(unsafe.Pointer(u16p(a.title()))))
	a.syncEdits()
	a.setInterval()
	a.startFetch()
	a.invalidate()
	a.box(fmt.Sprintf("Ayarlar yüklendi (%d bilgisayar).", len(a.cfg.Sources)), 0x40)
}

func (a *App) menu() {
	m := call(pCreatePopupMenu)
	defer call(pDestroyMenu, m)
	add := func(id int, text string, checked bool) {
		fl := uintptr(0)
		if checked {
			fl = 0x8
		}
		call(pAppendMenuW, m, fl, uintptr(id), uintptr(unsafe.Pointer(u16p(text))))
	}
	sep := func() { call(pAppendMenuW, m, 0x800, 0, 0) }
	cfg := a.cfg
	add(1, "Yenile\tF5", false)
	im := call(pCreatePopupMenu)
	for i, v := range []float64{1, 2, 3, 5, 10} {
		fl := uintptr(0)
		if cfg.Interval == v {
			fl = 8
		}
		t := strconv.Itoa(int(v)) + " saniye"
		if v == 2 {
			t += " (varsayılan)"
		}
		call(pAppendMenuW, im, fl, uintptr(60+i), uintptr(unsafe.Pointer(u16p(t))))
	}
	call(pAppendMenuW, m, 0x10, im, uintptr(unsafe.Pointer(u16p("Veri yenileme aralığı"))))
	add(14, "Düzenleme ekranı", a.mode == "edit")
	sep()
	add(2, "Basit liste tasarımı\tT", cfg.Design == "simple")
	call(pAppendMenuW, m, 0x10, a.cardSubMenu(), uintptr(unsafe.Pointer(u16p("Kart tasarımı"))))
	add(3, "Min / Max göster\tM", cfg.ShowMinMax)
	add(4, "Değer çubukları\tB", cfg.ShowBars)
	add(8, "Açık tema", cfg.Light())
	sep()
	add(5, "Yazıyı büyüt\t+", false)
	add(6, "Yazıyı küçült\t-", false)
	add(7, "Yazı boyutunu sıfırla\t0", false)
	sep()
	add(9, "Tam ekran\tF11", a.full)
	add(10, "Her zaman üstte", cfg.Topmost)
	add(15, "Çerçevesiz (başlık çubuğunu gizle)\tF9", cfg.Frameless)
	sep()
	add(37, "Ayarları dosyaya kaydet…", false)
	add(38, "Ayarları dosyadan yükle…", false)
	add(39, "Otomatik yedekten geri yükle…", false)
	add(11, "Ayarları panodan yükle…", false)
	add(12, "Ayar dosyasını aç", false)
	add(16, "Tüm ayarları sıfırla…", false)
	sep()
	add(17, "Simge durumuna gizle (bildirim alanı)", false)
	add(18, "Görev çubuğunda değer göster", cfg.TbOn)
	add(19, "   Değerin birimini de göster", cfg.TbUnit)
	add(20, "   Değerin konumunu sıfırla", false)
	sep()
	sub := call(pCreatePopupMenu)
	sadd := func(id int, text string, checked bool) {
		fl := uintptr(0)
		if checked {
			fl = 0x8
		}
		call(pAppendMenuW, sub, fl, uintptr(id), uintptr(unsafe.Pointer(u16p(text))))
	}
	ssep := func() { call(pAppendMenuW, sub, 0x800, 0, 0) }
	sadd(21, "Windows ile başlat (bildirim alanında gizli)", autostartOn())
	sadd(31, "Ağda LHM ara…", false)
	ssep()
	sadd(24, "Değerleri CSV dosyasına kaydet", cfg.LogOn)
	sadd(25, "Kayıt klasörünü aç", false)
	ssep()
	sadd(26, "Oyun üstü gösterge\tCtrl+Alt+O", cfg.GameOn)
	call(pAppendMenuW, sub, 0x10, alphaMenu(cfg.GameAlpha, 85, 500), uintptr(unsafe.Pointer(u16p("   Oyun göstergesi saydamlığı"))))
	call(pAppendMenuW, sub, 0x10, alphaMenu(cfg.TbAlpha, tbAlphaDef, 520), uintptr(unsafe.Pointer(u16p("   Görev çubuğu genel saydamlığı"))))
	call(pAppendMenuW, sub, 0x10, fontMenu(cfg.GameFont, 540), uintptr(unsafe.Pointer(u16p("   Oyun göstergesi yazı boyutu"))))
	call(pAppendMenuW, sub, 0x10, fontMenu(cfg.TbFont, 570), uintptr(unsafe.Pointer(u16p("   Görev çubuğu yazı boyutu"))))
	if a.game.unlocked {
		sadd(36, "   Göstergeyi kilitle", false)
	} else {
		sadd(35, "   Göstergeyi sürükleyerek taşı (kilidi aç)", false)
	}
	for i, n := range []string{"Sol üst", "Sağ üst", "Sol alt", "Sağ alt"} {
		sadd(27+i, "   Köşe: "+n, !cfg.GameFree && cfg.GameCorner == i)
	}
	ssep()
	sadd(32, "Ayarları panoya kopyala", false)
	sadd(33, "Hata ve cihaz kaydını panoya kopyala", false)
	sadd(34, "Beklenmedik kapanırsa kendini yeniden başlat", cfg.AutoRestart)
	ps := call(pCreatePopupMenu)
	call(pAppendMenuW, ps, 0, 100, uintptr(unsafe.Pointer(u16p("Geçerli düzeni profil olarak kaydet…"))))
	profs := a.sortedProfiles()
	if len(profs) > 0 {
		call(pAppendMenuW, ps, 0x800, 0, 0)
	}
	for i, n := range profs {
		call(pAppendMenuW, ps, 0, uintptr(101+i), uintptr(unsafe.Pointer(u16p("Uygula: "+n))))
	}
	for i, n := range profs {
		call(pAppendMenuW, ps, 0, uintptr(201+i), uintptr(unsafe.Pointer(u16p("Sil: "+n))))
	}
	if len(cfg.Sources) > 0 {
		pm, tm := call(pCreatePopupMenu), call(pCreatePopupMenu)
		for i, s := range cfg.Sources {
			name := a.machineName(s.Addr)
			if name == "" {
				name = s.Addr
			} else {
				name += "  (" + s.Addr + ")"
			}
			f1, f2 := uintptr(0), uintptr(0)
			if !s.NoPanel {
				f1 = 8
			}
			if !s.NoTb {
				f2 = 8
			}
			call(pAppendMenuW, pm, f1, uintptr(300+i), uintptr(unsafe.Pointer(u16p(name))))
			call(pAppendMenuW, tm, f2, uintptr(400+i), uintptr(unsafe.Pointer(u16p(name))))
		}
		call(pAppendMenuW, m, 0x10, pm, uintptr(unsafe.Pointer(u16p("Panelde gösterilen bilgisayarlar"))))
		call(pAppendMenuW, m, 0x10, tm, uintptr(unsafe.Pointer(u16p("Görev çubuğunda gösterilen bilgisayarlar"))))
	}
	call(pAppendMenuW, m, 0x10, sub, uintptr(unsafe.Pointer(u16p("Araçlar ve ek özellikler"))))
	call(pAppendMenuW, m, 0x10, ps, uintptr(unsafe.Pointer(u16p("Profiller"))))
	sep()
	add(13, "Çıkış", false)
	var pt point
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForegroundWnd, a.hwnd)
	id := int(call(pTrackPopupMenu, m, 0x102, i32(int(pt.x)), i32(int(pt.y)), 0, a.hwnd, 0)) // RIGHTBUTTON|RETURNCMD
	switch id {
	case 1:
		a.startFetch()
	case 2:
		a.toggleDesign()
	case 3:
		cfg.ShowMinMax = !cfg.ShowMinMax
		a.saveConfig()
		a.invalidate()
	case 4:
		cfg.ShowBars = !cfg.ShowBars
		a.saveConfig()
		a.invalidate()
	case 5:
		a.setScale(cfg.Scale + .1)
	case 6:
		a.setScale(cfg.Scale - .1)
	case 7:
		a.setScale(1)
	case 8:
		if cfg.Light() {
			cfg.Theme = "dark"
		} else {
			cfg.Theme = "light"
		}
		a.saveConfig()
		a.invalidate()
	case 9:
		a.toggleFullscreen()
	case 10:
		a.toggleTopmost()
	case 11:
		a.importClipboard()
	case 12:
		a.saveConfig()
		call(pShellExecuteW, 0, uintptr(unsafe.Pointer(u16p("open"))), uintptr(unsafe.Pointer(u16p("notepad.exe"))), uintptr(unsafe.Pointer(u16p(a.cfgPath))), 0, swShow)
	case 13:
		call(pPostMessageW, a.hwnd, wmDestroy, 0, 0)
	case 15:
		a.toggleFrameless()
	case 16:
		a.resetAll()
	case 17:
		a.hideToTray()
	case 18:
		a.tbToggle()
	case 19:
		cfg.TbUnit = !cfg.TbUnit
		a.saveConfig()
		a.tbRefresh()
	case 20:
		cfg.TbDX, cfg.TbMode = 0, ""
		a.saveConfig()
		a.tbRefresh()
	case 21:
		setAutostart(!autostartOn())
	case 24:
		cfg.LogOn = !cfg.LogOn
		if cfg.LogOn && len(cfg.LogKeys) == 0 {
			a.box("Kaydedilecek bilgi seçilmedi.\n\nDüzenleme ekranında bir sensörün + simgesinden \"Kayda ekle / çıkar\" seç.", 0x40)
		}
		a.saveConfig()
	case 25:
		_ = os.MkdirAll(a.logDir(), 0o755)
		call(pShellExecuteW, 0, uintptr(unsafe.Pointer(u16p("open"))), uintptr(unsafe.Pointer(u16p(a.logDir()))), 0, 0, swShow)
	case 26:
		a.toggleGame()
	case 35:
		a.gameLock(false)
	case 36:
		a.gameLock(true)
	case 27, 28, 29, 30:
		cfg.GameCorner, cfg.GameFree = id-27, false
		a.saveConfig()
		a.gameRefresh()
	case 31:
		a.scanStart()
	case 32:
		if a.setClipboardText(a.exportJSON()) {
			a.flash("Ayarlar panoya kopyalandı ✓ (web sürümünde Düzenle → Metin olarak → Yapıştır)", true)
		}
	case 34:
		cfg.AutoRestart = !cfg.AutoRestart
		a.saveConfig()
	case 60, 61, 62, 63, 64:
		cfg.Interval = []float64{1, 2, 3, 5, 10}[id-60]
		if a.edInterval != 0 {
			a.setText(a.edInterval, strconv.FormatFloat(cfg.Interval, 'f', -1, 64))
		}
		a.setInterval()
		a.saveConfig()
		a.flash("Veri yenileme: "+strconv.Itoa(int(cfg.Interval))+" sn", true)
	case 33:
		a.copyDiag()
	case 37:
		a.saveSettingsFile()
	case 38:
		a.loadSettingsFile()
	case 39:
		a.loadAutoBackup()
	case 100:
		a.saveProfile()
	default:
		if a.cardMenuPick(id) {
			return
		}
		if v, ok := fontPick(id, 540, cfg.GameFont); ok {
			a.setGameFont(v)
			return
		}
		if v, ok := fontPick(id, 570, cfg.TbFont); ok {
			a.setTbFont(v)
			return
		}
		if id >= 500 && id < 500+len(alphaSteps) {
			a.setGameAlpha(alphaSteps[id-500])
			return
		}
		if id >= 520 && id < 520+len(alphaSteps) {
			a.setTbAlpha(alphaSteps[id-520])
			return
		}
		if id >= 300 && id < 300+len(cfg.Sources) {
			a.setSrcVis(id-300, true)
			return
		}
		if id >= 400 && id < 400+len(cfg.Sources) {
			a.setSrcVis(id-400, false)
			return
		}
		profs := a.sortedProfiles()
		if id >= 101 && id-101 < len(profs) {
			a.applyProfile(profs[id-101])
		} else if id >= 201 && id-201 < len(profs) {
			delete(cfg.Profiles, profs[id-201])
			a.saveConfig()
			a.flash("Profil silindi", true)
		}
	case 14:
		if a.mode == "edit" {
			a.setMode("panel")
		} else {
			a.setMode("edit")
		}
	}
}

// ---------------------------------------------------------------- pencere

func main() {
	if len(os.Args) >= 3 && os.Args[1] == "--izle" {
		runWatcher(os.Args[2])
		return
	}
	if !singleInstance() {
		return
	}
	debug.SetGCPercent(20)
	if pSetDpiAwareCtx.Find() == nil {
		call(pSetDpiAwareCtx, ^uintptr(3)) // PER_MONITOR_AWARE_V2 (-4)
	} else if pSetProcessDPIAware.Find() == nil {
		call(pSetProcessDPIAware)
	}
	a := app
	a.loadConfig()
	initCrashLog(filepath.Dir(a.cfgPath))
	startHeartbeat()
	a.migrateDevices()
	spawnWatcher()
	if len(a.cfg.Sources) == 0 {
		a.mode, a.view = "edit", "src"
	}
	inst := call(pGetModuleHandleW, 0)
	a.cb = syscall.NewCallback(a.wndProc)
	cls := u16p("LHMPanelNative")
	wc := wndClassEx{
		lpfnWndProc:   a.cb,
		hInstance:     inst,
		hIcon:         call(pLoadIconW, inst, 1),
		hCursor:       call(pLoadCursorW, 0, 32512),
		lpszClassName: cls,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	wc.style = 0x000B // CS_HREDRAW|CS_VREDRAW|CS_DBLCLKS
	wc.hIconSm = wc.hIcon
	call(pRegisterClassExW, uintptr(unsafe.Pointer(&wc)))

	x, y, w, h := uintptr(0x80000000), uintptr(0x80000000), uintptr(1100), uintptr(760)
	if wn := a.cfg.Win; wn != nil && wn.W >= 300 && wn.H >= 200 {
		sw, sh := int(call(pGetSystemMetrics, 0)), int(call(pGetSystemMetrics, 1))
		if wn.X > -wn.W+100 && wn.X < sw-100 && wn.Y > -50 && wn.Y < sh-100 {
			x, y, w, h = i32(wn.X), i32(wn.Y), i32(wn.W), i32(wn.H)
		}
	}
	hwnd := call(pCreateWindowExW, 0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16p(a.title()))), wsOverlappedWindow|0x02000000, x, y, w, h, 0, 0, inst, 0)
	if hwnd == 0 {
		return
	}
	a.hwnd = hwnd
	gizli := false
	for _, s := range os.Args[1:] {
		if strings.EqualFold(s, "--gizli") {
			gizli = true
		}
	}
	if !gizli {
		call(pShowWindow, hwnd, swShow)
	}
	if a.cfg.Topmost {
		call(pSetWindowPos, hwnd, ^uintptr(0), 0, 0, 0, 0, 0x3)
	}
	if a.cfg.Frameless {
		a.applyFrame()
	}
	exe := strings.ToLower(filepath.Base(os.Args[0]))
	full := strings.Contains(exe, "tam")
	for _, s := range os.Args[1:] {
		if strings.EqualFold(s, "--tam-ekran") || strings.EqualFold(s, "/tam") {
			full = true
		}
	}
	if full {
		a.toggleFullscreen()
	}
	a.taskbarMsg = uint32(call(pRegisterWindowMessageW, uintptr(unsafe.Pointer(u16p("TaskbarCreated")))))
	call(pRegisterHotKey, hwnd, 1, 0x1|0x2|0x4000, 0x4F) // Ctrl+Alt+O
	if gizli {
		a.hideToTray()
	}
	a.trayUpdate()
	a.tbRefresh()
	a.gameRefresh()
	a.startFetch()

	var m msgT
	for call(pGetMessageW, uintptr(unsafe.Pointer(&m)), 0, 0, 0) != 0 {
		call(pTranslateMessage, uintptr(unsafe.Pointer(&m)))
		call(pDispatchMessageW, uintptr(unsafe.Pointer(&m)))
	}
	logNote("mesaj döngüsü sona erdi (normal çıkış)")
}
