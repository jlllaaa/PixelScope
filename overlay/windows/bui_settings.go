//go:build windows

package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const (
	buiChange = 1
	buiClick  = 2
	buiCancel = 3
)

type buiAPI struct {
	node, freeNode, add, setNum, getNum, setStr, getStr, setItems *syscall.Proc
	setColor, getColor, context, freeContext, host, theme         *syscall.Proc
	window, freeWindow, show, handle, callbacks                   *syscall.Proc
}

var settingsAPI buiAPI

func loadBUI() error {
	if settingsAPI.window != nil {
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	dll, err := syscall.LoadDLL(filepath.Join(filepath.Dir(executable), "bui_kit.dll"))
	if err != nil {
		return err
	}
	var b buiAPI
	for name, destination := range map[string]**syscall.Proc{
		"BK_node_new": &b.node, "BK_node_free": &b.freeNode, "BK_node_add": &b.add,
		"BK_set_num": &b.setNum, "BK_get_num": &b.getNum, "BK_set_str": &b.setStr,
		"BK_get_str": &b.getStr, "BK_set_strs": &b.setItems, "BK_set_color": &b.setColor,
		"BK_get_color": &b.getColor, "BK_context_new": &b.context, "BK_context_free": &b.freeContext,
		"BK_context_set_host": &b.host, "BK_set_theme": &b.theme, "BK_window_new": &b.window,
		"BK_window_free": &b.freeWindow, "BK_window_show": &b.show, "BK_window_handle": &b.handle,
		"BK_window_set_callbacks": &b.callbacks,
	} {
		proc, err := dll.FindProc(name)
		if err != nil {
			dll.Release()
			return err
		}
		*destination = proc
	}
	settingsAPI = b
	return nil
}

type settingsPanel struct {
	window, hwnd, context, root                                            uintptr
	format, digits, rgb, bold, tint, opacity, points, region, pass, hotkey uintptr
	bPoints, bRegion, autoStart, checkUpdate                               uintptr
	cancel, save, clearHotkey                                              uintptr
	original                                                               config
	wasVisible                                                             bool
}

// BKHost.emit has two trailing floating-point arguments. The host only needs the first four.
var settingsEmit = syscall.NewCallback(func(hwnd, node, kind, _ uintptr) uintptr {
	if kind == buiChange || kind == buiClick {
		postMessage.Call(hwnd, wmSettingsEvent, kind, node)
	}
	return 0
})

var settingsClose = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
	postMessage.Call(hwnd, wmSettingsEvent, buiCancel, 0)
	return 0
})

func textPtr(text string) *byte {
	value, _ := syscall.BytePtrFromString(text)
	return value
}

func buiNum(node uintptr, key string, value float64) {
	settingsAPI.setNum.Call(node, uintptr(unsafe.Pointer(textPtr(key))), uintptr(math.Float64bits(value)))
}

func buiValue(node uintptr) float64 {
	// On Windows x64 SyscallN exposes the XMM0 return value as its second result.
	_, bits, _ := settingsAPI.getNum.Call(node, uintptr(unsafe.Pointer(textPtr("value"))))
	return math.Float64frombits(uint64(bits))
}

func buiText(node uintptr, property, value string) {
	settingsAPI.setStr.Call(node, uintptr(unsafe.Pointer(textPtr(property))), uintptr(unsafe.Pointer(textPtr(value))))
}

func buiString(node uintptr) string {
	address, _, _ := settingsAPI.getStr.Call(node, uintptr(unsafe.Pointer(textPtr("value"))))
	if address == 0 {
		return ""
	}
	data := (*[128]byte)(unsafe.Pointer(address))
	for i, b := range data {
		if b == 0 {
			return string(data[:i])
		}
	}
	return ""
}

func buiNode(parent uintptr, kind, text string) uintptr {
	node, _, _ := settingsAPI.node.Call(uintptr(unsafe.Pointer(textPtr(kind))))
	if text != "" {
		buiText(node, "text", text)
	}
	if parent != 0 {
		settingsAPI.add.Call(parent, node, ^uintptr(0))
	}
	return node
}

func buiDropdown(parent uintptr, items []string, index int) uintptr {
	node := buiNode(parent, "dropdown", "")
	labels := make([]*byte, len(items))
	for i, item := range items {
		labels[i] = textPtr(item)
	}
	settingsAPI.setItems.Call(node, uintptr(unsafe.Pointer(textPtr("items"))), uintptr(unsafe.Pointer(&labels[0])), uintptr(len(labels)))
	buiNum(node, "value", float64(index))
	buiNum(node, "weight", 1)
	return node
}

