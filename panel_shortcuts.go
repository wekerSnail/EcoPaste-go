package main

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
)

// panelRecordBase 是偏好设置里面板快捷键录制项的起始编号，避免与全局快捷键冲突。
const panelRecordBase = 100

// panelShortcutSpec 描述一个面板快捷键设置项。
type panelShortcutSpec struct {
	ID       int
	LabelKey string
	Get      func(PanelShortcuts) string
	Set      func(*PanelShortcuts, string)
	Range    bool // 形如 Ctrl+1..0 的按键族，占用了同一修饰键下的多个键
}

var panelShortcutSpecs = []panelShortcutSpec{
	{ID: panelRecordBase + 1, LabelKey: "shortcut.pasteSelected",
		Get: func(s PanelShortcuts) string { return s.PasteSelected },
		Set: func(s *PanelShortcuts, v string) { s.PasteSelected = v }},
	{ID: panelRecordBase + 2, LabelKey: "shortcut.pasteSelectedPlain",
		Get: func(s PanelShortcuts) string { return s.PasteSelectedPlain },
		Set: func(s *PanelShortcuts, v string) { s.PasteSelectedPlain = v }},
	{ID: panelRecordBase + 3, LabelKey: "shortcut.pasteNth", Range: true,
		Get: func(s PanelShortcuts) string { return s.PasteNth },
		Set: func(s *PanelShortcuts, v string) { s.PasteNth = v }},
	{ID: panelRecordBase + 4, LabelKey: "shortcut.copySelected",
		Get: func(s PanelShortcuts) string { return s.CopySelected },
		Set: func(s *PanelShortcuts, v string) { s.CopySelected = v }},
	{ID: panelRecordBase + 5, LabelKey: "shortcut.openSelected",
		Get: func(s PanelShortcuts) string { return s.OpenSelected },
		Set: func(s *PanelShortcuts, v string) { s.OpenSelected = v }},
	{ID: panelRecordBase + 6, LabelKey: "shortcut.noteSelected",
		Get: func(s PanelShortcuts) string { return s.NoteSelected },
		Set: func(s *PanelShortcuts, v string) { s.NoteSelected = v }},
	{ID: panelRecordBase + 7, LabelKey: "shortcut.favoriteSelected",
		Get: func(s PanelShortcuts) string { return s.FavoriteSelected },
		Set: func(s *PanelShortcuts, v string) { s.FavoriteSelected = v }},
	{ID: panelRecordBase + 8, LabelKey: "shortcut.pinSelected",
		Get: func(s PanelShortcuts) string { return s.PinSelected },
		Set: func(s *PanelShortcuts, v string) { s.PinSelected = v }},
	{ID: panelRecordBase + 9, LabelKey: "shortcut.deleteSelected",
		Get: func(s PanelShortcuts) string { return s.DeleteSelected },
		Set: func(s *PanelShortcuts, v string) { s.DeleteSelected = v }},
	{ID: panelRecordBase + 10, LabelKey: "shortcut.selectPrev",
		Get: func(s PanelShortcuts) string { return s.SelectPrev },
		Set: func(s *PanelShortcuts, v string) { s.SelectPrev = v }},
	{ID: panelRecordBase + 11, LabelKey: "shortcut.selectNext",
		Get: func(s PanelShortcuts) string { return s.SelectNext },
		Set: func(s *PanelShortcuts, v string) { s.SelectNext = v }},
	{ID: panelRecordBase + 12, LabelKey: "shortcut.focusSearch",
		Get: func(s PanelShortcuts) string { return s.FocusSearch },
		Set: func(s *PanelShortcuts, v string) { s.FocusSearch = v }},
	{ID: panelRecordBase + 13, LabelKey: "shortcut.toggleRange",
		Get: func(s PanelShortcuts) string { return s.ToggleRange },
		Set: func(s *PanelShortcuts, v string) { s.ToggleRange = v }},
	{ID: panelRecordBase + 14, LabelKey: "shortcut.categoryPrev",
		Get: func(s PanelShortcuts) string { return s.CategoryPrev },
		Set: func(s *PanelShortcuts, v string) { s.CategoryPrev = v }},
	{ID: panelRecordBase + 15, LabelKey: "shortcut.categoryNext",
		Get: func(s PanelShortcuts) string { return s.CategoryNext },
		Set: func(s *PanelShortcuts, v string) { s.CategoryNext = v }},
	{ID: panelRecordBase + 16, LabelKey: "shortcut.createGroup",
		Get: func(s PanelShortcuts) string { return s.CreateGroup },
		Set: func(s *PanelShortcuts, v string) { s.CreateGroup = v }},
	{ID: panelRecordBase + 17, LabelKey: "shortcut.pinWindow",
		Get: func(s PanelShortcuts) string { return s.PinWindow },
		Set: func(s *PanelShortcuts, v string) { s.PinWindow = v }},
	{ID: panelRecordBase + 18, LabelKey: "shortcut.showShortcuts",
		Get: func(s PanelShortcuts) string { return s.ShowShortcuts },
		Set: func(s *PanelShortcuts, v string) { s.ShowShortcuts = v }},
	{ID: panelRecordBase + 19, LabelKey: "shortcut.openPreference",
		Get: func(s PanelShortcuts) string { return s.OpenPreference },
		Set: func(s *PanelShortcuts, v string) { s.OpenPreference = v }},
	{ID: panelRecordBase + 20, LabelKey: "shortcut.closeWindow",
		Get: func(s PanelShortcuts) string { return s.CloseWindow },
		Set: func(s *PanelShortcuts, v string) { s.CloseWindow = v }},
}

