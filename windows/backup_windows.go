//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	pGetSaveFileNameW = comdlg32.NewProc("GetSaveFileNameW")
	pGetOpenFileNameW = comdlg32.NewProc("GetOpenFileNameW")
)

type openFileName struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	Flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	FlagsEx           uint32
}

// fileDialog: Windows'un kaydet / aç penceresi. Seçilen yolu döndürür ("" = iptal).
func (a *App) fileDialog(save bool, title, defName string) string {
	filter := utf16.Encode([]rune("Metin belgesi (*.txt)\x00*.txt\x00Tüm dosyalar (*.*)\x00*.*\x00\x00"))
	buf := make([]uint16, 1024)
	copy(buf, utf16.Encode([]rune(defName)))
	ext := u16p("txt")
	tt := u16p(title)
	of := openFileName{hwndOwner: a.hwnd, lpstrFilter: &filter[0], nFilterIndex: 1, lpstrFile: &buf[0], nMaxFile: uint32(len(buf)), lpstrTitle: tt, lpstrDefExt: ext}
	of.lStructSize = uint32(unsafe.Sizeof(of))
	var r uintptr
	if save {
		of.Flags = 0x2 | 0x8 | 0x800 // OVERWRITEPROMPT | NOCHANGEDIR | PATHMUSTEXIST
		r = call(pGetSaveFileNameW, uintptr(unsafe.Pointer(&of)))
	} else {
		of.Flags = 0x1000 | 0x800 | 0x8 // FILEMUSTEXIST | PATHMUSTEXIST | NOCHANGEDIR
		r = call(pGetOpenFileNameW, uintptr(unsafe.Pointer(&of)))
	}
	if r == 0 {
		return ""
	}
	n := 0
	for n < len(buf) && buf[n] != 0 {
		n++
	}
	return string(utf16.Decode(buf[:n]))
}

// ---------------------------------------------------------------- yedek dosyası biçimi
type backupFile struct {
	Kind    string          `json:"lhmPanelYedek"` // "tum" | "cihaz"
	When    string          `json:"tarih"`
	Config  json.RawMessage `json:"ayarlar,omitempty"`
	Devices []devFile       `json:"cihazlar,omitempty"`
	Device  *devFile        `json:"cihaz,omitempty"`
	// ağ ve disk toplamları (toplam.json)
	Totals map[string]*totRec `json:"toplamlar,omitempty"`
}

// fullBackup: bütün ayarlar, cihaz ayarları ve toplamlar
func (a *App) fullBackup() (bf backupFile, err error) {
	a.persistDevices()
	a.loadTot()
	c := *a.cfg
	c.Win = nil
	b, err := json.Marshal(&c)
	if err != nil {
		return bf, err
	}
	bf = backupFile{Kind: "tum", When: time.Now().Format("2006-01-02 15:04"), Config: b, Totals: a.cv.tot}
	for _, e := range a.cfg.SavedPCs {
		d, _ := a.loadDev(e.Addr)
		bf.Devices = append(bf.Devices, devFile{Addr: e.Addr, Name: e.Name, Data: d})
	}
	return bf, nil
}

// ---------------------------------------------------------------- otomatik yedek
const autoKeep = 14 // saklanan günlük yedek sayısı

func (a *App) bakDir() string { return filepath.Join(filepath.Dir(a.cfgPath), "yedekler") }
func (a *App) autoBackups() []string { // eskiden yeniye
	l, _ := filepath.Glob(filepath.Join(a.bakDir(), "otomatik-*.txt"))
	sort.Strings(l)
	return l
}

// autoBackup: günde bir kez (ilk veri geldiğinde) ayarların ve toplamların yedeğini alır.
func (a *App) autoBackup() {
	day := time.Now().Format("2006-01-02")
	if a.bakDay == day || len(a.cfg.Sources) == 0 {
		return
	}
	a.bakDay = day
	path := filepath.Join(a.bakDir(), "otomatik-"+day+".txt")
	if _, err := os.Stat(path); err == nil {
		return
	}
	bf, err := a.fullBackup()
	if err != nil {
		return
	}
	out, err := json.MarshalIndent(&bf, "", "  ")
	if err != nil || os.MkdirAll(a.bakDir(), 0o755) != nil {
		return
	}
	if os.WriteFile(path+".tmp", out, 0o644) != nil || os.Rename(path+".tmp", path) != nil {
		return
	}
	if l := a.autoBackups(); len(l) > autoKeep {
		for _, f := range l[:len(l)-autoKeep] {
			_ = os.Remove(f)
		}
	}
}

