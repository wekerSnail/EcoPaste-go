package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

// 录制项编号：全局快捷键用 1、2，面板快捷键从 panelRecordBase 起。
const (
	recOpenClipboard  = 1
	recOpenPreference = 2
)

// usageTTL 是存储占用与常用粘贴的重算间隔，避免滚动、悬停等高频重绘时反复查询。
const usageTTL = 3 * time.Second

// 设置页标签页下标。
const (
	tabGeneral = iota
	tabAppearance
	tabClipboard
	tabFrequent
	tabShortcuts
	tabStorage
	tabAbout
	tabCount
)

// PreferencesUI 是偏好设置窗口。
type PreferencesUI struct {
	app *App
	tab int

	scrolls [tabCount]ui.ScrollState

	recording int
	recordMsg string

	usage   StorageUsage
	usageAt time.Time

	frequent   []Item
	frequentAt time.Time

	backupBusy bool
	maintBusy  bool

	message    string
	messageBad bool
	messageAt  time.Time
}

func newPreferencesUI(a *App) *PreferencesUI {
	return &PreferencesUI{
		app: a,
		tab: 0,
	}
}

func (u *PreferencesUI) view(c *ui.Context) {
	t, _ := u.app.theme()
	c.SetTheme(t)
	u.reloadUsage(false)

	bg := ui.Hex("#f5f5f5")
	if t.Dark {
		bg = ui.Hex("#000000")
	}
	root := ui.Row(c).Fill().AlignItems(ui.Stretch).Background(bg)
	root.Children(func() {
		u.sidebar(c)
		u.content(c)
	})
}

// reloadUsage 按需重算存储占用：force 为真或距上次统计超过 usageTTL 才动手，
// 避免滚动、悬停等高频重绘时反复扫描图片目录与数据库。
func (u *PreferencesUI) reloadUsage(force bool) {
	if !force && !u.usageAt.IsZero() && time.Since(u.usageAt) < usageTTL {
		return
	}
	u.usage = u.app.store.Usage(filepath.Join(u.app.dataDir, "settings.json"))
	u.usageAt = time.Now()
}

// invalidateUsage 让下一次重绘重新统计，供重新打开设置窗口等外部场景调用。
func (u *PreferencesUI) invalidateUsage() { u.usageAt = time.Time{} }

// reloadFrequent 按需重新查询常用粘贴，force 为真时忽略缓存。
func (u *PreferencesUI) reloadFrequent(force bool) {
	if !force && !u.frequentAt.IsZero() && time.Since(u.frequentAt) < usageTTL {
		return
	}
	if items, err := u.app.store.ListFrequentItems(frequentLimit); err == nil {
		u.frequent = items
	}
	u.frequentAt = time.Now()
}

// invalidateFrequent 让下一次重绘重新查询常用粘贴。
func (u *PreferencesUI) invalidateFrequent() { u.frequentAt = time.Time{} }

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
			{iconCopy, "pref.frequent"},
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
				if u.recording != 0 {
					u.cancelRecording()
				}
				u.tab = i
				u.scrolls[i] = ui.ScrollState{}
				u.message = ""
				switch i {
				case tabStorage:
					u.reloadUsage(true)
				case tabFrequent:
					u.reloadFrequent(true)
				}
			}
		}

		ui.Box(c).Grow(1)

		// 底部：存储占用摘要
		ui.Textf(c, "%s %s", u.app.t("pref.storage.usage"), formatBytes(u.usage.TotalBytes)).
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
					case tabGeneral:
						u.generalTab(c)
					case tabAppearance:
						u.appearanceTab(c)
					case tabClipboard:
						u.clipboardTab(c)
					case tabFrequent:
						u.frequentTab(c)
					case tabShortcuts:
						u.shortcutsTab(c)
					case tabStorage:
						u.storageTab(c)
					case tabAbout:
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
	case tabGeneral:
		return u.app.t("pref.general"), u.app.t("pref.general.desc")
	case tabAppearance:
		return u.app.t("pref.appearance"), u.app.t("pref.appearance.desc")
	case tabClipboard:
		return u.app.t("pref.clipboard"), u.app.t("pref.clipboard.desc")
	case tabFrequent:
		return u.app.t("pref.frequent"), u.app.t("pref.frequent.desc")
	case tabShortcuts:
		return u.app.t("pref.shortcuts"), u.app.t("pref.shortcut.tabDesc")
	case tabStorage:
		return u.app.t("pref.storage"), u.app.t("pref.storage.hint")
	default:
		return u.app.t("pref.about"), u.app.t("pref.about.desc")
	}
}

