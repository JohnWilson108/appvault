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
	procFindWindowW        = user32.NewProc("FindWindowW")
	procSetForeground      = user32.NewProc("SetForegroundWindow")
	procSystemParameters   = user32.NewProc("SystemParametersInfoW")
)

const (
	swHide      = 0
	swRestore   = 9
	mbIconError = 0x00000010
	mbIconInfo  = 0x00000040
	mbTopMost   = 0x00040000
	spiWorkArea = 0x0030
)

// fitToScreen shrinks a window so it never extends under the taskbar, which
// would hide the bottom row of the UI on a 1366x768 laptop.
func fitToScreen(w, h uint) (uint, uint) {
	var r struct{ L, T, R, B int32 }
	ok, _, _ := procSystemParameters.Call(spiWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0)
	if ok == 0 {
		return w, h
	}
	availW := uint(r.R - r.L)
	availH := uint(r.B - r.T)
	// Leave room for the window frame and a little breathing space.
	if availW > 80 {
		availW -= 40
	}
	if availH > 80 {
		availH -= 60
	}
	if availW > 0 && w > availW {
		w = availW
	}
	if availH > 0 && h > availH {
		h = availH
	}
	return w, h
}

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

// focusWindow raises the window a previous launch created. The title is the
// handle: it is unique to this app and never changes.
func focusWindow(title string) {
	t, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(t)))
	if hwnd == 0 {
		return
	}
	procShowWindow.Call(hwnd, swRestore)
	procSetForeground.Call(hwnd)
}

func waitForInterrupt() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
}
