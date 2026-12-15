package main

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const clipboardPageSize = 100

// ClipboardUI 是剪贴板窗口的状态与绘制逻辑。
type ClipboardUI struct {
	app *App

	query    string
	rangeSel string
	category string
	groupID  string
	groups   []Group

	items       []Item
	total       int
	hasMore     bool
	loadingMore bool

	selected int
	list     ui.ListState
	search   ui.Handle

	pinned        bool
	showShortcuts bool
	showClear     bool

	// 被动模式：窗口以不激活方式显示，键盘由钩子按需接管。
	passive         bool
	passiveTakeover bool

	deleteOpen   bool
	deleteTarget string

	noteOpen   bool
	noteItemID string
	noteDraft  string

	groupOpen   bool
	groupEditID string
	groupDraft  string

	toast       string
	toastUntil  time.Time
	toastQueued bool

	pending func()

	// 缓存：图片、来源应用图标、文件图标。
	images    map[string]*ui.Bitmap
	appIcons  map[string]*ui.Bitmap
	fileIcons map[string]*ui.Bitmap
	entries   map[string]cachedEntry
}

type cachedEntry struct {
	entry FileEntry
	at    time.Time
}

func newClipboardUI(a *App) *ClipboardUI {
	u := &ClipboardUI{
		app:       a,
		rangeSel:  "all",
		selected:  -1,
		images:    map[string]*ui.Bitmap{},
		appIcons:  map[string]*ui.Bitmap{},
		fileIcons: map[string]*ui.Bitmap{},
		entries:   map[string]cachedEntry{},
	}
	u.resetList()
	u.reload()
	return u
}

func (a *ClipboardUI) resetList() {
	a.list = ui.ListState{}
	a.list.Key = func(i int) any {
		if i < 0 || i >= len(a.items) {
			return i
		}
		return a.items[i].ID
	}
	a.list.Label = func(i int) string {
		if i < 0 || i >= len(a.items) {
			return ""
		}
		return a.items[i].Summary
	}
	a.list.NearEnd = 20
	a.list.EndReached = func(last int) { a.loadMore() }
}

func (a *ClipboardUI) filter() Filter {
	return Filter{
		Keyword:  a.query,
		Range:    a.rangeSel,
		Category: a.category,
		GroupID:  a.groupID,
		Limit:    clipboardPageSize,
	}
}

func (a *ClipboardUI) reload() {
	prevID := ""
	if a.selected >= 0 && a.selected < len(a.items) {
		prevID = a.items[a.selected].ID
	}
	page, err := a.app.store.ListItems(a.filter())
	if err != nil {
		return
	}
	a.items = page.Items
	a.total = page.Total
	a.hasMore = len(a.items) < a.total
	a.selected = -1
	if prevID != "" {
		for i := range a.items {
			if a.items[i].ID == prevID {
				a.selected = i
				break
			}
		}
	}
	if a.selected < 0 && len(a.items) > 0 {
		a.selected = 0
	}
	a.loadGroups()
	if a.app.clipboardWin != nil && !a.app.clipboardWin.IsDestroyed() {
		a.app.clipboardWin.Invalidate()
	}
}

func (a *ClipboardUI) loadGroups() {
	groups, err := a.app.store.ListGroups()
	if err == nil {
		a.groups = groups
		if a.groupID != "" {
			found := false
			for _, g := range groups {
				if g.ID == a.groupID {
					found = true
					break
				}
			}
			if !found {
				a.groupID = ""
			}
		}
	}
}

func (a *ClipboardUI) loadMore() {
	if a.loadingMore || !a.hasMore {
		return
	}
	a.loadingMore = true
	f := a.filter()
	f.Offset = len(a.items)
	win := a.app.clipboardWin
	go func() {
		page, err := a.app.store.ListItems(f)
		mygo.RunOnMain(func() {
			a.loadingMore = false
			if err != nil || win == nil || win.IsDestroyed() {
				return
			}
			a.items = append(a.items, page.Items...)
			a.total = page.Total
			a.hasMore = len(a.items) < a.total
			win.Invalidate()
		})
	}()
}

// handleInsert 在采集到新记录后刷新列表；窗口隐藏时等下次打开再刷新。
func (a *ClipboardUI) handleInsert() {
	win := a.app.clipboardWin
	if win == nil || win.IsDestroyed() || !win.IsVisible() {
		return
	}
	atTop := a.selected <= 1
	a.reload()
	if atTop {
		a.selected = 0
		a.list.ScrollTo(0, ui.Start)
	}
}

func (a *ClipboardUI) prepareOpen() {
	s := a.app.settings.Get()
	if s.Clipboard.Search.ClearOnHide {
		a.query = ""
	}
	a.passiveTakeover = false
	a.reload()
	if s.Clipboard.Window.ScrollToTopOnOpen {
		a.list.ScrollTo(0, ui.Start)
	}
}

// focusSearch 聚焦搜索框；窗口取到焦点后再确认一次，避免激活时序丢焦点。
func (a *ClipboardUI) focusSearch() {
	a.search.Focus()
	go func() {
		time.Sleep(80 * time.Millisecond)
		mygo.RunOnMain(func() {
			win := a.app.clipboardWin
			if win == nil || win.IsDestroyed() || !win.IsFocused() {
				return
			}
			a.search.Focus()
		})
	}()
}

func (a *ClipboardUI) afterShow() {
	if a.app.settings.Get().Clipboard.Window.ScrollToTopOnOpen {
		a.list.ScrollTo(0, ui.Start)
	}
	if a.app.clipboardWin != nil {
		a.app.clipboardWin.Invalidate()
	}
}

func (a *ClipboardUI) onFocus() {
	a.setPassive(false)
	if a.app.clipboardWin != nil {
		a.app.clipboardWin.Invalidate()
	}
}

func (a *ClipboardUI) onHide() {
	a.setPassive(false)
	if a.app.settings.Get().Clipboard.Search.ClearOnHide && a.query != "" {
		a.query = ""
		a.reload()
	}
}

// setPassive 标记窗口是否以不激活方式显示；取得焦点或隐藏后回到普通模式。
func (a *ClipboardUI) setPassive(on bool) {
	a.passive = on
	if !on {
		a.passiveTakeover = false
	}
}

