package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// PreferencesUI 是偏好设置窗口。
type PreferencesUI struct {
	app *App
	tab int

	scrolls [6]ui.ScrollState

	shortcutClip string
	shortcutPref string

	usage StorageUsage

	message    string
	messageBad bool
	messageAt  time.Time
}

func newPreferencesUI(a *App) *PreferencesUI {
	s := a.settings.Get()
	return &PreferencesUI{
		app:          a,
		tab:          0,
		shortcutClip: s.Shortcuts.OpenClipboard,
		shortcutPref: s.Shortcuts.OpenPreference,
	}
}

func (u *PreferencesUI) view(c *ui.Context) {
	t, _ := u.app.theme()
	c.SetTheme(t)
	u.reloadUsage()

	bg := ui.Hex("#f5f5f5")
	if t.Dark {
		bg = ui.Hex("#000000")
	}
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(bg).Children(func() {
		u.sidebar(c)
		u.content(c)
	})
}

func (u *PreferencesUI) reloadUsage() {
	if u.usage == (StorageUsage{}) {
		u.usage = u.app.store.Usage(u.app.dataDir + "/settings.json")
	}
}

func (u *PreferencesUI) sidebar(c *ui.Context) {
	t := c.Theme()
	s := u.app.settings.Get()
	ui.Column(c).Width(220).Padding(20, 16, 16, 16).Gap(2).Children(func() {
		// 应用信息
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(0, 0, 16, 0).Children(func() {
			ui.Image(c, logoBitmap).Size(32, 32)
			ui.Column(c).Gap(1).Children(func() {
				ui.Text(c, appDisplayName).FontSize(15).Bold()
				ui.Textf(c, "v%s", u.app.version).FontSize(11).TextColor(t.TextMuted)
			})
		})

		tabs := []struct {
			icon *ui.SVG
			key  string
		}{
			{iconSettings, "pref.general"},
			{iconSun, "pref.appearance"},
			{iconClipboard, "pref.clipboard"},
			{iconKeyboard, "pref.shortcuts"},
			{iconFolder, "pref.storage"},
			{iconInfo, "pref.about"},
		}
		for i, tab := range tabs {
			selected := u.tab == i
			row := ui.Row(c).FillWidth().Height(36).Padding(0, 10).Gap(8).Radius(8).
				AlignItems(ui.Center).Cursor(ui.CursorPointer)
			row.Label(u.app.t(tab.key))
			if selected {
				row.Background(t.Background)
			} else if row.Hovered() {
				row.Background(ui.RGBA(0, 0, 0, 0.03))
				if t.Dark {
					row.Background(ui.RGBA(255, 255, 255, 0.06))
				}
			}
			row.Children(func() {
				ic := ui.Icon(c, tab.icon).FontSize(15)
				txt := ui.Text(c, u.app.t(tab.key)).FontSize(13)
				if selected {
					ic.TextColor(t.Accent)
					txt.TextColor(t.Accent)
				} else {
					ic.TextColor(t.TextMuted)
					txt.TextColor(t.Text)
				}
			})
			if row.Clicked() {
				u.tab = i
				u.scrolls[i] = ui.ScrollState{}
				u.message = ""
				if i == 4 {
					u.usage = u.app.store.Usage(u.app.dataDir + "/settings.json")
				}
			}
		}

		ui.Box(c).Grow(1)

		// 底部：存储占用摘要
		ui.Textf(c, "%s %.1f MB", u.app.t("pref.storage.usage"), float64(u.usage.TotalBytes)/1024/1024).
			FontSize(11).TextColor(t.TextMuted)
		_ = s
	})
}

