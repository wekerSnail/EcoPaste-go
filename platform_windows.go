//go:build windows

package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func platformName() string { return "windows" }

var (
	kernel32          = windows.NewLazySystemDLL("kernel32.dll")
	user32            = windows.NewLazySystemDLL("user32.dll")
	procGetUILanguage = kernel32.NewProc("GetUserDefaultUILanguage")
	procGetForeground = user32.NewProc("GetForegroundWindow")
	procGetWindowPID  = user32.NewProc("GetWindowThreadProcessId")
	procSendInput     = user32.NewProc("SendInput")
	procQueryFullPath = kernel32.NewProc("QueryFullProcessImageNameW")
	procOpenProcess   = kernel32.NewProc("OpenProcess")
	procCloseHandle   = kernel32.NewProc("CloseHandle")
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
	inputKeyboard = 1
	keyeventKeyUp = 0x0002
	vkControl     = 0x11
	vkV           = 0x56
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
const autoRunValue = "EcoPaste Go"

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

// ---------------------------------------------------------------- Win+V 接管

const (
	whKeyboardLL  = 13
	wmKeyDown     = 0x0100
	wmKeyUp       = 0x0101
	wmSysKeyDown  = 0x0104
	wmSysKeyUp    = 0x0105
	wmQuit        = 0x0012
	llkhfInjected = 0x10
	vkLWin        = 0x5B
	vkRWin        = 0x5C
	vkDummy       = 0xE8 // 未分配虚拟键，用于打断“Win 单击”语义
)

type kbdLLHookStruct struct {
	vkCode      uint32
	scanCode    uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr
}

var (
	procSetWindowsHookEx    = user32.NewProc("SetWindowsHookExW")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procPostThreadMessageW  = user32.NewProc("PostThreadMessageW")
	procGetAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
	procGetCurrentThreadID  = kernel32.NewProc("GetCurrentThreadId")

	winVEnabled  atomic.Bool
	winVConsumed atomic.Bool

	winVHookMu     sync.Mutex
	winVThreadID   uint32
	winVToggleMu   sync.RWMutex
	winVToggleFunc func()
	winVCallback   = syscall.NewCallback(winVHookProc)
)

// setWinVHook 按设置启停 Win+V 接管；仅 Windows。
func setWinVHook(enabled bool, toggle func()) {
	winVToggleMu.Lock()
	winVToggleFunc = toggle
	winVToggleMu.Unlock()

	winVEnabled.Store(enabled)
	if !enabled {
		winVHookMu.Lock()
		tid := winVThreadID
		winVHookMu.Unlock()
		if tid != 0 {
			procPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
		}
		return
	}

	winVHookMu.Lock()
	exists := winVThreadID != 0
	winVHookMu.Unlock()
	if !exists {
		go runWinVHookLoop()
	}
}

func runWinVHookLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hmod := uintptr(0)
	hook, _, err := procSetWindowsHookEx.Call(whKeyboardLL, winVCallback, hmod, 0)
	if hook == 0 {
		log.Println("win+v hook: SetWindowsHookExW failed:", err)
		return
	}
	tid, _, _ := procGetCurrentThreadID.Call()

	winVHookMu.Lock()
	winVThreadID = uint32(tid)
	winVHookMu.Unlock()

	var msg [64]byte
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
	}
	procUnhookWindowsHookEx.Call(hook)

	winVHookMu.Lock()
	winVThreadID = 0
	winVHookMu.Unlock()
	winVConsumed.Store(false)

	// 关闭与开启几乎同时发生时，保证最终状态仍是开启。
	if winVEnabled.Load() {
		setWinVHook(true, currentWinVToggle())
	}
}

func currentWinVToggle() func() {
	winVToggleMu.RLock()
	defer winVToggleMu.RUnlock()
	return winVToggleFunc
}

func winVHookProc(code int32, wparam, lparam uintptr) uintptr {
	if code < 0 || !winVEnabled.Load() {
		return callNextHook(code, wparam, lparam)
	}
	if lparam == 0 {
		return callNextHook(code, wparam, lparam)
	}
	kbd := (*kbdLLHookStruct)(pointerFromUintptr(lparam))
	if kbd.flags&llkhfInjected != 0 || kbd.vkCode != vkV {
		return callNextHook(code, wparam, lparam)
	}

	msg := uint32(wparam)
	switch msg {
	case wmKeyDown, wmSysKeyDown:
		if !winKeyDown() {
			return callNextHook(code, wparam, lparam)
		}
		// 按住 V 会持续重复 keydown，只在首次触发窗口切换。
		if winVConsumed.Swap(true) {
			return 1
		}
		suppressStartMenu()
		if fn := currentWinVToggle(); fn != nil {
			go func() {
				mygo.RunOnMain(fn)
			}()
		}
		return 1
	case wmKeyUp, wmSysKeyUp:
		if winVConsumed.Swap(false) {
			return 1
		}
	}
	return callNextHook(code, wparam, lparam)
}

func callNextHook(code int32, wparam, lparam uintptr) uintptr {
	r, _, _ := procCallNextHookEx.Call(0, uintptr(code), wparam, lparam)
	return r
}

// pointerFromUintptr 还原系统回调参数里的指针；用中转变量避免 vet 的
// uintptr→unsafe.Pointer 直接转换告警。
func pointerFromUintptr(v uintptr) unsafe.Pointer {
	var p unsafe.Pointer
	*(*uintptr)(unsafe.Pointer(&p)) = v
	return p
}

func winKeyDown() bool {
	l, _, _ := procGetAsyncKeyState.Call(vkLWin)
	if uint16(l)&0x8000 != 0 {
		return true
	}
	r, _, _ := procGetAsyncKeyState.Call(vkRWin)
	return uint16(r)&0x8000 != 0
}

// suppressStartMenu 注入一次占位键，避免系统在 Win 抬起时弹出开始菜单。
func suppressStartMenu() {
	inputs := []input{
		{typ: inputKeyboard, ki: keybdInput{wVk: vkDummy}},
		{typ: inputKeyboard, ki: keybdInput{wVk: vkDummy, dwFlags: keyeventKeyUp}},
	}
	procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
}
