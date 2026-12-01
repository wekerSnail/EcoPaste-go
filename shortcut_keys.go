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