// onPassiveTakeover 在钩子首次接管键盘时调用，只更新提示状态。
func (a *ClipboardUI) onPassiveTakeover() {
	a.passive = true
	a.passiveTakeover = true
	if win := a.app.clipboardWin; win != nil && !win.IsDestroyed() {
		win.Invalidate()
	}
}

// passiveHint 是被动模式下底部的键盘状态提示。
func (a *ClipboardUI) passiveHint() string {
	if a.passiveTakeover {
		return a.app.t("passive.active")
	}
	ps := a.app.settings.Get().Shortcuts.Panel
	keys := append(displayShortcutParts(ps.SelectPrev), displayShortcutParts(ps.SelectNext)...)
	if len(keys) == 0 {
		keys = []string{displayKeyName("Up"), displayKeyName("Down")}
	}
	return a.app.t("passive.hint", strings.Join(keys, " / "))
}

// ---------------------------------------------------------------- 视图

func (a *ClipboardUI) view(c *ui.Context) {
	t, p := a.app.theme()
	c.SetTheme(t)
	_ = p

	ui.Column(c).Fill().Background(t.Background).Radius(10).Border(1, t.Border).Clip().Children(func() {
		a.header(c)
		a.groupBar(c)
		a.listView(c)
		a.footer(c)
	})

	if a.noteOpen {
		a.noteModal(c)
	}
	if a.groupOpen {
		a.groupModal(c)
	}
	if a.showClear {
		a.clearModal(c)
	}
	if a.deleteOpen {
		a.deleteModal(c)
	}
	if a.toast != "" && time.Now().Before(a.toastUntil) {
		a.toastView(c)
		if !a.toastQueued {
			a.toastQueued = true
			c.After(time.Until(a.toastUntil))
		}
	} else if a.toast != "" {
		a.toast = ""
		a.toastQueued = false
	}

	if a.pending != nil {
		fn := a.pending
		a.pending = nil
		fn()
		c.Invalidate()
	}
}

func (a *ClipboardUI) header(c *ui.Context) {
	t := c.Theme()
	body := a.search
	ui.Row(c).Padding(12, 12, 8, 12).Gap(4).AlignItems(ui.Center).DragWindow().Children(func() {
		ui.Image(c, appLogo()).Size(20, 20)
		ui.Box(c).Grow(1)

		sf := ui.SearchField(c, &a.query).Width(160).Height(24).FontSize(12).
			Placeholder(a.app.t("search")).Label(a.app.t("search")).Bind(&a.search)
		if sf.Changed() {
			a.selected = 0
			a.reload()
		}
		// 粘贴快捷键仍是回车时，搜索框里的回车也算作粘贴高亮项。
		if sf.Submitted() && !a.noteOpen && !a.groupOpen &&
			isPlainShortcut(a.app.settings.Get().Shortcuts.Panel.PasteSelected, ui.KeyEnter) {
			a.pasteSelected(false)
		}
		_ = body

		pinBtn := iconButton(c, iconPin, a.app.t(map[bool]string{true: "unpin", false: "pin"}[a.pinned]), a.pinned)
		if pinBtn.Clicked() {
			a.pinned = !a.pinned
		}

		more := iconButton(c, iconMore, a.app.t("more"), false)
		if more.Clicked() {
			a.openMoreMenu()
		}
	})
	_ = t
}

func (a *ClipboardUI) openMoreMenu() {
	win := a.app.clipboardWin
	if win == nil {
		return
	}
	mygo.NewMenu([]*mygo.MenuItem{
		{Label: a.app.t("settings"), Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.app.showPreferences()
		}},
		mygo.Separator(),
		{Label: a.app.t("clear"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showClear = true
		}},
	}).Popup(win)
}

func (a *ClipboardUI) groupBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(0, 12, 8, 12).Gap(4).AlignItems(ui.Center).DragWindow().Children(func() {
		if b := a.filterButton(c, iconClipboard, a.app.t("all"), a.rangeSel == "all"); b.Clicked() {
			a.rangeSel = "all"
			a.reload()
		}
		if b := a.filterButton(c, iconStar, a.app.t("favorite"), a.rangeSel == "favorite"); b.Clicked() {
			a.rangeSel = "favorite"
			a.reload()
		}
		separator(c)
		if b := a.filterButton(c, iconType, a.app.t("text"), a.category == "text"); b.Clicked() {
			a.toggleCategory("text")
		}
		if b := a.filterButton(c, iconImage, a.app.t("image"), a.category == "image"); b.Clicked() {
			a.toggleCategory("image")
		}
		if b := a.filterButton(c, iconFolder, a.app.t("files"), a.category == "files"); b.Clicked() {
			a.toggleCategory("files")
		}
		separator(c)

		for i := range a.groups {
			g := &a.groups[i]
			if g.IsHidden {
				continue
			}
			sel := a.groupID == g.ID
			b := a.filterButton(c, iconFolder, g.Name, sel)
			b.ContextMenu(func(m *ui.Menu) {
				if m.Item(a.app.t("group.edit")).Chosen() {
					a.groupEditID = g.ID
					a.groupDraft = g.Name
					a.groupOpen = true
				}
				if m.Item(a.app.t("group.delete")).Chosen() {
					id := g.ID
					a.pending = func() {
						_ = a.app.store.DeleteGroup(id)
						if a.groupID == id {
							a.groupID = ""
						}
						a.reload()
					}
				}
			})
			if b.Clicked() {
				if a.groupID == g.ID {
					a.groupID = ""
				} else {
					a.groupID = g.ID
				}
				a.reload()
			}
		}

		if b := a.filterButton(c, iconPlus, a.app.t("newGroup"), false); b.Clicked() {
			a.groupEditID = ""
			a.groupDraft = ""
			a.groupOpen = true
		}
	})
	_ = t
}

