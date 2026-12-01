//go:build windows

package main

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	oleaut32 = windows.NewLazySystemDLL("oleaut32.dll")

	procGetForeground            = user32.NewProc("GetForegroundWindow")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procGetGUIThreadInfo         = user32.NewProc("GetGUIThreadInfo")
	procCoInitializeEx           = ole32.NewProc("CoInitializeEx")
	procCoCreateInstance         = ole32.NewProc("CoCreateInstance")
	procSysFreeString            = oleaut32.NewProc("SysFreeString")

	clsidCUIAutomation = windows.GUID{Data1: 0xFF48DBA4, Data2: 0x60EF, Data3: 0x4201,
		Data4: [8]byte{0xAA, 0x87, 0x54, 0x10, 0x3E, 0xEF, 0x59, 0x4E}}
	iidIUIAutomation = windows.GUID{Data1: 0x30CBE57D, Data2: 0xD9D0, Data3: 0x452A,
		Data4: [8]byte{0xAB, 0x13, 0x7A, 0xC5, 0xAC, 0x48, 0x25, 0xEE}}
)

type rect struct{ l, t, r, b int32 }

type guiThreadInfo struct {
	cbSize        uint32
	flags         uint32
	hwndActive    uintptr
	hwndFocus     uintptr
	hwndCapture   uintptr
	hwndMenuOwner uintptr
	hwndMoveSize  uintptr
	hwndCaret     uintptr
	rcCaret       rect
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--watch" {
		deadline := time.Now().Add(90 * time.Second)
		for time.Now().Before(deadline) {
			fg, _, _ := procGetForeground.Call()
			if strings.HasPrefix(className(fg), "Chrome_WidgetWin") {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
	}

	fg, _, _ := procGetForeground.Call()
	var pid uint32
	tid, _, _ := procGetWindowThreadProcessID.Call(fg, uintptr(unsafe.Pointer(&pid)))
	fmt.Printf("foreground hwnd=%#x class=%q pid=%d thread=%d\n", fg, className(fg), pid, tid)

	var info guiThreadInfo
	info.cbSize = uint32(unsafe.Sizeof(info))
	ok, _, _ := procGetGUIThreadInfo.Call(tid, uintptr(unsafe.Pointer(&info)))
	fmt.Printf("guiThreadInfo ok=%v flags=%#x focus=%#x(%q) caret=%#x(%q)\n",
		ok != 0, info.flags, info.hwndFocus, className(info.hwndFocus), info.hwndCaret, className(info.hwndCaret))

	hr, _, _ := procCoInitializeEx.Call(0, 0) // MTA
	fmt.Printf("CoInitializeEx hr=%#x\n", hr)

	var uia uintptr
	hr, _, _ = procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, 1,
		uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&uia)))
	fmt.Printf("CoCreateInstance hr=%#x uia=%#x\n", hr, uia)
	if uia == 0 {
		os.Exit(1)
	}
	defer comCall(uia, 2)

	var el uintptr
	if len(os.Args) > 1 && os.Args[1] == "--sample" {
		last := ""
		deadline := time.Now().Add(120 * time.Second)
		for time.Now().Before(deadline) {
			fg, _, _ := procGetForeground.Call()
			line := fmt.Sprintf("%s | %q %q | %s", time.Now().Format("15:04:05"),
				className(fg), windowTitle(fg), dumpFocused(uia))
			if line != last {
				fmt.Println(line)
				last = line
			}
			time.Sleep(time.Second)
		}
		return
	}

	hr = comCall(uia, 8, uintptr(unsafe.Pointer(&el)))
	fmt.Printf("GetFocusedElement hr=%#x el=%#x\n", hr, el)
	if el == 0 {
		os.Exit(1)
	}
	defer comCall(el, 2)

	fmt.Printf("controlType=%d name=%q class=%q automationId=%q pid=%d\n",
		intProp(el, 21), bstrProp(el, 23), bstrProp(el, 30), bstrProp(el, 29), intProp(el, 20))
	fmt.Printf("isKeyboardFocusable=%v isEnabled=%v isPassword=%v\n",
		intProp(el, 27) != 0, intProp(el, 28) != 0, intProp(el, 35) != 0)
	fmt.Printf("hasTextPattern=%v hasValuePattern=%v\n",
		hasPattern(el, 10014), hasPattern(el, 10002))
}

func windowTitle(hwnd uintptr) string {
	var buf [256]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func dumpFocused(uia uintptr) string {
	var el uintptr
	if hr := comCall(uia, 8, uintptr(unsafe.Pointer(&el))); int32(hr) < 0 || el == 0 {
		return "GetFocusedElement failed"
	}
	defer comCall(el, 2)
	return fmt.Sprintf("type=%d autoId=%q name=%q class=%q text=%v value=%v",
		intProp(el, 21), bstrProp(el, 29), bstrProp(el, 23), bstrProp(el, 30),
		hasPattern(el, 10014), hasPattern(el, 10002))
}

func className(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [128]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func comCall(obj uintptr, index int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(ptrOf(obj))
	fn := *(*uintptr)(ptrOf(vtbl + uintptr(index)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func ptrOf(v uintptr) unsafe.Pointer {
	var p unsafe.Pointer
	*(*uintptr)(unsafe.Pointer(&p)) = v
	return p
}

func intProp(el uintptr, index int) int32 {
	var v int32
	comCall(el, index, uintptr(unsafe.Pointer(&v)))
	return v
}

func bstrProp(el uintptr, index int) string {
	var b uintptr
	if hr := comCall(el, index, uintptr(unsafe.Pointer(&b))); int32(hr) < 0 || b == 0 {
		return ""
	}
	defer procSysFreeString.Call(b)
	return windows.UTF16PtrToString((*uint16)(ptrOf(b)))
}

func hasPattern(el uintptr, patternID int) bool {
	var p uintptr
	hr := comCall(el, 16, uintptr(patternID), uintptr(unsafe.Pointer(&p)))
	if p != 0 {
		comCall(p, 2)
	}
	return int32(hr) >= 0 && p != 0
}
