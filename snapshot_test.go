package main

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func savePNG(t *testing.T, name string, tt *ui.Tester) {
	t.Helper()
	dir := os.Getenv("ECOPASTE_SNAPSHOT_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshots(t *testing.T) {
	dir := t.TempDir()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	app := &App{version: appVersion, dataDir: dir, settings: settings, store: store}

	base := time.Now().Add(-5 * time.Minute)
	items := []*Item{
		{ID: "1", Kind: KindText, Content: "第一条测试文本", SearchText: "第一条测试文本", Summary: "第一条测试文本",
			ContentHash: "h1", Platform: "windows", UseCount: 2, CreatedAt: base, UpdatedAt: base},
		{ID: "2", Kind: KindText, SubKind: SubColor, Content: "#52c41a", SearchText: "#52c41a", Summary: "#52c41a",
			ContentHash: "h2", Platform: "windows", UseCount: 4, CreatedAt: base.Add(time.Minute), UpdatedAt: base.Add(time.Minute)},
		{ID: "3", Kind: KindText, SubKind: SubURL, Content: "https://github.com/EcoPasteHub/EcoPaste",
			SearchText: "https://github.com/EcoPasteHub/EcoPaste", Summary: "https://github.com/EcoPasteHub/EcoPaste",
			ContentHash: "h3", Platform: "windows", CreatedAt: base.Add(2 * time.Minute), UpdatedAt: base.Add(2 * time.Minute)},
		{ID: "4", Kind: KindText, Content: "一段较长的普通文本，用来检查多行裁剪与换行效果。EcoPaste 是一个跨平台的剪贴板管理工具，支持文本、图片和文件。",
			SearchText:  "一段较长的普通文本，用来检查多行裁剪与换行效果。EcoPaste 是一个跨平台的剪贴板管理工具，支持文本、图片和文件。",
			Summary:     "一段较长的普通文本，用来检查多行裁剪与换行效果。EcoPaste 是一个跨平台的剪贴板管理工具，支持文本、图片和文件。",
			ContentHash: "h4", Platform: "windows", CreatedAt: base.Add(3 * time.Minute), UpdatedAt: base.Add(3 * time.Minute)},
	}
	for _, it := range items {
		if err := store.InsertItem(it); err != nil {
			t.Fatal(err)
		}
	}

	app.clipUI = newClipboardUI(app)
	app.clipUI.reload()
	tt := ui.NewTester(app.clipUI.view, 360, 600)
	savePNG(t, "snap-clipboard.png", tt)

	app.previewUI = newPreviewUI(app)
	app.previewUI.SetItem(items[3])
	ptv := ui.NewTester(app.previewUI.view, 420, 480)
	savePNG(t, "snap-preview.png", ptv)
	app.previewUI.SetItem(items[2])
	ptv.Frame()
	savePNG(t, "snap-preview-link.png", ptv)

	app.onboardingUI = newOnboardingUI(app)
	ot := ui.NewTester(app.onboardingUI.view, 560, 520)
	savePNG(t, "snap-onboarding.png", ot)

	// hover 第一张卡片，显示快捷操作。
	tt.Move(180, 130)
	tt.Frame()
	savePNG(t, "snap-clipboard-hover.png", tt)
	app.clipUI.noteItemID = "4"
	app.clipUI.noteDraft = "这是一条备注"
	app.clipUI.noteOpen = true
	tt.Frame()
	savePNG(t, "snap-note-modal.png", tt)
	app.clipUI.noteOpen = false
	tt.Frame()

	// 搜索过滤。
	tt.Click("搜索")
	tt.Type("github")
	tt.Frame()
	savePNG(t, "snap-clipboard-search.png", tt)
	if !tt.HasText("共 1 条") {
		t.Fatalf("search should leave one item, texts: %v", tt.Texts())
	}
	app.clipUI.query = ""
	app.clipUI.reload()
	tt.Frame()

	// 右键菜单。
	if err := tt.RightClick("第一条测试文本"); err != nil {
		t.Logf("right click: %v", err)
	} else {
		t.Logf("menu: %v", tt.Menu())
		tt.CloseMenu()
	}

	// 深色主题。
	app.clipUI.query = ""
	app.clipUI.reload()
	settings.Update(func(s *Settings) { s.Appearance.Theme = ThemeDark })
	app.clipUI.reload()
	tt.SetDark(true)
	tt.Frame()
	savePNG(t, "snap-clipboard-dark.png", tt)
	settings.Update(func(s *Settings) { s.Appearance.Theme = ThemeAuto })
	tt.SetDark(false)
	tt.Frame()

	// 偏好设置各页。
	app.prefUI = newPreferencesUI(app)
	pt := ui.NewTester(app.prefUI.view, 960, 600)
	savePNG(t, "snap-pref-general.png", pt)
	for _, tab := range []struct{ label, file string }{
		{"外观", "snap-pref-appearance.png"},
		{"剪贴板", "snap-pref-clipboard.png"},
		{"常用粘贴", "snap-pref-frequent.png"},
		{"快捷键", "snap-pref-shortcuts.png"},
		{"存储", "snap-pref-storage.png"},
		{"关于", "snap-pref-about.png"},
	} {
		if err := pt.Click(tab.label); err != nil {
			t.Fatalf("click %s: %v", tab.label, err)
		}
		savePNG(t, tab.file, pt)
	}

	// 托盘菜单。
	app.clip = NewClipboardService(store, settings)
	app.trayMenuUI = newTrayMenuUI(app)
	app.trayMenuUI.prepare()
	menuTester := ui.NewTester(app.trayMenuUI.view, trayMenuWidth, trayMenuHeight(app.trayMenuUI.entries))
	savePNG(t, "snap-tray-menu.png", menuTester)

	// 英文界面。
	settings.Update(func(s *Settings) { s.Appearance.Language = LangEnUS })
	et := ui.NewTester(app.clipUI.view, 360, 600)
	savePNG(t, "snap-clipboard-en.png", et)
	app.trayMenuUI.prepare()
	menuEn := ui.NewTester(app.trayMenuUI.view, trayMenuWidth, trayMenuHeight(app.trayMenuUI.entries))
	savePNG(t, "snap-tray-menu-en.png", menuEn)
}

func TestShortcutRecorder(t *testing.T) {
	dir := t.TempDir()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	app := &App{version: "test", dataDir: dir, settings: settings, store: store}
	app.prefUI = newPreferencesUI(app)
	tt := ui.NewTester(app.prefUI.view, 960, 600)

	if err := tt.Click("快捷键"); err != nil {
		t.Fatalf("open shortcuts tab: %v", err)
	}
	if err := tt.Click("打开剪贴板 快捷键"); err != nil {
		t.Fatalf("click recorder: %v", err)
	}
	if app.prefUI.recording != 1 {
		savePNG(t, "snap-recorder-click.png", tt)
		t.Fatalf("recording did not start, tab=%d texts=%v", app.prefUI.tab, tt.Texts())
	}
	tt.Key(ui.Alt, ui.KeyJ)
	tt.Frame()
	if got := settings.Get().Shortcuts.OpenClipboard; got != "Alt+J" {
		t.Fatalf("recorded shortcut = %q, want Alt+J", got)
	}

	// 功能键允许不带修饰键，单独绑定 F1。
	if err := tt.Click("打开剪贴板 快捷键"); err != nil {
		t.Fatalf("click recorder for F1: %v", err)
	}
	tt.Key(0, ui.KeyF1)
	tt.Frame()
	if got := settings.Get().Shortcuts.OpenClipboard; got != "F1" {
		t.Fatalf("recorded function key = %q, want F1", got)
	}

	if err := tt.Click("打开剪贴板 快捷键"); err != nil {
		t.Fatalf("click recorder again: %v", err)
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if got := settings.Get().Shortcuts.OpenClipboard; got != "" {
		t.Fatalf("cleared shortcut = %q, want empty", got)
	}
	if !tt.HasText("未绑定") {
		t.Fatalf("unbound placeholder missing, texts: %v", tt.Texts())
	}
}

func TestPreferencesSelectSavesSetting(t *testing.T) {
	dir := t.TempDir()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	app := &App{version: "test", dataDir: dir, settings: settings, store: store}
	app.prefUI = newPreferencesUI(app)
	tt := ui.NewTester(app.prefUI.view, 960, 600)

	if err := tt.Click("剪贴板"); err != nil {
		t.Fatalf("open clipboard tab: %v", err)
	}
	if got := settings.Get().Clipboard.Display.ImageMaxHeight; got != 220 {
		t.Fatalf("default image max height = %d, want 220", got)
	}
	tt.Scroll(700, 300, 0, 400)
	if err := tt.Click("220"); err != nil {
		t.Fatalf("open image height select: %v", err)
	}
	if err := tt.Click("160"); err != nil {
		t.Fatalf("choose image height: %v", err)
	}
	if got := settings.Get().Clipboard.Display.ImageMaxHeight; got != 160 {
		t.Fatalf("image max height = %d, want 160", got)
	}
	if !tt.HasText("160") {
		t.Fatalf("select should show 160, texts: %v", tt.Texts())
	}
}

func TestPreferencesFrequentTab(t *testing.T) {
	dir := t.TempDir()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	if err := store.InsertItem(&Item{
		ID: "f1", Kind: KindText, Content: "常用内容", SearchText: "常用内容", Summary: "常用内容",
		ContentHash: "hf1", Platform: "windows", UseCount: 5, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	app := &App{version: "test", dataDir: dir, settings: settings, store: store}
	app.prefUI = newPreferencesUI(app)
	tt := ui.NewTester(app.prefUI.view, 960, 600)

	if err := tt.Click("常用粘贴"); err != nil {
		t.Fatalf("open frequent tab: %v", err)
	}
	if !tt.HasText("常用内容") || !tt.HasText("粘贴 5 次") {
		t.Fatalf("frequent item missing, texts: %v", tt.Texts())
	}
	if err := tt.Click("收藏"); err != nil {
		t.Fatalf("favorite frequent item: %v", err)
	}
	it, err := store.GetItem("f1")
	if err != nil || !it.IsFavorite {
		t.Fatalf("item should be favorited, err %v", err)
	}
	tt.Frame()
	if tt.HasText("常用内容") {
		t.Fatalf("favorited item should leave the frequent list, texts: %v", tt.Texts())
	}
}

func TestSearchSettingsDefaults(t *testing.T) {
	dir := t.TempDir()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	app := &App{version: "test", dataDir: dir, settings: settings, store: store}
	app.clipUI = newClipboardUI(app)

	search := settings.Get().Clipboard.Search
	if !search.DefaultFocus || !search.ClearOnHide || !search.SkipFocusWhileEditing {
		t.Fatalf("search defaults = %+v, want focus, clear on hide and skip focus while editing", search)
	}

	app.clipUI.query = "abc"
	app.clipUI.onHide()
	if app.clipUI.query != "" {
		t.Fatalf("query = %q, want cleared on hide", app.clipUI.query)
	}
}

func TestSearchFocusRequest(t *testing.T) {
	dir := t.TempDir()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	app := &App{version: "test", dataDir: dir, settings: settings, store: store}
	app.clipUI = newClipboardUI(app)
	app.clipUI.prepareOpen()

	tt := ui.NewTester(app.clipUI.view, 360, 600)
	app.clipUI.search.Focus()
	tt.Frame()
	tt.Type("hello")
	tt.Frame()
	if app.clipUI.query != "hello" {
		t.Fatalf("query = %q, want text typed into the focused search field", app.clipUI.query)
	}
}

func TestPreviewShowsImageFile(t *testing.T) {
	dir := t.TempDir()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{version: "test", dataDir: dir, settings: settings}

	imgPath := filepath.Join(dir, "shot.png")
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	app.previewUI = newPreviewUI(app)
	raw, err := json.Marshal([]string{imgPath})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	it := &Item{ID: "f1", Kind: KindFiles, Content: string(raw), SearchText: imgPath, Summary: imgPath,
		Platform: "windows", CreatedAt: now, UpdatedAt: now}
	app.previewUI.SetItem(it)
	if app.previewUI.bitmap == nil {
		t.Fatal("image file was not decoded for the preview")
	}

	tt := ui.NewTester(app.previewUI.view, 420, 480)
	if tt.HasText("shot.png") {
		t.Fatalf("preview shows the file name instead of the image: %v", tt.Texts())
	}
}

func TestGroupAndNote(t *testing.T) {
	dir := t.TempDir()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	app := &App{version: "test", dataDir: dir, settings: settings, store: store}
	now := time.Now()
	if err := store.InsertItem(&Item{ID: "n1", Kind: KindText, Content: "note me", SearchText: "note me",
		Summary: "note me", ContentHash: "hn1", Platform: "windows", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	app.clipUI = newClipboardUI(app)
	app.clipUI.reload()
	tt := ui.NewTester(app.clipUI.view, 360, 600)

	if err := tt.Click("新建分组"); err != nil {
		t.Fatalf("open group modal: %v", err)
	}
	tt.Type("工作")
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("save group: %v", err)
	}
	groups, err := store.ListGroups()
	if err != nil || len(groups) != 1 || groups[0].Name != "工作" {
		t.Fatalf("groups = %+v, err %v", groups, err)
	}

	app.clipUI.noteItemID = "n1"
	app.clipUI.noteDraft = "备注内容"
	app.clipUI.saveNote()
	it, err := store.GetItem("n1")
	if err != nil || it.Note != "备注内容" {
		t.Fatalf("note = %q, err %v", it.Note, err)
	}

	app.clipUI.reload()
	app.clipUI.pinned = true
	tt2 := ui.NewTester(app.clipUI.view, 360, 600)
	savePNG(t, "snap-clipboard-note.png", tt2)
	if !tt2.HasText("备注内容") {
		t.Fatalf("note should show on the card, texts: %v", tt2.Texts())
	}
}

func TestPassiveKeyboard(t *testing.T) {
	dir := t.TempDir()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	base := time.Now().Add(-time.Minute)
	for i, id := range []string{"p1", "p2", "p3"} {
		if err := store.InsertItem(&Item{ID: id, Kind: KindText, Content: id, SearchText: id, Summary: id,
			ContentHash: "h" + id, Platform: "windows",
			CreatedAt: base.Add(time.Duration(i) * time.Second), UpdatedAt: base}); err != nil {
			t.Fatal(err)
		}
	}
	app := &App{version: "test", dataDir: dir, settings: settings, store: store}
	app.clipUI = newClipboardUI(app)
	app.clipUI.reload()

	cases := []struct {
		name     string
		mods     ui.Modifiers
		key      ui.Key
		takeover bool
		want     bool
	}{
		{"导航键触发接管", 0, ui.KeyDown, false, true},
		{"未接管不抢回车", 0, ui.KeyEnter, false, false},
		{"未接管不抢组合键", ui.Ctrl, ui.KeyC, false, false},
		{"接管后回车归面板", 0, ui.KeyEnter, true, true},
		{"接管后组合键归面板", ui.Ctrl, ui.KeyC, true, true},
		{"接管后未绑定的键放行", 0, ui.KeyA, true, false},
	}
	for _, c := range cases {
		if got := app.clipUI.passiveShouldHandle(c.mods, c.key, c.takeover); got != c.want {
			t.Fatalf("%s: passiveShouldHandle = %v, want %v", c.name, got, c.want)
		}
	}

	if app.clipUI.selected != 0 {
		t.Fatalf("selected = %d, want 0", app.clipUI.selected)
	}
	app.clipUI.handlePassiveKey(0, ui.KeyDown)
	if app.clipUI.selected != 1 {
		t.Fatalf("selected after passive down = %d, want 1", app.clipUI.selected)
	}

	app.clipUI.setPassive(true)
	if app.clipUI.passiveHint() == "" {
		t.Fatal("passive hint should not be empty")
	}
	app.clipUI.onPassiveTakeover()
	if !app.clipUI.passiveTakeover {
		t.Fatal("takeover flag should be set")
	}
	app.clipUI.setPassive(false)
	if app.clipUI.passive || app.clipUI.passiveTakeover {
		t.Fatal("passive state should reset")
	}
}