func (a *ClipboardUI) filterButton(c *ui.Context, icon *ui.SVG, tooltip string, selected bool) ui.Element {
	t := c.Theme()
	b := ui.Row(c).Size(24, 24).Radius(6).AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer)
	b.Label(tooltip).Tooltip(tooltip)
	if selected {
		b.Background(t.Accent)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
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

func (a *ClipboardUI) toggleCategory(value string) {
	if a.category == value {
		a.category = ""
	} else {
		a.category = value
	}
	a.reload()
}

func (a *ClipboardUI) listView(c *ui.Context) {
	t := c.Theme()
	if len(a.items) == 0 {
		ui.Column(c).Grow(1).Children(func() {
			a.emptyState(c)
		})
	} else {
		listEl := ui.List(c, &a.list, len(a.items)).Grow(1).Padding(0, 12, 12, 12).Gap(12)
		listEl.Rows(func(row ui.ListRow) {
			a.card(row, t)
		})
		if listEl.Submitted() {
			a.pasteSelected(false)
		}
	}

	a.handleShortcuts(c)
}

func (a *ClipboardUI) card(row ui.ListRow, t *ui.Theme) {
	if row.Index < 0 || row.Index >= len(a.items) {
		return
	}
	c := row.Context
	it := &a.items[row.Index]
	selected := row.Index == a.selected
	hovered := row.Hovered()
	settings := a.app.settings.Get().Clipboard

	selBg := ui.Hex("#e6f4ff")
	if t.Dark {
		selBg = ui.Hex("#111d2c")
	}

	card := ui.Column(c).Padding(8).Gap(6).Radius(8).Border(1, t.Border).Cursor(ui.CursorPointer)
	if selected {
		card.BorderColor(t.Accent).Background(selBg)
	} else if it.IsPinned {
		card.BorderColor(t.Accent)
	}
	card.Label(it.Summary)

	card.ContextMenu(func(m *ui.Menu) {
		a.cardMenu(m, it)
	})

	card.Children(func() {
		// 顶部：来源应用、类型、时间 / 快捷操作。
		ui.Row(c).Height(20).AlignItems(ui.Center).Gap(4).Children(func() {
			ui.Image(c, a.sourceIcon(it)).Size(16, 16)
			ui.Text(c, itemTypeLabel(a.app, it)).FontSize(12).TextColor(t.TextMuted).SingleLine()
			ui.Box(c).Grow(1)
			if hovered {
				if b := actionButton(c, iconCopy, a.app.t("menu.copy"), false); b.Clicked() {
					a.pending = func() { a.copyItem(it, false) }
				}
				starIcon := iconStar
				if it.IsFavorite {
					starIcon = iconStarFilled
				}
				if b := actionButton(c, starIcon, a.app.t(map[bool]string{true: "menu.unstar", false: "menu.star"}[it.IsFavorite]), false); b.Clicked() {
					a.pending = func() { a.toggleFavorite(it) }
				}
				if b := actionButton(c, iconPin, a.app.t(map[bool]string{true: "menu.unpin", false: "menu.pin"}[it.IsPinned]), false); b.Clicked() {
					a.pending = func() { a.togglePinned(it) }
				}
				if b := actionButton(c, iconTrash, a.app.t("menu.delete"), true); b.Clicked() {
					a.pending = func() { a.requestDelete(it) }
				}
			} else {
				ui.Text(c, it.CreatedAtText).FontSize(12).TextColor(t.TextMuted).SingleLine()
			}
		})

		// 主体。
		if it.Note != "" && !hovered {
			ui.Row(c).Gap(4).AlignItems(ui.Start).Children(func() {
				ui.Icon(c, iconPencil).FontSize(11).TextColor(t.Warning).Margin(3, 0, 0, 0)
				ui.Text(c, it.Note).FontSize(13).TextColor(t.TextMuted).MaxLines(2).Grow(1)
			})
		} else {
			a.cardBody(c, it, settings)
		}

		// 右下角状态。
		if it.IsPinned || (it.IsSensitive && it.Kind == KindText) {
			ui.Row(c).Absolute().Right(8).Bottom(6).Gap(4).Children(func() {
				if it.IsPinned {
					ui.Icon(c, iconPin).FontSize(16).TextColor(t.TextMuted)
				}
				if it.IsSensitive && it.Kind == KindText {
					ui.Icon(c, iconKey).FontSize(16).TextColor(t.TextMuted)
				}
			})
		}
	})

	if card.RowClicked() {
		a.onRowClick(it)
	}
	if card.RowDoubleClicked() {
		a.onRowDoubleClick(it)
	}
}

func (a *ClipboardUI) cardBody(c *ui.Context, it *Item, settings ClipboardSettings) {
	t := c.Theme()
	switch it.Kind {
	case KindImage:
		if bm := a.imageBitmap(it.ImageFile); bm != nil {
			ui.Image(c, bm).FillWidth().MaxHeight(float32(settings.Display.ImageMaxHeight)).Fit(ui.Contain)
		}
		return
	case KindFiles:
		paths := it.ParseFiles()
		if len(paths) == 1 && isImagePath(paths[0]) {
			if bm := a.imageBitmap(paths[0]); bm != nil {
				ui.Image(c, bm).FillWidth().MaxHeight(float32(settings.Display.ImageMaxHeight)).Fit(ui.Contain)
				return
			}
		}
		max := settings.Display.FileMaxCount
		if max < 1 {
			max = 3
		}
		for i, path := range paths {
			if i >= max {
				ui.Textf(c, "+%d", len(paths)-max).FontSize(12).TextColor(t.TextMuted)
				break
			}
			entry := a.fileEntry(path)
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				if bm := a.fileIcon(path); bm != nil {
					ui.Image(c, bm).Size(18, 18)
				} else {
					ui.Icon(c, iconFileText).FontSize(14).TextColor(t.TextMuted)
				}
				name := ui.Text(c, entry.Name).FontSize(14).SingleLine().Grow(1)
				if !entry.Exists {
					name.Strikethrough()
				}
			})
		}
		return
	}

	if it.SubKind == SubColor {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			sw := ui.Box(c).Size(18, 18).Radius(4).Border(1, t.Border)
			if col, ok := parseCSSColor(it.SearchText); ok {
				sw.Background(col)
			}
			ui.Text(c, strings.TrimSpace(it.SearchText)).FontSize(14).SingleLine()
		})
		return
	}

	text := it.Summary
	if text == "" {
		text = it.SearchText
	}
	lines := settings.Display.TextMaxLines
	if lines < 1 {
		lines = 3
	}
	w, _ := c.Size()
	textWidth := w - 42
	ui.Text(c, text).FontSize(14).Width(textWidth).MaxLines(lines).Ellipsis("…")
}

