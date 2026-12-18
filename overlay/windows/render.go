//go:build windows

package main

import (
	"fmt"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

var (
	createDIB    = gdi32.NewProc("CreateDIBSection")
	flushGDI     = gdi32.NewProc("GdiFlush")
	fillRect     = user32.NewProc("FillRect")
	setBkMode    = gdi32.NewProc("SetBkMode")
	setTextColor = gdi32.NewProc("SetTextColor")
	textOut      = gdi32.NewProc("TextOutW")
	measureText  = gdi32.NewProc("GetTextExtentPoint32W")
)

type bitmapInfo struct {
	size              uint32
	width, height     int32
	planes, bits      uint16
	compression       uint32
	imageSize         uint32
	xPPM, yPPM        int32
	colors, important uint32
}

type surface struct {
	dc, bitmap, previous uintptr
	width, height        int32
	pixels               []uint32
}

func newSurface(screen uintptr, w, h int32) *surface {
	dc, _, _ := createMemDC.Call(screen)
	if dc == 0 {
		return nil
	}
	header := bitmapInfo{size: uint32(unsafe.Sizeof(bitmapInfo{})), width: w, height: -h, planes: 1, bits: 32}
	var pointer unsafe.Pointer
	bitmap, _, _ := createDIB.Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&pointer)), 0, 0)
	if bitmap == 0 || pointer == nil {
		deleteDC.Call(dc)
		return nil
	}
	previous, _, _ := selectObject.Call(dc, bitmap)
	return &surface{dc, bitmap, previous, w, h, unsafe.Slice((*uint32)(pointer), int(w)*int(h))}
}

func (s *surface) close() {
	selectObject.Call(s.dc, s.previous)
	deleteObject.Call(s.bitmap)
	deleteDC.Call(s.dc)
}

func (h *hud) repaint() {
	if !h.shown() {
		return
	}
	screen, _, _ := getDC.Call(0)
	if screen == 0 {
		return
	}
	defer releaseDC.Call(0, screen)
	w, ht := h.layout.size.x, h.layout.size.y
	black, white := newSurface(screen, w, ht), newSurface(screen, w, ht)
	if black != nil {
		defer black.close()
	}
	if white != nil {
		defer white.close()
	}
	if black == nil || white == nil {
		return
	}
	clear(black.pixels)
	for i := range white.pixels {
		white.pixels[i] = 0x00ffffff
	}
	h.drawContent(black.dc)
	h.drawContent(white.dc)
	flushGDI.Call()
	opacity := h.options.Opacity
	bg := uint32((opacity*255 + 50) / 100)
	for i, darkPixel := range black.pixels {
		lightPixel := white.pixels[i]
		// The difference between rendering on white and black recovers the
		// unpainted fraction, including grayscale antialiasing at text edges.
		lightGreen, darkGreen := int(lightPixel>>8&255), int(darkPixel>>8&255)
		remaining := uint32(min(255, max(0, lightGreen-darkGreen)))
		back := (bg*remaining + 127) / 255
		a := 255 - remaining + back
		if !h.options.Locked {
			a = max(1, a)
		}
		r := min(a, (darkPixel>>16&255)+(23*back+127)/255)
		g := min(a, (darkPixel>>8&255)+(25*back+127)/255)
		b := min(a, (darkPixel&255)+(27*back+127)/255)
		black.pixels[i] = a<<24 | r<<16 | g<<8 | b
	}
	size, source := point{w, ht}, point{}
	blend := [4]byte{0, 0, 255, 1} // AC_SRC_OVER, AC_SRC_ALPHA
	updateLayered.Call(h.hwnd, screen, 0, uintptr(unsafe.Pointer(&size)), black.dc,
		uintptr(unsafe.Pointer(&source)), 0, uintptr(unsafe.Pointer(&blend[0])), 2)
}

func makeFont(family string, height int32, weight uintptr) uintptr {
	font, _, _ := createFont.Call(uintptr(-height), 0, 0, 0, weight,
		0, 0, 0, 1, 0, 0, 4, 0, uintptr(unsafe.Pointer(wide(family))))
	return font
}

type hudLayout struct {
	size                        point
	pad, rowHeight, textHeight  int32
	swatchX, rgbX, channelWidth int32
	rightX, buttonsX            int32
}

func (h *hud) updateFont() {
	if h.font != 0 {
		deleteObject.Call(h.font)
	}
	weight := uintptr(400)
	if h.options.TextBold {
		weight = 700
	}
	h.font = makeFont("Consolas", h.px(13), weight)
}

func (h *hud) updateLayout() {
	dc, _, _ := createMemDC.Call(0)
	if dc != 0 {
		defer deleteDC.Call(dc)
		if h.font != 0 {
			selectObject.Call(dc, h.font)
		}
	}
	width := func(value string) int32 { return h.textSize(dc, value).x }
	pad, gap := h.px(8), h.px(7)
	textHeight := h.textSize(dc, "AB0").y
	l := hudLayout{pad: pad, textHeight: textHeight, rowHeight: max(textHeight, h.px(10)) + h.px(7)}
	l.swatchX = pad + width("A□") + h.px(4)
	next := l.swatchX + h.px(10) + gap

	if h.options.ShowRGB {
		l.rgbX = next
		l.channelWidth = max(width(fmt.Sprintf("%.*f", h.options.RGBDigits, 1.0)), width("—"))
		next += 4*l.channelWidth + 3*gap
	}
	if h.options.Mode != modeNone {
		if h.options.ShowRGB {
			next += h.px(14)
		}
		l.rightX = next
		next += width(modeWidthSample(h.options.Mode, h.options.RGBDigits))
	}
	l.buttonsX = next + h.px(12)
	l.size = point{l.buttonsX + 3*h.px(18) + pad, 2*l.rowHeight + h.px(4)}
	h.layout = l
}

