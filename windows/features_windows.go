//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const wmScan = 0x8003 // WM_APP+3: ağ taraması bitti

var (
	pRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	pRegSetValueExW   = advapi32.NewProc("RegSetValueExW")
	pRegDeleteValueW  = advapi32.NewProc("RegDeleteValueW")
	pRegCloseKey      = advapi32.NewProc("RegCloseKey")
	pEnableWindow     = user32.NewProc("EnableWindow")
	pIsDialogMessageW = user32.NewProc("IsDialogMessageW")
	pRegisterHotKey   = user32.NewProc("RegisterHotKey")
)

// ---------------------------------------------------------------- Windows ile başlat
const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func autostartOn() bool {
	var sz uint32
	k, n := u16p(runKey), u16p("LHM-Panel")
	r := call(pRegGetValueW, 0x80000001, uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(n)), 0x2, 0, 0, uintptr(unsafe.Pointer(&sz)))
	runtime.KeepAlive(k)
	runtime.KeepAlive(n)
	return r == 0
}

func setAutostart(on bool) {
	var hk uintptr
	k, name := u16p(runKey), u16p("LHM-Panel")
	defer runtime.KeepAlive(k)
	defer runtime.KeepAlive(name)
	if call(pRegOpenKeyExW, 0x80000001, uintptr(unsafe.Pointer(k)), 0, 0x2, uintptr(unsafe.Pointer(&hk))) != 0 {
		return
	}
	defer call(pRegCloseKey, hk)
	if on {
		exe, _ := os.Executable()
		val := append(utf16.Encode([]rune(`"`+exe+`" --gizli`)), 0)
		call(pRegSetValueExW, hk, uintptr(unsafe.Pointer(name)), 0, 1, uintptr(unsafe.Pointer(&val[0])), uintptr(len(val)*2))
		runtime.KeepAlive(val)
	} else {
		call(pRegDeleteValueW, hk, uintptr(unsafe.Pointer(name)))
	}
}

// ---------------------------------------------------------------- küçük giriş penceresi (modal)
type dlgState struct {
	hwnd, edit uintptr
	done, ok   bool
	text       string
	reg        bool
	cb         uintptr
}

func (a *App) prompt(title, label, init string) (string, bool) {
	d := &a.dlg
	inst := call(pGetModuleHandleW, 0)
	cls := u16p("LHMPanelDlg")
	if !d.reg {
		d.cb = syscall.NewCallback(a.dlgProc)
		wc := wndClassEx{lpfnWndProc: d.cb, hInstance: inst, hCursor: call(pLoadCursorW, 0, 32512), hbrBackground: 16, lpszClassName: cls}
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		call(pRegisterClassExW, uintptr(unsafe.Pointer(&wc)))
		d.reg = true
	}
	a.ensureFonts()
	dpi := a.dpi()
	sc := func(v int) int { return v * dpi / 96 }
	W, H := sc(420), sc(190)
	sw, sh := int(call(pGetSystemMetrics, 0)), int(call(pGetSystemMetrics, 1))
	d.done, d.ok, d.text = false, false, ""
	// WS_POPUP | WS_CAPTION | WS_SYSMENU ; TOPMOST
	d.hwnd = call(pCreateWindowExW, 0x8, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16p(title))), 0x80000000|0x00C00000|0x00080000, i32((sw-W)/2), i32((sh-H)/2), uintptr(W), uintptr(H), 0, 0, inst, 0)
	if d.hwnd == 0 {
		return "", false
	}
	var rc rect
	call(pGetClientRect, d.hwnd, uintptr(unsafe.Pointer(&rc)))
	cw := int(rc.right)
	pad := sc(14)
	child := func(class string, style uintptr, text string, x, y, w, h int, id int) uintptr {
		c := call(pCreateWindowExW, 0, uintptr(unsafe.Pointer(u16p(class))), uintptr(unsafe.Pointer(u16p(text))), style, uintptr(x), uintptr(y), uintptr(w), uintptr(h), d.hwnd, uintptr(id), inst, 0)
		call(pSendMessageW, c, 0x30, a.fn.normal, 1)
		return c
	}
	child("STATIC", 0x50000000, label, pad, pad, cw-2*pad, sc(56), 0)
	d.edit = child("EDIT", 0x50810080, "", pad, pad+sc(60), cw-2*pad, sc(26), 3)
	bw, bh := sc(96), sc(28)
	by := int(rc.bottom) - pad - bh
	child("BUTTON", 0x50010001, "Tamam", cw-pad-2*bw-sc(8), by, bw, bh, 1)
	child("BUTTON", 0x50010000, "İptal", cw-pad-bw, by, bw, bh, 2)
	call(pSetWindowTextW, d.edit, uintptr(unsafe.Pointer(u16p(init))))
	call(pSendMessageW, d.edit, 0xB1, 0, ^uintptr(0)) // EM_SETSEL(0,-1)
	call(pShowWindow, d.hwnd, 5)
	call(pSetForegroundWnd, d.hwnd)
	call(pSetFocus, d.edit)
	owner := !a.hidden
	if owner {
		call(pEnableWindow, a.hwnd, 0)
	}
	var m msgT
	for !d.done {
		r := int32(call(pGetMessageW, uintptr(unsafe.Pointer(&m)), 0, 0, 0))
		if r == 0 {
			call(pPostQuitMessage, 0)
			break
		}
		if r < 0 {
			break
		}
		if call(pIsDialogMessageW, d.hwnd, uintptr(unsafe.Pointer(&m))) == 0 {
			call(pTranslateMessage, uintptr(unsafe.Pointer(&m)))
			call(pDispatchMessageW, uintptr(unsafe.Pointer(&m)))
		}
	}
	if owner {
		call(pEnableWindow, a.hwnd, 1)
	}
	call(pDestroyWindow, d.hwnd)
	d.hwnd = 0
	if owner {
		call(pSetForegroundWnd, a.hwnd)
	}
	return d.text, d.ok
}