func (a *ClipboardUI) emptyState(c *ui.Context) {
	t := c.Theme()
	iconColor := ui.RGBA(0, 0, 0, 0.15)
	if t.Dark {
		iconColor = ui.RGBA(255, 255, 255, 0.15)
	}
	ui.Column(c).Fill().Center().Gap(8).Children(func() {
		ui.Icon(c, iconClipboard).FontSize(40).TextColor(iconColor)
		title := a.app.t("empty.title")
		hint := a.app.t("empty.hint")
		if a.query != "" {
			title = a.app.t("empty.search")
			hint = a.app.t("empty.searchHint")
		}
		ui.Text(c, title).FontSize(14).TextColor(t.TextMuted)
		ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted)
	})
}

func (a *ClipboardUI) footer(c *ui.Context) {
	t := c.Theme()
	rows := a.shortcutHelpRows()
	var anchor ui.Element
	ui.Row(c).Padding(12, 4, 12, 4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.app.t("footer.total", a.total)).FontSize(12).TextColor(t.TextMuted)
		ui.Box(c).Grow(1)
		if a.passive {
			ui.Text(c, a.passiveHint()).FontSize(12).TextColor(t.Accent)
		}
		if len(rows) > 0 {
			anchor = iconButton(c, iconKeyboard, a.app.t("footer.shortcuts"), false)
			if anchor.Clicked() {
				a.showShortcuts = !a.showShortcuts
			}
		}
	})
	if anchor.Valid() {
		ui.Popover(c, anchor, &a.showShortcuts, func() {
			a.shortcutPanel(c)
		})
	}
}

type shortcutHelpRow struct {
	label string
	keys  []string
}

// shortcutHelpRows 按当前配置生成帮助内容，未绑定的动作不显示。
func (a *ClipboardUI) shortcutHelpRows() []shortcutHelpRow {
	ps := a.app.settings.Get().Shortcuts.Panel
	rows := []shortcutHelpRow{
		{a.app.t("shortcut.pasteSelected"), displayShortcutParts(ps.PasteSelected)},
		{a.app.t("shortcut.pasteSelectedPlain"), displayShortcutParts(ps.PasteSelectedPlain)},
		{a.app.t("shortcut.pasteNth"), displayRangeParts(ps.PasteNth)},
		{a.app.t("shortcut.copySelected"), displayShortcutParts(ps.CopySelected)},
		{a.app.t("shortcut.openSelected"), displayShortcutParts(ps.OpenSelected)},
		{a.app.t("shortcut.noteSelected"), displayShortcutParts(ps.NoteSelected)},
		{a.app.t("shortcut.favoriteSelected"), displayShortcutParts(ps.FavoriteSelected)},
		{a.app.t("shortcut.pinSelected"), displayShortcutParts(ps.PinSelected)},
		{a.app.t("shortcut.deleteSelected"), displayShortcutParts(ps.DeleteSelected)},
		{a.app.t("shortcut.navigate"), append(displayShortcutParts(ps.SelectPrev), displayShortcutParts(ps.SelectNext)...)},
		{a.app.t("shortcut.focusSearch"), displayShortcutParts(ps.FocusSearch)},
		{a.app.t("shortcut.toggleRange"), displayShortcutParts(ps.ToggleRange)},
		{a.app.t("shortcut.switchCategory"), append(displayShortcutParts(ps.CategoryPrev), displayShortcutParts(ps.CategoryNext)...)},
		{a.app.t("shortcut.createGroup"), displayShortcutParts(ps.CreateGroup)},
		{a.app.t("shortcut.pinWindow"), displayShortcutParts(ps.PinWindow)},
		{a.app.t("shortcut.showShortcuts"), displayShortcutParts(ps.ShowShortcuts)},
		{a.app.t("shortcut.openPreference"), displayShortcutParts(ps.OpenPreference)},
		{a.app.t("shortcut.closeWindow"), displayShortcutParts(ps.CloseWindow)},
	}
	out := rows[:0]
	for _, row := range rows {
		if len(row.keys) > 0 {
			out = append(out, row)
		}
	}
	return out
}

func (a *ClipboardUI) shortcutPanel(c *ui.Context) {
	t := c.Theme()
	rows := a.shortcutHelpRows()
	if len(rows) == 0 {
		return
	}
	ui.Column(c).Width(300).Padding(12).Gap(2).Radius(8).Background(t.Background).
		Border(1, t.Border).Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, 0.22)).
		Children(func() {
			ui.Text(c, a.app.t("footer.shortcuts")).FontSize(13).Bold().Padding(0, 0, 4, 0)
			ui.Scroll(c).Height(320).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					for _, row := range rows {
						shortcutRow(c, row.label, row.keys...)
					}
				})
			})
		})
}

// ---------------------------------------------------------------- 操作

func (a *ClipboardUI) selectedItem() *Item {
	if a.selected < 0 || a.selected >= len(a.items) {
		return nil
	}
	return &a.items[a.selected]
}

func (a *ClipboardUI) pasteSelected(plain bool) {
	it := a.selectedItem()
	if it == nil {
		return
	}
	if a.app.settings.Get().Clipboard.Content.PastePlain {
		plain = true
	}
	a.app.hidePreview()
	item := *it
	a.pending = func() {
		a.app.clip.WriteItem(&item, plain)
		if a.app.settings.Get().Clipboard.Content.UpdateOnReuse {
			_ = a.app.store.TouchItem(item.ID)
		}
		a.app.hideClipboard()
		go func() {
			time.Sleep(90 * time.Millisecond)
			mygo.RunOnMain(sendPasteKeystroke)
		}()
	}
}

func (a *ClipboardUI) copyItem(it *Item, plain bool) {
	if err := a.app.clip.WriteItem(it, plain); err != nil {
		return
	}
	a.app.hidePreview()
	if a.app.settings.Get().Clipboard.Content.UpdateOnReuse {
		_ = a.app.store.TouchItem(it.ID)
	}
	a.showToast(a.app.t("copied"))
	if a.app.settings.Get().Clipboard.Content.CopyThenHideWindow {
		a.app.hideClipboard()
	}
}

func (a *ClipboardUI) toggleFavorite(it *Item) {
	next, err := a.app.store.SetFavorite(it.ID, !it.IsFavorite)
	if err != nil {
		return
	}
	if next {
		a.showToast(a.app.t("favorite.added"))
	} else {
		a.showToast(a.app.t("favorite.removed"))
	}
	a.reload()
}

func (a *ClipboardUI) togglePinned(it *Item) {
	next, err := a.app.store.SetPinned(it.ID, !it.IsPinned)
	if err != nil {
		return
	}
	if next {
		a.showToast(a.app.t("pinned.added"))
	} else {
		a.showToast(a.app.t("pinned.removed"))
	}
	a.reload()
}

