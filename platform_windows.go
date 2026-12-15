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
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func platformName() string { return "windows" }

// skipPassthroughFormat 过滤无法经 HGLOBAL 安全往返的 OLE 格式，以及会改变
// 粘贴语义的文件元数据（复制/移动）。
func skipPassthroughFormat(f transfer.Format) bool {
	switch string(f) {
	case "Embed Source", "Object Descriptor", "Link Source", "Link Source Descriptor",
		"OwnerLink", "Ole Private Data", "OLE Private Data", "Preferred DropEffect":
		return true
	}
	return false
}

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

// setAutoStart 写入/删除开机启动注册表项。启动项带 --silent，登录后后台运行。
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
	want := `"` + exe + `" ` + silentFlag
	if cur, _, err := k.GetStringValue(autoRunValue); err == nil && cur == want {
		return nil
	}
	return k.SetStringValue(autoRunValue, want)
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

// ---------------------------------------------------------------- 剪贴板被动窗口钩子
//
// 与 EcoPaste 一致：剪贴板窗口在 Windows 上以不激活方式显示，避免打断文件
// 重命名等正在进行的编辑。窗口没有键盘焦点时，低级键盘钩子把按键交给应用
// 自己的回调处理：未接管时只有导航键会触发接管，接管后也只吞掉面板绑定的
// 按键，其余按键照常发给原来的窗口；点击窗口内升级为真焦点，点击窗口外
// 关闭窗口。

const (
	whMouseLL     = 14
	wmLButtonDown = 0x0201
	wmRButtonDown = 0x0204
	wmMButtonDown = 0x0207
	wmXButtonDown = 0x020B

	vkShift    = 0x10
	vkMenu     = 0x12
	vkTab      = 0x09
	vkReturn   = 0x0D
	vkEscape   = 0x1B
	vkSpace    = 0x20
	vkLeft     = 0x25
	vkUp       = 0x26
	vkRight    = 0x27
	vkDown     = 0x28
	vkHome     = 0x24
	vkEnd      = 0x23
	vkPageUp   = 0x21
	vkPageDown = 0x22
	vkBack     = 0x08
	vkDelete   = 0x2E
	vkInsert   = 0x2D
	vkCapsLock = 0x14
	vkLShift   = 0xA0
	vkRShift   = 0xA1
	vkLControl = 0xA2
	vkRControl = 0xA3
	vkLMenu    = 0xA4
	vkRMenu    = 0xA5
	vkF1       = 0x70
)

type point32 struct{ x, y int32 }

type winRect struct{ left, top, right, bottom int32 }

type msllHookStruct struct {
	pt          point32
	mouseData   uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr
}

var (
	procGetWindowRect   = user32.NewProc("GetWindowRect")
	procIsWindowVisible = user32.NewProc("IsWindowVisible")

	clipHooksOn  atomic.Bool
	clipTopHWND  atomic.Uintptr
	clipTakeover atomic.Bool

	clipHookMu       sync.Mutex
	clipHookThreadID uint32
	clipHookStarting bool

	clipHandlersMu sync.RWMutex
	clipHandlers   clipPassiveHandlers

	clipQuickMu     sync.RWMutex
	clipQuickFn     func(int)
	clipQuickPrefix atomic.Uint32

	clipConsumedMu sync.Mutex
	clipConsumed   = map[uint32]bool{}

	clipKeyCallback   = syscall.NewCallback(clipKeyboardHookProc)
	clipMouseCallback = syscall.NewCallback(clipMouseHookProc)
)

// setClipboardPassiveHooks 让不激活的剪贴板窗口仍可用键盘操作：键盘钩子按
// 需接管并把按键交给 h.Handle，鼠标钩子负责窗口内点击升级与窗口外关闭。
func setClipboardPassiveHooks(win *mygo.Window, h clipPassiveHandlers) {
	if win == nil || win.IsDestroyed() {
		return
	}
	top := win.NativeHandle()
	if top == 0 {
		return
	}
	clipTopHWND.Store(top)
	clipHandlersMu.Lock()
	clipHandlers = h
	clipHandlersMu.Unlock()
	clipTakeover.Store(false)
	clipHooksOn.Store(true)
	startClipboardHookLoop()
}