// selectIndex 画一个文案下拉框，并把用户选中的文案映射回 options 下标。
// 不能直接传 &options[idx] 给 ui.Select：它会把新文案写进切片，idx 不会变。
func selectIndex(c *ui.Context, idx int, options []string) (int, bool) {
	cur := options[idx]
	if !ui.Select(c, &cur, options).Changed() {
		return idx, false
	}
	for i, opt := range options {
		if opt == cur {
			return i, true
		}
	}
	return idx, true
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
	winSettings := s.Clipboard.Window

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
		if idx, ok := selectIndex(c, autoIdx, autoLabels); ok {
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
		if idx, ok := selectIndex(c, lineIdx, lineLabels); ok {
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
		if idx, ok := selectIndex(c, heightIdx, heightLabels); ok {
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
		if idx, ok := selectIndex(c, fileIdx, fileLabels); ok {
			count := []int{1, 2, 3, 5, 10}[idx]
			u.app.updateSettings(func(st *Settings) { st.Clipboard.Display.FileMaxCount = count })
		}
	})

	sectionTitle(c, u.app.t("pref.window"))

	followMouse := winSettings.FollowMouse
	settingRow(c, u.app.t("pref.followMouse"), "", func() {
		if ui.Switch(c, &followMouse).Changed() {
			u.app.updateSettings(func(st *Settings) { st.Clipboard.Window.FollowMouse = followMouse })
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
		if idx, ok := selectIndex(c, countIdx, countLabels); ok {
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
		if idx, ok := selectIndex(c, retIdx, retLabels); ok {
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
	if platformName() == "windows" {
		skipEditing := search.SkipFocusWhileEditing
		settingRow(c, u.app.t("pref.search.skipEditingFocus"), "", func() {
			if ui.Switch(c, &skipEditing).Changed() {
				u.app.updateSettings(func(st *Settings) { st.Clipboard.Search.SkipFocusWhileEditing = skipEditing })
			}
		})
	}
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

func (u *PreferencesUI) frequentTab(c *ui.Context) {
	t := c.Theme()
	u.reloadFrequent(false)
	items := u.frequent

	if len(items) == 0 {
		iconColor := ui.RGBA(0, 0, 0, 0.15)
		if t.Dark {
			iconColor = ui.RGBA(255, 255, 255, 0.15)
		}
		ui.Column(c).FillWidth().Padding(12, 28).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconCopy).FontSize(32).TextColor(iconColor)
			ui.Text(c, u.app.t("pref.frequent.empty")).FontSize(13).TextColor(t.TextMuted)
			ui.Text(c, u.app.t("pref.frequent.emptyHint")).FontSize(12).TextColor(t.TextMuted)
		})
	} else {
		ui.Text(c, u.app.t("pref.frequent.hint")).FontSize(12).TextColor(t.TextMuted).Padding(12, 0, 12, 6)
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			for i := range items {
				u.frequentRow(c, &items[i])
			}
		})
	}

	// 停留在本页时按 TTL 自动刷新，离开本页后不再查询。
	d := time.Until(u.frequentAt.Add(usageTTL))
	if d < 100*time.Millisecond {
		d = 100 * time.Millisecond
	}
	c.After(d)
}

// frequentRow 是常用粘贴里的一行：类型、内容摘要、粘贴次数与快捷操作。
func (u *PreferencesUI) frequentRow(c *ui.Context, it *Item) {
	t := c.Theme()
	row := ui.Row(c).FillWidth().Padding(8).Gap(10).AlignItems(ui.Center).Radius(8).Border(1, t.Border)
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		ui.Row(c).Size(32, 32).Radius(6).AlignItems(ui.Center).Justify(ui.Center).
			Background(t.SurfaceHover).Children(func() {
			ui.Icon(c, frequentIcon(it)).FontSize(16).TextColor(t.TextMuted)
		})
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			title := it.Summary
			if it.Note != "" {
				title = it.Note
			}
			if title == "" {
				title = it.SearchText
			}
			ui.Text(c, title).FontSize(13).SingleLine()
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				if it.IsPinned {
					ui.Icon(c, iconPin).FontSize(11).TextColor(t.Accent)
				}
				meta := fmt.Sprintf(u.app.t("pref.frequent.meta"), itemTypeLabel(u.app, it), it.UseCount)
				if ts := formatItemTime(it.UpdatedAt); ts != "" {
					meta += " · " + ts
				}
				ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})
		})
		if b := actionButton(c, iconCopy, u.app.t("menu.copy"), false); b.Clicked() {
			u.copyFrequent(it)
		}
		if b := actionButton(c, iconStar, u.app.t("menu.star"), false); b.Clicked() {
			u.favoriteFrequent(it)
		}
		pinTip := map[bool]string{true: "menu.unpin", false: "menu.pin"}[it.IsPinned]
		if b := actionButton(c, iconPin, u.app.t(pinTip), false); b.Clicked() {
			u.toggleFrequentPin(it)
		}
		if b := actionButton(c, iconTrash, u.app.t("menu.delete"), true); b.Clicked() {
			u.requestDeleteFrequent(it)
		}
	})
}