func (a *ClipboardUI) requestDelete(it *Item) {
	s := a.app.settings.Get().Clipboard.Content
	if it.IsFavorite && !s.DeleteFavoriteItems {
		return
	}
	if it.IsPinned && !s.DeletePinnedItems {
		return
	}
	need := (!it.IsFavorite && !it.IsPinned && s.DeleteConfirm) ||
		(it.IsFavorite && s.DeleteFavoriteConfirm) ||
		(it.IsPinned && s.DeletePinnedConfirm)
	if need {
		a.deleteTarget = it.ID
		a.deleteOpen = true
		return
	}
	a.deleteItem(it.ID)
}

func (a *ClipboardUI) deleteItem(id string) {
	_ = a.app.store.DeleteItem(id)
	a.app.hidePreview()
	a.showToast(a.app.t("deleted"))
	a.reload()
}

func (a *ClipboardUI) openSelected() {
	it := a.selectedItem()
	if it == nil {
		return
	}
	switch {
	case it.SubKind == SubURL:
		_ = mygo.Shell.OpenExternal(it.SearchText)
		a.app.hideClipboard()
	case it.SubKind == SubEmail:
		_ = mygo.Shell.OpenExternal("mailto:" + strings.TrimSpace(it.SearchText))
		a.app.hideClipboard()
	case it.Kind == KindFiles:
		paths := it.ParseFiles()
		if len(paths) > 0 {
			mygo.Shell.ShowItemInFolder(paths[0])
			a.app.hideClipboard()
		}
	case it.SubKind == SubPath:
		mygo.Shell.ShowItemInFolder(strings.TrimSpace(it.SearchText))
		a.app.hideClipboard()
	}
}

func (a *ClipboardUI) openNote(it *Item) {
	a.noteItemID = it.ID
	a.noteDraft = it.Note
	a.noteOpen = true
}

func (a *ClipboardUI) saveNote() {
	id := a.noteItemID
	note := strings.TrimSpace(a.noteDraft)
	_ = a.app.store.SetNote(id, note)
	if note != "" && a.app.settings.Get().Clipboard.Content.AutoFavorite {
		_, _ = a.app.store.SetFavorite(id, true)
	}
	a.noteOpen = false
	a.showToast(a.app.t("note.saved"))
	a.reload()
}

func (a *ClipboardUI) saveImage(it *Item) {
	win := a.app.clipboardWin
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       a.app.t("menu.saveImage"),
			DefaultPath: "image.png",
			Filters:     []mygo.FileFilter{{Name: "PNG", Extensions: []string{"png"}}},
		})
		if err != nil || path == "" {
			return
		}
		data, err := os.ReadFile(it.ImageFile)
		if err != nil {
			return
		}
		_ = os.WriteFile(path, data, 0o644)
	}()
}

func (a *ClipboardUI) cardMenu(m *ui.Menu, it *Item) {
	if m.Item(a.app.t("menu.paste")).Shortcut(0, ui.KeyEnter).Chosen() {
		a.pasteSelected(false)
	}
	if m.Item(a.app.t("menu.pastePlain")).Chosen() {
		a.pasteSelected(true)
	}
	if m.Item(a.app.t("menu.copy")).Shortcut(ui.Cmd, ui.KeyC).Chosen() {
		a.copyItem(it, false)
	}
	if m.Item(a.app.t("menu.copyPlain")).Chosen() {
		a.copyItem(it, true)
	}
	if it.SubKind == SubURL && m.Item(a.app.t("menu.openLink")).Chosen() {
		_ = mygo.Shell.OpenExternal(it.SearchText)
		a.app.hideClipboard()
	}
	if it.SubKind == SubEmail && m.Item(a.app.t("menu.sendEmail")).Chosen() {
		_ = mygo.Shell.OpenExternal("mailto:" + strings.TrimSpace(it.SearchText))
		a.app.hideClipboard()
	}
	if (it.Kind == KindFiles || it.SubKind == SubPath) && m.Item(a.app.t("menu.reveal")).Chosen() {
		target := it.SearchText
		if it.Kind == KindFiles {
			if paths := it.ParseFiles(); len(paths) > 0 {
				target = paths[0]
			}
		}
		mygo.Shell.ShowItemInFolder(strings.TrimSpace(target))
	}
	if it.Kind == KindImage && m.Item(a.app.t("menu.saveImage")).Chosen() {
		a.saveImage(it)
	}
	m.Separator()
	if it.IsFavorite {
		if m.Item(a.app.t("menu.unstar")).Shortcut(ui.Cmd, ui.KeyD).Chosen() {
			a.pending = func() { a.toggleFavorite(it) }
		}
	} else if m.Item(a.app.t("menu.star")).Shortcut(ui.Cmd, ui.KeyD).Chosen() {
		a.pending = func() { a.toggleFavorite(it) }
	}
	if it.IsPinned {
		if m.Item(a.app.t("menu.unpin")).Shortcut(ui.Cmd, ui.KeyT).Chosen() {
			a.pending = func() { a.togglePinned(it) }
		}
	} else if m.Item(a.app.t("menu.pin")).Shortcut(ui.Cmd, ui.KeyT).Chosen() {
		a.pending = func() { a.togglePinned(it) }
	}
	if m.Item(a.app.t("menu.note")).Shortcut(ui.Cmd, ui.KeyM).Chosen() {
		a.openNote(it)
	}
	m.Separator()
	m.Submenu(a.app.t("menu.moveToGroup"), func(sub *ui.Menu) {
		if sub.Item(a.app.t("menu.noGroup")).Radio(it.GroupID == "").Chosen() {
			a.pending = func() {
				_ = a.app.store.SetGroup(it.ID, "")
				a.reload()
			}
		}
		for i := range a.groups {
			g := &a.groups[i]
			if sub.Item(g.Name).Radio(it.GroupID == g.ID).Chosen() {
				id := g.ID
				a.pending = func() {
					_ = a.app.store.SetGroup(it.ID, id)
					a.showToast(a.app.t("group.moved"))
					a.reload()
				}
			}
		}
	})
	if m.Item(a.app.t("menu.delete")).Shortcut(ui.Cmd, ui.KeyBackspace).Chosen() {
		a.pending = func() { a.requestDelete(it) }
	}
}

