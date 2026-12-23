package main

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	procSetWinEventHook = user32.NewProc("SetWinEventHook")
	followFrontOnce     sync.Once
)

const (
	eventSystemForeground  = 0x0003
	winEventSkipOwnProcess = 0x0002
)

// followFront calls fn on the main thread, which it must be called on, with
// each window of another app that comes to the front. It starts once, for the
// app's life.
func followFront(fn func(uintptr)) {
	followFrontOnce.Do(func() {
		callback := syscall.NewCallback(func(hook, event, hwnd, object, child, thread, at uintptr) uintptr {
			if hwnd != 0 && !shellWindow(hwnd) {
				fn(hwnd)
			}
			return 0
		})
		procSetWinEventHook.Call(eventSystemForeground, eventSystemForeground, 0, callback, 0, 0, winEventSkipOwnProcess)
	})
}

// shellWindow reports whether a window is the taskbar or a switcher of
// Windows, which the user only passes through on the way to an app.
func shellWindow(hwnd uintptr) bool {
	var name [64]uint16
	procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	switch syscall.UTF16ToString(name[:]) {
	case "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "NotifyIconOverflowWindow", "TopLevelWindowForOverflowXamlIsland",
		"XamlExplorerHostIslandWindow", "MultitaskingViewFrame", "ForegroundStaging":
		return true
	}
	return false
}