func frequentIcon(it *Item) *ui.SVG {
	switch it.Kind {
	case KindImage:
		return iconImage
	case KindFiles:
		return iconFileText
	default:
		return iconType
	}
}

// copyFrequent 把常用条目复制回剪贴板。
func (u *PreferencesUI) copyFrequent(it *Item) {
	if u.app.clip == nil {
		return
	}
	if err := u.app.clip.WriteItem(it, false); err != nil {
		return
	}
	if u.app.settings.Get().Clipboard.Content.UpdateOnReuse {
		_ = u.app.store.TouchItem(it.ID)
		u.reloadFrequent(true)
	}
	u.setMessage(u.app.t("copied"), false)
	u.invalidatePref()
}

// favoriteFrequent 收藏一条常用记录，收藏后它会离开本列表。
func (u *PreferencesUI) favoriteFrequent(it *Item) {
	if _, err := u.app.store.SetFavorite(it.ID, true); err != nil {
		return
	}
	u.reloadFrequent(true)
	u.refreshAfterFrequentChange()
	u.setMessage(u.app.t("favorite.added"), false)
}

// toggleFrequentPin 切换置顶状态。
func (u *PreferencesUI) toggleFrequentPin(it *Item) {
	next, err := u.app.store.SetPinned(it.ID, !it.IsPinned)
	if err != nil {
		return
	}
	u.reloadFrequent(true)
	u.refreshAfterFrequentChange()
	if next {
		u.setMessage(u.app.t("pinned.added"), false)
	} else {
		u.setMessage(u.app.t("pinned.removed"), false)
	}
}

// requestDeleteFrequent 按删除设置决定是否弹窗确认，再删除记录。
func (u *PreferencesUI) requestDeleteFrequent(it *Item) {
	content := u.app.settings.Get().Clipboard.Content
	if it.IsPinned && !content.DeletePinnedItems {
		return
	}
	need := (!it.IsPinned && content.DeleteConfirm) || (it.IsPinned && content.DeletePinnedConfirm)
	if !need {
		u.deleteFrequent(it.ID)
		return
	}
	id := it.ID
	go func() {
		confirm, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:        u.app.prefWin,
			Type:          mygo.MessageQuestion,
			Title:         u.app.t("delete.title"),
			Message:       u.app.t("delete.content"),
			Buttons:       []string{u.app.t("delete"), u.app.t("cancel")},
			DefaultButton: 0,
			CancelButton:  1,
		})
		if err != nil || confirm.Button != 0 {
			return
		}
		mygo.RunOnMain(func() { u.deleteFrequent(id) })
	}()
}

func (u *PreferencesUI) deleteFrequent(id string) {
	if err := u.app.store.DeleteItem(id); err != nil {
		return
	}
	u.reloadFrequent(true)
	u.refreshAfterFrequentChange()
	u.setMessage(u.app.t("deleted"), false)
}

// refreshAfterFrequentChange 在记录变化后同步剪贴板窗口与设置窗口。
func (u *PreferencesUI) refreshAfterFrequentChange() {
	if u.app.clipUI != nil {
		u.app.clipUI.reload()
	}
	u.invalidatePref()
}

