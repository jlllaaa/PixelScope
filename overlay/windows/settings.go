//go:build windows

package main

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

var (
	shell32            = syscall.NewLazyDLL("shell32.dll")
	notifyIcon         = shell32.NewProc("Shell_NotifyIconW")
	registerMessage    = user32.NewProc("RegisterWindowMessageW")
	createIconIndirect = user32.NewProc("CreateIconIndirect")
	loadIcon           = user32.NewProc("LoadIconW")
	destroyIcon        = user32.NewProc("DestroyIcon")
	createBitmap       = gdi32.NewProc("CreateBitmap")
	createMenu         = user32.NewProc("CreatePopupMenu")
	appendMenu         = user32.NewProc("AppendMenuW")
	destroyMenu        = user32.NewProc("DestroyMenu")
	popupMenu          = user32.NewProc("TrackPopupMenu")
	setForeground      = user32.NewProc("SetForegroundWindow")
	messageBox         = user32.NewProc("MessageBoxW")
)

const (
	trayShow = 201 + iota
	trayLock
	traySettings
	trayReset
	trayClear
	trayClearB
	trayUpdate
	trayExit
	trayShowRGB
	trayFormat = 220
)

const (
	nimAdd = iota
	nimModify
	nimDelete
)

type trayData struct {
	size                uint32
	hwnd                uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, stateMask    uint32
	info                [256]uint16
	version             uint32
	title               [64]uint16
	infoFlags           uint32
	guid                [16]byte
	balloon             uintptr
}

func (h *hud) installTray() {
	h.taskbarCreated, _, _ = registerMessage.Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	h.registerTray()
}

func (h *hud) registerTray() {
	if h.hwnd == 0 {
		return
	}
	h.trayReady = h.updateTray(nimAdd) || h.updateTray(nimModify)
	h.nextTrayTry = time.Now().Add(2 * time.Second)
}

func (h *hud) updateTray(action uintptr) bool {
	payload := trayData{size: uint32(unsafe.Sizeof(trayData{})), hwnd: h.hwnd, id: 1, flags: 7, callback: wmTray, icon: h.icon}
	name, _ := syscall.UTF16FromString("PixelScope · 浮动取色")
	copy(payload.tip[:], name)
	ok, _, _ := notifyIcon.Call(action, uintptr(unsafe.Pointer(&payload)))
	return ok != 0
}

func (h *hud) removeTray() { h.updateTray(nimDelete) }

func makeTrayIcon() uintptr {
	icon := newSurface(0, 32, 32)
	if icon == nil {
		return 0
	}
	defer icon.close()
	var mask [32 * 4]byte
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			dx, dy := x-16, y-16
			if dx*dx+dy*dy > 220 {
				mask[y*4+x/8] |= 0x80 >> (x % 8)
				continue
			}
			ink := uint32(0xff30373d)
			if (x == 9 || x == 22) && (y >= 9 && y <= 13 || y >= 18 && y <= 22) ||
				(y == 9 || y == 22) && (x >= 9 && x <= 13 || x >= 18 && x <= 22) {
				ink = 0xff9abebd
			}
			if (x-16)*(x-16)+(y-16)*(y-16) <= 12 {
				ink = 0xffd9b68a
			}
			icon.pixels[y*32+x] = ink
		}
	}
	maskBitmap, _, _ := createBitmap.Call(32, 32, 1, 1, uintptr(unsafe.Pointer(&mask[0])))
	if maskBitmap == 0 {
		return 0
	}
	defer deleteObject.Call(maskBitmap)
	info := struct {
		icon, x, y  uint32
		mask, color uintptr
	}{1, 0, 0, maskBitmap, icon.bitmap}
	handle, _, _ := createIconIndirect.Call(uintptr(unsafe.Pointer(&info)))
	return handle
}

func menuItem(menu, id uintptr, label string, checked bool) {
	var flags uintptr
	if checked {
		flags = 8
	}
	appendMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(wide(label))))
}

func (h *hud) trayMenu() {
	menu, _, _ := createMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu)
	menuItem(menu, traySettings, "设置…", false)
	menuItem(menu, trayShow, "显示悬浮条", h.visible && h.hasDisplayData())
	menuItem(menu, trayShowRGB, "显示 RGB（含 Alpha）", h.options.ShowRGB)
	menuItem(menu, trayLock, "锁定位置（鼠标穿透）", h.options.Locked)
	modeMenu, _, _ := createMenu.Call()
	if modeMenu != 0 {
		for _, mode := range formatChoices {
			menuItem(modeMenu, trayFormat+uintptr(mode), formats[mode], h.options.Mode == mode)
		}
		appendMenu.Call(menu, 0x10, modeMenu, uintptr(unsafe.Pointer(wide("右侧数据"))))
	}
	menuItem(menu, trayReset, "移回屏幕右上角", false)
	menuItem(menu, trayClear, "清除参考色 A", false)
	menuItem(menu, trayClearB, "取消固定 B", false)
	menuItem(menu, trayUpdate, fmt.Sprintf("检查更新（v%s）", appVersion), false)
	appendMenu.Call(menu, 0x800, 0, 0)
	menuItem(menu, trayExit, "退出", false)

	p, _ := cursor()
	setForeground.Call(h.hwnd)
	command, _, _ := popupMenu.Call(menu, 0x0102, uintptr(p.x), uintptr(p.y), 0, h.hwnd, 0)
	postMessage.Call(h.hwnd, 0, 0, 0)
	switch {
	case command == traySettings:
		h.openSettings()
	case command == trayShow:
		h.toggleVisibility()
	case command == trayShowRGB:
		h.options.ShowRGB = !h.options.ShowRGB
		h.applyOptions()
	case command == trayLock:
		h.options.Locked = !h.options.Locked
		h.applyOptions()
	case command == trayReset:
		h.options.Position = nil
		h.options.Corner = 0
		h.monitor = cursorMonitor()
		h.applyOptions()
	case command == trayClear:
		h.a = colorSample{}
		h.repaint()
	case command == trayClearB:
		h.clearBPin()
	case command == trayUpdate:
		go h.checkForUpdates(true)
	case command == trayExit:
		h.exit()
	case command >= trayFormat && command < trayFormat+uintptr(len(formats)):
		h.options.Mode = displayMode(command - trayFormat)
		h.visible = true
		h.applyOptions()
	}
}
