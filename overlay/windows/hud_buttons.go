//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

const (
	hudPin = iota + 1
	hudMinimize
	hudClose
)

type hudButtons struct {
	hwnd            uintptr
	visible, pinned bool
	bounds          rect
}

var buttonsClass = wide("PixelScopeFloatButtons")
var buttonsCallback = syscall.NewCallback(buttonsProc)

func buttonsProc(hwnd, event, wParam, lParam uintptr) uintptr {
	h := &windowState
	switch event {
	case wmMouseActivate:
		return 3 // MA_NOACTIVATE
	case wmLeftUp:
		x := int32(int16(lParam & 0xffff))
		unit := h.px(18)
		if x >= 0 && x < 3*unit {
			postMessage.Call(h.hwnd, wmHUDAction, uintptr(x/unit+hudPin), 0)
		}
		return 0
	}
	result, _, _ := defWindowProc.Call(hwnd, event, wParam, lParam)
	return result
}

func (h *hud) createButtons() {
	class := windowClass{
		size: uint32(unsafe.Sizeof(windowClass{})), name: buttonsClass,
		instance: h.instance, callback: buttonsCallback,
	}
	registerClass.Call(uintptr(unsafe.Pointer(&class)))
	h.buttons.hwnd, _, _ = createWindow.Call(
		wsExTopmost|wsExToolWindow|wsExLayered|wsExNoActivate,
		uintptr(unsafe.Pointer(buttonsClass)), 0, wsPopup,
		0, 0, 1, 1, h.hwnd, 0, h.instance, 0,
	)
}

func (h *hud) updateButtons() {
	buttons := &h.buttons
	p, ok := cursor()
	bounds := h.bounds()
	show := h.shown() && h.drag == nil && ok && bounds.contains(p) && !h.settingsAt(p)
	if !show {
		if buttons.visible {
			showWindow.Call(buttons.hwnd, swHide)
			buttons.visible = false
		}
		return
	}
	if buttons.hwnd == 0 {
		h.createButtons()
		if buttons.hwnd == 0 {
			return
		}
	}
	unit := h.px(18)
	x := bounds.left + h.layout.buttonsX
	y := bounds.top + h.px(2) + (h.layout.rowHeight-unit)/2
	target := rect{x, y, x + 3*unit, y + unit}
	if buttons.visible && buttons.bounds == target && buttons.pinned == h.options.Locked {
		return
	}
	if !h.drawButtons(target) {
		return
	}
	buttons.pinned, buttons.bounds = h.options.Locked, target
	if !buttons.visible {
		setWindowPos.Call(buttons.hwnd, ^uintptr(0), 0, 0, 0, 0, swpNoActivate|swpNoSize|0x0002)
		showWindow.Call(buttons.hwnd, swShowNoActivate)
		buttons.visible = true
	}
}

func (h *hud) drawButtons(target rect) bool {
	bar := newSurface(0, target.width(), target.height())
	if bar == nil {
		return false
	}
	defer bar.close()
	unit := h.px(18)
	for i := int32(0); i < 3; i++ {
		x := i * unit
		bg := color(42, 46, 51)
		if i == 0 && h.options.Locked {
			bg = color(59, 93, 128)
		}
		h.fill(bar.dc, rect{x, 0, x + unit, unit}, bg)
	}
	ink := color(211, 217, 224)
	stroke := max(1, h.px(1))
	c := unit / 2
	pinLeft, pinRight := c-h.px(4), c+h.px(4)
	h.fill(bar.dc, rect{pinLeft, h.px(4), pinRight, h.px(5) + stroke}, ink)
	h.fill(bar.dc, rect{c - stroke, h.px(6), c + stroke, h.px(10)}, ink)
	h.fill(bar.dc, rect{pinLeft + stroke, h.px(9), pinRight - stroke, h.px(10) + stroke}, ink)
	h.fill(bar.dc, rect{c, h.px(11), c + stroke, h.px(15)}, ink)
	h.fill(bar.dc, rect{unit + c - h.px(4), c, unit + c + h.px(4), c + stroke}, ink)
	for i := int32(-3); i <= 3; i++ {
		off := h.px(i+3) - h.px(3)
		x := 2*unit + c + off
		h.fill(bar.dc, rect{x, c + off, x + stroke, c + off + stroke}, ink)
		h.fill(bar.dc, rect{x, c - off, x + stroke, c - off + stroke}, ink)
	}
	flushGDI.Call()
	for i := range bar.pixels {
		bar.pixels[i] |= 0xff000000
	}
	position, size, source := point{target.left, target.top}, point{target.width(), target.height()}, point{}
	blend := [4]byte{0, 0, 255, 1}
	ok, _, _ := updateLayered.Call(h.buttons.hwnd, 0, uintptr(unsafe.Pointer(&position)), uintptr(unsafe.Pointer(&size)), bar.dc,
		uintptr(unsafe.Pointer(&source)), 0, uintptr(unsafe.Pointer(&blend[0])), 2)
	return ok != 0
}

func (h *hud) destroyButtons() {
	if h.buttons.hwnd != 0 {
		destroyWindow.Call(h.buttons.hwnd)
		h.buttons = hudButtons{}
	}
}