func (a *App) dlgProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			logCrash("dlgProc", r, msg)
			a.dlg.done = true
			ret = 0
		}
	}()
	d := &a.dlg
	switch msg {
	case 0x0111: // WM_COMMAND
		switch wp & 0xFFFF {
		case 1:
			d.text, d.ok, d.done = strings.TrimSpace(getText(d.edit)), true, true
		case 2:
			d.done = true
		}
		return 0
	case 0x0010:
		d.done = true
		return 0
	}
	return call(pDefWindowProcW, hwnd, msg, wp, lp)
}

// ---------------------------------------------------------------- uyarılar
func (a *App) keyName(key string) string {
	if sn := a.snapshot(); sn != nil && sn.idx != nil && sn.idx[key] != nil {
		return a.nodeName(sn.idx[key])
	}
	return key
}

func numStr(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".")
}

func (a *App) trayUpdate() {
	want := a.hidden
	if want && !a.trayOn {
		a.trayAdd()
	} else if !want && a.trayOn {
		a.trayRemove()
	}
}

// ---------------------------------------------------------------- geçmiş + istatistik
type histSeries struct {
	pts           []float32
	min, max, sum float64
	n             int
}

const (
	sampleEvery = 10 * time.Second
	maxPts      = 8640 // 24 saat
)

func (a *App) trackedKeys() map[string]bool {
	k := map[string]bool{}
	for _, x := range a.cfg.TbKeys {
		k[x] = true
	}
	for _, x := range a.cfg.LogKeys {
		k[x] = true
	}
	return k
}

func (a *App) recordSeries(sn *snapshot) {
	if sn == nil || sn.idx == nil {
		return
	}
	if a.ser == nil {
		a.ser = map[string]*histSeries{}
	}
	keys := a.trackedKeys()
	now := time.Now()
	sample := now.Sub(a.lastSample) >= sampleEvery
	if sample {
		a.lastSample = now
	}
	for k := range keys {
		n := sn.idx[k]
		if n == nil {
			continue
		}
		v, _, ok := ParseVal(n.Value)
		if !ok {
			continue
		}
		s := a.ser[k]
		if s == nil {
			s = &histSeries{min: v, max: v}
			a.ser[k] = s
		}
		s.min, s.max = math.Min(s.min, v), math.Max(s.max, v)
		s.sum += v
		s.n++
		if sample {
			s.pts = append(s.pts, float32(v))
			if len(s.pts) > maxPts {
				s.pts = append(s.pts[:0], s.pts[len(s.pts)-maxPts:]...)
			}
		}
	}
	for k := range a.ser {
		if !keys[k] {
			delete(a.ser, k)
		}
	}
}

// ---------------------------------------------------------------- CSV kayıt
func (a *App) logDir() string { return filepath.Join(filepath.Dir(a.cfgPath), "kayitlar") }

