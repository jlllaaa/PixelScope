//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	getPixel            = gdi32.NewProc("GetPixel")
	bitBlt              = gdi32.NewProc("BitBlt")
	createRectRgn       = gdi32.NewProc("CreateRectRgn")
	combineRgn          = gdi32.NewProc("CombineRgn")
	createSolidBrush    = gdi32.NewProc("CreateSolidBrush")
	enumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	setMouseHook        = user32.NewProc("SetWindowsHookExW")
	callNextHook        = user32.NewProc("CallNextHookEx")
	unhook              = user32.NewProc("UnhookWindowsHookEx")
	dwmFlush            = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmFlush")
)

type mouseGesture struct {
	start                                     point
	targetB, allowPoint, allowRegion          bool
	swallow, canceled                         bool
}

type pickRequest struct {
	start, end      point
	targetB, region bool
}

func (h *hud) installMouseHook() {
	callback := syscall.NewCallback(mouseProc)
	h.mouseHook, _, _ = setMouseHook.Call(14, callback, h.instance, 0) // WH_MOUSE_LL
	if h.mouseHook == 0 {
		messageBox.Call(0, uintptr(unsafe.Pointer(wide("无法启用鼠标取色手势。"))), uintptr(unsafe.Pointer(wide("PixelScope"))), 0x30)
	}
}

func (h *hud) uninstallMouseHook() {
	if h.mouseHook != 0 {
		unhook.Call(h.mouseHook)
		h.mouseHook = 0
	}
}

func mouseProc(code, event, data uintptr) uintptr {
	h := &windowState
	if int32(code) == 0 && data != 0 && h.mouseEvent(event, *(*point)(unsafe.Pointer(data))) {
		return 1
	}
	result, _, _ := callNextHook.Call(0, code, event, data)
	return result
}

func (h *hud) mouseEvent(event uintptr, pos point) bool {
	switch event {
	case wmLeftDown:
		if h.hwnd == 0 || h.settingsAt(pos) || h.captureBusy || h.drag != nil || h.shown() && h.bounds().contains(pos) {
			return false
		}
		active := modifiers()
		aPoint := active == h.options.PointMods
		aRegion := active == h.options.RegionMods
		if aPoint || aRegion {
			h.gesture = &mouseGesture{start: pos, allowPoint: aPoint, allowRegion: aRegion, swallow: !h.options.PassThrough}
			return h.gesture.swallow
		}
		bPoint := active == h.options.BPointMods
		bRegion := active == h.options.BRegionMods
		if bPoint || bRegion {
			h.gesture = &mouseGesture{start: pos, targetB: true, allowPoint: bPoint, allowRegion: bRegion, swallow: !h.options.PassThrough}
			return h.gesture.swallow
		}
		return false
	case wmLeftUp:
		if h.drag != nil {
			postMessage.Call(h.hwnd, wmEndMove, 0, 0)
		}
		gesture := h.gesture
		h.gesture = nil
		if gesture == nil {
			return false
		}
		area := selection(gesture.start, pos)
		isDrag := area.width() > h.px(5) || area.height() > h.px(5)
		if !gesture.canceled {
			if isDrag && gesture.allowRegion {
				h.pending = &pickRequest{start: gesture.start, end: pos, targetB: gesture.targetB, region: true}
			} else if !isDrag && gesture.allowPoint {
				h.pending = &pickRequest{start: gesture.start, end: pos, targetB: gesture.targetB, region: false}
			}
		}
		// Run capture and any compositor work outside the low-level input callback.
		postMessage.Call(h.hwnd, wmPick, 0, 0)
		return gesture.swallow
	case wmRightDown:
		if h.hwnd == 0 || h.settingsAt(pos) || h.captureBusy || h.drag != nil || !h.bPinned() {
			return false
		}
		active := modifiers()
		if active == h.options.BPointMods || active == h.options.BRegionMods {
			h.bRightCancel = true
			return !h.options.PassThrough
		}
		return false
	case wmRightUp:
		if h.bRightCancel {
			h.bRightCancel = false
			postMessage.Call(h.hwnd, wmClearB, 0, 0)
			return !h.options.PassThrough
		}
		return false
	}
	return false
}

func (h *hud) commitPick() {
	h.hideOutline()
	pick := h.pending
	h.pending = nil
	if pick == nil {
		return
	}
	if pick.targetB {
		if !pick.region {
			h.setBPinPoint(pick.end)
			return
		}
		area := selection(pick.start, pick.end)
		if dwmFlush.Find() == nil {
			dwmFlush.Call()
		}
		h.setBPinArea(area)
		return
	}
	if !pick.region {
		h.setReference(h.samplePoint(pick.end))
		return
	}
	area := selection(pick.start, pick.end)
	// Hide our own pixels when a selection spans the HUD or its outline.
	h.captureBusy = true
	h.syncVisibility()
	if dwmFlush.Find() == nil {
		dwmFlush.Call()
	}
	h.setReference(sampleArea(area))
	h.captureBusy = false
	h.syncVisibility()
}