func (u *PreferencesUI) shortcutsTab(c *ui.Context) {
	t := c.Theme()
	s := u.app.settings.Get()

	settingRow(c, u.app.t("pref.shortcut.openClipboard"), u.app.t("pref.shortcut.desc"), func() {
		u.shortcutRow(c, recOpenClipboard, s.Shortcuts.OpenClipboard, u.app.t("pref.shortcut.openClipboard"))
	})

	settingRow(c, u.app.t("pref.shortcut.openPreference"), "", func() {
		u.shortcutRow(c, recOpenPreference, s.Shortcuts.OpenPreference, u.app.t("pref.shortcut.openPreference"))
	})

	if platformName() == "windows" {
		winv := s.Shortcuts.WinV
		settingRow(c, u.app.t("pref.shortcut.winV"), u.app.t("pref.shortcut.winV.desc"), func() {
			if ui.Switch(c, &winv).Changed() {
				u.app.updateSettings(func(st *Settings) { st.Shortcuts.WinV = winv })
			}
		})
	}

	sectionTitle(c, u.app.t("pref.shortcut.panel"))
	ui.Text(c, u.app.t("pref.shortcut.panel.desc")).FontSize(12).TextColor(t.TextMuted).Padding(12, 2, 12, 6)
	for _, spec := range panelShortcutSpecs {
		spec := spec
		value := spec.Get(s.Shortcuts.Panel)
		label := u.app.t(spec.LabelKey)
		settingRow(c, label, "", func() {
			// 按键族只绑定前缀，数字固定，所以在录制框前说明。
			if spec.Range {
				ui.Text(c, u.app.t("pref.shortcut.rangeNote")).FontSize(12).TextColor(t.TextMuted)
			}
			u.shortcutRow(c, spec.ID, value, label)
		})
	}

	if u.recording != 0 {
		hint := u.app.t("pref.shortcut.recordingHint")
		if spec := panelSpecByID(u.recording); spec != nil {
			hint = u.app.t("pref.shortcut.recordingHintPanel")
			if spec.Range {
				hint = u.app.t("pref.shortcut.recordingHintRange")
			}
		}
		ui.Text(c, hint).FontSize(12).TextColor(t.Accent).Padding(12, 0, 0, 0)
		if u.recordMsg != "" {
			ui.Text(c, u.recordMsg).FontSize(12).TextColor(t.Danger).Padding(2, 0, 0, 0)
		}
	}

	if u.app.shortcutError != "" {
		ui.Text(c, u.app.t("pref.shortcut.failed")).FontSize(12).TextColor(t.Danger).Padding(12, 0, 0, 0)
		ui.Text(c, u.app.shortcutError).FontSize(11).TextColor(t.Danger).Padding(2, 12, 0, 0)
	}
}

// shortcutRow 画一个录制框与清除按钮。
func (u *PreferencesUI) shortcutRow(c *ui.Context, which int, value, label string) {
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		u.shortcutRecorder(c, which, value, label+" "+u.app.t("pref.shortcut.suffix"))
		if value != "" {
			if b := iconButton(c, iconX, u.app.t("pref.shortcut.clear"), false); b.Clicked() {
				u.clearShortcut(which)
			}
		}
	})
}

// shortcutRecorder 画一个可点击录制快捷键的输入框。
func (u *PreferencesUI) shortcutRecorder(c *ui.Context, which int, value, label string) ui.Element {
	t := c.Theme()
	recording := u.recording == which
	b := ui.Row(c).Height(32).Width(140).Padding(0, 10).Radius(6).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).Border(1, t.Border).Background(t.Surface).Focusable()
	b.Label(label)
	b.HandleInput(func(ev ui.InputEvent) bool {
		if u.recording != which {
			return false
		}
		u.onInput(ev)
		return ev.Kind == ui.InputKeyDown
	})
	if recording {
		b.BorderColor(t.Accent)
	} else if b.Hovered() {
		b.BorderColor(t.Accent)
	}
	b.Children(func() {
		text := displayShortcutText(value)
		color := t.Text
		if recording {
			text = u.app.t("pref.shortcut.recording")
			color = t.Accent
		} else if value == "" {
			text = u.app.t("pref.shortcut.unbound")
			color = t.TextMuted
		}
		ui.Text(c, text).FontSize(12).TextColor(color).SingleLine()
	})
	if b.Clicked() {
		if recording {
			u.cancelRecording()
		} else {
			u.startRecording(which)
			b.Focus()
		}
	}
	return b
}

// startRecording 进入录制状态，暂时停用已有全局快捷键与 Win+V 接管。
func (u *PreferencesUI) startRecording(which int) {
	u.recording = which
	u.recordMsg = ""
	if mygo.App.IsReady() {
		mygo.GlobalShortcut.UnregisterAll()
		setWinVHook(false, nil)
	}
}

// cancelRecording 退出录制并恢复快捷键。
func (u *PreferencesUI) cancelRecording() {
	if u.recording == 0 {
		return
	}
	u.recording = 0
	u.recordMsg = ""
	u.app.registerShortcuts()
	u.app.syncWinV()
}

