package main

import (
	"log"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// pastesDrops says that clips dropped on an app that takes no drops, as many
// editors and terminals do not, are pasted into it instead.
const pastesDrops = true

const (
	hoverPoll  = 100 * time.Millisecond
	hoverDelay = 500 * time.Millisecond  // over a button of the taskbar, until its app comes to the front
	hoverNext  = 1200 * time.Millisecond // until the app's next window does
	barRefresh = 2 * time.Second         // the buttons move as apps open and close
)

var (
	procWindowFromPoint   = user32.NewProc("WindowFromPoint")
	procGetAncestor       = user32.NewProc("GetAncestor")
	procSetCursorPos      = user32.NewProc("SetCursorPos")
	procIsWindowVisible   = user32.NewProc("IsWindowVisible")
	procIsIconic          = user32.NewProc("IsIconic")
	procGetTopWindow      = user32.NewProc("GetTopWindow")
	procGetWindow         = user32.NewProc("GetWindow")
	procGetWindowLongPtrW = user32.NewProc("GetWindowLongPtrW")
	procShowWindowAsync   = user32.NewProc("ShowWindowAsync")
	procFindWindowExW     = user32.NewProc("FindWindowExW")
	procRegisterClassExW  = user32.NewProc("RegisterClassExW")
	procCreateWindowExW   = user32.NewProc("CreateWindowExW")
	procDestroyWindow     = user32.NewProc("DestroyWindow")
	procDefWindowProcW    = user32.NewProc("DefWindowProcW")
	procSetWindowPos      = user32.NewProc("SetWindowPos")
	procSetLayeredWindow  = user32.NewProc("SetLayeredWindowAttributes")

	procGetApplicationUserModelID = kernel32.NewProc("GetApplicationUserModelId")

	procDwmGetWindowAttribute = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
	shell32DLL                = syscall.NewLazyDLL("shell32.dll")
	procGetWindowProperties   = shell32DLL.NewProc("SHGetPropertyStoreForWindow")
	procSHAppBarMessage       = shell32DLL.NewProc("SHAppBarMessage")
	procPropVariantToString   = syscall.NewLazyDLL("propsys.dll").NewProc("PropVariantToString")

	ole32DLL             = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx   = ole32DLL.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32DLL.NewProc("CoUninitialize")
	procCoCreateInstance = ole32DLL.NewProc("CoCreateInstance")
	procPropVariantClear = ole32DLL.NewProc("PropVariantClear")

	oleaut32DLL       = syscall.NewLazyDLL("oleaut32.dll")
	procSysFreeString = oleaut32DLL.NewProc("SysFreeString")
	procSysStringLen  = oleaut32DLL.NewProc("SysStringLen")
)

func cursorAt() (p screenPoint) {
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return p
}

// windowAt is the top-level window at a point of the screen.
func windowAt(p screenPoint) uintptr {
	// A POINT is passed by value, in one register.
	h, _, _ := procWindowFromPoint.Call(uintptr(uint32(p.x)) | uintptr(uint32(p.y))<<32)
	if h == 0 {
		return 0
	}
	root, _, _ := procGetAncestor.Call(h, 2) // GA_ROOT
	return root
}

func windowClass(h uintptr) string {
	var name [64]uint16
	procGetClassNameW.Call(h, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	return syscall.UTF16ToString(name[:])
}

func windowProcess(h uintptr) (pid uint32) {
	procGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

// dropTarget is the window of another app under the pointer, where a drag
// was let go, and what gives the place there the keyboard; or zero.
func dropTarget() (target uintptr, focus func()) {
	p := cursorAt()
	target = windowAt(p)
	if target == 0 || int(windowProcess(target)) == os.Getpid() || shellWindow(target) {
		return 0, nil
	}
	switch windowClass(target) {
	case "Progman", "WorkerW", "CabinetWClass", "Windows.UI.Core.CoreWindow": // the desktop, folders and the Start menu
		return 0, nil
	}
	return target, func() { focusAt(target, p) }
}

type mouseInput struct {
	typ   uint32
	_     uint32
	x, y  int32
	data  uint32
	flags uint32
	time  uint32
	_     uint32
	extra uintptr
}

// focusAt brings a window to the front and clicks it at a point, so that a
// paste goes to the pane and the place dropped on.
func focusAt(target uintptr, p screenPoint) {
	procSetForegroundWindow.Call(target)
	time.Sleep(50 * time.Millisecond)
	if windowAt(p) != target {
		return
	}
	for _, vk := range pasteModifiers {
		if state, _, _ := procGetAsyncKeyState.Call(uintptr(vk)); state&0x8000 != 0 {
			return // the click would do something else
		}
	}
	down, up := uint32(0x0002), uint32(0x0004)
	if swapped, _, _ := procGetSystemMetrics.Call(smSwapButton); swapped != 0 {
		down, up = 0x0008, 0x0010
	}
	inputs := [2]mouseInput{{flags: down}, {flags: up}}
	back := cursorAt()
	procSetCursorPos.Call(uintptr(p.x), uintptr(p.y))
	if n, _, err := procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0])); n != uintptr(len(inputs)) {
		log.Printf("drop: SendInput sent %d/%d events: %v", n, len(inputs), err)
	}
	time.Sleep(60 * time.Millisecond) // until the app handled it
	if back != p {
		procSetCursorPos.Call(uintptr(back.x), uintptr(back.y))
	}
}

