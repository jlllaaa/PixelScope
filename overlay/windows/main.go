//go:build windows

package main

import (
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const (
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmSettingChange = 0x001a
	wmMouseActivate = 0x0021
	wmDisplayChange = 0x007e
	wmNCHitTest     = 0x0084
	wmCommand       = 0x0111
	wmTimer         = 0x0113
	wmHScroll       = 0x0114
	wmMouseMove     = 0x0200
	wmLeftDown      = 0x0201
	wmLeftUp        = 0x0202
	wmLeftDouble    = 0x0203
	wmRightDown     = 0x0204
	wmRightUp       = 0x0205
	wmCaptureChange = 0x0215
	wmDPIChanged    = 0x02e0
	wmTray          = 0x8010
	wmPick          = 0x8011
	wmEndMove       = 0x8012
	wmShowInstance  = 0x8013
	wmHUDAction     = 0x8014
	wmSettingsEvent = 0x8015
	wmClearB        = 0x8016

	wsPopup          = 0x80000000
	wsExTopmost      = 0x00000008
	wsExTransparent  = 0x00000020
	wsExToolWindow   = 0x00000080
	wsExLayered      = 0x00080000
	wsExNoActivate   = 0x08000000
	swHide           = 0
	swShowNoActivate = 4
	swpNoActivate    = 0x0010
	swpNoSize        = 0x0001
	swpNoZOrder      = 0x0004
	swpFrameChanged  = 0x0020
	timerID          = 1
	captureInterval  = time.Second / 30

	vkShift   = 0x10
	vkControl = 0x11
	vkAlt     = 0x12
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	getModuleHandle = kernel32.NewProc("GetModuleHandleW")
	createMutex     = kernel32.NewProc("CreateMutexW")
	closeHandle     = kernel32.NewProc("CloseHandle")

	registerClass     = user32.NewProc("RegisterClassExW")
	createWindow      = user32.NewProc("CreateWindowExW")
	findWindow        = user32.NewProc("FindWindowW")
	destroyWindow     = user32.NewProc("DestroyWindow")
	defWindowProc     = user32.NewProc("DefWindowProcW")
	getMessage        = user32.NewProc("GetMessageW")
	translateMessage  = user32.NewProc("TranslateMessage")
	dispatchMessage   = user32.NewProc("DispatchMessageW")
	postQuitMessage   = user32.NewProc("PostQuitMessage")
	postMessage       = user32.NewProc("PostMessageW")
	sendMessage       = user32.NewProc("SendMessageW")
	showWindow        = user32.NewProc("ShowWindow")
	setWindowPos      = user32.NewProc("SetWindowPos")
	getWindowRect     = user32.NewProc("GetWindowRect")
	setWindowRgn      = user32.NewProc("SetWindowRgn")
	setLayeredAttrs   = user32.NewProc("SetLayeredWindowAttributes")
	updateLayered     = user32.NewProc("UpdateLayeredWindow")
	getStyle          = user32.NewProc("GetWindowLongPtrW")
	setStyle          = user32.NewProc("SetWindowLongPtrW")
	setCapture        = user32.NewProc("SetCapture")
	releaseCapture    = user32.NewProc("ReleaseCapture")
	getDC             = user32.NewProc("GetDC")
	releaseDC         = user32.NewProc("ReleaseDC")
	getCursorPos      = user32.NewProc("GetCursorPos")
	getPhysicalCursor = user32.NewProc("GetPhysicalCursorPos")
	getAsyncKeyState  = user32.NewProc("GetAsyncKeyState")
	setTimer          = user32.NewProc("SetTimer")
	killTimer         = user32.NewProc("KillTimer")
	monitorFromPoint  = user32.NewProc("MonitorFromPoint")
	getMonitorInfo    = user32.NewProc("GetMonitorInfoW")
	getDPIForWindow   = user32.NewProc("GetDpiForWindow")
	setDPIContext     = user32.NewProc("SetProcessDpiAwarenessContext")
	setDPIAware       = user32.NewProc("SetProcessDPIAware")

	createFont   = gdi32.NewProc("CreateFontW")
	deleteObject = gdi32.NewProc("DeleteObject")
	selectObject = gdi32.NewProc("SelectObject")
	createMemDC  = gdi32.NewProc("CreateCompatibleDC")
	deleteDC     = gdi32.NewProc("DeleteDC")

	windowState hud
)

type message struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	point          point
	private        uint32
}