func (u *PreferencesUI) content(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Grow(1).Margin(0, 0, 0, 0).Padding(8, 8, 8, 8).Children(func() {
		panel := ui.Column(c).Fill().Padding(24).Gap(4).Radius(10).Background(t.Background)
		if !t.Dark {
			panel.Border(1, ui.Hex("#f0f0f0"))
		}
		panel.Children(func() {
			title, desc := u.tabTitle()
			ui.Text(c, title).FontSize(20).Bold()
			ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted).Padding(0, 0, 12, 0)

			ui.Scroll(c).TrackScroll(&u.scrolls[u.tab]).Grow(1).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					switch u.tab {
					case 0:
						u.generalTab(c)
					case 1:
						u.appearanceTab(c)
					case 2:
						u.clipboardTab(c)
					case 3:
						u.shortcutsTab(c)
					case 4:
						u.storageTab(c)
					case 5:
						u.aboutTab(c)
					}
				})
			})

			if u.message != "" && time.Now().Before(u.messageAt) {
				color := t.Success
				if u.messageBad {
					color = t.Danger
				}
				ui.Text(c, u.message).FontSize(12).TextColor(color).Padding(8, 0, 0, 0)
				c.After(time.Until(u.messageAt))
			}
		})
	})
}

func (u *PreferencesUI) tabTitle() (string, string) {
	switch u.tab {
	case 0:
		return u.app.t("pref.general"), u.app.t("pref.general.desc")
	case 1:
		return u.app.t("pref.appearance"), u.app.t("pref.appearance.desc")
	case 2:
		return u.app.t("pref.clipboard"), u.app.t("pref.clipboard.desc")
	case 3:
		return u.app.t("pref.shortcuts"), u.app.t("pref.shortcut.desc")
	case 4:
		return u.app.t("pref.storage"), u.app.t("pref.storage.hint")
	default:
		return u.app.t("pref.about"), u.app.t("pref.about.desc")
	}
}

// ---------------------------------------------------------------- 各页

func (u *PreferencesUI) generalTab(c *ui.Context) {
	s := u.app.settings.Get()
	v := s.General.AutoStart
	settingRow(c, u.app.t("pref.autoStart"), u.app.t("pref.autoStart.desc"), func() {
		if ui.Switch(c, &v).Changed() {
			u.app.updateSettings(func(st *Settings) { st.General.AutoStart = v })
		}
	})

	tray := s.General.TrayIcon
	settingRow(c, u.app.t("pref.trayIcon"), u.app.t("pref.trayIcon.desc"), func() {
		if ui.Switch(c, &tray).Changed() {
			u.app.updateSettings(func(st *Settings) { st.General.TrayIcon = tray })
		}
	})

	ui.Row(c).Padding(12, 0).Gap(8).Children(func() {
		if ui.Button(c, u.app.t("pref.reset")).Clicked() {
			u.app.settings.Update(func(st *Settings) {
				lang := st.Appearance.Language
				*st = DefaultSettings()
				st.Appearance.Language = lang
			})
			next := u.app.settings.Get()
			u.app.afterSettingsChange(s, next)
			u.message = u.app.t("pref.reset.done")
			u.messageBad = false
			u.messageAt = time.Now().Add(2 * time.Second)
		}
	})
}

func (u *PreferencesUI) appearanceTab(c *ui.Context) {
	s := u.app.settings.Get()

	themeIdx := 0
	switch s.Appearance.Theme {
	case ThemeLight:
		themeIdx = 1
	case ThemeDark:
		themeIdx = 2
	}
	settingRow(c, u.app.t("pref.theme"), "", func() {
		idx := themeIdx
		if ui.Segmented(c, &idx, u.app.t("pref.theme.auto"), u.app.t("pref.theme.light"), u.app.t("pref.theme.dark")).Changed() {
			mode := ThemeAuto
			switch idx {
			case 1:
				mode = ThemeLight
			case 2:
				mode = ThemeDark
			}
			u.app.updateSettings(func(st *Settings) { st.Appearance.Theme = mode })
		}
	})

	langIdx := 0
	if s.Appearance.Language == LangEnUS {
		langIdx = 1
	}
	settingRow(c, u.app.t("pref.language"), u.app.t("pref.language.desc"), func() {
		idx := langIdx
		if ui.Segmented(c, &idx, "简体中文", "English").Changed() {
			lang := LangZhCN
			if idx == 1 {
				lang = LangEnUS
			}
			u.app.updateSettings(func(st *Settings) { st.Appearance.Language = lang })
		}
	})
}