// windowClassEx is WNDCLASSEXW.
type windowClassEx struct {
	size, style                        uint32
	proc                               uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	smallIcon                          uintptr
}

var coverClass = sync.OnceValue(func() *uint16 {
	name, _ := syscall.UTF16PtrFromString("CopiedTaskbarCover")
	class := windowClassEx{proc: procDefWindowProcW.Addr(), name: name}
	class.size = uint32(unsafe.Sizeof(class))
	if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		log.Print("drag: registering a window class: ", err)
	}
	return name
})

// coverTaskbars puts a window too faint to see over each taskbar, and
// returns the taskbars by it. Windows 11's taskbar draws a page that cannot
// be dropped at the pointer of any drag it takes no part in; under a cover,
// the drag does not come to it. Main thread only.
func coverTaskbars() map[uintptr]uintptr {
	covers := map[uintptr]uintptr{}
	var data [48]byte // APPBARDATA
	*(*uint32)(unsafe.Pointer(&data[0])) = uint32(len(data))
	if state, _, _ := procSHAppBarMessage.Call(4, uintptr(unsafe.Pointer(&data[0]))); state&1 != 0 { // ABM_GETSTATE, ABS_AUTOHIDE
		return covers // the pointer has to reach it to show it
	}
	for _, class := range []string{"Shell_TrayWnd", "Shell_SecondaryTrayWnd"} {
		name, _ := syscall.UTF16PtrFromString(class)
		var bar uintptr
		for {
			bar, _, _ = procFindWindowExW.Call(0, bar, uintptr(unsafe.Pointer(name)), 0)
			if bar == 0 {
				break
			}
			var r screenRect
			procGetWindowRect.Call(bar, uintptr(unsafe.Pointer(&r)))
			if windowAt(screenPoint{(r.left + r.right) / 2, (r.top + r.bottom) / 2}) != bar {
				continue // hidden, or behind an app in full screen
			}
			// WS_EX_TOPMOST, _TOOLWINDOW, _LAYERED and _NOACTIVATE; WS_POPUP
			cover, _, err := procCreateWindowExW.Call(0x08080088, uintptr(unsafe.Pointer(coverClass())), 0, 0x80000000,
				uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), 0, 0, 0, 0)
			if cover == 0 {
				log.Print("drag: covering the taskbar: ", err)
				continue
			}
			procSetLayeredWindow.Call(cover, 0, 1, 2) // LWA_ALPHA; at 0 the pointer would pass through
			raiseCover(cover)
			covers[cover] = bar
		}
	}
	return covers
}

// raiseCover shows a cover above the taskbar, from any thread.
func raiseCover(cover uintptr) {
	// HWND_TOPMOST; SWP_NOSIZE, _NOMOVE, _NOACTIVATE, _SHOWWINDOW and _ASYNCWINDOWPOS
	procSetWindowPos.Call(cover, ^uintptr(0), 0, 0, 0, 0, 0x4053)
}

// raiseHovered brings an app to the front, minimized or not, as the pointer
// rests on its button in the taskbar, until stopped: to drag clips into it.
// Resting on shows the app's windows in turn. Start and stop it on the main
// thread.
func raiseHovered() (stop func()) {
	done := make(chan struct{})
	covers := coverTaskbars()
	go func() {
		runtime.LockOSThread() // for COM; the thread ends with the goroutine
		if hr, _, _ := procCoInitializeEx.Call(0, 0); int32(hr) < 0 {
			return
		}
		defer procCoUninitialize.Call()
		bar := taskbar{covers: covers}
		defer bar.close()
		tick := time.NewTicker(hoverPoll)
		defer tick.Stop()

		var over taskbarButton
		var since time.Time
		var wait time.Duration
		var windows []uintptr
		next := 0
		for {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			if button := bar.buttonAt(cursorAt()); button != over {
				over, since, wait, windows = button, time.Now(), hoverDelay, nil
				continue
			}
			if over.id == "" || time.Since(since) < wait {
				continue
			}
			since, wait = time.Now(), hoverNext
			if windows == nil {
				windows, next = over.windows(), 0
				if i := slices.Index(windows, frontWindow()); i >= 0 {
					next = i + 1
					continue // it shows already
				}
			} else if len(windows) < 2 {
				continue
			}
			if len(windows) > 0 {
				raiseWindow(windows[next%len(windows)])
				next++
			}
		}
	}()
	return sync.OnceFunc(func() {
		close(done)
		for cover := range covers {
			procDestroyWindow.Call(cover)
		}
	})
}