func panelSpecByID(id int) *panelShortcutSpec {
	for i := range panelShortcutSpecs {
		if panelShortcutSpecs[i].ID == id {
			return &panelShortcutSpecs[i]
		}
	}
	return nil
}

// displayKeyName 把加速器里的键名换成适合展示的文案。
func displayKeyName(name string) string {
	switch name {
	case "Backspace":
		return "⌫"
	case "Escape":
		return "Esc"
	case "Up":
		return "↑"
	case "Down":
		return "↓"
	case "Left":
		return "←"
	case "Right":
		return "→"
	case "PageUp":
		return "PgUp"
	case "PageDown":
		return "PgDn"
	case "Delete":
		return "Del"
	case "Super":
		if runtime.GOOS == "darwin" {
			return "Cmd"
		}
		return "Win"
	}
	return name
}

// displayShortcutParts 把加速器拆成用于键帽展示的片段。
func displayShortcutParts(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	raw := strings.Split(value, "+")
	parts := make([]string, 0, len(raw))
	for _, p := range raw {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, displayKeyName(p))
		}
	}
	return parts
}

// modifierDisplayName 把单修饰键前缀换成展示用的名称。
func modifierDisplayName(value string) string {
	mods, ok := parseModifierPrefix(value)
	if !ok {
		return ""
	}
	switch mods {
	case ui.Ctrl:
		return displayKeyName("Ctrl")
	case ui.Alt:
		return displayKeyName("Alt")
	case ui.Shift:
		return displayKeyName("Shift")
	case ui.Super:
		return displayKeyName("Super")
	}
	return ""
}

// displayRangeParts 展示“修饰键 + 固定数字 1-0”的按键族。
func displayRangeParts(value string) []string {
	name := modifierDisplayName(value)
	if name == "" {
		return nil
	}
	return []string{name, "1-0"}
}

// displayShortcutText 把加速器拼成一行展示文案。
func displayShortcutText(value string) string {
	return strings.Join(displayShortcutParts(value), "+")
}

// shortcutVariants 把按键族展开为它占用的所有加速器，用于冲突检测。
func shortcutVariants(value string, isRange bool) []string {
	if value == "" || !isRange {
		return []string{value}
	}
	mods, ok := parseModifierPrefix(value)
	if !ok {
		return []string{value}
	}
	variants := make([]string, 0, 10)
	for _, d := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "0"} {
		variants = append(variants, formatShortcut(mods, d))
	}
	return variants
}

// shortcutMatches 报告当前帧是否按下了 value 绑定的按键。
func shortcutMatches(c *ui.Context, value string) bool {
	mods, key, ok := parseAccelerator(value)
	return ok && c.Shortcut(mods, key)
}