func (u *PreferencesUI) clipboardTab(c *ui.Context) {
	s := u.app.settings.Get()
	cc := s.Clipboard.Capture
	content := s.Clipboard.Content
	display := s.Clipboard.Display
	history := s.Clipboard.History
	search := s.Clipboard.Search
	feedback := s.Clipboard.Feedback

	sectionTitle(c, u.app.t("pref.capture"))
	toggles := []struct {
		label string
		value *bool
		key   string
	}{
		{u.app.t("pref.capture.text"), &cc.Text, "text"},
		{u.app.t("pref.capture.html"), &cc.HTML, "html"},
		{u.app.t("pref.capture.rtf"), &cc.RTF, "rtf"},
		{u.app.t("pref.capture.image"), &cc.Image, "image"},
		{u.app.t("pref.capture.files"), &cc.Files, "files"},
	}
	for _, item := range toggles {
		item := item
		settingRow(c, item.label, "", func() {
			val := *item.value
			if ui.Switch(c, &val).Changed() {
				u.app.updateSettings(func(st *Settings) {
					switch item.key {
					case "text":
						st.Clipboard.Capture.Text = val
					case "html":
						st.Clipboard.Capture.HTML = val
					case "rtf":
						st.Clipboard.Capture.RTF = val
					case "image":
						st.Clipboard.Capture.Image = val
					case "files":
						st.Clipboard.Capture.Files = val
					}
				})
			}
		})
	}

	sectionTitle(c, u.app.t("pref.content"))

	autoLabels := []string{
		u.app.t("pref.autoPaste.disabled"),
		u.app.t("pref.autoPaste.singlePaste"),
		u.app.t("pref.autoPaste.doublePaste"),
		u.app.t("pref.autoPaste.singleCopy"),
		u.app.t("pref.autoPaste.doubleCopy"),
	}
	autoValues := []AutoPaste{
		AutoPasteDisabled, AutoPasteSingleClickPaste, AutoPasteDoubleClickPaste,
		AutoPasteSingleClickCopy, AutoPasteDoubleClickCopy,
	}
	autoIdx := 2
	for i, v := range autoValues {
		if v == content.AutoPaste {
			autoIdx = i
		}
	}
	settingRow(c, u.app.t("pref.autoPaste"), "", func() {
		idx := autoIdx
		if ui.Select(c, &autoLabels[idx], autoLabels).Changed() {
			u.app.updateSettings(func(st *Settings) { st.Clipboard.Content.AutoPaste = autoValues[idx] })
		}
	})

	boolRows := []struct {
		label string
		value *bool
		apply func(*Settings, bool)
	}{
		{u.app.t("pref.copyPlain"), &content.CopyPlain, func(st *Settings, v bool) { st.Clipboard.Content.CopyPlain = v }},
		{u.app.t("pref.pastePlain"), &content.PastePlain, func(st *Settings, v bool) { st.Clipboard.Content.PastePlain = v }},
		{u.app.t("pref.pasteFilesAsPath"), &content.PasteFilesAsPath, func(st *Settings, v bool) { st.Clipboard.Content.PasteFilesAsPath = v }},
		{u.app.t("pref.autoFavorite"), &content.AutoFavorite, func(st *Settings, v bool) { st.Clipboard.Content.AutoFavorite = v }},
		{u.app.t("pref.updateOnReuse"), &content.UpdateOnReuse, func(st *Settings, v bool) { st.Clipboard.Content.UpdateOnReuse = v }},
	}
	for _, item := range boolRows {
		item := item
		settingRow(c, item.label, "", func() {
			val := *item.value
			if ui.Switch(c, &val).Changed() {
				u.app.updateSettings(func(st *Settings) { item.apply(st, val) })
			}
		})
	}

	sectionTitle(c, u.app.t("pref.display"))

	lineLabels := []string{"1", "2", "3", "4", "5"}
	lineIdx := display.TextMaxLines - 1
	if lineIdx < 0 || lineIdx >= len(lineLabels) {
		lineIdx = 2
	}
	settingRow(c, u.app.t("pref.textMaxLines"), "", func() {
		idx := lineIdx
		if ui.Select(c, &lineLabels[idx], lineLabels).Changed() {
			lines := idx + 1
			u.app.updateSettings(func(st *Settings) { st.Clipboard.Display.TextMaxLines = lines })
		}
	})

	heightLabels := []string{"120", "160", "200", "220", "280"}
	heightIdx := 3
	for i, v := range []int{120, 160, 200, 220, 280} {
		if v == display.ImageMaxHeight {
			heightIdx = i
		}
	}
	settingRow(c, u.app.t("pref.imageMaxHeight"), "", func() {
		idx := heightIdx
		if ui.Select(c, &heightLabels[idx], heightLabels).Changed() {
			height := []int{120, 160, 200, 220, 280}[idx]
			u.app.updateSettings(func(st *Settings) { st.Clipboard.Display.ImageMaxHeight = height })
		}
	})

	fileLabels := []string{"1", "2", "3", "5", "10"}
	fileIdx := 2
	for i, v := range []int{1, 2, 3, 5, 10} {
		if v == display.FileMaxCount {
			fileIdx = i
		}
	}
	settingRow(c, u.app.t("pref.fileMaxCount"), "", func() {
		idx := fileIdx
		if ui.Select(c, &fileLabels[idx], fileLabels).Changed() {
			count := []int{1, 2, 3, 5, 10}[idx]
			u.app.updateSettings(func(st *Settings) { st.Clipboard.Display.FileMaxCount = count })
		}
	})

	sectionTitle(c, u.app.t("pref.history"))

	countLabels := []string{"100", "200", "500", "1000", "2000"}
	countIdx := 2
	for i, v := range []int{100, 200, 500, 1000, 2000} {
		if v == history.MaxCount {
			countIdx = i
		}
	}
	settingRow(c, u.app.t("pref.maxCount"), "", func() {
		idx := countIdx
		if ui.Select(c, &countLabels[idx], countLabels).Changed() {
			count := []int{100, 200, 500, 1000, 2000}[idx]
			u.app.updateSettings(func(st *Settings) { st.Clipboard.History.MaxCount = count })
		}
	})

	retLabels := []string{u.app.t("pref.retention.forever"), "7 " + u.app.t("pref.retention.days"),
		"30 " + u.app.t("pref.retention.days"), "90 " + u.app.t("pref.retention.days")}
	retIdx := 0
	switch history.Retention.Value {
	case 7:
		retIdx = 1
	case 30:
		retIdx = 2
	case 90:
		retIdx = 3
	}
	settingRow(c, u.app.t("pref.retention"), "", func() {
		idx := retIdx
		if ui.Select(c, &retLabels[idx], retLabels).Changed() {
			days := []int{0, 7, 30, 90}[idx]
			u.app.updateSettings(func(st *Settings) {
				if days == 0 {
					st.Clipboard.History.Retention = Retention{Value: 0, Unit: "forever"}
				} else {
					st.Clipboard.History.Retention = Retention{Value: days, Unit: "days"}
				}
			})
		}
	})

	sectionTitle(c, u.app.t("pref.search"))

	focus := search.DefaultFocus
	settingRow(c, u.app.t("pref.search.defaultFocus"), "", func() {
		if ui.Switch(c, &focus).Changed() {
			u.app.updateSettings(func(st *Settings) { st.Clipboard.Search.DefaultFocus = focus })
		}
	})
	clear := search.ClearOnHide
	settingRow(c, u.app.t("pref.search.clearOnHide"), "", func() {
		if ui.Switch(c, &clear).Changed() {
			u.app.updateSettings(func(st *Settings) { st.Clipboard.Search.ClearOnHide = clear })
		}
	})

	sectionTitle(c, u.app.t("pref.feedback"))
	sound := feedback.CopySound
	settingRow(c, u.app.t("pref.copySound"), "", func() {
		if ui.Switch(c, &sound).Changed() {
			u.app.updateSettings(func(st *Settings) { st.Clipboard.Feedback.CopySound = sound })
		}
	})
}