func raiseWindow(h uintptr) {
	if iconic, _, _ := procIsIconic.Call(h); iconic != 0 {
		procShowWindowAsync.Call(h, 9) // SW_RESTORE
	}
	if ok, _, _ := procSetForegroundWindow.Call(h); ok == 0 {
		log.Print("drag: the window did not come to the front")
	}
}

// taskbar finds the buttons of Windows 11's taskbar through UI Automation,
// the only way it tells of them.
type taskbar struct {
	covers     map[uintptr]uintptr // the taskbars, by the windows over them; not changed
	automation unsafe.Pointer      // IUIAutomation
	hwnd       uintptr             // the taskbar the buttons are of
	loaded     time.Time
	buttons    []taskbarButton
}

// taskbarButton is an app's button. The id is the app's, or the path of its
// program, and the name starts with the app's.
type taskbarButton struct {
	rect     screenRect
	id, name string
}

func (b *taskbar) close() { comRelease(b.automation) }

// buttonAt is the button at a point of the screen, or an empty one.
func (b *taskbar) buttonAt(p screenPoint) taskbarButton {
	h := windowAt(p)
	if bar, ok := b.covers[h]; ok {
		h = bar
	} else {
		switch windowClass(h) {
		case "Shell_TrayWnd", "Shell_SecondaryTrayWnd":
			for cover, bar := range b.covers {
				if bar == h {
					raiseCover(cover) // the taskbar came above it
				}
			}
		default:
			b.hwnd = 0
			return taskbarButton{}
		}
	}
	if h != b.hwnd || time.Since(b.loaded) > barRefresh {
		b.load(h)
	}
	for _, button := range b.buttons {
		r := button.rect
		if p.x >= r.left && p.x < r.right && p.y >= r.top && p.y < r.bottom {
			return button
		}
	}
	return taskbarButton{}
}

// The places of the methods used in the tables of UI Automation's
// interfaces.
const (
	automationElementFromHandle = 6
	automationTrueCondition     = 21
	elementFindAll              = 6
	elementName                 = 23
	elementAutomationID         = 29
	elementClassName            = 30
	elementRectangle            = 43
	elementsLength              = 3
	elementsAt                  = 4
	propertiesValue             = 5
)

func (b *taskbar) load(h uintptr) {
	b.hwnd, b.loaded, b.buttons = h, time.Now(), nil
	if b.automation == nil {
		class := syscall.GUID{Data1: 0xff48dba4, Data2: 0x60ef, Data3: 0x4201, Data4: [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
		iid := syscall.GUID{Data1: 0x30cbe57d, Data2: 0xd9d0, Data3: 0x452a, Data4: [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
		hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&class)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&b.automation)))
		if int32(hr) < 0 || b.automation == nil {
			log.Printf("drag: UI Automation: %#x", uint32(hr))
			return
		}
	}
	var bar, all, found unsafe.Pointer
	defer func() { comRelease(found); comRelease(all); comRelease(bar) }()
	if !comCall(b.automation, automationElementFromHandle, h, uintptr(unsafe.Pointer(&bar))) || bar == nil ||
		!comCall(b.automation, automationTrueCondition, uintptr(unsafe.Pointer(&all))) || all == nil ||
		!comCall(bar, elementFindAll, 4 /* TreeScope_Descendants */, uintptr(all), uintptr(unsafe.Pointer(&found))) || found == nil {
		return
	}
	var n int32
	comCall(found, elementsLength, uintptr(unsafe.Pointer(&n)))
	for i := range int(n) {
		var element unsafe.Pointer
		if !comCall(found, elementsAt, uintptr(i), uintptr(unsafe.Pointer(&element))) || element == nil {
			continue
		}
		if elementText(element, elementClassName) == "Taskbar.TaskListButtonAutomationPeer" {
			button := taskbarButton{
				id:   strings.TrimPrefix(elementText(element, elementAutomationID), "Appid: "),
				name: elementText(element, elementName),
			}
			if button.id != "" && comCall(element, elementRectangle, uintptr(unsafe.Pointer(&button.rect))) {
				b.buttons = append(b.buttons, button)
			}
		}
		comRelease(element)
	}
}

// windows are the windows the button stands for, the last used first.
func (b taskbarButton) windows() []uintptr {
	var found []uintptr
	h, _, _ := procGetTopWindow.Call(0)
	for n := 0; h != 0 && n < 10000; n++ {
		if onTaskbar(h) && b.standsFor(h) {
			found = append(found, h)
		}
		h, _, _ = procGetWindow.Call(h, 2) // GW_HWNDNEXT
	}
	return found
}

