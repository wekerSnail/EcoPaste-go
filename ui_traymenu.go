package main

import (
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	trayMenuWidth   = 224
	trayMenuItemH   = 32
	trayMenuSepH    = 9
	trayMenuPadding = 6
)

// trayMenuEntry 是托盘菜单里的一项；separator 为真时忽略其余字段。
type trayMenuEntry struct {
	label       string
	accelerator string
	separator   bool
	disabled    bool
	action      func()
}

// TrayMenuUI 是托盘右键菜单的自绘界面。
// 用独立窗口代替系统原生菜单，避免 TrackPopupMenuEx 模态循环阻塞其他界面，
// 并在窗口失焦（点击别处）时自动关闭。
type TrayMenuUI struct {
	app     *App
	entries []trayMenuEntry
	chosen  int
}

func newTrayMenuUI(a *App) *TrayMenuUI {
	return &TrayMenuUI{app: a, chosen: -1}
}

// prepare 按当前语言与监听状态重建菜单项。
func (u *TrayMenuUI) prepare() {
	s := u.app.settings.Get()
	pauseLabel := u.app.t("tray.pause")
	if u.app.clip.Paused() {
		pauseLabel = u.app.t("tray.resume")
	}
	u.entries = []trayMenuEntry{
		{label: u.app.t("tray.openClipboard"), accelerator: s.Shortcuts.OpenClipboard, action: u.app.showClipboard},
		{label: u.app.t("settings"), accelerator: s.Shortcuts.OpenPreference, action: u.app.showPreferences},
		{separator: true},
		{label: pauseLabel, action: func() { u.app.clip.SetPaused(!u.app.clip.Paused()) }},
		{label: u.app.t("tray.openSource"), action: func() { _ = mygo.Shell.OpenExternal(projectURL) }},
		{label: fmt.Sprintf("%s v%s", u.app.t("tray.version"), u.app.version), disabled: true},
		{separator: true},
		{label: u.app.t("tray.relaunch"), action: u.app.relaunch},
		{label: u.app.t("tray.exit"), action: u.app.quit},
	}
	u.chosen = -1
}

// trayMenuHeight 返回菜单窗口所需高度。
func trayMenuHeight(entries []trayMenuEntry) int {
	h := trayMenuPadding * 2
	for _, e := range entries {
		if e.separator {
			h += trayMenuSepH
			continue
		}
		h += trayMenuItemH
	}
	return h
}

func (u *TrayMenuUI) view(c *ui.Context) {
	t, p := u.app.theme()
	c.SetTheme(t)

	if c.Shortcut(0, ui.KeyEscape) {
		u.app.hideTrayMenu()
		return
	}

	root := ui.Column(c).Fill().Padding(trayMenuPadding).
		Background(t.Background).Radius(10).Border(1, t.Border).Clip()
	root.Children(func() {
		for i := range u.entries {
			e := &u.entries[i]
			if e.separator {
				ui.Row(c).FillWidth().Height(trayMenuSepH).AlignItems(ui.Center).Children(func() {
					ui.Box(c).FillWidth().Height(1).Background(t.Border)
				})
				continue
			}

			row := ui.Row(c).FillWidth().Height(trayMenuItemH).Padding(0, 12).
				Gap(8).Radius(6).AlignItems(ui.Center)
			if !e.disabled {
				row.Cursor(ui.CursorPointer)
				if row.Hovered() {
					row.Background(p.hover)
				}
				if row.Clicked() {
					u.chosen = i
				}
			}
			row.Children(func() {
				labelColor := t.Text
				if e.disabled {
					labelColor = t.TextMuted
				}
				ui.Text(c, e.label).FontSize(13).MaxLines(1).TextColor(labelColor)
				ui.Box(c).Grow(1)
				if e.accelerator != "" {
					ui.Text(c, e.accelerator).FontSize(11).MaxLines(1).TextColor(t.TextMuted)
				}
			})
		}
	})

	if u.chosen >= 0 {
		i := u.chosen
		u.chosen = -1
		action := u.entries[i].action
		u.app.hideTrayMenu()
		if action != nil {
			// 当前帧结束后再执行，避免在绘制过程中销毁或重建窗口。
			go mygo.RunOnMain(action)
		}
	}
}
