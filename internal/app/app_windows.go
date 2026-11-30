//go:build windows

package app

import (
	"os"
	"os/signal"
	"syscall"
	"unsafe"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")

	procGetConsoleWindow   = kernel32.NewProc("GetConsoleWindow")
	procShowWindow         = user32.NewProc("ShowWindow")
	procMessageBoxW        = user32.NewProc("MessageBoxW")
	procSetProcessDPIAware = user32.NewProc("SetProcessDPIAware")
)

const (
	swHide      = 0
	mbIconError = 0x00000010
	mbIconInfo  = 0x00000040
	mbTopMost   = 0x00040000
)

// hideConsole removes the console window a double-click would otherwise leave
// behind. The CLI never reaches this: it is only called on the app path.
func hideConsole() {
	procSetProcessDPIAware.Call()
	hwnd, _, _ := procGetConsoleWindow.Call()
	if hwnd != 0 {
		procShowWindow.Call(hwnd, swHide)
	}
}

func notifyError(title, body string) {
	t, _ := syscall.UTF16PtrFromString(title)
	b, _ := syscall.UTF16PtrFromString(body)
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), mbIconError|mbTopMost)
}

func isFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

func waitForInterrupt() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
}