func clearClipboardPassiveHooks() {
	clipHooksOn.Store(false)
	clipTakeover.Store(false)
	clipHookMu.Lock()
	tid := clipHookThreadID
	clipHookMu.Unlock()
	if tid != 0 {
		procPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
	}
}

func clipPassiveHandler() clipPassiveHandlers {
	clipHandlersMu.RLock()
	defer clipHandlersMu.RUnlock()
	return clipHandlers
}

// setClipboardQuickPaste 注册“前缀修饰键 + 数字”的快捷粘贴通道：窗口未聚焦
// 时键盘钩子直接回调 fn，而不是伪造按键（窗口没有焦点时收不到修饰键状态）。
func setClipboardQuickPaste(fn func(int), prefix string) {
	clipQuickMu.Lock()
	clipQuickFn = fn
	clipQuickMu.Unlock()
	var vk uint32
	if mods, ok := parseModifierPrefix(prefix); ok {
		switch mods {
		case ui.Ctrl:
			vk = vkControl
		case ui.Alt:
			vk = vkMenu
		case ui.Shift:
			vk = vkShift
		case ui.Super:
			vk = vkLWin
		}
	}
	clipQuickPrefix.Store(vk)
}

func clipQuickPasteFunc() func(int) {
	clipQuickMu.RLock()
	defer clipQuickMu.RUnlock()
	return clipQuickFn
}

// quickPasteDigit 把数字键的虚拟键码映射为列表下标，0 键对应第 10 项。
func quickPasteDigit(vk uint32) int {
	switch {
	case vk >= 0x31 && vk <= 0x39:
		return int(vk - 0x31)
	case vk == 0x30:
		return 9
	}
	return -1
}

// clipQuickPasteKey 处理前缀修饰键 + 数字的按下与抬起，报告是否已消费。
func clipQuickPasteKey(msg, vk uint32) bool {
	index := quickPasteDigit(vk)
	if index < 0 {
		return false
	}
	fn := clipQuickPasteFunc()
	if fn == nil {
		return false
	}
	down := msg == wmKeyDown || msg == wmSysKeyDown
	up := msg == wmKeyUp || msg == wmSysKeyUp
	if !down && !up {
		return false
	}
	if down {
		prefix := clipQuickPrefix.Load()
		if prefix == 0 || !isAsyncKeyDown(uintptr(prefix)) {
			return false
		}
	}
	clipConsumedMu.Lock()
	repeat := clipConsumed[vk]
	if down {
		clipConsumed[vk] = true
	}
	used := clipConsumed[vk]
	if up {
		delete(clipConsumed, vk)
	}
	clipConsumedMu.Unlock()
	if down {
		// 按住数字只触发一次粘贴。
		if !repeat {
			go func() {
				mygo.RunOnMain(func() { fn(index) })
			}()
		}
		return true
	}
	return used
}

func startClipboardHookLoop() {
	clipHookMu.Lock()
	if clipHookThreadID != 0 || clipHookStarting {
		clipHookMu.Unlock()
		return
	}
	clipHookStarting = true
	clipHookMu.Unlock()
	go runClipboardHookLoop()
}

func runClipboardHookLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	keyHook, _, keyErr := procSetWindowsHookEx.Call(whKeyboardLL, clipKeyCallback, 0, 0)
	mouseHook, _, mouseErr := procSetWindowsHookEx.Call(whMouseLL, clipMouseCallback, 0, 0)
	if keyHook == 0 && mouseHook == 0 {
		log.Println("clipboard hooks: SetWindowsHookExW failed:", keyErr, mouseErr)
		clipHookMu.Lock()
		clipHookStarting = false
		clipHookMu.Unlock()
		return
	}
	tid, _, _ := procGetCurrentThreadID.Call()

	clipHookMu.Lock()
	clipHookStarting = false
	clipHookThreadID = uint32(tid)
	clipHookMu.Unlock()

	var msg [64]byte
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
	}
	if keyHook != 0 {
		procUnhookWindowsHookEx.Call(keyHook)
	}
	if mouseHook != 0 {
		procUnhookWindowsHookEx.Call(mouseHook)
	}

	clipHookMu.Lock()
	clipHookThreadID = 0
	clipHookMu.Unlock()
	clipConsumedMu.Lock()
	clear(clipConsumed)
	clipConsumedMu.Unlock()

	// 关闭与开启几乎同时发生时，保证最终状态仍是开启。
	if clipHooksOn.Load() {
		startClipboardHookLoop()
	}
}