func (a *App) writeLog(sn *snapshot) {
	if !a.cfg.LogOn || len(a.cfg.LogKeys) == 0 || sn == nil || sn.idx == nil {
		return
	}
	now := time.Now()
	if now.Sub(a.lastLog) < 5*time.Second {
		return
	}
	a.lastLog = now
	dir := a.logDir()
	_ = os.MkdirAll(dir, 0o755)
	path := filepath.Join(dir, "kayit-"+now.Format("2006-01-02")+".csv")
	sig := strings.Join(a.cfg.LogKeys, "\x00")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	if st, e := f.Stat(); e == nil && (st.Size() == 0 || sig != a.logSig) {
		f.WriteString("\ufeff")
		hdr := []string{"Zaman"}
		for _, k := range a.cfg.LogKeys {
			hdr = append(hdr, strings.ReplaceAll(a.keyName(k), ";", ","))
		}
		if st.Size() > 0 {
			f.WriteString("\r\n")
		}
		f.WriteString(strings.Join(hdr, ";") + "\r\n")
		a.logSig = sig
		// 30 günden eski kayıtları sil
		if es, e2 := os.ReadDir(dir); e2 == nil {
			for _, en := range es {
				if fi, e3 := en.Info(); e3 == nil && time.Since(fi.ModTime()) > 30*24*time.Hour {
					os.Remove(filepath.Join(dir, en.Name()))
				}
			}
		}
	}
	row := []string{now.Format("2006-01-02 15:04:05")}
	for _, k := range a.cfg.LogKeys {
		cell := ""
		if n := sn.idx[k]; n != nil {
			if v, _, ok := ParseVal(n.Value); ok {
				cell = strings.ReplaceAll(strconv.FormatFloat(v, 'f', -1, 64), ".", ",")
			}
		}
		row = append(row, cell)
	}
	f.WriteString(strings.Join(row, ";") + "\r\n")
}

func (a *App) toggleLogKey(key string) {
	for i, k := range a.cfg.LogKeys {
		if k == key {
			a.cfg.LogKeys = append(a.cfg.LogKeys[:i:i], a.cfg.LogKeys[i+1:]...)
			a.touch()
			a.flash("Kayıt listesinden çıkarıldı", true)
			return
		}
	}
	a.cfg.LogKeys = append(a.cfg.LogKeys, key)
	if !a.cfg.LogOn {
		a.cfg.LogOn = true
	}
	a.touch()
	a.flash("Kayda eklendi ✓", true)
}