func buiCheck(parent uintptr, title string, enabled bool) uintptr {
	row := buiRow(parent, "")
	buiNum(row, "weight", 0)
	buiNum(row, "spacing", 6)
	label := buiNode(row, "label", title)
	buiNum(label, "weight", 0)
	node := buiNode(row, "checkbox", "")
	buiNum(node, "weight", 0)
	if enabled {
		buiNum(node, "value", 1)
	}
	return node
}

func buiRow(parent uintptr, label string) uintptr {
	row := buiNode(parent, "row", "")
	buiNum(row, "spacing", 8)
	if label != "" {
		buiNode(row, "label", label)
	}
	return row
}

func buiGestureRow(parent uintptr, label string, items []string, index int, suffix string) uintptr {
	row := buiRow(parent, "")
	title := buiNode(row, "label", label)
	buiNum(title, "weight", 0.75)
	drop := buiDropdown(row, items, index)
	buiNum(drop, "weight", 1.25)
	tail := buiNode(row, "label", suffix)
	buiNum(tail, "weight", 0)
	return drop
}

var mouseKeys = [...]struct {
	name string
	mods int
}{{"Ctrl", 2}, {"Ctrl + Shift", 3}, {"Alt", 4}, {"Shift + Alt", 5}, {"Shift", 1}, {"Ctrl + Alt", 6}, {"Ctrl + Alt + Shift", 7}}

func newSettingsPanel(options config) *settingsPanel {
	s := &settingsPanel{original: options}
	s.root = buiNode(0, "column", "")
	buiNum(s.root, "padding", 14)
	buiNum(s.root, "spacing", 10)
	display := buiNode(s.root, "box", "")
	buiNum(display, "padding", 10)
	buiNum(display, "spacing", 7)
	buiNode(display, "label", "显示")
	formatsList := make([]string, len(formatChoices))
	selected := 0
	for i, mode := range formatChoices {
		formatsList[i] = formats[mode]
		if options.Mode == mode {
			selected = i
		}
	}
	s.format = buiDropdown(buiRow(display, "右侧数据"), formatsList, selected)
	s.rgb = buiCheck(display, "显示 RGB（含 Alpha）", options.ShowRGB)
	s.digits = buiDropdown(buiRow(display, "小数位数"), []string{"0 位", "1 位", "2 位", "3 位", "4 位", "5 位", "6 位"}, options.RGBDigits)
	row := buiRow(display, "文字颜色")
	s.tint = buiNode(row, "swatch", "")
	tint := [4]float32{float32(options.TextColor&255) / 255, float32(options.TextColor>>8&255) / 255, float32(options.TextColor>>16&255) / 255, 1}
	settingsAPI.setColor.Call(s.tint, uintptr(unsafe.Pointer(textPtr("color"))), uintptr(unsafe.Pointer(&tint[0])))
	buiNum(s.tint, "alpha", 0)
	s.bold = buiCheck(row, "文字加粗", options.TextBold)
	s.opacity = buiNode(display, "slider", "")
	buiText(s.opacity, "label", "底色不透明度")
	buiText(s.opacity, "suffix", "%")
	buiNum(s.opacity, "min", 0)
	buiNum(s.opacity, "max", 100)
	buiNum(s.opacity, "step", 1)
	buiNum(s.opacity, "precision", 0)
	buiNum(s.opacity, "value", float64(options.Opacity))

	input := buiNode(s.root, "box", "")
	buiNum(input, "padding", 10)
	buiNum(input, "spacing", 7)
	buiNode(input, "label", "取色与快捷键")
	mouse := make([]string, len(mouseKeys))
	pointIndex, regionIndex, bPointIndex, bRegionIndex := 5, 5, 3, 3
	for i, key := range mouseKeys {
		mouse[i] = key.name
		if key.mods == options.PointMods {
			pointIndex = i
		}
		if key.mods == options.RegionMods {
			regionIndex = i
		}
		if key.mods == options.BPointMods {
			bPointIndex = i
		}
		if key.mods == options.BRegionMods {
			bRegionIndex = i
		}
	}
	s.points = buiGestureRow(input, "固定 A 点", mouse, pointIndex, "+ 左键单击")
	s.region = buiGestureRow(input, "固定 A 区域", mouse, regionIndex, "+ 左键拖动")
	s.bPoints = buiGestureRow(input, "固定 B 点位置", mouse, bPointIndex, "+ 左键单击")
	s.bRegion = buiGestureRow(input, "固定 B 区域", mouse, bRegionIndex, "+ 左键拖动")
	s.pass = buiCheck(input, "取色手势同时传给当前软件", options.PassThrough)
	row = buiRow(input, "隐藏 / 显示")
	s.hotkey = buiNode(row, "hotkey", "")
	buiText(s.hotkey, "value", shortcutLabel(options.VisibilityKey))
	buiNum(s.hotkey, "weight", 1)
	s.clearHotkey = buiNode(row, "button", "清除")

	s.autoStart = buiCheck(input, "开机自动启动", isAutoStartEnabled())
	row = buiRow(input, "当前版本 v"+appVersion)
	s.checkUpdate = buiNode(row, "button", "检查更新")
	buiNum(s.checkUpdate, "weight", 0)

	row = buiRow(s.root, "")
	s.cancel = buiNode(row, "button", "取消")
	s.save = buiNode(row, "button", "保存")
	buiNum(s.cancel, "weight", 1)
	buiNum(s.save, "weight", 1)
	return s
}

