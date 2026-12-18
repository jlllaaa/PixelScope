package main

import (
	"fmt"
	"math"
)

type rgb [3]float64

type colorSample struct {
	rgb   rgb
	valid bool
	area  rect
}

type rect struct{ left, top, right, bottom int32 }
type point struct{ x, y int32 }

func (a rect) width() int32  { return a.right - a.left }
func (a rect) height() int32 { return a.bottom - a.top }
func (a rect) contains(p point) bool {
	return p.x >= a.left && p.x < a.right && p.y >= a.top && p.y < a.bottom
}

func (a rect) intersect(b rect) rect {
	return rect{max(a.left, b.left), max(a.top, b.top), min(a.right, b.right), min(a.bottom, b.bottom)}
}

func (a rect) empty() bool { return a.width() <= 0 || a.height() <= 0 }

func selection(a, b point) rect {
	return rect{min(a.x, b.x), min(a.y, b.y), max(a.x, b.x) + 1, max(a.y, b.y) + 1}
}

func color(r, g, b uint32) uint32 { return r | g<<8 | b<<16 }

func fromPixel(pixel uint32) rgb {
	return rgb{float64(pixel&255) / 255, float64(pixel>>8&255) / 255, float64(pixel>>16&255) / 255}
}

func byteValue(component float64) uint32 {
	return uint32(math.Round(min(1, max(0, component)) * 255))
}

func (c rgb) pixel() uint32 { return color(byteValue(c[0]), byteValue(c[1]), byteValue(c[2])) }

type displayMode int

const (
	modeHSVL displayMode = iota
	modeRGBA
	modeBytes
	modeHex
	modeLog
	modeSpotmeter
	modeNone
	modeHSV
)

var formats = [...]string{"HSVL", "RGBA", "8-bit", "8-bit Hex", "Log", "Spotmeter", "隐藏右侧数据", "HSV"}
var formatChoices = [...]displayMode{modeHSV, modeHSVL, modeRGBA, modeBytes, modeHex, modeLog, modeSpotmeter, modeNone}

func (mode displayMode) valid() bool { return mode >= 0 && int(mode) < len(formats) }

func (c rgb) luma() float64 { return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2] }

func (c rgb) hsvl() [4]float64 {
	r, g, b := c[0], c[1], c[2]
	maximum, minimum := max(r, g, b), min(r, g, b)
	span := maximum - minimum
	result := [4]float64{0, 0, maximum, c.luma()}
	if span == 0 {
		return result
	}
	switch maximum {
	case r:
		result[0] = 60 * math.Mod((g-b)/span+6, 6)
	case g:
		result[0] = 60 * ((b-r)/span + 2)
	default:
		result[0] = 60 * ((r-g)/span + 4)
	}
	result[1] = span / maximum
	return result
}

func (c rgb) linearLuma() float64 {
	for index, v := range c {
		if v <= 0.04045 {
			c[index] = v / 12.92
		} else {
			c[index] = math.Pow((v+0.055)/1.055, 2.4)
		}
	}
	return c.luma()
}

func (c rgb) subtract(a rgb) rgb {
	return rgb{c[0] - a[0], c[1] - a[1], c[2] - a[2]}
}

func (c rgb) component(mode displayMode, index, digits int) string {
	// Desktop capture samples the composited screen, whose effective alpha is 1.
	value := 1.0
	if index < 3 {
		value = c[index]
	}
	switch mode {
	case modeBytes:
		return fmt.Sprintf("%d", byteValue(value))
	case modeLog:
		return fmt.Sprintf("%.3f", math.Log10(max(value, 1.0/255)))
	default:
		return fmt.Sprintf("%.*f", digits, value)
	}
}

func (c rgb) hex() string {
	return fmt.Sprintf("#%02X%02X%02X", byteValue(c[0]), byteValue(c[1]), byteValue(c[2]))
}

func (c rgb) displayHSV(includeLuma bool, digits int) string {
	f := c.hsvl()
	text := fmt.Sprintf("H %4.0f  S %5.2f  V %.*f", math.Mod(math.Round(f[0]), 360), f[1], digits, f[2])
	if includeLuma {
		text += fmt.Sprintf("  L %.*f", digits, f[3])
	}
	return text
}

func (c rgb) deltaHSV(reference rgb, includeLuma bool) string {
	f, a := c.hsvl(), reference.hsvl()
	hue := math.Mod(f[0]-a[0]+540, 360) - 180
	hueLabel := fmt.Sprintf("%+.0f", hue)
	if f[1] == 0 || a[1] == 0 {
		hueLabel = "—"
	}
	text := fmt.Sprintf("H %4s  S %+5.2f  V %+5.2f", hueLabel, f[1]-a[1], f[2]-a[2])
	if includeLuma {
		text += fmt.Sprintf("  L %+.5f", f[3]-a[3])
	}
	return text
}

func (c rgb) displaySpot(digits int) string {
	y := c.linearLuma()
	if y == 0 {
		return fmt.Sprintf("Y: %.*f    EV: −∞", digits, y)
	}
	return fmt.Sprintf("Y: %.*f    EV: %+.2f", digits, y, math.Log2(y/0.18))
}

func deltaComponents(mode displayMode, a, b rgb, index int) string {
	if index == 3 {
		if mode == modeRGBA {
			return "0.00000"
		}
		return "0"
	}
	switch mode {
	case modeBytes, modeHex:
		return fmt.Sprintf("%+d", int(byteValue(b[index]))-int(byteValue(a[index])))
	case modeLog:
		return fmt.Sprintf("%+.3f", math.Log10(max(b[index], 1.0/255))-math.Log10(max(a[index], 1.0/255)))
	default:
		return fmt.Sprintf("%+.5f", b[index]-a[index])
	}
}
