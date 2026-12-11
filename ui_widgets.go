package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// iconButton 画一个 24x24 的幽灵图标按钮；selected 时用主题色填充。
func iconButton(c *ui.Context, icon *ui.SVG, tooltip string, selected bool) ui.Element {
	t := c.Theme()
	b := ui.Row(c).Size(24, 24).Radius(6).AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer)
	b.Label(tooltip)
	if selected {
		b.Background(t.Accent)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Tooltip(tooltip)
	b.Children(func() {
		ic := ui.Icon(c, icon).FontSize(14)
		if selected {
			ic.TextColor(t.AccentText)
		} else {
			ic.TextColor(t.TextMuted)
		}
	})
	return b
}

// actionButton 画卡片 hover 时出现的小按钮。
func actionButton(c *ui.Context, icon *ui.SVG, tooltip string, danger bool) ui.Element {
	t := c.Theme()
	b := ui.Row(c).Size(20, 20).Radius(4).AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer)
	b.Label(tooltip)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Tooltip(tooltip)
	b.Children(func() {
		color := t.TextMuted
		if danger {
			color = t.Danger
		}
		ui.Icon(c, icon).FontSize(13).TextColor(color)
	})
	return b
}

// separator 是分组栏里的竖线。
func separator(c *ui.Context) {
	ui.Box(c).Width(1).Height(16).Background(c.Theme().Border).Margin(4, 0)
}

// keyBadge 是展示单个按键的键帽。
func keyBadge(c *ui.Context, label string) {
	t := c.Theme()
	ui.Box(c).Padding(3, 7).Radius(4).Background(t.SurfaceHover).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
}

// shortcutRow 是快捷键帮助里的一行。
func shortcutRow(c *ui.Context, label string, keys ...string) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Padding(2, 0).Children(func() {
		ui.Text(c, label).FontSize(12).Grow(1).SingleLine()
		for _, k := range keys {
			keyBadge(c, k)
		}
	})
}

// modalCard 在遮罩上画一个居中的卡片。
func modalCard(c *ui.Context, width float32, build func()) {
	t := c.Theme()
	ui.Column(c).
		Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Background(ui.RGBA(0, 0, 0, 0.35)).
		ZIndex(1000).
		Justify(ui.Center).AlignItems(ui.Center).
		Children(func() {
			ui.Column(c).Width(width).Padding(16).Gap(12).Radius(10).
				Background(t.Background).Border(1, t.Border).
				Shadow(0, 8, 28, 0, ui.RGBA(0, 0, 0, 0.24)).
				Children(build)
		})
}

// sectionTitle 是设置页里的分组标题。
func sectionTitle(c *ui.Context, title string) {
	t := c.Theme()
	ui.Text(c, title).FontSize(14).Bold().Padding(0, 0, 2, 0)
	_ = t
}

// settingRow 是设置页里的一行：标题、描述与右侧控件。
func settingRow(c *ui.Context, title, desc string, control func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().Padding(12, 0).AlignItems(ui.Center).Gap(16).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(14).SingleLine()
			if desc != "" {
				ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted).SingleLine()
			}
		})
		control()
	})
	ui.Box(c).FillWidth().Height(1).Background(t.Border)
}

// formatBytes 把字节数格式化为 B / KB / MB / GB。
func formatBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/1024/1024)
	default:
		return fmt.Sprintf("%.2f GB", float64(n)/1024/1024/1024)
	}
}

// statRow 是存储明细的一行：标题 + 补充说明，右侧数值（value 为空则不画）。
func statRow(c *ui.Context, title, desc, value string) {
	t := c.Theme()
	settingRow(c, title, desc, func() {
		if value != "" {
			ui.Text(c, value).FontSize(13).TextColor(t.TextMuted).SingleLine()
		}
	})
}

// storagePalette 是存储分布环形图的配色，顺序与物理占用图例一致。
var storagePalette = []ui.Color{ui.Hex("#3b82f6"), ui.Hex("#f59e0b"), ui.Hex("#10b981"), ui.Hex("#94a3b8")}

// itemTypeLabel 返回条目类型的本地化名称。
func itemTypeLabel(a *App, it *Item) string {
	key := string(it.Kind)
	if it.SubKind != "" {
		key = string(it.SubKind)
	}
	return a.t("types." + key)
}
