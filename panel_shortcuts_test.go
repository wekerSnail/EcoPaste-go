package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPanelShortcutDefaults(t *testing.T) {
	d := DefaultSettings().Shortcuts.Panel
	cases := []struct {
		value string
		mods  ui.Modifiers
		key   ui.Key
	}{
		{d.PasteSelected, 0, ui.KeyEnter},
		{d.PasteSelectedPlain, ui.Cmd, ui.KeyEnter},
		{d.CopySelected, ui.Cmd, ui.KeyC},
		{d.DeleteSelected, ui.Cmd, ui.KeyBackspace},
		{d.SelectPrev, 0, ui.KeyUp},
		{d.SelectNext, 0, ui.KeyDown},
		{d.CategoryPrev, 0, ui.KeyLeft},
		{d.CategoryNext, 0, ui.KeyRight},
		{d.OpenPreference, ui.Cmd, ui.KeyComma},
		{d.CloseWindow, 0, ui.KeyEscape},
	}
	for _, c := range cases {
		mods, key, ok := parseAccelerator(c.value)
		if !ok || mods != c.mods || key != c.key {
			t.Fatalf("parse %q = %v %v %v, want %v %v", c.value, mods, key, ok, c.mods, c.key)
		}
	}
	// 粘贴第 1-10 项只绑定一个修饰键，数字 1-0 固定。
	if mods, ok := parseModifierPrefix(d.PasteNth); !ok || mods != ui.Cmd {
		t.Fatalf("paste nth prefix = %v %v, want %v", mods, ok, ui.Cmd)
	}
}

func TestPanelShortcutSettingsPersist(t *testing.T) {
	dir := t.TempDir()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Update(func(s *Settings) { s.Shortcuts.Panel.CopySelected = "" }); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Get().Shortcuts.Panel.CopySelected; got != "" {
		t.Fatalf("copy shortcut = %q, want unbound", got)
	}
	if got, want := reopened.Get().Shortcuts.Panel.PinSelected, DefaultPanelShortcuts().PinSelected; got != want {
		t.Fatalf("pin shortcut = %q, want default %q", got, want)
	}
}

func TestShortcutHelpFollowsConfig(t *testing.T) {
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

	find := func(rows []shortcutHelpRow, label string) (shortcutHelpRow, bool) {
		for _, row := range rows {
			if row.label == label {
				return row, true
			}
		}
		return shortcutHelpRow{}, false
	}

	rows := app.clipUI.shortcutHelpRows()
	if len(rows) != 18 {
		t.Fatalf("default help rows = %d, want 18", len(rows))
	}
	if row, ok := find(rows, app.t("shortcut.navigate")); !ok || len(row.keys) != 2 || row.keys[0] != "↑" || row.keys[1] != "↓" {
		t.Fatalf("navigate row = %+v", row)
	}
	if row, ok := find(rows, app.t("shortcut.pasteNth")); !ok {
		t.Fatalf("paste nth row missing")
	} else if want := displayRangeParts(DefaultPanelShortcuts().PasteNth); len(row.keys) != len(want) || row.keys[0] != want[0] || row.keys[len(row.keys)-1] != want[len(want)-1] {
		t.Fatalf("paste nth row = %+v, want %+v", row.keys, want)
	}
	if row, ok := find(rows, app.t("shortcut.closeWindow")); !ok || len(row.keys) != 1 || row.keys[0] != "Esc" {
		t.Fatalf("close row = %+v", row)
	}

	settings.Update(func(s *Settings) { s.Shortcuts.Panel.CopySelected = "" })
	rows = app.clipUI.shortcutHelpRows()
	if _, ok := find(rows, app.t("shortcut.copySelected")); ok {
		t.Fatalf("unbound copy row should be hidden")
	}
	if len(rows) != 17 {
		t.Fatalf("rows after unbinding = %d, want 17", len(rows))
	}

	settings.Update(func(s *Settings) { s.Shortcuts.Panel = PanelShortcuts{} })
	if rows := app.clipUI.shortcutHelpRows(); len(rows) != 0 {
		t.Fatalf("rows with no bindings = %d, want 0", len(rows))
	}
}

func newPanelRecorderApp(t *testing.T) (*App, *PreferencesUI) {
	t.Helper()
	dir := t.TempDir()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	app := &App{version: "test", dataDir: dir, settings: settings, store: store}
	return app, newPreferencesUI(app)
}