type windowClass struct {
	size, style          uint32
	callback             uintptr
	classExtra, winExtra int32
	instance, icon       uintptr
	cursor, background   uintptr
	menu, name           *uint16
	smallIcon            uintptr
}

type monitorInfo struct {
	size          uint32
	monitor, work rect
	flags         uint32
}

type moveGesture struct {
	cursor, origin point
}

type hud struct {
	hwnd, instance, monitor uintptr
	dpi                     int32

	visible, captureBusy bool
	bPin                 *point
	bArea                rect
	bRightCancel         bool
	a, b                 colorSample
	options              config
	keyDown              bool
	lastCapture          time.Time
	font                 uintptr
	layout               hudLayout
	drag                 *moveGesture

	icon, taskbarCreated uintptr
	settings             *settingsPanel
	buttons              hudButtons
	ownsIcon, trayReady  bool
	nextTrayTry          time.Time
	mouseHook, outline   uintptr
	gesture              *mouseGesture
	pending              *pickRequest
	outlineRect          rect
}

func wide(value string) *uint16 {
	result, _ := syscall.UTF16PtrFromString(value)
	return result
}

func (h *hud) px(value int32) int32 { return scale(value, h.dpi) }
func scale(value, dpi int32) int32  { return (value*dpi + 48) / 96 }

const instanceClass = "PixelScopeFloatHUD3"

func main() {
	runtime.LockOSThread()
	mutex, _, err := createMutex.Call(0, 0, uintptr(unsafe.Pointer(wide(`Local\PixelScopeFloatV1`))))
	if mutex == 0 {
		startupError("无法创建单实例锁", err)
		return
	}
	if err == syscall.Errno(183) {
		closeHandle.Call(mutex)
		showRunningInstance()
		return
	}
	defer closeHandle.Call(mutex)

	if setDPIContext.Find() == nil {
		result, _, _ := setDPIContext.Call(^uintptr(3)) // Per-monitor v2
		if result == 0 && setDPIAware.Find() == nil {
			setDPIAware.Call()
		}
	} else if setDPIAware.Find() == nil {
		setDPIAware.Call()
	}

	h := &windowState
	h.dpi = 96
	h.options = loadConfig()
	h.visible = true
	h.instance, _, _ = getModuleHandle.Call(0)
	h.icon, _, _ = loadIcon.Call(h.instance, 1)
	if h.icon == 0 {
		h.icon = makeTrayIcon()
		h.ownsIcon = h.icon != 0
	}
	if h.icon == 0 {
		h.icon, _, _ = loadIcon.Call(0, 32512) // IDI_APPLICATION
	}
	defer h.cleanup()

	name := wide(instanceClass)
	class := windowClass{
		name: name, instance: h.instance, callback: syscall.NewCallback(windowProc),
		icon: h.icon, smallIcon: h.icon,
	}
	class.size = uint32(unsafe.Sizeof(class))
	if result, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class))); result == 0 {
		startupError("无法注册悬浮条窗口", err)
		return
	}

	h.monitor = cursorMonitor()
	if h.options.Position != nil {
		h.monitor = monitorFor(point{h.options.Position.X, h.options.Position.Y})
	}
	work := workArea(h.monitor)
	h.hwnd, _, err = createWindow.Call(
		wsExTopmost|wsExToolWindow|wsExLayered|wsExNoActivate,
		uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(wide("PixelScope Float"))), wsPopup,
		uintptr(work.left+12), uintptr(work.top+12), 1, 1,
		0, 0, h.instance, 0,
	)
	if h.hwnd == 0 {
		startupError("无法创建悬浮条窗口", err)
		return
	}
	defer h.exit()
	if timer, _, err := setTimer.Call(h.hwnd, timerID, 12, 0); timer == 0 {
		startupError("无法启动取色计时器", err)
		return
	}
	h.dpi = dpiFor(h.hwnd)
	h.updateFont()
	h.updateLayout()
	h.updateLock()
	h.place()
	h.b = h.sampleCursor()
	h.syncVisibility()
	h.installTray()
	h.installMouseHook()
	go h.backgroundUpdateCheck()

	var event message
	for {
		status, _, err := getMessage.Call(uintptr(unsafe.Pointer(&event)), 0, 0, 0)
		if int32(status) == -1 {
			startupError("窗口消息循环失败", err)
		}
		if int32(status) <= 0 {
			return
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&event)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&event)))
	}
}

