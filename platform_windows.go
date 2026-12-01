//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func platformName() string { return "windows" }

var (
	kernel32            = windows.NewLazySystemDLL("kernel32.dll")
	user32              = windows.NewLazySystemDLL("user32.dll")
	procGetUILanguage   = kernel32.NewProc("GetUserDefaultUILanguage")
	procGetForeground   = user32.NewProc("GetForegroundWindow")
	procGetWindowPID    = user32.NewProc("GetWindowThreadProcessId")
	procSendInput       = user32.NewProc("SendInput")
	procQueryFullPath   = kernel32.NewProc("QueryFullProcessImageNameW")
	procOpenProcess     = kernel32.NewProc("OpenProcess")
	procCloseHandle     = kernel32.NewProc("CloseHandle")
)

func windowsUILanguage() string {
	r, _, _ := procGetUILanguage.Call()
	// LANGID 低 10 位是主语言；0x04 为中文。
	if uint32(r)&0x3ff == 0x04 {
		return "zh-CN"
	}
	return "en-US"
}

// foregroundApp 返回当前前台窗口所属应用的名称与可执行文件路径。
func foregroundApp() (name, path string) {
	hwnd, _, _ := procGetForeground.Call()
	if hwnd == 0 {
		return "", ""
	}
	var pid uint32
	procGetWindowPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return "", ""
	}
	const processQueryLimitedInformation = 0x1000
	h, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return "", ""
	}
	defer procCloseHandle.Call(h)
	buf := make([]uint16, 32768)
	size := uint32(len(buf))
	r, _, _ := procQueryFullPath.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 {
		return "", ""
	}
	path = windows.UTF16ToString(buf[:size])
	base := filepath.Base(path)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	return base, path
}

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type input struct {
	typ  uint32
	pad0 uint32
	ki   keybdInput
	pad  [4]byte
}

const (
	inputKeyboard  = 1
	keyeventKeyUp  = 0x0002
	vkControl      = 0x11
	vkV            = 0x56
)

// sendPasteKeystroke 模拟按下 Ctrl+V（macOS 上为 Command+V）。
func sendPasteKeystroke() {
	inputs := []input{
		{typ: inputKeyboard, ki: keybdInput{wVk: vkControl}},
		{typ: inputKeyboard, ki: keybdInput{wVk: vkV}},
	}
	procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
	time.Sleep(20 * time.Millisecond)
	inputs = []input{
		{typ: inputKeyboard, ki: keybdInput{wVk: vkV, dwFlags: keyeventKeyUp}},
		{typ: inputKeyboard, ki: keybdInput{wVk: vkControl, dwFlags: keyeventKeyUp}},
	}
	procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
}

const autoRunKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const autoRunValue = "EcoPaste"

// setAutoStart 写入/删除开机启动注册表项。
func setAutoStart(enabled bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, autoRunKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enabled {
		return k.DeleteValue(autoRunValue)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(autoRunValue, `"`+exe+`"`)
}

// isAutoStart 查询注册表中的开机启动状态。
func isAutoStart() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, autoRunKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(autoRunValue)
	return err == nil
}

// hideConsoleWindow 在双击 exe 启动时隐藏控制台窗口。
func hideConsoleWindow() {
	k := kernel32.NewProc("GetConsoleWindow")
	hwnd, _, _ := k.Call()
	if hwnd != 0 {
		user32.NewProc("ShowWindow").Call(hwnd, 0)
	}
}

var _ = syscall.Handle(0)
