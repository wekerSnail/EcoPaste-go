package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// isModifierCode 判断按键本身是否只是修饰键。
func isModifierCode(code ui.KeyCode) bool {
	switch code {
	case ui.CodeShiftLeft, ui.CodeShiftRight,
		ui.CodeControlLeft, ui.CodeControlRight,
		ui.CodeAltLeft, ui.CodeAltRight,
		ui.CodeSuperLeft, ui.CodeSuperRight,
		ui.CodeCapsLock:
		return true
	}
	return false
}

// isFunctionKey 判断是否为功能键（允许不带修饰键单独绑定）。
func isFunctionKey(k ui.Key) bool {
	switch k {
	case ui.KeyF1, ui.KeyF2, ui.KeyF3, ui.KeyF4, ui.KeyF5, ui.KeyF6,
		ui.KeyF7, ui.KeyF8, ui.KeyF9, ui.KeyF10, ui.KeyF11, ui.KeyF12:
		return true
	}
	return false
}

// isPlainShortcutKey 判断面板快捷键里允许单独绑定（不带修饰键）的按键。
func isPlainShortcutKey(k ui.Key) bool {
	switch k {
	case ui.KeyEnter, ui.KeyEscape, ui.KeyUp, ui.KeyDown, ui.KeyLeft, ui.KeyRight,
		ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown:
		return true
	}
	return false
}

var (
	letterKeys = []ui.Key{ui.KeyA, ui.KeyB, ui.KeyC, ui.KeyD, ui.KeyE, ui.KeyF, ui.KeyG,
		ui.KeyH, ui.KeyI, ui.KeyJ, ui.KeyK, ui.KeyL, ui.KeyM, ui.KeyN, ui.KeyO, ui.KeyP,
		ui.KeyQ, ui.KeyR, ui.KeyS, ui.KeyT, ui.KeyU, ui.KeyV, ui.KeyW, ui.KeyX, ui.KeyY, ui.KeyZ}
	digitKeys    = []ui.Key{ui.Key0, ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	functionKeys = []ui.Key{ui.KeyF1, ui.KeyF2, ui.KeyF3, ui.KeyF4, ui.KeyF5, ui.KeyF6,
		ui.KeyF7, ui.KeyF8, ui.KeyF9, ui.KeyF10, ui.KeyF11, ui.KeyF12}
)

// acceleratorKey 把加速器里的按键名（acceleratorKeyName 的输出）还原为 ui.Key。
func acceleratorKey(name string) (ui.Key, bool) {
	if len(name) == 1 {
		c := name[0]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if c >= 'A' && c <= 'Z' {
			return letterKeys[c-'A'], true
		}
		if c >= '0' && c <= '9' {
			return digitKeys[c-'0'], true
		}
	}
	if len(name) >= 2 && (name[0] == 'F' || name[0] == 'f') {
		if n := functionKeyIndex(name[1:]); n >= 0 {
			return functionKeys[n], true
		}
	}
	switch name {
	case "-":
		return ui.KeyMinus, true
	case "=":
		return ui.KeyEqual, true
	case ",":
		return ui.KeyComma, true
	case ".":
		return ui.KeyPeriod, true
	case "/":
		return ui.KeySlash, true
	case ";":
		return ui.KeySemicolon, true
	case "'":
		return ui.KeyQuote, true
	case "[":
		return ui.KeyBracketLeft, true
	case "]":
		return ui.KeyBracketRight, true
	case "\\":
		return ui.KeyBackslash, true
	case "`":
		return ui.KeyBackquote, true
	}
	switch strings.ToLower(name) {
	case "enter", "return":
		return ui.KeyEnter, true
	case "escape", "esc":
		return ui.KeyEscape, true
	case "backspace":
		return ui.KeyBackspace, true
	case "tab":
		return ui.KeyTab, true
	case "space":
		return ui.KeySpace, true
	case "delete", "del":
		return ui.KeyDelete, true
	case "insert", "ins":
		return ui.KeyInsert, true
	case "home":
		return ui.KeyHome, true
	case "end":
		return ui.KeyEnd, true
	case "pageup":
		return ui.KeyPageUp, true
	case "pagedown":
		return ui.KeyPageDown, true
	case "left", "arrowleft":
		return ui.KeyLeft, true
	case "right", "arrowright":
		return ui.KeyRight, true
	case "up", "arrowup":
		return ui.KeyUp, true
	case "down", "arrowdown":
		return ui.KeyDown, true
	}
	return 0, false
}

func functionKeyIndex(s string) int {
	if s == "" || len(s) > 2 {
		return -1
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return -1
		}
		n = n*10 + int(r-'0')
	}
	if n < 1 || n > 12 {
		return -1
	}
	return n - 1
}

// parseAccelerator 解析 "Ctrl+Backspace" 这类加速器。
func parseAccelerator(value string) (ui.Modifiers, ui.Key, bool) {
	parts := strings.Split(strings.TrimSpace(value), "+")
	if len(parts) == 0 {
		return 0, 0, false
	}
	keyName := strings.TrimSpace(parts[len(parts)-1])
	if keyName == "" {
		return 0, 0, false
	}
	key, ok := acceleratorKey(keyName)
	if !ok {
		return 0, 0, false
	}
	var mods ui.Modifiers
	for _, raw := range parts[:len(parts)-1] {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "super", "cmd", "command", "win", "meta":
			mods |= ui.Super
		case "ctrl", "control":
			mods |= ui.Ctrl
		case "alt", "option":
			mods |= ui.Alt
		case "shift":
			mods |= ui.Shift
		default:
			return 0, 0, false
		}
	}
	return mods, key, true
}