func (u *PreferencesUI) shortcutsTab(c *ui.Context) {
	t := c.Theme()
	s := u.app.settings.Get()

	clip := s.Shortcuts.OpenClipboard
	settingRow(c, u.app.t("pref.shortcut.openClipboard"), u.app.t("pref.shortcut.desc"), func() {
		in := ui.TextInput(c, &clip).Width(140)
		if in.Submitted() {
			u.applyShortcut(true, clip)
		}
	})

	pref := s.Shortcuts.OpenPreference
	settingRow(c, u.app.t("pref.shortcut.openPreference"), "", func() {
		in := ui.TextInput(c, &pref).Width(140)
		if in.Submitted() {
			u.applyShortcut(false, pref)
		}
	})

	if u.app.shortcutError != "" {
		ui.Text(c, u.app.t("pref.shortcut.failed")).FontSize(12).TextColor(t.Danger).Padding(12, 0, 0, 0)
		ui.Text(c, u.app.shortcutError).FontSize(11).TextColor(t.Danger).Padding(2, 12, 0, 0)
	}
}

func (u *PreferencesUI) applyShortcut(clipboard bool, value string) {
	value = strings.TrimSpace(value)
	if value == "" || !strings.Contains(value, "+") {
		u.message = u.app.t("pref.shortcut.invalid")
		u.messageBad = true
		u.messageAt = time.Now().Add(3 * time.Second)
		return
	}
	s := u.app.settings.Get()
	other := s.Shortcuts.OpenPreference
	if !clipboard {
		other = s.Shortcuts.OpenClipboard
	}
	if strings.EqualFold(value, other) {
		u.message = u.app.t("pref.shortcut.duplicate")
		u.messageBad = true
		u.messageAt = time.Now().Add(3 * time.Second)
		return
	}
	u.app.updateSettings(func(st *Settings) {
		if clipboard {
			st.Shortcuts.OpenClipboard = value
		} else {
			st.Shortcuts.OpenPreference = value
		}
	})
	u.message = ""
}

