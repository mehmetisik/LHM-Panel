//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	pOpenProcess         = kernel32.NewProc("OpenProcess")
	pWaitForSingleObject = kernel32.NewProc("WaitForSingleObject")
	pGetExitCodeProcess  = kernel32.NewProc("GetExitCodeProcess")
)

// spawnWatcher: ana işlemi izleyen küçük, görünmez bir yardımcı işlem başlatır.
// Ana işlem sonlanırsa çıkış kodunu cokme.log'a yazar; beklenmedik kapanmaysa (ve ayar açıksa)
// uygulamayı gizli olarak yeniden başlatır.
func spawnWatcher() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe, "--izle", strconv.Itoa(os.Getpid()))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | 0x00000008} // NO_WINDOW | DETACHED
	if cmd.Start() == nil {
		go func() { _ = cmd.Wait() }()
	}
}

func runWatcher(pidStr string) {
	defer func() { _ = recover() }()
	pid, err := strconv.Atoi(pidStr)
	if err != nil {
		return
	}
	crashDir = filepath.Join(os.Getenv("APPDATA"), "LHM-Panel")
	h, _, _ := pOpenProcess.Call(0x100000|0x1000, 0, uintptr(pid)) // SYNCHRONIZE | QUERY_LIMITED_INFORMATION
	if h == 0 {
		return
	}
	pWaitForSingleObject.Call(h, 0xFFFFFFFF)
	var code uint32
	pGetExitCodeProcess.Call(h, uintptr(unsafe.Pointer(&code)))
	if code == 0 {
		return // normal çıkış
	}
	logNote(fmt.Sprintf("ANA İŞLEM SONLANDI: çıkış kodu=0x%x (%d)", code, code))
	if d, e := os.ReadFile(filepath.Join(crashDir, "durum.txt")); e == nil {
		logNote("son durum kaydı: " + strings.TrimSpace(string(d)))
	}
	auto := true
	if b, e := os.ReadFile(filepath.Join(crashDir, "ayarlar.json")); e == nil {
		var c struct {
			AutoRestart *bool `json:"autoRestart"`
		}
		if json.Unmarshal(b, &c) == nil && c.AutoRestart != nil {
			auto = *c.AutoRestart
		}
	}
	if !auto || !restartAllowed() {
		return
	}
	time.Sleep(3 * time.Second)
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if exec.Command(exe, "--gizli").Start() == nil {
		logNote("uygulama otomatik yeniden başlatıldı (gizli)")
	}
}

// restartAllowed: döngüye girmesin diye saatte en fazla 6 yeniden başlatma.
func restartAllowed() bool {
	p := filepath.Join(crashDir, "yeniden.txt")
	var stamps []int64
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &stamps)
	}
	now := time.Now().Unix()
	keep := stamps[:0]
	for _, s := range stamps {
		if now-s < 3600 {
			keep = append(keep, s)
		}
	}
	if len(keep) >= 6 {
		return false
	}
	keep = append(keep, now)
	b, _ := json.Marshal(keep)
	_ = os.WriteFile(p, b, 0o644)
	return true
}
