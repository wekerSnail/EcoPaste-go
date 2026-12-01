package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// palette 是仿 Ant Design 默认主题的一组颜色。
type palette struct {
	dark          bool
	bg            ui.Color
	border        ui.Color
	text          ui.Color
	muted         ui.Color
	faint         ui.Color
	fill          ui.Color
	fillSecondary ui.Color
	hover         ui.Color
}

func antPalette(dark bool) palette {
	if dark {
		return palette{
			dark:          true,
			bg:            ui.Hex("#141414"),
			border:        ui.Hex("#303030"),
			text:          ui.Hex("#d9d9d9"),
			muted:         ui.Hex("#8c8c8c"),
			faint:         ui.Hex("#595959"),
			fill:          ui.RGBA(255, 255, 255, 0.06),
			fillSecondary: ui.RGBA(255, 255, 255, 0.08),
			hover:         ui.RGBA(255, 255, 255, 0.08),
		}
	}
	return palette{
		bg:            ui.Hex("#ffffff"),
		border:        ui.Hex("#f0f0f0"),
		text:          ui.Hex("#1f1f1f"),
		muted:         ui.Hex("#595959"),
		faint:         ui.Hex("#8c8c8c"),
		fill:          ui.RGBA(0, 0, 0, 0.04),
		fillSecondary: ui.RGBA(0, 0, 0, 0.06),
		hover:         ui.RGBA(0, 0, 0, 0.04),
	}
}

// isDark 解析设置的主题与系统外观。
func isDark(mode ThemeMode) bool {
	switch mode {
	case ThemeLight:
		return false
	case ThemeDark:
		return true
	default:
		if !mygo.App.IsReady() {
			return false
		}
		return mygo.Theme.IsDark()
	}
}

// buildTheme 返回与 Ant Design 视觉接近的 ui.Theme。
func buildTheme(mode ThemeMode) (*ui.Theme, palette) {
	dark := isDark(mode)
	p := antPalette(dark)
	var t *ui.Theme
	if dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	t.Background = p.bg
	t.Surface = ui.Hex("#f5f5f5")
	t.SurfaceHover = p.hover
	t.SurfacePressed = ui.Hex("#e6e6e6")
	if dark {
		t.Surface = ui.Hex("#1f1f1f")
		t.SurfaceHover = p.hover
		t.SurfacePressed = ui.Hex("#262626")
	}
	t.Border = p.border
	t.Text = p.text
	t.TextMuted = p.muted
	t.Accent = ui.Hex("#1677ff")
	t.AccentHover = ui.Hex("#4096ff")
	t.AccentPressed = ui.Hex("#0958d9")
	t.AccentText = ui.Hex("#ffffff")
	t.InactiveAccent = ui.Hex("#1677ff")
	t.Danger = ui.Hex("#ff4d4f")
	t.Warning = ui.Hex("#faad14")
	t.Success = ui.Hex("#52c41a")
	t.Selection = ui.RGBA(22, 119, 255, 0.25)
	t.Focus = ui.Hex("#1677ff")
	t.Radius = 6
	t.Spacing = 4
	t.FontSize = 14
	t.Scrollbar = ui.RGBA(0, 0, 0, 0.22)
	if dark {
		t.Scrollbar = ui.RGBA(255, 255, 255, 0.22)
	}
	t.ScrollbarWidth = 6
	return t, p
}

// applyTheme 把应用主题同步给 MyGo 原生外观与设置窗口。
func applyTheme(mode ThemeMode) {
	switch mode {
	case ThemeLight:
		mygo.Theme.SetSource(mygo.ThemeLight)
	case ThemeDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}