// onTaskbar reports whether a window is one the taskbar has a button for.
func onTaskbar(h uintptr) bool {
	if visible, _, _ := procIsWindowVisible.Call(h); visible == 0 || int(windowProcess(h)) == os.Getpid() {
		return false
	}
	style, _, _ := procGetWindowLongPtrW.Call(h, ^uintptr(19)) // GWL_EXSTYLE, -20
	owner, _, _ := procGetWindow.Call(h, 4)                    // GW_OWNER
	if style&0x80 != 0 || owner != 0 && style&0x40000 == 0 {   // WS_EX_TOOLWINDOW, WS_EX_APPWINDOW
		return false
	}
	var cloaked uint32 // as on another desktop
	procDwmGetWindowAttribute.Call(h, 14, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
	return cloaked == 0
}

// standsFor reports whether the button is the one of a window. An id an app
// gave its process cannot be asked for; the app's name serves then.
func (b taskbarButton) standsFor(h uintptr) bool {
	if id := windowAppID(h); id != "" {
		return strings.EqualFold(id, b.id)
	}
	pid := windowProcess(h)
	if id := packageAppID(pid); id != "" {
		return strings.EqualFold(id, b.id)
	}
	path := processPath(pid)
	if path == "" {
		return false
	}
	if strings.Contains(b.id, `\`) {
		// A path may start with the id of a known folder, in braces.
		if folder, rest, ok := strings.Cut(b.id, "}"); ok && strings.HasPrefix(folder, "{") {
			return strings.HasSuffix(strings.ToLower(path), strings.ToLower(rest))
		}
		return strings.EqualFold(path, b.id)
	}
	name := fileDescription(path)
	return name != "" && (b.name == name || strings.HasPrefix(b.name, name+" - "))
}

// windowAppID is the id an app gave a window for the taskbar, if any.
func windowAppID(h uintptr) string {
	iid := syscall.GUID{Data1: 0x886d8eeb, Data2: 0x8cf2, Data3: 0x4446, Data4: [8]byte{0x8d, 0x02, 0xcd, 0xba, 0x1d, 0xbd, 0xcf, 0x99}}
	var properties unsafe.Pointer // IPropertyStore
	if hr, _, _ := procGetWindowProperties.Call(h, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&properties))); int32(hr) < 0 || properties == nil {
		return ""
	}
	defer comRelease(properties)
	key := struct { // PKEY_AppUserModel_ID
		format syscall.GUID
		id     uint32
	}{syscall.GUID{Data1: 0x9f4c2855, Data2: 0x9f79, Data3: 0x4b39, Data4: [8]byte{0xa8, 0xd0, 0xe1, 0xd4, 0x2d, 0xe1, 0xd5, 0xf3}}, 5}
	var value [3]uint64 // PROPVARIANT
	if !comCall(properties, propertiesValue, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&value))) {
		return ""
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(&value)))
	var id [256]uint16
	if hr, _, _ := procPropVariantToString.Call(uintptr(unsafe.Pointer(&value)), uintptr(unsafe.Pointer(&id[0])), uintptr(len(id))); int32(hr) < 0 {
		return ""
	}
	return syscall.UTF16ToString(id[:])
}

// packageAppID is the id of the packaged app a process runs, if any.
func packageAppID(pid uint32) string {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	var id [256]uint16
	n := uint32(len(id))
	if r, _, _ := procGetApplicationUserModelID.Call(uintptr(h), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&id[0]))); r != 0 {
		return ""
	}
	return syscall.UTF16ToString(id[:])
}

// elementText reads a text property of an element of UI Automation.
func elementText(element unsafe.Pointer, method uintptr) string {
	var text *uint16 // BSTR
	if !comCall(element, method, uintptr(unsafe.Pointer(&text))) || text == nil {
		return ""
	}
	defer procSysFreeString.Call(uintptr(unsafe.Pointer(text)))
	n, _, _ := procSysStringLen.Call(uintptr(unsafe.Pointer(text)))
	return syscall.UTF16ToString(unsafe.Slice(text, int(n)))
}

// comCall calls a method of a COM object, by its place in the object's
// table, and reports whether it succeeded.
//
//go:uintptrescapes
func comCall(object unsafe.Pointer, method uintptr, args ...uintptr) bool {
	table := *(*unsafe.Pointer)(object)
	fn := *(*uintptr)(unsafe.Add(table, method*unsafe.Sizeof(uintptr(0))))
	hr, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(object)}, args...)...)
	return int32(hr) >= 0
}

func comRelease(object unsafe.Pointer) {
	if object != nil {
		comCall(object, 2)
	}
}