func (a *App) loadAutoBackup() {
	l := a.autoBackups()
	if len(l) == 0 {
		a.box("Henüz otomatik yedek yok.\n\nProgram her gün ilk veri geldiğinde bir yedek alır.", 0x40)
		return
	}
	if path := a.fileDialog(false, "Otomatik yedek seç", l[len(l)-1]); path != "" {
		a.loadBackupPath(path)
	}
}

func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == ' ' || r == '.' || r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127 {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return strings.TrimSpace(b.String())
}

func (a *App) srcLabel(s Source) string {
	if n := a.machineName(s.Addr); n != "" {
		return n + "  (" + s.Addr + ")"
	}
	return s.Addr
}

// saveSettingsFile: önce neyin kaydedileceğini sorar (tüm ayarlar / tek cihaz), sonra .txt olarak kaydeder.
func (a *App) saveSettingsFile() {
	m := call(pCreatePopupMenu)
	defer call(pDestroyMenu, m)
	call(pAppendMenuW, m, 0, 1, uintptr(unsafe.Pointer(u16p("Tüm ayarlar (bütün cihazlar dahil)"))))
	if len(a.cfg.Sources) > 0 {
		call(pAppendMenuW, m, 0x800, 0, 0)
	}
	for i, s := range a.cfg.Sources {
		call(pAppendMenuW, m, 0, uintptr(10+i), uintptr(unsafe.Pointer(u16p("Yalnızca bu cihaz: "+a.srcLabel(s)))))
	}
	var pt point
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForegroundWnd, a.hwnd)
	id := int(call(pTrackPopupMenu, m, 0x102, i32(int(pt.x)), i32(int(pt.y)), 0, a.hwnd, 0))
	call(pPostMessageW, a.hwnd, 0, 0, 0)
	day := time.Now().Format("2006-01-02")
	bf := backupFile{When: time.Now().Format("2006-01-02 15:04")}
	var def string
	switch {
	case id == 1:
		var err error
		if bf, err = a.fullBackup(); err != nil {
			return
		}
		def = "LHM-Panel tum ayarlar " + day + ".txt"
	case id >= 10 && id-10 < len(a.cfg.Sources):
		s := a.cfg.Sources[id-10]
		name := a.lhmName(s.Addr)
		for _, e := range a.cfg.SavedPCs {
			if name == "" && e.Addr == strings.TrimSpace(s.Addr) {
				name = e.Name
			}
		}
		d := a.extractPC(s, false)
		bf.Kind, bf.Device = "cihaz", &devFile{Addr: strings.TrimSpace(s.Addr), Name: name, Label: a.devLabel(s.Addr), Data: d}
		lbl := a.devLabel(s.Addr)
		if lbl == "" {
			lbl = name
		}
		if lbl == "" {
			lbl = s.Addr
		}
		def = "LHM-Panel " + safeName(lbl) + " " + day + ".txt"
	default:
		return
	}
	path := a.fileDialog(true, "Ayarları kaydet", def)
	if path == "" {
		return
	}
	out, err := json.MarshalIndent(&bf, "", "  ")
	if err == nil {
		err = os.WriteFile(path, out, 0o644)
	}
	if err != nil {
		a.box("Kaydedilemedi:\n"+err.Error(), 0x10)
		return
	}
	a.flash("Kaydedildi: "+filepath.Base(path), true)
}

// loadSettingsFile: dosyadaki yedeğin türüne göre tüm ayarları ya da tek cihazın ayarlarını yükler.
func (a *App) loadSettingsFile() {
	if path := a.fileDialog(false, "Ayar dosyası seç", ""); path != "" {
		a.loadBackupPath(path)
	}
}

func (a *App) loadBackupPath(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		a.box("Dosya okunamadı:\n"+err.Error(), 0x10)
		return
	}
	raw = []byte(strings.TrimPrefix(string(raw), "\ufeff"))
	var bf backupFile
	if json.Unmarshal(raw, &bf) != nil || (bf.Kind != "tum" && bf.Kind != "cihaz") {
		a.box("Bu dosya bir LHM Panel ayar dosyası değil.", 0x10)
		return
	}
	if bf.Kind == "tum" {
		a.loadAll(bf)
	} else if bf.Device != nil {
		a.loadOne(*bf.Device)
	}
}