func modeWidthSample(mode displayMode, digits int) string {
	value := fmt.Sprintf("%.*f", digits, 1.0)
	switch mode {
	case modeHSV:
		return "H  359  S  1.00  V " + value
	case modeHSVL:
		return "H  359  S  1.00  V " + value + "  L " + value
	case modeBytes:
		return "+255  +255  +255  255"
	case modeHex:
		return "+255  +255  +255"
	case modeLog:
		return "-2.407  -2.407  -2.407  0.000"
	case modeSpotmeter:
		return "Y: " + value + "    EV: -99.00"
	default:
		return strings.Repeat(value+"  ", 3) + value
	}
}

func (h *hud) textSize(dc uintptr, value string) point {
	if dc != 0 {
		text, _ := syscall.UTF16FromString(value)
		var size point
		if ok, _, _ := measureText.Call(dc, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)-1), uintptr(unsafe.Pointer(&size))); ok != 0 {
			return size
		}
	}
	return point{h.px(10) * int32(utf8.RuneCountInString(value)), h.px(16)}
}

func (h *hud) drawContent(dc uintptr) {
	setBkMode.Call(dc, 1) // TRANSPARENT
	if h.font != 0 {
		selectObject.Call(dc, h.font)
	}
	setTextColor.Call(dc, uintptr(h.options.TextColor))
	l := h.layout
	rule := color(59, 66, 72)
	labels := [2]string{"A", "B"}
	if !h.a.area.empty() {
		labels[0] = "A□"
	}
	if !h.bArea.empty() {
		labels[1] = "B□"
	} else if h.bPin != nil {
		labels[1] = "B·"
	}
	samples := [2]colorSample{h.a, h.b}
	for i, sample := range samples {
		top := h.px(2) + int32(i)*l.rowHeight
		y := top + (l.rowHeight-l.textHeight)/2
		if i != 0 {
			h.fill(dc, rect{l.pad, top, l.size.x - l.pad, top + max(1, h.px(1))}, rule)
		}
		drawText(dc, l.pad, y, labels[i])
		h.swatch(dc, l.swatchX, top+(l.rowHeight-h.px(10))/2, sample)
		if l.rgbX != 0 {
			h.drawRGB(dc, l.rgbX, y, sample)
		}
		if l.rightX != 0 {
			value := "—"
			if sample.valid {
				value = h.rightText(sample)
			}
			drawText(dc, l.rightX, y, value)
		}
	}
	if l.rgbX != 0 && l.rightX != 0 {
		x := l.rightX - h.px(7)
		h.fill(dc, rect{x, h.px(5), x + max(1, h.px(1)), l.size.y - h.px(5)}, rule)
	}
}

var rgbTints = [3]uint32{color(212, 97, 97), color(96, 180, 96), color(120, 120, 222)}

func (h *hud) drawRGB(dc uintptr, x, y int32, sample colorSample) {
	for i := 0; i < 4; i++ {
		tint := h.options.TextColor
		width := h.layout.channelWidth
		value := "—"
		if i < len(rgbTints) {
			tint = rgbTints[i]
		}
		if sample.valid {
			value = sample.rgb.component(modeRGBA, i, h.options.RGBDigits)
		}
		setTextColor.Call(dc, uintptr(tint))
		drawText(dc, x+width-h.textSize(dc, value).x, y, value)
		x += width + h.px(7)
	}
	setTextColor.Call(dc, uintptr(h.options.TextColor))
}

func (h *hud) rightText(sample colorSample) string {
	mode := h.options.Mode
	switch mode {
	case modeHSV, modeHSVL:
		return sample.rgb.displayHSV(mode == modeHSVL, h.options.RGBDigits)
	case modeHex:
		return sample.rgb.hex()
	case modeSpotmeter:
		return sample.rgb.displaySpot(h.options.RGBDigits)
	}

	var values [4]string
	for i := range values {
		values[i] = sample.rgb.component(mode, i, h.options.RGBDigits)
	}
	return strings.Join(values[:], "  ")
}

func (h *hud) swatch(dc uintptr, x, y int32, sample colorSample) {
	size := h.px(10)
	border := max(1, h.px(1))
	h.fill(dc, rect{x, y, x + size, y + size}, color(106, 112, 119))
	tint := color(23, 25, 27)
	if sample.valid {
		tint = sample.rgb.pixel()
	}
	h.fill(dc, rect{x + border, y + border, x + size - border, y + size - border}, tint)
}

func (h *hud) fill(dc uintptr, area rect, tint uint32) {
	brush, _, _ := createSolidBrush.Call(uintptr(tint))
	if brush == 0 {
		return
	}
	fillRect.Call(dc, uintptr(unsafe.Pointer(&area)), brush)
	deleteObject.Call(brush)
}

func drawText(dc uintptr, x, y int32, text string) {
	value, _ := syscall.UTF16FromString(text)
	textOut.Call(dc, uintptr(x), uintptr(y), uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)-1))
}