func (h *hud) openSettings() {
	if h.settings != nil {
		setForeground.Call(h.settings.hwnd)
		return
	}
	if err := loadBUI(); err != nil {
		startupError("无法加载 BUI 设置组件。请将试用 ZIP 完整解压后再打开。", err)
		return
	}
	settingsAPI.theme.Call(uintptr(unsafe.Pointer(textPtr("dark"))))
	s := newSettingsPanel(h.options)
	s.wasVisible = h.visible
	s.context, _, _ = settingsAPI.context.Call(s.root)
	host := [8]uintptr{h.hwnd, 0, 0, 0, 0, 0, 0, settingsEmit}
	settingsAPI.host.Call(s.context, uintptr(unsafe.Pointer(&host[0])))
	s.window, _, _ = settingsAPI.window.Call(s.context, uintptr(unsafe.Pointer(textPtr("PixelScope 设置"))), 480, 596)
	if s.window == 0 {
		s.free()
		startupError("无法创建 BUI 设置窗口", nil)
		return
	}
	s.hwnd, _, _ = settingsAPI.handle.Call(s.window)
	if s.hwnd != 0 && h.icon != 0 {
		const wmSetIcon = 0x0080
		sendMessage.Call(s.hwnd, wmSetIcon, 0, h.icon) // ICON_SMALL
		sendMessage.Call(s.hwnd, wmSetIcon, 1, h.icon) // ICON_BIG
	}
	callbacks := [6]uintptr{h.hwnd, 0, settingsClose}
	settingsAPI.callbacks.Call(s.window, uintptr(unsafe.Pointer(&callbacks[0])))
	h.settings = s
	h.visible = true
	h.syncVisibility()
	settingsAPI.show.Call(s.window)
	setForeground.Call(s.hwnd)
}

func (s *settingsPanel) free() {
	if s.window != 0 {
		settingsAPI.freeWindow.Call(s.window)
	}
	settingsAPI.freeContext.Call(s.context)
	settingsAPI.freeNode.Call(s.root)
}

func (h *hud) settingsAt(pos point) bool {
	if h.settings == nil || h.settings.hwnd == 0 {
		return false
	}
	var bounds rect
	ok, _, _ := getWindowRect.Call(h.settings.hwnd, uintptr(unsafe.Pointer(&bounds)))
	return ok != 0 && bounds.contains(pos)
}

func (h *hud) overSettings() bool {
	if h.settings == nil {
		return false
	}
	pos, ok := cursor()
	return ok && h.settingsAt(pos)
}

var foregroundWindow = user32.NewProc("GetForegroundWindow")

func (h *hud) settingsFocused() bool {
	if h.settings == nil {
		return false
	}
	hwnd, _, _ := foregroundWindow.Call()
	return hwnd == h.settings.hwnd
}

func (s *settingsPanel) values(next config) (config, string) {
	next.Mode = formatChoices[min(len(formatChoices)-1, max(0, int(buiValue(s.format))))]
	next.RGBDigits = min(6, max(0, int(buiValue(s.digits))))
	next.ShowRGB = buiValue(s.rgb) != 0
	next.TextBold = buiValue(s.bold) != 0
	next.PassThrough = buiValue(s.pass) != 0
	next.Opacity = min(100, max(0, int(math.Round(buiValue(s.opacity)))))
	var tint [4]float32
	if ok, _, _ := settingsAPI.getColor.Call(s.tint, uintptr(unsafe.Pointer(textPtr("color"))), uintptr(unsafe.Pointer(&tint[0]))); ok != 0 {
		next.TextColor = color(byteValue(float64(tint[0])), byteValue(float64(tint[1])), byteValue(float64(tint[2])))
	}
	point := mouseKeys[min(len(mouseKeys)-1, max(0, int(buiValue(s.points))))].mods
	region := mouseKeys[min(len(mouseKeys)-1, max(0, int(buiValue(s.region))))].mods
	bPoint := mouseKeys[min(len(mouseKeys)-1, max(0, int(buiValue(s.bPoints))))].mods
	bRegion := mouseKeys[min(len(mouseKeys)-1, max(0, int(buiValue(s.bRegion))))].mods
	problem := ""
	if !modsConflict(point, region, bPoint, bRegion) {
		next.PointMods, next.RegionMods = point, region
		next.BPointMods, next.BRegionMods = bPoint, bRegion
	} else {
		problem = "固定 A 与固定 B 不能使用相同的修饰键。"
	}
	if shortcut, valid := parseShortcut(buiString(s.hotkey)); valid {
		next.VisibilityKey = shortcut
	} else if problem == "" {
		problem = "隐藏 / 显示支持字母、数字、方向键和功能键，可配合 Ctrl、Shift 或 Alt。"
	}
	return next, problem
}