func (a *ClipboardUI) onRowClick(it *Item) {
	for i := range a.items {
		if &a.items[i] == it {
			a.selected = i
			a.list.ScrollIntoView(i)
			break
		}
	}
	if a.selected < 0 {
		return
	}
	// RowClicked 不会让引擎再构建一遍，而高亮是在构建时按 selected 算的，
	// 这里主动请求重建，否则要等到下一个事件才刷新选中态。
	if a.app.clipboardWin != nil && !a.app.clipboardWin.IsDestroyed() {
		a.app.clipboardWin.Invalidate()
	}
	switch a.app.settings.Get().Clipboard.Content.AutoPaste {
	case AutoPasteSingleClickPaste:
		if a.selected >= 0 && a.selected < len(a.items) && a.items[a.selected].ID == it.ID {
			a.pasteSelected(false)
		}
	case AutoPasteSingleClickCopy:
		a.pending = func() { a.copyItem(it, false) }
	}
}

func (a *ClipboardUI) onRowDoubleClick(it *Item) {
	switch a.app.settings.Get().Clipboard.Content.AutoPaste {
	case AutoPasteDoubleClickPaste:
		a.pasteSelected(false)
	case AutoPasteDoubleClickCopy:
		a.pending = func() { a.copyItem(it, false) }
	}
}

func (a *ClipboardUI) handleShortcuts(c *ui.Context) {
	ps := a.app.settings.Get().Shortcuts.Panel

	if shortcutMatches(c, ps.SelectNext) {
		a.moveSelection(1)
	}
	if shortcutMatches(c, ps.SelectPrev) {
		a.moveSelection(-1)
	}
	if c.Shortcut(0, ui.KeyHome) {
		if len(a.items) > 0 {
			a.selected = 0
			a.list.ScrollIntoView(0)
		}
	}
	if c.Shortcut(0, ui.KeyEnd) {
		if len(a.items) > 0 {
			a.selected = len(a.items) - 1
			a.list.ScrollIntoView(a.selected)
		}
	}
	if c.Shortcut(0, ui.KeySpace) && !a.search.Focused(c) && !a.noteOpen && !a.groupOpen {
		a.togglePreview()
	}
	if shortcutMatches(c, ps.PasteSelected) && !a.noteOpen && !a.groupOpen {
		a.pasteSelected(false)
	}
	if shortcutMatches(c, ps.FocusSearch) {
		a.search.Focus()
	}
	if shortcutMatches(c, ps.CopySelected) {
		if it := a.selectedItem(); it != nil {
			a.pending = func() { a.copyItem(it, false) }
		}
	}
	if shortcutMatches(c, ps.OpenSelected) {
		a.openSelected()
	}
	if shortcutMatches(c, ps.FavoriteSelected) {
		if it := a.selectedItem(); it != nil {
			a.pending = func() { a.toggleFavorite(it) }
		}
	}
	if shortcutMatches(c, ps.PinSelected) {
		if it := a.selectedItem(); it != nil {
			a.pending = func() { a.togglePinned(it) }
		}
	}
	if shortcutMatches(c, ps.NoteSelected) {
		if it := a.selectedItem(); it != nil {
			a.openNote(it)
		}
	}
	if shortcutMatches(c, ps.DeleteSelected) {
		if it := a.selectedItem(); it != nil {
			a.pending = func() { a.requestDelete(it) }
		}
	}
	if shortcutMatches(c, ps.ToggleRange) {
		if a.rangeSel == "all" {
			a.rangeSel = "favorite"
		} else {
			a.rangeSel = "all"
		}
		a.reload()
	}
	if shortcutMatches(c, ps.CreateGroup) {
		a.groupEditID = ""
		a.groupDraft = ""
		a.groupOpen = true
	}
	if shortcutMatches(c, ps.PinWindow) {
		a.pinned = !a.pinned
	}
	if shortcutMatches(c, ps.ShowShortcuts) && len(a.shortcutHelpRows()) > 0 {
		a.showShortcuts = !a.showShortcuts
	}
	if shortcutMatches(c, ps.OpenPreference) {
		a.app.showPreferences()
	}
	if shortcutMatches(c, ps.CategoryPrev) {
		a.cycleCategory(-1)
	}
	if shortcutMatches(c, ps.CategoryNext) {
		a.cycleCategory(1)
	}
	if shortcutMatches(c, ps.PasteSelectedPlain) {
		a.pasteSelected(true)
	}
	if shortcutMatches(c, ps.CloseWindow) {
		a.closeShortcut(a.search.Focused(c))
	}

	// 修饰键 + 数字 1..9 / 0 快速粘贴。
	if mods, ok := parseModifierPrefix(ps.PasteNth); ok {
		keys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9, ui.Key0}
		for i, k := range keys {
			if c.Shortcut(mods, k) {
				a.pasteNthItem(i)
				break
			}
		}
	}
}

// closeShortcut 关闭最上层的浮层，都没有了就隐藏窗口。
func (a *ClipboardUI) closeShortcut(searchFocused bool) {
	switch {
	case a.showShortcuts:
		a.showShortcuts = false
	case a.noteOpen:
		a.noteOpen = false
	case a.groupOpen:
		a.groupOpen = false
	case a.showClear:
		a.showClear = false
	case a.deleteOpen:
		a.deleteOpen = false
	case a.app.previewVisible():
		a.app.hidePreview()
	case a.query != "" && !searchFocused:
		a.query = ""
		a.reload()
	default:
		a.app.hideClipboard()
	}
}

// matchesShortcut 报告 mods+key 是否恰好是加速器 value 绑定的按键。
func matchesShortcut(mods ui.Modifiers, key ui.Key, value string) bool {
	m, k, ok := parseAccelerator(value)
	return ok && m == mods && k == key
}

func isNavKey(k ui.Key) bool {
	switch k {
	case ui.KeyUp, ui.KeyDown, ui.KeyLeft, ui.KeyRight,
		ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown:
		return true
	}
	return false
}