// onInput 在录制状态捕获按键并生成绑定。
func (u *PreferencesUI) onInput(ev ui.InputEvent) {
	if u.recording == 0 || ev.Kind != ui.InputKeyDown || ev.Repeat {
		return
	}
	spec := panelSpecByID(u.recording)
	isRange := spec != nil && spec.Range

	// 全局快捷键录制时 Esc 取消；普通面板快捷键允许把 Esc 绑给某个动作。
	if ev.Key == ui.KeyEscape && (spec == nil || isRange) {
		u.cancelRecording()
		return
	}
	if (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete) && ev.Mods == 0 {
		u.clearShortcut(u.recording)
		return
	}
	if isRange {
		// 按键族只绑定一个修饰键，数字 1-0 固定。
		name, ok := modifierKeyName(ev.Code)
		if !ok {
			u.recordMsg = u.app.t("pref.shortcut.needPrefix")
			return
		}
		if u.shortcutConflict(u.recording, name) {
			u.recordMsg = u.app.t("pref.shortcut.duplicate")
			return
		}
		u.commitRecorded(name)
		return
	}
	if isModifierCode(ev.Code) {
		return
	}
	name, ok := acceleratorKeyName(ev)
	if !ok {
		return
	}
	key := ev.PhysicalKey
	if key == ui.KeyUnknown {
		key = ev.Key
	}
	if ev.Mods == 0 {
		plain := spec != nil && isPlainShortcutKey(key)
		if !plain && !isFunctionKey(key) {
			u.recordMsg = u.app.t("pref.shortcut.needModifier")
			return
		}
	}
	value := formatShortcut(ev.Mods, name)
	if u.shortcutConflict(u.recording, value) {
		u.recordMsg = u.app.t("pref.shortcut.duplicate")
		return
	}
	u.commitRecorded(value)
}

// shortcutConflict 报告 value 是否已被其它快捷键占用，按键族按其占用的所有键判断。
func (u *PreferencesUI) shortcutConflict(which int, value string) bool {
	s := u.app.settings.Get()
	spec := panelSpecByID(which)
	want := shortcutVariants(value, spec != nil && spec.Range)
	conflict := func(id int, v string, isRange bool) bool {
		if id == which || v == "" {
			return false
		}
		for _, a := range want {
			for _, b := range shortcutVariants(v, isRange) {
				if strings.EqualFold(a, b) {
					return true
				}
			}
		}
		return false
	}
	if conflict(recOpenClipboard, s.Shortcuts.OpenClipboard, false) ||
		conflict(recOpenPreference, s.Shortcuts.OpenPreference, false) {
		return true
	}
	for _, panel := range panelShortcutSpecs {
		if conflict(panel.ID, panel.Get(s.Shortcuts.Panel), panel.Range) {
			return true
		}
	}
	return false
}

func (u *PreferencesUI) commitRecorded(value string) {
	which := u.recording
	u.recording = 0
	u.recordMsg = ""
	u.app.updateSettings(func(st *Settings) {
		if spec := panelSpecByID(which); spec != nil {
			spec.Set(&st.Shortcuts.Panel, value)
			return
		}
		if which == recOpenClipboard {
			st.Shortcuts.OpenClipboard = value
		} else {
			st.Shortcuts.OpenPreference = value
		}
	})
	// 录制期间全局快捷键被注销；即使绑定值未变化也要重新注册。
	u.app.registerShortcuts()
	u.app.syncWinV()
	u.message = u.app.t("pref.shortcut.updated")
	u.messageBad = false
	u.messageAt = time.Now().Add(3 * time.Second)
}

// clearShortcut 解除一个快捷键绑定。
func (u *PreferencesUI) clearShortcut(which int) {
	u.recording = 0
	u.recordMsg = ""
	u.app.updateSettings(func(st *Settings) {
		if spec := panelSpecByID(which); spec != nil {
			spec.Set(&st.Shortcuts.Panel, "")
			return
		}
		if which == recOpenClipboard {
			st.Shortcuts.OpenClipboard = ""
		} else {
			st.Shortcuts.OpenPreference = ""
		}
	})
	u.app.syncWinV()
	u.message = u.app.t("pref.shortcut.cleared")
	u.messageBad = false
	u.messageAt = time.Now().Add(3 * time.Second)
}

