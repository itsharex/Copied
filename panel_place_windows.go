package main

import (
	"math"
	"sync"
	"syscall"
	"unsafe"
)

// systemMovesPanel says that movePanel works here.
const systemMovesPanel = true

var (
	procGetSystemMetrics  = user32.NewProc("GetSystemMetrics")
	procSetWindowLongPtrW = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW   = user32.NewProc("CallWindowProcW")
	procGetWindowRect     = user32.NewProc("GetWindowRect")
	procGetCursorPos      = user32.NewProc("GetCursorPos")
	procMonitorFromPoint  = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW   = user32.NewProc("GetMonitorInfoW")
	procGetDpiForWindow   = user32.NewProc("GetDpiForWindow")
	procPostMessageW      = user32.NewProc("PostMessageW")
	procReleaseCapture    = user32.NewProc("ReleaseCapture")
)

const (
	wmNCDestroy     = 0x0082
	wmNCLButtonDown = 0x00A1
	wmMoving        = 0x0216
	wmExitSizeMove  = 0x0232
	htCaption       = 2
	smSwapButton    = 23
	vkLButton       = 0x01
	vkRButton       = 0x02
	monitorNearest  = 2
	gwlpWndProc     = ^uintptr(3) // -4
)

type screenPoint struct{ x, y int32 }

type screenRect struct{ left, top, right, bottom int32 }

type monitorInfo struct {
	size          uint32
	monitor, work screenRect
	flags         uint32
}

// panelMove is the system moving the panel. Main thread only.
var panelMove struct {
	hwnd         uintptr // the window panelProc is the procedure of
	proc         uintptr // the procedure it had
	active       bool
	grabX, grabY float64 // where the pointer holds it, as parts of its size
	moved        func(panelCenter)
	ended        func()
}

var panelProcCallback = sync.OnceValue(func() uintptr { return syscall.NewCallback(panelProc) })

// movePanel has the system move a window with the pointer, until the button
// pressed is let go: it follows the pointer pixel by pixel, and no frame
// has to be built for it. moved gets where it snapped to the middle of the
// display, and ended runs at the end. It returns at once.
func movePanel(hwnd uintptr, moved func(panelCenter), ended func()) {
	button := uintptr(vkLButton)
	if swapped, _, _ := procGetSystemMetrics.Call(smSwapButton); swapped != 0 {
		button = vkRButton
	}
	if state, _, _ := procGetAsyncKeyState.Call(button); state&0x8000 == 0 {
		return // let go already
	}
	var p screenPoint
	var r screenRect
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	if r.right <= r.left || r.bottom <= r.top {
		return
	}
	m := &panelMove
	if m.hwnd != hwnd {
		old, _, _ := procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, panelProcCallback())
		if old == 0 {
			return
		}
		m.hwnd, m.proc = hwnd, old
	}
	m.active, m.moved, m.ended = true, moved, ended
	m.grabX = float64(p.x-r.left) / float64(r.right-r.left)
	m.grabY = float64(p.y-r.top) / float64(r.bottom-r.top)
	// As a press of a title bar. Posted, the system's loop runs outside of
	// any callback of the panel.
	procReleaseCapture.Call()
	procPostMessageW.Call(hwnd, wmNCLButtonDown, htCaption, 0)
}

// panelProc is the panel's window procedure once it was moved. It places
// the panel as the system moves it, and leaves the rest to MyGo's.
func panelProc(hwnd, msg, wp, lp uintptr) uintptr {
	m := &panelMove
	proc := m.proc
	switch msg {
	case wmMoving:
		if m.active {
			r, center := placeMovedPanel(hwnd)
			// lp points to the place the system is about to give it.
			procRtlMoveMemory.Call(lp, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r))
			m.moved(center)
			return 1
		}
	case wmExitSizeMove:
		result, _, _ := procCallWindowProcW.Call(proc, hwnd, msg, wp, lp)
		if m.active {
			m.active = false
			m.ended()
		}
		return result
	case wmNCDestroy:
		procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, proc)
		m.hwnd, m.active, m.moved, m.ended = 0, false, nil, nil
	}
	result, _, _ := procCallWindowProcW.Call(proc, hwnd, msg, wp, lp)
	return result
}

// placeMovedPanel is where the window being moved goes: held at the same
// part of it by the pointer, whatever the scale of the display it comes to,
// and drawn to the middle of the display when near.
func placeMovedPanel(hwnd uintptr) (screenRect, panelCenter) {
	var p screenPoint
	var r screenRect
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	width, height := int(r.right-r.left), int(r.bottom-r.top)
	x := int(p.x) - int(math.Round(panelMove.grabX*float64(width)))
	y := int(p.y) - int(math.Round(panelMove.grabY*float64(height)))

	var center panelCenter
	// A POINT is passed by value, in one register.
	monitor, _, _ := procMonitorFromPoint.Call(uintptr(uint32(p.x))|uintptr(uint32(p.y))<<32, monitorNearest)
	info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
		dpi, _, _ := procGetDpiForWindow.Call(hwnd)
		near := panelSnap * int(dpi) / 96
		work := info.work
		x, center.x = snapToCenter(int(work.left), int(work.right-work.left), width, x, near)
		y, center.y = snapToCenter(int(work.top), int(work.bottom-work.top), height, y, near)
	}
	return screenRect{int32(x), int32(y), int32(x + width), int32(y + height)}, center
}