// passiveShouldHandle 决定被动模式下这次按键是否由面板消费。未接管时只有
// 不带修饰键的导航键会触发接管；接管后凡是绑定了面板动作的键都归面板，其余
// 按键照常发给原来的窗口。只读设置，可以在钩子线程调用。
func (a *ClipboardUI) passiveShouldHandle(mods ui.Modifiers, key ui.Key, takeover bool) bool {
	ps := a.app.settings.Get().Shortcuts.Panel
	if !takeover {
		if mods != 0 {
			return false
		}
		return matchesShortcut(mods, key, ps.SelectPrev) ||
			matchesShortcut(mods, key, ps.SelectNext) ||
			matchesShortcut(mods, key, ps.CategoryPrev) ||
			matchesShortcut(mods, key, ps.CategoryNext) ||
			isNavKey(key)
	}
	if mods == 0 && (isNavKey(key) || key == ui.KeySpace) {
		return true
	}
	for _, spec := range panelShortcutSpecs {
		if matchesShortcut(mods, key, spec.Get(ps)) {
			return true
		}
	}
	return false
}

// handlePassiveKey 在主线程执行被动模式接管后的按键，动作与 handleShortcuts
// 保持一致。窗口没有焦点，需要输入的动作（搜索、弹窗）直接升级为真焦点。
func (a *ClipboardUI) handlePassiveKey(mods ui.Modifiers, key ui.Key) {
	ps := a.app.settings.Get().Shortcuts.Panel
	match := func(v string) bool { return matchesShortcut(mods, key, v) }
	modal := a.noteOpen || a.groupOpen || a.showClear || a.deleteOpen

	switch {
	case match(ps.CloseWindow):
		a.closeShortcut(false)
	case modal:
		a.app.activateClipboardWindow()
	case match(ps.SelectNext):
		a.moveSelection(1)
	case match(ps.SelectPrev):
		a.moveSelection(-1)
	case match(ps.CategoryNext):
		a.cycleCategory(1)
	case match(ps.CategoryPrev):
		a.cycleCategory(-1)
	case mods == 0 && key == ui.KeyHome:
		if len(a.items) > 0 {
			a.selected = 0
			a.list.ScrollIntoView(0)
		}
	case mods == 0 && key == ui.KeyEnd:
		if len(a.items) > 0 {
			a.selected = len(a.items) - 1
			a.list.ScrollIntoView(a.selected)
		}
	case mods == 0 && key == ui.KeySpace:
		a.togglePreview()
	case match(ps.PasteSelected):
		a.pasteSelected(false)
	case match(ps.PasteSelectedPlain):
		a.pasteSelected(true)
	case match(ps.CopySelected):
		if it := a.selectedItem(); it != nil {
			item := *it
			a.pending = func() { a.copyItem(&item, false) }
		}
	case match(ps.OpenSelected):
		a.openSelected()
	case match(ps.FavoriteSelected):
		if it := a.selectedItem(); it != nil {
			item := *it
			a.pending = func() { a.toggleFavorite(&item) }
		}
	case match(ps.PinSelected):
		if it := a.selectedItem(); it != nil {
			item := *it
			a.pending = func() { a.togglePinned(&item) }
		}
	case match(ps.NoteSelected):
		if it := a.selectedItem(); it != nil {
			a.openNote(it)
			a.app.activateClipboardWindow()
		}
	case match(ps.DeleteSelected):
		if it := a.selectedItem(); it != nil {
			item := *it
			a.pending = func() { a.requestDelete(&item) }
		}
	case match(ps.ToggleRange):
		if a.rangeSel == "all" {
			a.rangeSel = "favorite"
		} else {
			a.rangeSel = "all"
		}
		a.reload()
	case match(ps.CreateGroup):
		a.groupEditID = ""
		a.groupDraft = ""
		a.groupOpen = true
		a.app.activateClipboardWindow()
	case match(ps.PinWindow):
		a.pinned = !a.pinned
	case match(ps.ShowShortcuts):
		a.showShortcuts = !a.showShortcuts
	case match(ps.OpenPreference):
		a.app.showPreferences()
	case match(ps.FocusSearch):
		a.app.activateClipboard()
	}

	if win := a.app.clipboardWin; win != nil && !win.IsDestroyed() {
		win.Invalidate()
	}
}

// pasteNthItem 安排粘贴列表中的第 index 项，供快捷键与被动模式钩子共用。
func (a *ClipboardUI) pasteNthItem(index int) {
	if index < 0 || index >= len(a.items) {
		return
	}
	it := a.items[index]
	plain := a.app.settings.Get().Clipboard.Content.PastePlain
	a.pending = func() {
		_ = a.app.clip.WriteItem(&it, plain)
		if a.app.settings.Get().Clipboard.Content.UpdateOnReuse {
			_ = a.app.store.TouchItem(it.ID)
		}
		a.app.hideClipboard()
		go func() {
			time.Sleep(90 * time.Millisecond)
			mygo.RunOnMain(sendPasteKeystroke)
		}()
	}
}

func (a *ClipboardUI) moveSelection(delta int) {
	if len(a.items) == 0 {
		return
	}
	if a.selected < 0 {
		a.selected = 0
	} else {
		a.selected += delta
		if a.selected >= len(a.items) {
			a.selected = len(a.items) - 1
		}
		if a.selected < 0 {
			a.selected = 0
		}
	}
	a.list.ScrollIntoView(a.selected)
	if a.app.previewVisible() {
		if it := a.selectedItem(); it != nil {
			a.app.previewUI.SetItem(it)
			a.app.previewWin.Invalidate()
		}
	}
}

// togglePreview 打开或关闭预览窗口。
func (a *ClipboardUI) togglePreview() {
	if a.app.previewVisible() {
		a.app.hidePreview()
		return
	}
	if it := a.selectedItem(); it != nil {
		a.app.showPreview(it)
	}
}

func (a *ClipboardUI) cycleCategory(dir int) {
	opts := []string{"text", "image", "files"}
	cur := -1
	for i, v := range opts {
		if v == a.category {
			cur = i
		}
	}
	next := 0
	if cur >= 0 {
		next = (cur + dir + len(opts)) % len(opts)
	} else if dir > 0 {
		next = 0
	} else {
		next = len(opts) - 1
	}
	a.category = opts[next]
	a.reload()
}

// ---------------------------------------------------------------- 弹窗