func (u *PreferencesUI) storageTab(c *ui.Context) {
	t := c.Theme()
	us := u.usage

	settingRow(c, u.app.t("pref.storage.location"), u.app.dataDir, func() {
		if ui.Button(c, u.app.t("pref.storage.open")).Clicked() {
			_ = mygo.Shell.OpenPath(u.app.dataDir)
		}
	})

	settingRow(c, u.app.t("pref.storage.usage"), "", func() {
		ui.Text(c, formatBytes(us.TotalBytes)).FontSize(13).TextColor(t.TextMuted)
	})

	sectionTitle(c, u.app.t("pref.storage.breakdown"))
	u.storageBreakdown(c)

	sectionTitle(c, u.app.t("pref.storage.composition"))
	statRow(c, u.app.t("pref.capture.text"),
		fmt.Sprintf(u.app.t("pref.storage.count"), us.TextCount), formatBytes(us.TextBytes))
	statRow(c, u.app.t("pref.capture.image"),
		fmt.Sprintf(u.app.t("pref.storage.imageNote"), us.ImageCount), formatBytes(us.ImageBytes))
	statRow(c, u.app.t("pref.capture.files"),
		fmt.Sprintf(u.app.t("pref.storage.filesNote"), us.FilesCount, formatBytes(us.FilesBytes)), "")
	statRow(c, u.app.t("pref.storage.formats"),
		fmt.Sprintf(u.app.t("pref.storage.formats.desc"), us.FormatsCount), formatBytes(us.FormatsBytes))
	if us.Incomplete {
		ui.Text(c, u.app.t("pref.storage.partial")).FontSize(11).TextColor(t.TextMuted).Padding(12, 6, 12, 0)
	}

	sectionTitle(c, u.app.t("pref.storage.cleanSection"))
	settingRow(c, u.app.t("pref.storage.clean"), "", func() {
		if ui.Button(c, u.app.t("pref.storage.cleanKind")).Clicked() {
			u.cleanOrphanImages()
		}
	})
	u.cleanupKindRow(c, KindText, "pref.capture.text", us.TextCount)
	u.cleanupKindRow(c, KindImage, "pref.capture.image", us.ImageCount)
	u.cleanupKindRow(c, KindFiles, "pref.capture.files", us.FilesCount)
	settingRow(c, u.app.t("pref.storage.vacuum"), u.app.t("pref.storage.vacuum.desc"), func() {
		if ui.Button(c, u.app.t("pref.storage.vacuum.action")).Clicked() {
			u.vacuumDatabase()
		}
	})
	if u.maintBusy {
		ui.Text(c, u.app.t("pref.storage.busy")).FontSize(12).TextColor(t.TextMuted).Padding(12, 0, 0, 0)
	}

	sectionTitle(c, u.app.t("pref.storage.maxSize"))
	history := u.app.settings.Get().Clipboard.History
	limits := []int{0, 100, 200, 500, 1000, 2000}
	limitLabels := []string{
		u.app.t("pref.storage.maxSize.unlimited"), "100 MB", "200 MB", "500 MB", "1 GB", "2 GB",
	}
	limitIdx := 0
	for i, v := range limits {
		if v == history.MaxStorageMB {
			limitIdx = i
		}
	}
	settingRow(c, u.app.t("pref.storage.maxSize"), u.app.t("pref.storage.maxSize.desc"), func() {
		if idx, ok := selectIndex(c, limitIdx, limitLabels); ok {
			limit := limits[idx]
			u.app.updateSettings(func(st *Settings) { st.Clipboard.History.MaxStorageMB = limit })
			u.applyMaxStorage()
		}
	})

	// 停留在本页时按 TTL 自动刷新；离开本页后不再重排。
	d := time.Until(u.usageAt.Add(usageTTL))
	if d < 100*time.Millisecond {
		d = 100 * time.Millisecond
	}
	c.After(d)

	sectionTitle(c, u.app.t("pref.storage.backup"))
	settingRow(c, u.app.t("pref.storage.export"), u.app.t("pref.storage.export.desc"), func() {
		if ui.Button(c, u.app.t("pref.storage.export.action")).Clicked() {
			u.exportBackup()
		}
	})
	settingRow(c, u.app.t("pref.storage.import"), u.app.t("pref.storage.import.desc"), func() {
		if ui.Button(c, u.app.t("pref.storage.import.action")).Clicked() {
			u.importBackup()
		}
	})
	if u.backupBusy {
		ui.Text(c, u.app.t("pref.storage.busy")).FontSize(12).TextColor(t.TextMuted).Padding(12, 0, 0, 0)
	}
}

// cleanupKindRow 是一行按类型清理：类型名、条数与清理按钮。
func (u *PreferencesUI) cleanupKindRow(c *ui.Context, kind Kind, labelKey string, count int) {
	settingRow(c, u.app.t(labelKey), fmt.Sprintf(u.app.t("pref.storage.kindCount"), count), func() {
		if ui.Button(c, u.app.t("pref.storage.cleanKind")).Clicked() {
			u.cleanupKind(kind, count, u.app.t(labelKey))
		}
	})
}

func (u *PreferencesUI) cleanOrphanImages() {
	removed, bytes := u.app.store.RemoveOrphanImages()
	u.reloadUsage(true)
	u.message = fmt.Sprintf("%s (%d, %s)", u.app.t("pref.storage.cleaned"), removed, formatBytes(bytes))
	u.messageBad = false
	u.messageAt = time.Now().Add(3 * time.Second)
}