// isPlainShortcut 报告 value 是否恰好是单独的这个按键（无修饰键）。
func isPlainShortcut(value string, key ui.Key) bool {
	mods, k, ok := parseAccelerator(value)
	return ok && mods == 0 && k == key
}

// modifierKeyName 把修饰键的物理键码映射成加速器里的修饰键名。
func modifierKeyName(code ui.KeyCode) (string, bool) {
	switch code {
	case ui.CodeControlLeft, ui.CodeControlRight:
		return "Ctrl", true
	case ui.CodeAltLeft, ui.CodeAltRight:
		return "Alt", true
	case ui.CodeShiftLeft, ui.CodeShiftRight:
		return "Shift", true
	case ui.CodeSuperLeft, ui.CodeSuperRight:
		return "Super", true
	}
	return "", false
}

// parseModifierPrefix 解析只含一个修饰键的前缀绑定，如 "Ctrl"。
func parseModifierPrefix(value string) (ui.Modifiers, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "ctrl", "control":
		return ui.Ctrl, true
	case "alt", "option":
		return ui.Alt, true
	case "shift":
		return ui.Shift, true
	case "super", "cmd", "command", "win", "meta":
		return ui.Super, true
	}
	return 0, false
}

// acceleratorKeyName 把录制到的按键转换成 MyGo 加速器里的键名。
func acceleratorKeyName(ev ui.InputEvent) (string, bool) {
	k := ev.PhysicalKey
	if k == ui.KeyUnknown {
		k = ev.Key
	}
	switch k {
	case ui.KeyA:
		return "A", true
	case ui.KeyB:
		return "B", true
	case ui.KeyC:
		return "C", true
	case ui.KeyD:
		return "D", true
	case ui.KeyE:
		return "E", true
	case ui.KeyF:
		return "F", true
	case ui.KeyG:
		return "G", true
	case ui.KeyH:
		return "H", true
	case ui.KeyI:
		return "I", true
	case ui.KeyJ:
		return "J", true
	case ui.KeyK:
		return "K", true
	case ui.KeyL:
		return "L", true
	case ui.KeyM:
		return "M", true
	case ui.KeyN:
		return "N", true
	case ui.KeyO:
		return "O", true
	case ui.KeyP:
		return "P", true
	case ui.KeyQ:
		return "Q", true
	case ui.KeyR:
		return "R", true
	case ui.KeyS:
		return "S", true
	case ui.KeyT:
		return "T", true
	case ui.KeyU:
		return "U", true
	case ui.KeyV:
		return "V", true
	case ui.KeyW:
		return "W", true
	case ui.KeyX:
		return "X", true
	case ui.KeyY:
		return "Y", true
	case ui.KeyZ:
		return "Z", true
	case ui.Key0:
		return "0", true
	case ui.Key1:
		return "1", true
	case ui.Key2:
		return "2", true
	case ui.Key3:
		return "3", true
	case ui.Key4:
		return "4", true
	case ui.Key5:
		return "5", true
	case ui.Key6:
		return "6", true
	case ui.Key7:
		return "7", true
	case ui.Key8:
		return "8", true
	case ui.Key9:
		return "9", true
	case ui.KeyF1:
		return "F1", true
	case ui.KeyF2:
		return "F2", true
	case ui.KeyF3:
		return "F3", true
	case ui.KeyF4:
		return "F4", true
	case ui.KeyF5:
		return "F5", true
	case ui.KeyF6:
		return "F6", true
	case ui.KeyF7:
		return "F7", true
	case ui.KeyF8:
		return "F8", true
	case ui.KeyF9:
		return "F9", true
	case ui.KeyF10:
		return "F10", true
	case ui.KeyF11:
		return "F11", true
	case ui.KeyF12:
		return "F12", true
	case ui.KeyEnter:
		return "Enter", true
	case ui.KeyEscape:
		return "Escape", true
	case ui.KeyBackspace:
		return "Backspace", true
	case ui.KeyTab:
		return "Tab", true
	case ui.KeySpace:
		return "Space", true
	case ui.KeyDelete:
		return "Delete", true
	case ui.KeyInsert:
		return "Insert", true
	case ui.KeyHome:
		return "Home", true
	case ui.KeyEnd:
		return "End", true
	case ui.KeyPageUp:
		return "PageUp", true
	case ui.KeyPageDown:
		return "PageDown", true
	case ui.KeyLeft:
		return "Left", true
	case ui.KeyRight:
		return "Right", true
	case ui.KeyUp:
		return "Up", true
	case ui.KeyDown:
		return "Down", true
	case ui.KeyMinus:
		return "-", true
	case ui.KeyEqual:
		return "=", true
	case ui.KeyComma:
		return ",", true
	case ui.KeyPeriod:
		return ".", true
	case ui.KeySlash:
		return "/", true
	case ui.KeySemicolon:
		return ";", true
	case ui.KeyQuote:
		return "'", true
	case ui.KeyBracketLeft:
		return "[", true
	case ui.KeyBracketRight:
		return "]", true
	case ui.KeyBackslash:
		return "\\", true
	case ui.KeyBackquote:
		return "`", true
	}
	return "", false
}

// formatShortcut 按 MyGo 加速器的规范顺序拼接修饰键与按键。
func formatShortcut(mods ui.Modifiers, key string) string {
	var parts []string
	if mods&ui.Super != 0 {
		parts = append(parts, "Super")
	}
	if mods&ui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	parts = append(parts, key)
	return strings.Join(parts, "+")
}