// clipboardHookActive 表示钩子应当接管输入：窗口可见且未取得前台焦点。
func clipboardHookActive() bool {
	if !clipHooksOn.Load() {
		return false
	}
	top := clipTopHWND.Load()
	if top == 0 {
		return false
	}
	if v, _, _ := procIsWindowVisible.Call(top); v == 0 {
		return false
	}
	fg, _, _ := procGetForeground.Call()
	return fg != top
}

func clipKeyboardHookProc(code int32, wparam, lparam uintptr) uintptr {
	if code < 0 || lparam == 0 || !clipboardHookActive() {
		return callNextHook(code, wparam, lparam)
	}
	kbd := (*kbdLLHookStruct)(pointerFromUintptr(lparam))
	if kbd.flags&llkhfInjected != 0 {
		return callNextHook(code, wparam, lparam)
	}
	// 窗口未聚焦时也响应“前缀修饰键 + 数字”，并吞掉这次按键。
	if clipQuickPasteKey(uint32(wparam), kbd.vkCode) {
		return 1
	}

	switch uint32(wparam) {
	case wmKeyUp, wmSysKeyUp:
		clipConsumedMu.Lock()
		used := clipConsumed[kbd.vkCode]
		delete(clipConsumed, kbd.vkCode)
		clipConsumedMu.Unlock()
		if used {
			return 1
		}
		return callNextHook(code, wparam, lparam)
	case wmKeyDown, wmSysKeyDown:
	default:
		return callNextHook(code, wparam, lparam)
	}

	// Win 组合键留给系统；修饰键本身与无法识别的键不参与接管。
	if winKeyDown() {
		return callNextHook(code, wparam, lparam)
	}
	key, ok := clipKeyFromVK(kbd.vkCode)
	if !ok {
		return callNextHook(code, wparam, lparam)
	}
	h := clipPassiveHandler()
	if h.ShouldHandle == nil || h.Handle == nil {
		return callNextHook(code, wparam, lparam)
	}
	mods := clipModifiers()
	takeover := clipTakeover.Load()
	if !h.ShouldHandle(mods, key, takeover) {
		return callNextHook(code, wparam, lparam)
	}

	clipConsumedMu.Lock()
	repeat := clipConsumed[kbd.vkCode]
	clipConsumed[kbd.vkCode] = true
	clipConsumedMu.Unlock()

	if !takeover {
		clipTakeover.Store(true)
		if h.Takeover != nil {
			fn := h.Takeover
			go func() { mygo.RunOnMain(fn) }()
		}
	}
	// 按住空格只切换一次预览，其余按键的重复照常处理。
	if repeat && key == ui.KeySpace {
		return 1
	}
	handle := h.Handle
	go func() {
		mygo.RunOnMain(func() { handle(mods, key) })
	}()
	return 1
}

func clipMouseHookProc(code int32, wparam, lparam uintptr) uintptr {
	if code < 0 || lparam == 0 || !clipboardHookActive() {
		return callNextHook(code, wparam, lparam)
	}
	switch uint32(wparam) {
	case wmLButtonDown, wmRButtonDown, wmMButtonDown, wmXButtonDown:
	default:
		return callNextHook(code, wparam, lparam)
	}
	mi := (*msllHookStruct)(pointerFromUintptr(lparam))
	h := clipPassiveHandler()
	if pointInWindow(clipTopHWND.Load(), mi.pt.x, mi.pt.y) {
		// 点击面板：升级为真焦点，之后的按键由窗口自己处理。
		if h.InsideClick != nil {
			fn := h.InsideClick
			go func() { mygo.RunOnMain(fn) }()
		}
		return callNextHook(code, wparam, lparam)
	}
	if h.OutsideClick != nil {
		fn := h.OutsideClick
		go fn()
	}
	return callNextHook(code, wparam, lparam)
}

func isAsyncKeyDown(vk uintptr) bool {
	r, _, _ := procGetAsyncKeyState.Call(vk)
	return uint16(r)&0x8000 != 0
}

