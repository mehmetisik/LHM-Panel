//go:build windows

package main

import (
	"syscall"
	"time"
	"unsafe"
)

const wmShowMe = 0x8005

var (
	pCreateMutexW = kernel32.NewProc("CreateMutexW")
	instMutex     uintptr
	pCloseHandle  = kernel32.NewProc("CloseHandle")
)

// singleInstance: uygulamanın yalnızca bir kopyası çalışsın. İki kopya aynı ayar ve cihaz
// dosyalarına sırayla yazınca birbirinin ayarlarını eziyordu. İkinci kopya açılırsa
// çalışan kopyayı öne getirir ve kapanır.
func singleInstance() bool {
	name := u16p("Local\\LHM-Panel-tek-kopya")
	for try := 0; try < 3; try++ {
		h, _, err := pCreateMutexW.Call(0, 1, uintptr(unsafe.Pointer(name)))
		if h != 0 && err != syscall.Errno(183) { // ERROR_ALREADY_EXISTS
			instMutex = h
			return true
		}
		if h != 0 {
			call(pCloseHandle, h)
		}
		if w := call(pFindWindowW, uintptr(unsafe.Pointer(u16p("LHMPanelNative"))), 0); w != 0 {
			call(pPostMessageW, w, wmShowMe, 0, 0)
			return false
		}
		time.Sleep(700 * time.Millisecond) // diğer kopya kapanıyor olabilir
	}
	return false
}