func (a *App) loadAll(bf backupFile) {
	nc := DefaultConfig()
	if json.Unmarshal(bf.Config, nc) != nil {
		a.box("Dosyadaki ayarlar okunamadı.", 0x10)
		return
	}
	if !a.ask("Tüm ayarlar dosyadan yüklensin mi?\n\nKaydedilme: " + bf.When + "\nCihaz sayısı: " + itoa(len(bf.Devices)) + "\n\nŞu anki tüm ayarların ve cihaz ayarlarının yerine geçer.") {
		return
	}
	for _, d := range bf.Devices {
		a.devCache = nil
		a.saveDev(d.Addr, d.Name, d.Data)
	}
	nc.Win, nc.Topmost, nc.AutoRestart = a.cfg.Win, a.cfg.Topmost, a.cfg.AutoRestart
	if nc.SavedPCs == nil {
		nc.SavedPCs = []SavedPC{}
	}
	for _, d := range bf.Devices {
		dup := false
		for _, e := range nc.SavedPCs {
			dup = dup || e.Addr == d.Addr
		}
		if !dup {
			nc.SavedPCs = append(nc.SavedPCs, SavedPC{Addr: d.Addr, Name: d.Name})
		}
	}
	a.devCache = nil
	a.applyNewConfig(nc)
	a.restoreTotals(bf.Totals)
	logNote("dosyadan tüm ayarlar yüklendi")
	a.box("Tüm ayarlar yüklendi ("+itoa(len(a.cfg.Sources))+" bağlı cihaz).", 0x40)
}

func (a *App) restoreTotals(t map[string]*totRec) {
	for k, r := range t {
		if r == nil {
			delete(t, k)
		}
	}
	a.loadTot()
	if len(t) == 0 || (len(a.cv.tot) > 0 && !a.ask("Ağ ve disk toplamları da yedekteki haline dönsün mü?\n\nHayır dersen şu anki toplamlar kalır.")) {
		return
	}
	a.cv.tot = t
	a.saveTot()
}

func (a *App) loadOne(df devFile) {
	// hangi cihaza uygulanacak?
	m := call(pCreatePopupMenu)
	defer call(pDestroyMenu, m)
	src := df.Name
	if src == "" {
		src = df.Addr
	} else {
		src += " (" + df.Addr + ")"
	}
	call(pAppendMenuW, m, 1, 0, uintptr(unsafe.Pointer(u16p("Dosyadaki cihaz: "+src+" — nereye yüklensin?"))))
	call(pAppendMenuW, m, 0x800, 0, 0)
	for i, s := range a.cfg.Sources {
		t := "Bağlı cihaza: " + a.srcLabel(s)
		if strings.EqualFold(strings.TrimSpace(s.Addr), df.Addr) {
			t += "   ← aynı cihaz"
		}
		call(pAppendMenuW, m, 0, uintptr(10+i), uintptr(unsafe.Pointer(u16p(t))))
	}
	if !a.isConnected(df.Addr) {
		call(pAppendMenuW, m, 0, 1, uintptr(unsafe.Pointer(u16p("Kendi adresine kaydet ("+df.Addr+") — bağlanınca gelir"))))
	}
	var pt point
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForegroundWnd, a.hwnd)
	id := int(call(pTrackPopupMenu, m, 0x102, i32(int(pt.x)), i32(int(pt.y)), 0, a.hwnd, 0))
	call(pPostMessageW, a.hwnd, 0, 0, 0)
	switch {
	case id == 1:
		a.devCache = nil
		a.saveDev(df.Addr, df.Name, df.Data)
		a.upsertSaved(df.Addr, df.Name)
		if df.Label != "" {
			for i := range a.cfg.SavedPCs {
				if a.cfg.SavedPCs[i].Addr == df.Addr {
					a.cfg.SavedPCs[i].Label = df.Label
				}
			}
		}
		a.saveConfig()
		a.invalidate()
		a.flash("Cihaz ayarları kaydedildi — Bilgisayarlar → Bağlan ile yüklenir", true)
	case id >= 10 && id-10 < len(a.cfg.Sources):
		s := a.cfg.Sources[id-10]
		a.restorePC(df.Data, s.ID)
		logNote("dosyadan tek cihaz ayarı yüklendi: " + df.Addr + " → " + s.Addr)
		a.afterDeviceSwitch()
		a.flash("Ayarlar yüklendi: "+a.srcLabel(s), true)
	}
}

func (a *App) ask(text string) bool {
	return int(call(pMessageBoxW, a.hwnd, uintptr(unsafe.Pointer(u16p(text))), uintptr(unsafe.Pointer(u16p("LHM Panel"))), 0x24)) == 6
}