// clipModifiers 读取当前按住的修饰键。钩子线程自己读全局键盘状态，因此带
// 修饰键的面板快捷键在窗口没有焦点时同样可用。
func clipModifiers() ui.Modifiers {
	var mods ui.Modifiers
	if isAsyncKeyDown(vkControl) {
		mods |= ui.Ctrl
	}
	if isAsyncKeyDown(vkMenu) {
		mods |= ui.Alt
	}
	if isAsyncKeyDown(vkShift) {
		mods |= ui.Shift
	}
	return mods
}

// clipKeyFromVK 把虚拟键码映射为 MyGo 的按键。修饰键与无法识别的键返回
// false，按键照常发给原来的窗口。
func clipKeyFromVK(vk uint32) (ui.Key, bool) {
	switch vk {
	case vkLeft:
		return ui.KeyLeft, true
	case vkRight:
		return ui.KeyRight, true
	case vkUp:
		return ui.KeyUp, true
	case vkDown:
		return ui.KeyDown, true
	case vkHome:
		return ui.KeyHome, true
	case vkEnd:
		return ui.KeyEnd, true
	case vkPageUp:
		return ui.KeyPageUp, true
	case vkPageDown:
		return ui.KeyPageDown, true
	case vkReturn:
		return ui.KeyEnter, true
	case vkEscape:
		return ui.KeyEscape, true
	case vkTab:
		return ui.KeyTab, true
	case vkSpace:
		return ui.KeySpace, true
	case vkBack:
		return ui.KeyBackspace, true
	case vkDelete:
		return ui.KeyDelete, true
	case vkInsert:
		return ui.KeyInsert, true
	case 0xBD: // VK_OEM_MINUS
		return ui.KeyMinus, true
	case 0xBB: // VK_OEM_PLUS
		return ui.KeyEqual, true
	case 0xBC: // VK_OEM_COMMA
		return ui.KeyComma, true
	case 0xBE: // VK_OEM_PERIOD
		return ui.KeyPeriod, true
	case 0xBF: // VK_OEM_2
		return ui.KeySlash, true
	case 0xBA: // VK_OEM_1
		return ui.KeySemicolon, true
	case 0xDE: // VK_OEM_7
		return ui.KeyQuote, true
	case 0xDB: // VK_OEM_4
		return ui.KeyBracketLeft, true
	case 0xDD: // VK_OEM_6
		return ui.KeyBracketRight, true
	case 0xDC: // VK_OEM_5
		return ui.KeyBackslash, true
	case 0xC0: // VK_OEM_3
		return ui.KeyBackquote, true
	}
	if vk >= 'A' && vk <= 'Z' {
		return letterKeys[vk-'A'], true
	}
	if vk >= '0' && vk <= '9' {
		return digitKeys[vk-'0'], true
	}
	if vk >= vkF1 && vk < vkF1+12 {
		return functionKeys[vk-vkF1], true
	}
	return 0, false
}

func pointInWindow(hwnd uintptr, x, y int32) bool {
	var r winRect
	ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	if ok == 0 {
		return false
	}
	return x >= r.left && x < r.right && y >= r.top && y < r.bottom
}

// ---------------------------------------------------------------- 编辑状态识别

type guiThreadInfo struct {
	cbSize        uint32
	flags         uint32
	hwndActive    uintptr
	hwndFocus     uintptr
	hwndCapture   uintptr
	hwndMenuOwner uintptr
	hwndMoveSize  uintptr
	hwndCaret     uintptr
	rcCaret       winRect
}

const (
	guiCaretBlinking = 0x00000001

	coinitMultithreaded = 0x0
	clsctxInprocServer  = 0x1
	rpcChangedMode      = 0x80010106

	// UIA_EditControlTypeId：可编辑文本控件的 ControlType。
	uiaEditControlTypeID = 50004

	// COM vtable 下标：IUnknown 为 0-2，之后按接口声明顺序。
	uiaGetFocusedElement  = 8  // IUIAutomation::GetFocusedElement
	uiaCurrentControlType = 21 // IUIAutomationElement::get_CurrentControlType
	comReleaseIndex       = 2  // IUnknown::Release

	uiaQueryTimeout = 120 * time.Millisecond
)