func (h *hud) sampleCursor() colorSample {
	if p, ok := cursor(); ok {
		return h.samplePoint(p)
	}
	return colorSample{}
}

func (h *hud) samplePoint(p point) colorSample {
	if h.shown() && h.bounds().contains(p) {
		return colorSample{}
	}
	screen, _, _ := getDC.Call(0)
	if screen == 0 {
		return colorSample{}
	}
	defer releaseDC.Call(0, screen)
	value, _, _ := getPixel.Call(screen, uintptr(p.x), uintptr(p.y))
	if uint32(value) == 0xffffffff {
		return colorSample{}
	}
	return colorSample{rgb: fromPixel(uint32(value)), valid: true}
}

var areaParts []rect

var enumerateRects = syscall.NewCallback(func(_, _, bounds, _ uintptr) uintptr {
	if bounds != 0 {
		part := *(*rect)(unsafe.Pointer(bounds))
		for _, existing := range areaParts {
			if existing == part {
				return 1
			}
		}
		areaParts = append(areaParts, part)
	}
	return 1
})

func sampleArea(area rect) colorSample {
	// Only display pixels count. A virtual desktop can contain gaps between monitors.
	areaParts = areaParts[:0]
	enumDisplayMonitors.Call(0, 0, enumerateRects, 0)
	screen, _, _ := getDC.Call(0)
	if screen == 0 {
		return colorSample{}
	}
	defer releaseDC.Call(0, screen)

	var totals [3]uint64
	var count uint64
	for _, monitor := range areaParts {
		part := area.intersect(monitor)
		if part.empty() {
			continue
		}
		surface := newSurface(screen, part.width(), min(256, part.height()))
		if surface == nil {
			return colorSample{}
		}
		for top := part.top; top < part.bottom; {
			rows := min(surface.height, part.bottom-top)
			ok, _, _ := bitBlt.Call(surface.dc, 0, 0, uintptr(part.width()), uintptr(rows), screen, uintptr(part.left), uintptr(top), 0x40cc0020)
			if ok == 0 {
				surface.close()
				return colorSample{}
			}
			flushGDI.Call()
			for _, pixel := range surface.pixels[:int(rows*part.width())] {
				totals[0] += uint64(pixel >> 16 & 255)
				totals[1] += uint64(pixel >> 8 & 255)
				totals[2] += uint64(pixel & 255)
			}
			count += uint64(rows) * uint64(part.width())
			top += rows
		}
		surface.close()
	}
	if count == 0 {
		return colorSample{}
	}
	scale := float64(count) * 255
	return colorSample{rgb: rgb{float64(totals[0]) / scale, float64(totals[1]) / scale, float64(totals[2]) / scale}, valid: true, area: area}
}

func outlineProc(hwnd, event, wParam, lParam uintptr) uintptr {
	if event == wmNCHitTest {
		return ^uintptr(0)
	}
	result, _, _ := defWindowProc.Call(hwnd, event, wParam, lParam)
	return result
}

func (h *hud) showOutline(area rect) {
	if area == h.outlineRect {
		return
	}
	if h.outline == 0 {
		name := wide("PixelScopeSelection")
		brush, _, _ := createSolidBrush.Call(uintptr(color(123, 184, 182)))
		class := windowClass{instance: h.instance, name: name, callback: syscall.NewCallback(outlineProc), background: brush}
		class.size = uint32(unsafe.Sizeof(class))
		if registered, _, _ := registerClass.Call(uintptr(unsafe.Pointer(&class))); registered == 0 {
			deleteObject.Call(brush)
			return
		}
		h.outline, _, _ = createWindow.Call(wsExTopmost|wsExLayered|wsExTransparent|wsExToolWindow|wsExNoActivate,
			uintptr(unsafe.Pointer(name)), 0, wsPopup, 0, 0, 1, 1, 0, 0, h.instance, 0)
		if h.outline == 0 {
			return
		}
		setLayeredAttrs.Call(h.outline, 0, 230, 2)
	}
	w, ht, thickness := uintptr(area.width()), uintptr(area.height()), uintptr(max(1, h.px(1)))
	outer, _, _ := createRectRgn.Call(0, 0, w, ht)
	inner, _, _ := createRectRgn.Call(thickness, thickness, w-thickness, ht-thickness)
	combineRgn.Call(outer, outer, inner, 4) // RGN_DIFF
	deleteObject.Call(inner)
	if ok, _, _ := setWindowRgn.Call(h.outline, outer, 1); ok == 0 {
		deleteObject.Call(outer)
	}
	setWindowPos.Call(h.outline, ^uintptr(0), uintptr(area.left), uintptr(area.top), w, ht, swpNoActivate)
	showWindow.Call(h.outline, swShowNoActivate)
	h.outlineRect = area
}

func (h *hud) hideOutline() {
	if h.outline != 0 && !h.outlineRect.empty() {
		showWindow.Call(h.outline, swHide)
		h.outlineRect = rect{}
	}
}