// cleanupKind 确认后删除某一类型的记录，保留收藏与置顶。
func (u *PreferencesUI) cleanupKind(kind Kind, count int, label string) {
	if count == 0 || u.maintBusy {
		return
	}
	u.maintBusy = true
	go func() {
		confirm, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:        u.app.prefWin,
			Type:          mygo.MessageQuestion,
			Title:         u.app.t("pref.storage.kindCleanTitle"),
			Message:       fmt.Sprintf(u.app.t("pref.storage.kindCleanConfirm"), count, label),
			Buttons:       []string{u.app.t("pref.storage.kindDelete"), u.app.t("pref.storage.cancel")},
			DefaultButton: 1,
			CancelButton:  1,
		})
		if err != nil || confirm.Button != 0 {
			mygo.RunOnMain(func() {
				u.maintBusy = false
				u.invalidatePref()
			})
			return
		}
		removed, err := u.app.store.DeleteByKind(kind, true)
		mygo.RunOnMain(func() {
			u.maintBusy = false
			u.reloadUsage(true)
			if u.app.clipUI != nil {
				u.app.clipUI.reload()
			}
			if err != nil {
				u.setMessage(u.app.t("pref.storage.kindCleanFailed"), true)
			} else {
				u.setMessage(fmt.Sprintf(u.app.t("pref.storage.kindCleaned"), removed), false)
			}
			u.invalidatePref()
		})
	}()
}

// vacuumDatabase 在后台压缩数据库并截断 WAL。
func (u *PreferencesUI) vacuumDatabase() {
	if u.maintBusy {
		return
	}
	u.maintBusy = true
	go func() {
		before, after, err := u.app.store.Vacuum()
		mygo.RunOnMain(func() {
			u.maintBusy = false
			u.reloadUsage(true)
			if err != nil {
				u.setMessage(u.app.t("pref.storage.vacuum.failed"), true)
			} else {
				freed := before - after
				if freed < 0 {
					freed = 0
				}
				u.setMessage(fmt.Sprintf(u.app.t("pref.storage.vacuum.done"), formatBytes(freed)), false)
			}
			u.invalidatePref()
		})
	}()
}

// applyMaxStorage 在容量上限变更后立即按新上限在后台清理一次。
func (u *PreferencesUI) applyMaxStorage() {
	if u.maintBusy {
		return
	}
	u.maintBusy = true
	go func() {
		removed := u.app.store.Cleanup(u.app.settings.Get())
		mygo.RunOnMain(func() {
			u.maintBusy = false
			u.reloadUsage(true)
			if removed > 0 {
				if u.app.clipUI != nil {
					u.app.clipUI.reload()
				}
				u.setMessage(fmt.Sprintf(u.app.t("pref.storage.cleanupDone"), removed), false)
			}
			u.invalidatePref()
		})
	}()
}

func (u *PreferencesUI) invalidatePref() {
	if u.app.prefWin != nil && !u.app.prefWin.IsDestroyed() {
		u.app.prefWin.Invalidate()
	}
}

// storageBreakdown 画占用分布的环形图与文字图例。
func (u *PreferencesUI) storageBreakdown(c *ui.Context) {
	t := c.Theme()
	us := u.usage
	values := []int64{
		us.DatabaseBytes,
		us.DatabaseWALBytes + us.DatabaseSHMBytes + us.TempBytes,
		us.ResourcesBytes,
		us.SettingsBytes,
	}
	names := []string{
		u.app.t("pref.storage.db"),
		u.app.t("pref.storage.temps"),
		u.app.t("pref.storage.images"),
		u.app.t("pref.storage.settingsFile"),
	}
	descs := []string{
		"",
		fmt.Sprintf(u.app.t("pref.storage.temps.desc"),
			formatBytes(us.DatabaseWALBytes), formatBytes(us.DatabaseSHMBytes+us.TempBytes)),
		fmt.Sprintf(u.app.t("pref.storage.images.desc"), us.ResourcesFiles),
		"settings.json",
	}
	shares := make([]float64, len(values))
	for i, v := range values {
		shares[i] = float64(v)
	}
	slices := chart.Pie(shares, 0.02)
	pct := func(v int64) string {
		if us.TotalBytes <= 0 {
			return "0.0%"
		}
		return fmt.Sprintf("%.1f%%", float64(v)/float64(us.TotalBytes)*100)
	}

	const size, inner, outer = 150, 48, 72
	ui.Row(c).FillWidth().Padding(12, 8).Gap(24).AlignItems(ui.Center).Children(func() {
		ring := ui.Box(c).Size(size, size).Label(u.app.t("pref.storage.chart"))
		hover := -1
		if x, y, over := ring.PointerPosition(); over {
			if i, ok := chart.SliceAt(slices, x-size/2, y-size/2, inner, outer); ok {
				hover = i
			}
		}
		ring.Draw(func(p *ui.Painter, r ui.Rect) {
			for i, s := range slices {
				out := float32(outer - 3)
				if i == hover {
					out = outer
				}
				p.FillPath(chart.Sector(r.X+size/2, r.Y+size/2, inner, out, s), storagePalette[i])
			}
		})
		ring.Children(func() {
			ui.Column(c).Fill().Center().Children(func() {
				if hover >= 0 {
					ui.Text(c, names[hover]).FontSize(10).TextColor(t.TextMuted).SingleLine()
					ui.Text(c, formatBytes(values[hover])).FontSize(14).Bold().SingleLine()
					return
				}
				ui.Text(c, u.app.t("pref.storage.usage")).FontSize(10).TextColor(t.TextMuted)
				ui.Text(c, formatBytes(us.TotalBytes)).FontSize(14).Bold()
			})
		})

		ui.Column(c).Grow(1).Gap(8).Children(func() {
			for i, name := range names {
				u.storageLegendRow(c, i, name, descs[i], values[i], pct(values[i]))
			}
		})
	})
}