var (
	procGetClassNameW    = user32.NewProc("GetClassNameW")
	procGetGUIThreadInfo = user32.NewProc("GetGUIThreadInfo")

	ole32                = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")

	clsidCUIAutomation = windows.GUID{Data1: 0xFF48DBA4, Data2: 0x60EF, Data3: 0x4201,
		Data4: [8]byte{0xAA, 0x87, 0x54, 0x10, 0x3E, 0xEF, 0x59, 0x4E}}
	iidIUIAutomation = windows.GUID{Data1: 0x30CBE57D, Data2: 0xD9D0, Data3: 0x452A,
		Data4: [8]byte{0xAB, 0x13, 0x7A, 0xC5, 0xAC, 0x48, 0x25, 0xEE}}

	uiaOnce     sync.Once
	uiaDisabled atomic.Bool
	uiaObject   uintptr
	uiaReqCh    = make(chan uiaRequest, 1)
)

type uiaRequest struct{ done chan bool }

// foregroundTextEditing 报告前台线程是否正在编辑文本：有闪烁光标即为编辑中，
// 覆盖资源管理器重命名、记事本、Word 等原生控件；个别控件不上报 caret 时，
// 焦点落在 Edit 控件上同样视为编辑。
func foregroundTextEditing() bool {
	fg, _, _ := procGetForeground.Call()
	if fg == 0 {
		return false
	}
	// 终端没有原生 caret，UIA 也只暴露文本控件；前台是终端即视为在输入。
	switch windowClass(fg) {
	case "ConsoleWindowClass", "CASCADIA_HOSTING_WINDOW_CLASS":
		return true
	}
	tid, _, _ := procGetWindowPID.Call(fg, 0)
	if tid == 0 {
		return false
	}
	var info guiThreadInfo
	info.cbSize = uint32(unsafe.Sizeof(info))
	if ok, _, _ := procGetGUIThreadInfo.Call(tid, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return false
	}
	if info.hwndCaret != 0 || info.flags&guiCaretBlinking != 0 {
		return true
	}
	return info.hwndFocus != 0 && info.hwndFocus != fg && windowClass(info.hwndFocus) == "Edit"
}

func windowClass(hwnd uintptr) string {
	var buf [128]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// foregroundUIAEditing 用 UI Automation 查询焦点元素是否为编辑控件，覆盖
// Electron/Chromium 等没有原生 caret 的应用。查询在专用线程进行，超时或
// 失败按“未编辑”处理，绝不阻塞界面。
func foregroundUIAEditing() bool {
	if uiaDisabled.Load() {
		return false
	}
	uiaOnce.Do(startUIAWorker)
	if uiaDisabled.Load() {
		return false
	}
	req := uiaRequest{done: make(chan bool, 1)}
	timer := time.NewTimer(uiaQueryTimeout)
	defer timer.Stop()
	select {
	case uiaReqCh <- req:
	case <-timer.C:
		return false
	}
	select {
	case r := <-req.done:
		return r
	case <-timer.C:
		return false
	}
}

func startUIAWorker() {
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if !uiaInit() {
			uiaDisabled.Store(true)
			return
		}
		for req := range uiaReqCh {
			req.done <- uiaFocusedIsEdit()
		}
	}()
}

func uiaInit() bool {
	hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
	if int32(hr) < 0 && uint32(hr) != rpcChangedMode {
		return false
	}
	var obj uintptr
	hr, _, _ = procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidCUIAutomation)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation)),
		uintptr(unsafe.Pointer(&obj)),
	)
	if int32(hr) < 0 || obj == 0 {
		return false
	}
	uiaObject = obj
	return true
}

// uiaFocusedIsEdit 判定焦点元素是否为可编辑控件。实测 Chromium 系应用的
// input/textarea/contenteditable 都暴露为 Edit，页面主体为 Document，
// 列表等为 Group，因此只认 Edit 即可区分“在输入”和“只是在浏览”。
func uiaFocusedIsEdit() bool {
	var el uintptr
	if hr := comCall(uiaObject, uiaGetFocusedElement, uintptr(unsafe.Pointer(&el))); int32(hr) < 0 || el == 0 {
		return false
	}
	defer comRelease(el)
	var ct int32
	if hr := comCall(el, uiaCurrentControlType, uintptr(unsafe.Pointer(&ct))); int32(hr) < 0 {
		return false
	}
	return ct == uiaEditControlTypeID
}

func comCall(obj uintptr, index int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(pointerFromUintptr(obj))
	fn := *(*uintptr)(pointerFromUintptr(vtbl + uintptr(index)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func comRelease(obj uintptr) {
	comCall(obj, comReleaseIndex) // IUnknown::Release
}