func (h *hud) refreshSettings(next config) {
	boldChanged := h.options.TextBold != next.TextBold
	h.options = next
	if boldChanged {
		h.updateFont()
	}
	h.updateLayout()
	h.place()
	h.syncVisibility()
}

func (h *hud) handleSettingsEvent(kind, node uintptr) {
	s := h.settings
	if s == nil {
		return
	}
	switch {
	case kind == buiCancel || kind == buiClick && node == s.cancel:
		h.closeSettings(false)
	case kind == buiClick && node == s.save:
		h.closeSettings(true)
	case kind == buiClick && node == s.clearHotkey:
		buiText(s.hotkey, "value", "")
		next, _ := s.values(h.options)
		h.refreshSettings(next)
	case kind == buiClick && node == s.checkUpdate:
		go h.checkForUpdates(true)
	case kind == buiChange:
		next, _ := s.values(h.options)
		h.refreshSettings(next)
	}
}

func (h *hud) closeSettings(save bool) {
	s := h.settings
	if s == nil {
		return
	}
	next := h.savedOptions()
	if save {
		var problem string
		next, problem = s.values(h.options)
		if problem == "" {
			if err := next.save(); err != nil {
				problem = "无法保存设置：" + err.Error()
			} else if err := setAutoStart(buiValue(s.autoStart) != 0); err != nil {
				problem = "无法更新开机自启设置：" + err.Error()
			}
		}
		if problem != "" {
			messageBox.Call(s.hwnd, uintptr(unsafe.Pointer(wide(problem))), uintptr(unsafe.Pointer(wide("PixelScope 设置"))), 0x30)
			return
		}
	} else {
		h.visible = s.wasVisible
	}
	h.settings = nil
	s.free()
	h.refreshSettings(next)
}

func (h *hud) savedOptions() config {
	if h.settings == nil {
		return h.options
	}
	base := h.settings.original
	base.Position, base.Corner, base.Locked = h.options.Position, h.options.Corner, h.options.Locked
	return base
}

func (h *hud) persistOptions() {
	_ = h.savedOptions().save()
}

var otherHotkeys = map[string]uint16{
	"backspace": 0x08, "tab": 0x09, "return": 0x0d, "enter": 0x0d, "pause": 0x13,
	"space": 0x20, "spacebar": 0x20, "pageup": 0x21, "prior": 0x21, "pagedown": 0x22, "next": 0x22,
	"end": 0x23, "home": 0x24, "left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28,
	"insert": 0x2d, "delete": 0x2e,
}

func shortcutLabel(key uint16) string {
	if byte(key) == 0 {
		return ""
	}
	parts := []string{}
	for _, mod := range []struct {
		name string
		mask uint16
	}{{"Ctrl", 2}, {"Shift", 1}, {"Alt", 4}} {
		if (key>>8)&mod.mask != 0 {
			parts = append(parts, mod.name)
		}
	}
	code := byte(key)
	name := ""
	switch {
	case code >= 0x70 && code <= 0x87:
		name = fmt.Sprintf("F%d", code-0x6f)
	case code >= '0' && code <= '9', code >= 'A' && code <= 'Z':
		name = string(code)
	default:
		for label, value := range otherHotkeys {
			if value == uint16(code) {
				name = label
				break
			}
		}
	}
	if name == "" {
		return ""
	}
	return strings.Join(append(parts, name), "+")
}

func parseShortcut(text string) (uint16, bool) {
	text = strings.ToLower(text)
	text = strings.NewReplacer("+", " ", "page up", "pageup", "page down", "pagedown").Replace(text)
	parts := strings.Fields(text)
	if len(parts) == 0 {
		return 0, true
	}
	var mods uint16
	for _, part := range parts[:len(parts)-1] {
		switch part {
		case "ctrl", "control":
			mods |= 2
		case "shift":
			mods |= 1
		case "alt":
			mods |= 4
		default:
			return 0, false
		}
	}
	key := parts[len(parts)-1]
	if len(key) == 1 {
		c := strings.ToUpper(key)[0]
		if c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' {
			return mods<<8 | uint16(c), true
		}
	}
	if strings.HasPrefix(key, "f") {
		if index, err := strconv.Atoi(key[1:]); err == nil && index >= 1 && index <= 24 {
			return mods<<8 | uint16(0x6f+index), true
		}
	}
	code, ok := otherHotkeys[key]
	return mods<<8 | code, ok
}