func (a *ClipboardUI) noteModal(c *ui.Context) {
	t := c.Theme()
	modalCard(c, 300, func() {
		ui.Text(c, a.app.t("note.title")).FontSize(16).Bold()
		ui.Text(c, a.app.t("note.hint")).FontSize(12).TextColor(t.TextMuted)
		in := ui.TextInput(c, &a.noteDraft).Multiline(true).Height(88).Width(268).Placeholder(a.app.t("note.placeholder"))
		if in.Submitted() {
			a.saveNote()
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, a.app.t("cancel")).Clicked() {
				a.noteOpen = false
			}
			if ui.PrimaryButton(c, a.app.t("save")).Clicked() {
				a.saveNote()
			}
		})
	})
}

func (a *ClipboardUI) groupModal(c *ui.Context) {
	t := c.Theme()
	title := a.app.t("group.new")
	if a.groupEditID != "" {
		title = a.app.t("group.edit")
	}
	modalCard(c, 280, func() {
		ui.Text(c, title).FontSize(16).Bold()
		in := ui.TextInput(c, &a.groupDraft).Width(248).Placeholder(a.app.t("groupName")).AutoFocus()
		if in.Submitted() {
			a.saveGroup()
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, a.app.t("cancel")).Clicked() {
				a.groupOpen = false
			}
			if ui.PrimaryButton(c, a.app.t("save")).Clicked() {
				a.saveGroup()
			}
		})
	})
	_ = t
}

func (a *ClipboardUI) saveGroup() {
	name := strings.TrimSpace(a.groupDraft)
	if name == "" {
		return
	}
	if a.groupEditID == "" {
		_, _ = a.app.store.CreateGroup(name, "folder")
	} else {
		_ = a.app.store.UpdateGroup(a.groupEditID, name, "folder")
	}
	a.groupOpen = false
	a.reload()
}

func (a *ClipboardUI) clearModal(c *ui.Context) {
	t := c.Theme()
	modalCard(c, 300, func() {
		ui.Text(c, a.app.t("clear.title")).FontSize(16).Bold()
		ui.Text(c, a.app.t("clear.content")).FontSize(13).TextColor(t.TextMuted)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, a.app.t("cancel")).Clicked() {
				a.showClear = false
			}
			if ui.Button(c, a.app.t("clear.keepProtected")).Clicked() {
				_, _ = a.app.store.ClearItems(false, false)
				a.showClear = false
				a.reload()
			}
			if ui.PrimaryButton(c, a.app.t("clear.deleteAll")).Clicked() {
				_, _ = a.app.store.ClearItems(true, true)
				a.showClear = false
				a.reload()
			}
		})
	})
}

func (a *ClipboardUI) deleteModal(c *ui.Context) {
	t := c.Theme()
	modalCard(c, 280, func() {
		ui.Text(c, a.app.t("delete.title")).FontSize(16).Bold()
		ui.Text(c, a.app.t("delete.content")).FontSize(13).TextColor(t.TextMuted)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, a.app.t("cancel")).Clicked() {
				a.deleteOpen = false
			}
			if ui.PrimaryButton(c, a.app.t("delete")).Clicked() {
				id := a.deleteTarget
				a.deleteOpen = false
				a.deleteItem(id)
			}
		})
	})
}

func (a *ClipboardUI) toastView(c *ui.Context) {
	t := c.Theme()
	ui.Box(c).Absolute().Top(12).Left(0).Right(0).ZIndex(900).Justify(ui.Center).Children(func() {
		ui.Row(c).Padding(6, 14).Radius(8).Background(t.Inverse).Gap(6).Children(func() {
			ui.Text(c, a.toast).FontSize(12).TextColor(t.InverseText)
		})
	})
}

func (a *ClipboardUI) showToast(msg string) {
	a.toast = msg
	a.toastUntil = time.Now().Add(1800 * time.Millisecond)
	a.toastQueued = false
	if a.app.clipboardWin != nil && !a.app.clipboardWin.IsDestroyed() {
		a.app.clipboardWin.Invalidate()
	}
}

// ---------------------------------------------------------------- 资源缓存

func (a *ClipboardUI) imageBitmap(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	if bm, ok := a.images[path]; ok {
		return bm
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	bm, err := ui.DecodeBitmap(data)
	if err != nil {
		return nil
	}
	if len(a.images) > 40 {
		for k := range a.images {
			delete(a.images, k)
			if len(a.images) <= 30 {
				break
			}
		}
	}
	a.images[path] = bm
	return bm
}

func (a *ClipboardUI) sourceIcon(it *Item) *ui.Bitmap {
	if it.SourceAppPath != "" {
		if bm := a.iconFor(it.SourceAppPath, 16); bm != nil {
			return bm
		}
	}
	return logoBitmap
}

func (a *ClipboardUI) fileIcon(path string) *ui.Bitmap {
	return a.iconFor(path, 20)
}

func (a *ClipboardUI) iconFor(path string, size int) *ui.Bitmap {
	key := path
	if bm, ok := a.fileIcons[key]; ok {
		return bm
	}
	png, err := mygo.Shell.FileIcon(path, size)
	if err != nil {
		return nil
	}
	bm, err := ui.DecodeBitmap(png)
	if err != nil {
		return nil
	}
	if len(a.fileIcons) > 80 {
		for k := range a.fileIcons {
			delete(a.fileIcons, k)
			if len(a.fileIcons) <= 60 {
				break
			}
		}
	}
	a.fileIcons[key] = bm
	return bm
}

func (a *ClipboardUI) fileEntry(path string) FileEntry {
	if c, ok := a.entries[path]; ok && time.Since(c.at) < 2*time.Second {
		return c.entry
	}
	entry := fileEntryOf(path)
	if len(a.entries) > 256 {
		for k := range a.entries {
			delete(a.entries, k)
			if len(a.entries) <= 200 {
				break
			}
		}
	}
	a.entries[path] = cachedEntry{entry: entry, at: time.Now()}
	return entry
}

func fileEntryOf(path string) FileEntry {
	e := FileEntry{Path: path, Name: filepath.Base(path)}
	if fi, err := os.Stat(path); err == nil {
		e.Exists = true
		e.IsDir = fi.IsDir()
		e.Size = fi.Size()
	}
	e.IsImage = isImagePath(path)
	return e
}

func isImagePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".avif", ".ico", ".tif", ".tiff":
		return true
	}
	return false
}

func parseCSSColor(value string) (ui.Color, bool) {
	v := strings.TrimSpace(value)
	if strings.HasPrefix(v, "#") {
		return ui.Hex(v), true
	}
	return ui.Color{}, false
}

var _ = bytes.MinRead
var _ = image.Rect
