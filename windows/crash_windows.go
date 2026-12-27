//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var crashDir string

// initCrashLog: beklenmedik çökmeleri %APPDATA%\LHM-Panel\cokme.log dosyasına yazar.
func initCrashLog(dir string) {
	crashDir = dir
	_ = os.MkdirAll(dir, 0o755)
	path := filepath.Join(dir, "cokme.log")
	if st, err := os.Stat(path); err == nil && st.Size() > 256<<10 {
		_ = os.Remove(path)
	}
	if b, err := os.ReadFile(path); err == nil {
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			if strings.HasPrefix(lines[i], "## ") {
				if strings.Contains(lines[i], "başladı") {
					logNote("ÖNCEKİ OTURUM BEKLENMEDİK ŞEKİLDE SONLANDI (Go hatası yok; işlem dışarıdan veya sistem tarafından sonlandırılmış)")
					if d, e := os.ReadFile(filepath.Join(dir, "durum.txt")); e == nil {
						logNote("son durum kaydı: " + strings.TrimSpace(string(d)))
					}
				}
				break
			}
		}
	}
	logNote("başladı")
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		_ = debug.SetCrashOutput(f, debug.CrashOptions{}) // kurtarılamayan hatalar (fatal error) da buraya düşer
	}
}

// logCrash: kurtarılan bir hatayı kaydeder; uygulama kapanmadan çalışmaya devam eder.
func logCrash(where string, r any, msg uintptr) {
	if crashDir == "" {
		return
	}
	f, err := os.OpenFile(filepath.Join(crashDir, "cokme.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "\n--- %s  %s  msg=0x%x\n%v\n%s\n", time.Now().Format("2006-01-02 15:04:05"), where, msg, r, debug.Stack())
}

// logNote: kısa işaret satırı ("## zaman  not"). Normal kapanış ile çökme ayırt edilir.
func logNote(s string) {
	if crashDir == "" {
		return
	}
	f, err := os.OpenFile(filepath.Join(crashDir, "cokme.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "## %s  %s\n", time.Now().Format("2006-01-02 15:04:05"), s)
}

var lastMsg uintptr // son işlenen pencere iletisi (tanı için)

func setLastMsg(m uintptr) { atomic.StoreUintptr(&lastMsg, m) }

var (
	pGetGuiResources       = user32.NewProc("GetGuiResources")
	pGetCurrentProcess     = kernel32.NewProc("GetCurrentProcess")
	pGetProcessHandleCount = kernel32.NewProc("GetProcessHandleCount")
)

// startHeartbeat: 30 sn'de bir kaynak kullanımını durum.txt'ye yazar (üstüne yazar, büyümez).
// Beklenmedik kapanmada bir sonraki açılışta cokme.log'a eklenir.
func startHeartbeat() {
	if crashDir == "" {
		return
	}
	start := time.Now()
	go func() {
		defer func() { _ = recover() }()
		for {
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			proc, _, _ := pGetCurrentProcess.Call()
			gdi, _, _ := pGetGuiResources.Call(proc, 0)
			usr, _, _ := pGetGuiResources.Call(proc, 1)
			var hc uint32
			pGetProcessHandleCount.Call(proc, uintptr(unsafe.Pointer(&hc)))
			line := fmt.Sprintf("%s  çalışma=%s  GDI=%d USER=%d handle=%d  heap=%dMB sys=%dMB  goroutine=%d  sonMsg=0x%x",
				time.Now().Format("2006-01-02 15:04:05"), time.Since(start).Round(time.Second), gdi, usr, hc,
				ms.HeapAlloc>>20, ms.Sys>>20, runtime.NumGoroutine(), atomic.LoadUintptr(&lastMsg))
			_ = os.WriteFile(filepath.Join(crashDir, "durum.txt"), []byte(line+"\n"), 0o644)
			time.Sleep(30 * time.Second)
		}
	}()
}

var _ = syscall.Errno(0)

// copyDiag: cokme.log'un son kısmını, durum.txt'yi ve cihaz dosyalarının özetini panoya koyar.
func (a *App) copyDiag() {
	var sb strings.Builder
	if b, err := os.ReadFile(filepath.Join(crashDir, "cokme.log")); err == nil {
		if len(b) > 6000 {
			b = b[len(b)-6000:]
		}
		sb.WriteString("== cokme.log (son kısım) ==\n" + string(b) + "\n")
	}
	if b, err := os.ReadFile(filepath.Join(crashDir, "durum.txt")); err == nil {
		sb.WriteString("== durum.txt ==\n" + string(b) + "\n")
	}
	sb.WriteString("== bağlı ==\n")
	for _, s := range a.cfg.Sources {
		sb.WriteString(fmt.Sprintf("id %s  %s  canlı: %s\n", s.ID, s.Addr, func() string { d := a.extractPC(s, false); return d.summary() }()))
	}
	sb.WriteString("== cihaz dosyaları ==\n")
	for _, e := range a.cfg.SavedPCs {
		if d, ok := a.loadDev(e.Addr); ok {
			sb.WriteString(fmt.Sprintf("%s (%s): %s\n", e.Addr, e.Name, d.summary()))
		} else {
			sb.WriteString(fmt.Sprintf("%s (%s): DOSYA YOK\n", e.Addr, e.Name))
		}
	}
	if a.setClipboardText(sb.String()) {
		a.flash("Kayıt panoya kopyalandı ✓ — sohbete yapıştır", true)
	}
}