func showRunningInstance() {
	for attempt := 0; attempt < 20; attempt++ {
		hwnd, _, _ := findWindow.Call(uintptr(unsafe.Pointer(wide(instanceClass))), 0)
		if hwnd != 0 {
			if posted, _, _ := postMessage.Call(hwnd, wmShowInstance, 0, 0); posted != 0 {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	startupError("后台已有旧版 PixelScope。请从旧版托盘菜单退出，再打开这个版本。", nil)
}

func startupError(message string, err error) {
	if err != nil && err != syscall.Errno(0) {
		message = fmt.Sprintf("%s\n\n%v", message, err)
	}
	messageBox.Call(0, uintptr(unsafe.Pointer(wide(message))), uintptr(unsafe.Pointer(wide("PixelScope"))), 0x10030)
}

func windowProc(hwnd, event, wParam, lParam uintptr) uintptr {
	h := &windowState
	if event == h.taskbarCreated && h.taskbarCreated != 0 {
		h.trayReady = false
		h.registerTray()
		return 0
	}
	switch event {
	case wmNCHitTest:
		if h.options.Locked {
			return ^uintptr(0)
		} // HTTRANSPARENT
		return 1
	case wmMouseActivate:
		return 3
	case wmLeftDown:
		if !h.options.Locked {
			h.startMoving()
		}
	case wmMouseMove:
		if h.drag != nil {
			h.move()
		}
	case wmLeftUp, wmCaptureChange, wmEndMove:
		if h.drag != nil {
			h.finishMoving()
		}
	case wmRightUp:
		h.trayMenu()
	case wmTray:
		switch lParam & 0xffff {
		case wmRightUp:
			h.trayMenu()
		case wmLeftUp:
			if !h.visible || !h.hasDisplayData() {
				h.toggleVisibility()
			} else {
				h.openSettings()
			}
		}
	case wmHUDAction:
		switch wParam {
		case hudPin:
			h.options.Locked = !h.options.Locked
			h.applyOptions()
		case hudMinimize:
			h.visible = false
			h.syncVisibility()
		case hudClose:
			h.exit()
		}
	case wmSettingsEvent:
		h.handleSettingsEvent(wParam, lParam)
	case wmShowInstance:
		h.showOverlay()
		if !h.trayReady {
			h.openSettings()
		}
	case wmTimer:
		if wParam == timerID {
			h.tick()
		}
	case wmPick:
		h.commitPick()
	case wmClearB:
		h.clearBPin()
	case wmDPIChanged:
		if newDPI := int32(wParam & 0xffff); newDPI > 0 && newDPI != h.dpi {
			h.dpi = newDPI
			if h.hwnd != 0 {
				h.updateFont()
				h.updateLayout()
				if h.drag != nil && lParam != 0 {
					suggested := (*rect)(unsafe.Pointer(lParam))
					setWindowPos.Call(hwnd, 0, uintptr(suggested.left), uintptr(suggested.top), uintptr(h.layout.size.x), uintptr(h.layout.size.y), swpNoZOrder|swpNoActivate)
				} else {
					h.place()
				}
				h.repaint()
			}
		}
	case wmDisplayChange, wmSettingChange:
		if h.hwnd != 0 && h.drag == nil {
			h.place()
			h.repaint()
		}
	case wmClose:
		h.exit()
	case wmDestroy:
		postQuitMessage.Call(0)
	default:
		result, _, _ := defWindowProc.Call(hwnd, event, wParam, lParam)
		return result
	}
	return 0
}

func dpiFor(hwnd uintptr) int32 {
	if getDPIForWindow.Find() == nil {
		if dpi, _, _ := getDPIForWindow.Call(hwnd); dpi != 0 {
			return int32(dpi)
		}
	}
	return 96
}

func cursor() (point, bool) {
	var pos point
	read := getCursorPos
	if getPhysicalCursor.Find() == nil {
		read = getPhysicalCursor
	}
	ok, _, _ := read.Call(uintptr(unsafe.Pointer(&pos)))
	return pos, ok != 0
}

func cursorMonitor() uintptr {
	pos, _ := cursor()
	return monitorFor(pos)
}

func monitorFor(pos point) uintptr {
	packed := uint64(uint32(pos.x)) | uint64(uint32(pos.y))<<32
	monitor, _, _ := monitorFromPoint.Call(uintptr(packed), 2)
	return monitor
}

func workArea(monitor uintptr) rect {
	info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return rect{right: 1024, bottom: 768}
	}
	return info.work
}

func (h *hud) bounds() rect {
	var area rect
	getWindowRect.Call(h.hwnd, uintptr(unsafe.Pointer(&area)))
	return area
}

func (h *hud) place() {
	if h.options.Position != nil {
		h.monitor = monitorFor(point{h.options.Position.X, h.options.Position.Y})
	}
	work := workArea(h.monitor)
	w, height, margin := h.layout.size.x, h.layout.size.y, h.px(10)
	x, y := work.right-w-margin, work.top+margin
	if h.options.Corner == 1 || h.options.Corner == 2 {
		y = work.bottom - height - margin
	}
	if h.options.Corner == 2 || h.options.Corner == 3 {
		x = work.left + margin
	}
	if pos := h.options.Position; pos != nil {
		x = max(work.left, min(pos.X, work.right-w))
		y = max(work.top, min(pos.Y, work.bottom-height))
	}
	setWindowPos.Call(h.hwnd, ^uintptr(0), uintptr(x), uintptr(y), uintptr(w), uintptr(height), swpNoActivate)
}

func (h *hud) hasDisplayData() bool { return h.options.ShowRGB || h.options.Mode != modeNone }

func (h *hud) shown() bool { return h.visible && !h.captureBusy && h.hasDisplayData() }

func (h *hud) syncVisibility() {
	if h.shown() {
		h.repaint()
		showWindow.Call(h.hwnd, swShowNoActivate)
	} else {
		showWindow.Call(h.hwnd, swHide)
	}
	h.updateButtons()
}

func (h *hud) toggleVisibility() {
	if h.visible && h.hasDisplayData() {
		h.visible = false
		h.syncVisibility()
		return
	}
	h.showOverlay()
}

func (h *hud) showOverlay() {
	h.visible = true
	if !h.hasDisplayData() {
		h.options.Mode = modeHSV
		h.applyOptions()
	} else {
		h.place()
		h.syncVisibility()
	}
}

func (h *hud) updateLock() {
	if h.options.Locked && h.drag != nil {
		h.finishMoving()
	}
	index := ^uintptr(19) // GWL_EXSTYLE
	ex, _, _ := getStyle.Call(h.hwnd, index)
	if h.options.Locked {
		ex |= wsExTransparent
	} else {
		ex &^= wsExTransparent
	}
	setStyle.Call(h.hwnd, index, ex)
	setWindowPos.Call(h.hwnd, 0, 0, 0, 0, 0, swpFrameChanged|swpNoActivate|swpNoSize|swpNoZOrder|0x0002)
}

func (h *hud) startMoving() {
	if p, ok := cursor(); ok {
		area := h.bounds()
		h.drag = &moveGesture{p, point{area.left, area.top}}
		setCapture.Call(h.hwnd)
	}
}

func (h *hud) move() {
	m := h.drag
	if p, ok := cursor(); ok {
		setWindowPos.Call(h.hwnd, 0, uintptr(m.origin.x+p.x-m.cursor.x), uintptr(m.origin.y+p.y-m.cursor.y), 0, 0, swpNoActivate|swpNoSize|swpNoZOrder)
	}
}

func (h *hud) finishMoving() {
	h.drag = nil
	releaseCapture.Call()
	area := h.bounds()
	h.options.Position = &savedPosition{area.left, area.top}
	h.monitor = monitorFor(point{area.left + area.width()/2, area.top + area.height()/2})
	h.persistOptions()
}

func pressed(key uintptr) bool {
	result, _, _ := getAsyncKeyState.Call(key)
	return result&0x8000 != 0
}

func modifiers() int {
	mods := 0
	if pressed(vkControl) {
		mods |= modCtrl
	}
	if pressed(vkShift) {
		mods |= modShift
	}
	if pressed(vkAlt) {
		mods |= modAlt
	}
	return mods
}

func (h *hud) tick() {
	now := time.Now()
	if !h.trayReady && !now.Before(h.nextTrayTry) {
		h.registerTray()
	}
	if h.drag != nil {
		h.move()
	}
	h.updateButtons()
	key := h.options.VisibilityKey
	down := key != 0 && !h.settingsFocused() && int(key>>8)&7 == modifiers() && pressed(uintptr(byte(key)))
	if down && !h.keyDown {
		h.toggleVisibility()
	}
	h.keyDown = down

	if h.gesture != nil && h.gesture.allowRegion && !h.gesture.canceled {
		if pressed(0x1b) {
			h.gesture.canceled = true
			h.hideOutline()
		} else if pos, ok := cursor(); ok {
			if area := selection(h.gesture.start, pos); area.width() > h.px(5) || area.height() > h.px(5) {
				h.showOutline(area)
			} else {
				h.hideOutline()
			}
		}
		return
	}
	interval := captureInterval
	if !h.bArea.empty() && int64(h.bArea.width())*int64(h.bArea.height()) > 250000 {
		interval = 100 * time.Millisecond
	}
	if h.shown() && (h.bPinned() || !h.overSettings()) && now.Sub(h.lastCapture) >= interval {
		h.lastCapture = now
		var current colorSample
		switch {
		case !h.bArea.empty():
			current = sampleArea(h.bArea)
		case h.bPin != nil:
			current = h.samplePoint(*h.bPin)
		default:
			current = h.sampleCursor()
		}
		if current.valid && current != h.b {
			h.b = current
			h.repaint()
		}
	}
}

func (h *hud) bPinned() bool { return h.bPin != nil || !h.bArea.empty() }

func (h *hud) setBPinPoint(p point) {
	pos := p
	h.bPin = &pos
	h.bArea = rect{}
	if current := h.samplePoint(pos); current.valid {
		h.b = current
	}
	h.repaint()
}

func (h *hud) setBPinArea(area rect) {
	h.bPin = nil
	h.bArea = area
	if current := sampleArea(area); current.valid {
		h.b = current
	}
	h.repaint()
}

func (h *hud) clearBPin() {
	if !h.bPinned() {
		return
	}
	h.bPin = nil
	h.bArea = rect{}
	if current := h.sampleCursor(); current.valid {
		h.b = current
	}
	h.repaint()
}

func (h *hud) applyOptions() {
	h.updateLock()
	h.updateLayout()
	h.place()
	h.syncVisibility()
	h.persistOptions()
}

func (h *hud) setReference(sample colorSample) {
	if sample.valid {
		h.a = sample
		if !h.bPinned() {
			h.b = colorSample{rgb: sample.rgb, valid: true}
		}
		h.repaint()
	}
}

func (h *hud) exit() {
	if h.hwnd == 0 {
		return
	}
	h.closeSettings(false)
	h.destroyButtons()
	killTimer.Call(h.hwnd, timerID)
	h.removeTray()
	destroyWindow.Call(h.hwnd)
	h.hwnd = 0
}

func (h *hud) cleanup() {
	h.uninstallMouseHook()
	if h.outline != 0 {
		destroyWindow.Call(h.outline)
	}
	if h.ownsIcon {
		destroyIcon.Call(h.icon)
	}
	if h.font != 0 {
		deleteObject.Call(h.font)
	}
}