// storageLegendRow 是环形图右侧的一行图例：色块、名称、补充说明与数值。
func (u *PreferencesUI) storageLegendRow(c *ui.Context, i int, name, desc string, value int64, percent string) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(10, 10).Radius(3).Background(storagePalette[i])
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, name).FontSize(13).SingleLine()
			if desc != "" {
				ui.Text(c, desc).FontSize(11).TextColor(t.TextMuted).SingleLine()
			}
		})
		ui.Textf(c, "%s · %s", formatBytes(value), percent).FontSize(12).TextColor(t.TextMuted).SingleLine()
	})
}

// setMessage 在设置页底部显示一条提示，供主线程调用。
func (u *PreferencesUI) setMessage(text string, bad bool) {
	u.message = text
	u.messageBad = bad
	u.messageAt = time.Now().Add(4 * time.Second)
}

// finishBackup 结束导出/导入流程并重绘窗口，供主线程调用。
func (u *PreferencesUI) finishBackup(msg string, bad bool) {
	u.backupBusy = false
	if msg != "" {
		u.setMessage(msg, bad)
	}
	if u.app.prefWin != nil && !u.app.prefWin.IsDestroyed() {
		u.app.prefWin.Invalidate()
	}
}

func (u *PreferencesUI) exportBackup() {
	if u.backupBusy {
		return
	}
	u.backupBusy = true
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      u.app.prefWin,
			Title:       u.app.t("pref.storage.export"),
			DefaultPath: backupDefaultPath(),
			Filters:     []mygo.FileFilter{{Name: "EcoPaste Backup", Extensions: []string{"zip"}}},
		})
		if err != nil || path == "" {
			mygo.RunOnMain(func() { u.finishBackup("", false) })
			return
		}
		stats, err := u.app.ExportBackup(path)
		if err != nil {
			msg := u.app.t("pref.storage.export.failed")
			mygo.Dialog.Error(u.app.t("pref.storage.export"), msg+"\n"+err.Error())
			mygo.RunOnMain(func() { u.finishBackup(msg, true) })
			return
		}
		msg := fmt.Sprintf(u.app.t("pref.storage.export.done"), stats.Items, float64(stats.Bytes)/1024/1024)
		mygo.RunOnMain(func() { u.finishBackup(msg, false) })
	}()
}

func (u *PreferencesUI) importBackup() {
	if u.backupBusy {
		return
	}
	u.backupBusy = true
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  u.app.prefWin,
			Title:   u.app.t("pref.storage.import"),
			Filters: []mygo.FileFilter{{Name: "EcoPaste Backup", Extensions: []string{"zip"}}},
		})
		if err != nil || len(paths) == 0 {
			mygo.RunOnMain(func() { u.finishBackup("", false) })
			return
		}
		confirm, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:        u.app.prefWin,
			Type:          mygo.MessageQuestion,
			Title:         u.app.t("pref.storage.import"),
			Message:       u.app.t("pref.storage.import.confirm"),
			Buttons:       []string{u.app.t("pref.storage.import.confirm.ok"), u.app.t("pref.storage.cancel")},
			DefaultButton: 0,
			CancelButton:  1,
		})
		if err != nil || confirm.Button != 0 {
			mygo.RunOnMain(func() { u.finishBackup("", false) })
			return
		}
		stats, err := u.app.ImportBackup(paths[0])
		if err != nil {
			msg := u.app.t("pref.storage.import.failed")
			mygo.Dialog.Error(u.app.t("pref.storage.import"), err.Error())
			mygo.RunOnMain(func() { u.finishBackup(msg, true) })
			return
		}
		msg := fmt.Sprintf(u.app.t("pref.storage.import.done"), stats.Items, stats.Skipped)
		mygo.RunOnMain(func() {
			u.reloadUsage(true)
			u.app.clipUI.reload()
			u.app.invalidateAll()
			u.finishBackup(msg, false)
		})
	}()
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
			ui.Link(c, "github.com/wekerSnail/EcoPaste-go", projectURL)
		})
	})
}