func keyEvent(mods ui.Modifiers, key ui.Key) ui.InputEvent {
	return ui.InputEvent{Kind: ui.InputKeyDown, Key: key, PhysicalKey: key, Mods: mods}
}

func TestPanelShortcutRecorder(t *testing.T) {
	specID := func(labelKey string) int {
		for _, spec := range panelShortcutSpecs {
			if spec.LabelKey == labelKey {
				return spec.ID
			}
		}
		t.Fatalf("spec %q not found", labelKey)
		return 0
	}
	app, u := newPanelRecorderApp(t)

	// 面板项允许不带修饰键的导航键。
	u.startRecording(specID("shortcut.selectNext"))
	u.onInput(keyEvent(0, ui.KeyPageDown))
	if got := app.settings.Get().Shortcuts.Panel.SelectNext; got != "PageDown" {
		t.Fatalf("select next = %q, want PageDown", got)
	}
	if u.recording != 0 {
		t.Fatalf("recording did not stop")
	}

	// 按键族只绑定一个修饰键，数字 1-0 固定。
	app.settings.Update(func(s *Settings) { s.Shortcuts.Panel.PasteNth = "" })
	u.startRecording(specID("shortcut.pasteNth"))
	u.onInput(keyEvent(0, ui.KeyF5))
	if u.recording == 0 || u.recordMsg == "" {
		t.Fatalf("range shortcut accepted a non-modifier key")
	}
	u.onInput(ui.InputEvent{Kind: ui.InputKeyDown, Code: ui.CodeControlLeft, Mods: ui.Ctrl})
	if got := app.settings.Get().Shortcuts.Panel.PasteNth; got != "Ctrl" {
		t.Fatalf("paste nth = %q, want Ctrl", got)
	}
	if u.recording != 0 {
		t.Fatalf("recording did not stop after modifier")
	}

	// Esc 取消按键族录制。
	u.startRecording(specID("shortcut.pasteNth"))
	u.onInput(keyEvent(0, ui.KeyEscape))
	if u.recording != 0 {
		t.Fatalf("Esc should cancel range recording")
	}

	// 与其它面板快捷键冲突时拒绝。
	u.startRecording(specID("shortcut.copySelected"))
	u.onInput(keyEvent(ui.Cmd, ui.KeyD))
	if got, want := app.settings.Get().Shortcuts.Panel.CopySelected, DefaultPanelShortcuts().CopySelected; got != want {
		t.Fatalf("copy shortcut = %q, want unchanged %q", got, want)
	}
	if u.recordMsg == "" {
		t.Fatalf("conflict was not reported")
	}
	u.cancelRecording()

	// 按键族的任意一个数字都算冲突。
	u.startRecording(specID("shortcut.copySelected"))
	u.onInput(keyEvent(ui.Cmd, ui.Key5))
	if u.recordMsg == "" {
		t.Fatalf("range conflict was not reported")
	}
	u.cancelRecording()

	// 已有 Ctrl+数字 绑定时，按键族前缀不能再选 Ctrl。
	app.settings.Update(func(s *Settings) {
		s.Shortcuts.Panel.PasteNth = ""
		s.Shortcuts.Panel.CopySelected = "Ctrl+5"
	})
	u.startRecording(specID("shortcut.pasteNth"))
	u.onInput(ui.InputEvent{Kind: ui.InputKeyDown, Code: ui.CodeControlLeft, Mods: ui.Ctrl})
	if u.recordMsg == "" {
		t.Fatalf("prefix conflict was not reported")
	}
	if got := app.settings.Get().Shortcuts.Panel.PasteNth; got != "" {
		t.Fatalf("paste nth = %q, want unchanged", got)
	}
	u.cancelRecording()

	// 关闭窗口可以绑定 Esc。
	app.settings.Update(func(s *Settings) { s.Shortcuts.Panel.CloseWindow = "" })
	u.startRecording(specID("shortcut.closeWindow"))
	u.onInput(keyEvent(0, ui.KeyEscape))
	if got := app.settings.Get().Shortcuts.Panel.CloseWindow; got != "Escape" {
		t.Fatalf("close window = %q, want Escape", got)
	}
	if u.recording != 0 {
		t.Fatalf("recording did not stop after Escape")
	}
}