func (a *App) inLog(key string) bool {
	for _, k := range a.cfg.LogKeys {
		if k == key {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- profiller
func (a *App) saveProfile() {
	name, ok := a.prompt("Profil kaydet", "Geçerli düzen (tasarım, gizlenenler, yazı boyutu, görev çubuğu, oyun göstergesi…) bu adla kaydedilsin:", "Profil "+itoa(len(a.cfg.Profiles)+1))
	if !ok || name == "" {
		return
	}
	c := *a.cfg
	c.Sources, c.Profiles, c.Win, c.LogKeys, c.LogOn, c.SavedPCs = nil, nil, nil, nil, false, nil
	b, err := json.Marshal(&c)
	if err != nil {
		return
	}
	a.cfg.Profiles[name] = json.RawMessage(b)
	a.saveConfig()
	a.flash("Profil kaydedildi: "+name, true)
}

func (a *App) applyProfile(name string) {
	raw, ok := a.cfg.Profiles[name]
	if !ok {
		return
	}
	nc := DefaultConfig()
	if err := json.Unmarshal(raw, nc); err != nil {
		a.box("Profil okunamadı: "+err.Error(), 0x10)
		return
	}
	o := a.cfg
	nc.Sources, nc.Profiles, nc.Win, nc.SavedPCs, nc.LogOn, nc.LogKeys = o.Sources, o.Profiles, o.Win, o.SavedPCs, o.LogOn, o.LogKeys
	a.applyNewConfig(nc)
	a.flash("Profil uygulandı: "+name, true)
}

func (a *App) sortedProfiles() []string {
	var names []string
	for k := range a.cfg.Profiles {
		names = append(names, k)
	}
	sort.Strings(names)
	if len(names) > 90 {
		names = names[:90]
	}
	return names
}

// applyNewConfig: yeni ayar kümesini çalışan pencereye uygular.
func (a *App) applyNewConfig(nc *Config) {
	old := a.cfg
	nc.Normalize()
	a.cfg = nc
	if old.Frameless != nc.Frameless && !a.full {
		a.applyFrame()
	}
	if old.Topmost != nc.Topmost {
		z := ^uintptr(1)
		if nc.Topmost {
			z = ^uintptr(0)
		}
		call(pSetWindowPos, a.hwnd, z, 0, 0, 0, 0, 0x3)
	}
	a.saveConfig()
	a.mu.Lock()
	a.snap = nil
	a.mu.Unlock()
	a.scrollY = 0
	call(pSetWindowTextW, a.hwnd, uintptr(unsafe.Pointer(u16p(a.title()))))
	a.setMode("panel")
	a.syncEdits()
	a.setInterval()
	a.trayUpdate()
	a.tbRefresh()
	a.gameRefresh()
	a.startFetch()
	a.invalidate()
}

// ---------------------------------------------------------------- ağda LHM bulma
type foundLHM struct{ addr, name string }

func (a *App) scanStart() {
	if !atomic.CompareAndSwapInt32(&a.scanning, 0, 1) {
		return
	}
	a.flash("Ağ taranıyor… (birkaç saniye)", true)
	hwnd := a.hwnd
	go func() {
		defer atomic.StoreInt32(&a.scanning, 0)
		defer func() {
			if r := recover(); r != nil {
				logCrash("scan", r, 0)
			}
		}()
		res := scanLAN()
		a.mu.Lock()
		a.scanRes = res
		a.mu.Unlock()
		call(pPostMessageW, hwnd, wmScan, 0, 0)
	}()
}

func scanLAN() []foundLHM {
	hosts := []string{"127.0.0.1"}
	seen := map[string]bool{}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, ad := range addrs {
			ipn, ok := ad.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipn.IP.To4()
			if ip == nil || ip.IsLoopback() || !(ip.IsPrivate()) {
				continue
			}
			pre := fmt.Sprintf("%d.%d.%d.", ip[0], ip[1], ip[2])
			if seen[pre] {
				continue
			}
			seen[pre] = true
			for i := 1; i < 255; i++ {
				hosts = append(hosts, pre+itoa(i))
			}
		}
	}
	cl := &http.Client{Timeout: 1200 * time.Millisecond, Transport: &http.Transport{
		Proxy: nil, DisableKeepAlives: true,
		DialContext: (&net.Dialer{Timeout: 800 * time.Millisecond}).DialContext,
	}}
	sem := make(chan struct{}, 96)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var out []foundLHM
	for _, h := range hosts {
		wg.Add(1)
		go func(h string) {
			sem <- struct{}{}
			defer func() { <-sem; wg.Done(); _ = recover() }()
			resp, err := cl.Get("http://" + h + ":8085/data.json")
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				return
			}
			var d struct {
				Children []struct{ Text string }
			}
			if json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&d) != nil {
				return
			}
			name := ""
			if len(d.Children) > 0 {
				name = d.Children[0].Text
			}
			mu.Lock()
			out = append(out, foundLHM{h + ":8085", name})
			mu.Unlock()
		}(h)
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].addr < out[j].addr })
	return out
}

func (a *App) scanDone() {
	a.mu.Lock()
	res := a.scanRes
	a.mu.Unlock()
	have := map[string]bool{}
	for _, s := range a.cfg.Sources {
		have[strings.TrimSpace(s.Addr)] = true
	}
	var list []foundLHM
	for _, f := range res {
		if !have[f.addr] {
			list = append(list, f)
		}
	}
	if len(list) == 0 {
		if len(res) > 0 {
			a.box("Bulunan LHM zaten listede.", 0x40)
		} else {
			a.box("Ağda LibreHardwareMonitor bulunamadı (port 8085).\n\nLHM'de Options → Remote Web Server → Run açık olmalı; güvenlik duvarı 8085'e izin vermeli.", 0x40)
		}
		return
	}
	m := call(pCreatePopupMenu)
	defer call(pDestroyMenu, m)
	for i, f := range list {
		t := f.addr
		if f.name != "" {
			t = f.name + "  (" + f.addr + ")"
		}
		call(pAppendMenuW, m, 0, uintptr(1+i), uintptr(unsafe.Pointer(u16p("Ekle: "+t))))
	}
	var pt point
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForegroundWnd, a.hwnd)
	id := int(call(pTrackPopupMenu, m, 0x102, i32(int(pt.x)), i32(int(pt.y)), 0, a.hwnd, 0))
	call(pPostMessageW, a.hwnd, 0, 0, 0)
	if id < 1 || id > len(list) {
		return
	}
	a.upsertSaved(list[id-1].addr, list[id-1].name)
	a.addSaved(list[id-1].addr)
	a.flash("Eklendi: "+list[id-1].addr, true)
}
