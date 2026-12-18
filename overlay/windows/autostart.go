//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	advapi32        = syscall.NewLazyDLL("advapi32.dll")
	regOpenKeyEx    = advapi32.NewProc("RegOpenKeyExW")
	regCreateKeyEx  = advapi32.NewProc("RegCreateKeyExW")
	regQueryValueEx = advapi32.NewProc("RegQueryValueExW")
	regSetValueEx   = advapi32.NewProc("RegSetValueExW")
	regDeleteValue  = advapi32.NewProc("RegDeleteValueW")
	regCloseKey     = advapi32.NewProc("RegCloseKey")
)

const (
	hkeyCurrentUser = uintptr(0x80000001)
	keyQueryValue   = 0x0001
	keySetValue     = 0x0002
	regSZ           = 1
	autoStartSubKey = `Software\Microsoft\Windows\CurrentVersion\Run`
	autoStartName   = "PixelScope"
)

func isAutoStartEnabled() bool {
	var key uintptr
	status, _, _ := regOpenKeyEx.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(wide(autoStartSubKey))),
		0,
		keyQueryValue,
		uintptr(unsafe.Pointer(&key)),
	)
	if status != 0 {
		return false
	}
	defer regCloseKey.Call(key)
	var dataType, size uint32
	status, _, _ = regQueryValueEx.Call(
		key,
		uintptr(unsafe.Pointer(wide(autoStartName))),
		0,
		uintptr(unsafe.Pointer(&dataType)),
		0,
		uintptr(unsafe.Pointer(&size)),
	)
	return status == 0 && dataType == regSZ && size > 2
}

func setAutoStart(enable bool) error {
	var key uintptr
	status, _, _ := regCreateKeyEx.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(wide(autoStartSubKey))),
		0, 0, 0,
		keySetValue,
		0,
		uintptr(unsafe.Pointer(&key)),
		0,
	)
	if status != 0 {
		return syscall.Errno(status)
	}
	defer regCloseKey.Call(key)

	if !enable {
		status, _, _ = regDeleteValue.Call(key, uintptr(unsafe.Pointer(wide(autoStartName))))
		if status == 0 || status == 2 { // ERROR_SUCCESS or ERROR_FILE_NOT_FOUND
			return nil
		}
		return syscall.Errno(status)
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd, err := syscall.UTF16FromString(`"` + exe + `"`)
	if err != nil {
		return err
	}
	status, _, _ = regSetValueEx.Call(
		key,
		uintptr(unsafe.Pointer(wide(autoStartName))),
		0,
		regSZ,
		uintptr(unsafe.Pointer(&cmd[0])),
		uintptr(len(cmd)*2),
	)
	if status != 0 {
		return syscall.Errno(status)
	}
	return nil
}