func (u *PreferencesUI) storageTab(c *ui.Context) {
	t := c.Theme()
	settingRow(c, u.app.t("pref.storage.location"), u.app.dataDir, func() {
		if ui.Button(c, u.app.t("pref.storage.open")).Clicked() {
			_ = mygo.Shell.OpenPath(u.app.dataDir)
		}
	})

	settingRow(c, u.app.t("pref.storage.usage"), "", func() {
		ui.Textf(c, "%.1f MB", float64(u.usage.TotalBytes)/1024/1024).FontSize(13).TextColor(t.TextMuted)
	})

	ui.Row(c).Padding(12, 0).Gap(8).Children(func() {
		if ui.Button(c, u.app.t("pref.storage.clean")).Clicked() {
			removed, bytes := u.app.store.RemoveOrphanImages()
			u.usage = u.app.store.Usage(u.app.dataDir + "/settings.json")
			u.message = fmt.Sprintf("%s (%d, %.1f MB)", u.app.t("pref.storage.cleaned"), removed, float64(bytes)/1024/1024)
			u.messageBad = false
			u.messageAt = time.Now().Add(3 * time.Second)
		}
	})
}

func (u *PreferencesUI) aboutTab(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Padding(12, 0).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, u.app.t("pref.about.version")).FontSize(13).TextColor(t.TextMuted).Width(100)
			ui.Text(c, u.app.version).FontSize(13)
		})
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, u.app.t("pref.about.license")).FontSize(13).TextColor(t.TextMuted)
			ui.Link(c, "Apache-2.0", "https://www.apache.org/licenses/LICENSE-2.0")
		})
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, u.app.t("pref.about.credit")).FontSize(13).TextColor(t.TextMuted)
		})
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, u.app.t("pref.about.repo")).FontSize(13).TextColor(t.TextMuted).Width(100)
			ui.Link(c, "github.com/wekerSnail/EcoPaste-go", "https://github.com/wekerSnail/EcoPaste-go")
		})
	})
}
