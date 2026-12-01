package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	appVersion     = "1.1.0"
	appDisplayName = "EcoPaste Go"
)

// App 持有应用级状态：存储、设置、窗口与系统集成。
type App struct {
	version  string
	dataDir  string
	settings *SettingsStore
	store    *Store
	clip     *ClipboardService

	clipUI *ClipboardUI
	prefUI *PreferencesUI

	clipboardWin  *mygo.Window
	prefWin       *mygo.Window
	previewWin    *mygo.Window
	onboardingWin *mygo.Window
	tray          *mygo.Tray
	previewUI     *PreviewUI
	onboardingUI  *OnboardingUI

	shortcutError string
}

// t 取当前界面语言下的文案。
func (a *App) t(key string, args ...any) string {
	return tr(a.settings.Get().Appearance.Language, key, args...)
}

func (a *App) theme() (*ui.Theme, palette) {
	return buildTheme(a.settings.Get().Appearance.Theme)
}

func (a *App) updateSettings(fn func(*Settings)) {
	old := a.settings.Get()
	next, err := a.settings.Update(fn)
	if err != nil {
		log.Println("save settings:", err)
		return
	}
	a.afterSettingsChange(old, next)
}

func (a *App) afterSettingsChange(old, next Settings) {
	if old.Appearance.Theme != next.Appearance.Theme {
		applyTheme(next.Appearance.Theme)
		a.invalidateAll()
	}
	if old.Appearance.Language != next.Appearance.Language {
		a.rebuildTray()
		a.invalidateAll()
	}
	if old.Shortcuts != next.Shortcuts {
		a.registerShortcuts()
		if old.Shortcuts.WinV != next.Shortcuts.WinV {
			a.syncWinV()
		}
	}
	if old.General.AutoStart != next.General.AutoStart {
		if err := setAutoStart(next.General.AutoStart); err != nil {
			log.Println("autostart:", err)
		}
	}
	if old.General.TrayIcon != next.General.TrayIcon {
		a.rebuildTray()
	}
	a.invalidateAll()
}

func (a *App) invalidateAll() {
	if a.clipboardWin != nil && !a.clipboardWin.IsDestroyed() {
		a.clipboardWin.Invalidate()
	}
	if a.prefWin != nil && !a.prefWin.IsDestroyed() {
		a.prefWin.Invalidate()
	}
}

// ---------------------------------------------------------------- 窗口

func (a *App) ensureClipboardWindow() {
	if a.clipboardWin != nil && !a.clipboardWin.IsDestroyed() {
		return
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:             appDisplayName,
		Width:             360,
		Height:            600,
		MinWidth:          360,
		MinHeight:         600,
		Hidden:            true,
		Frameless:         true,
		Transparent:       true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		CornerRadius:      10,
		DisableResize:     true,
		DisableMaximize:   true,
		DisableMinimize:   true,
		DisableFullScreen: true,
		DisableShadow:     false,
		Content:           ui.View(a.clipUI.view),
	})
	win.OnClose(func(e *mygo.CloseEvent) {
		e.PreventDefault()
		a.hideClipboard()
	})
	win.OnBlur(func() {
		if !a.clipUI.pinned {
			a.hideClipboard()
		}
	})
	win.OnFocus(func() {
		a.clipUI.onFocus()
	})
	a.clipboardWin = win
}

func (a *App) positionClipboard() {
	win := a.clipboardWin
	if win == nil {
		return
	}
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	width, height := win.Size()
	wa := d.WorkArea
	x := wa.X + (wa.Width-width)/2
	y := wa.Y + wa.Height - height - 8
	if a.settings.Get().Clipboard.Window.Position == "center" {
		y = wa.Y + (wa.Height-height)/2
	}
	win.SetPosition(x, y)
}

func (a *App) showClipboard() {
	a.ensureClipboardWindow()
	if a.clipboardWin.IsVisible() {
		a.hideClipboard()
		return
	}
	a.clipUI.prepareOpen()
	a.positionClipboard()
	a.clipboardWin.Show()
	a.clipboardWin.Focus()
	a.clipUI.afterShow()
}

func (a *App) hideClipboard() {
	a.hidePreview()
	if a.clipboardWin == nil || !a.clipboardWin.IsVisible() {
		return
	}
	a.clipUI.onHide()
	a.clipboardWin.Hide()
}

// ---------------------------------------------------------------- 预览窗口

func (a *App) ensurePreviewWindow() {
	if a.previewWin != nil && !a.previewWin.IsDestroyed() {
		return
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:             appDisplayName + " Preview",
		Width:             420,
		Height:            480,
		Hidden:            true,
		Frameless:         true,
		Transparent:       true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		CornerRadius:      10,
		DisableResize:     true,
		DisableMaximize:   true,
		DisableMinimize:   true,
		DisableFullScreen: true,
		Content:           ui.View(a.previewUI.view),
	})
	win.OnBlur(func() {
		a.hidePreview()
	})
	a.previewWin = win
}

func (a *App) showPreview(it *Item) {
	a.ensurePreviewWindow()
	a.previewUI.SetItem(it)
	a.positionPreview()
	a.previewWin.ShowInactive()
	a.previewWin.Invalidate()
}

func (a *App) hidePreview() {
	if a.previewWin == nil || a.previewWin.IsDestroyed() || !a.previewWin.IsVisible() {
		return
	}
	a.previewWin.Hide()
}

func (a *App) previewVisible() bool {
	return a.previewWin != nil && !a.previewWin.IsDestroyed() && a.previewWin.IsVisible()
}

func (a *App) positionPreview() {
	if a.clipboardWin == nil || a.previewWin == nil {
		return
	}
	cbx, cby := a.clipboardWin.Position()
	cw, ch := a.clipboardWin.Size()
	pw, ph := a.previewWin.Size()
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	wa := d.WorkArea
	x := cbx - pw - 12
	if x < wa.X+4 {
		x = cbx + cw + 12
	}
	y := cby + ch - ph
	if y+ph > wa.Y+wa.Height-4 {
		y = wa.Y + wa.Height - ph - 4
	}
	if y < wa.Y+4 {
		y = wa.Y + 4
	}
	a.previewWin.SetPosition(x, y)
}

func (a *App) showPreferences() {
	if a.prefWin == nil || a.prefWin.IsDestroyed() {
		a.prefWin = mygo.NewWindow(mygo.WindowOptions{
			Title:     a.t("app.preference"),
			Width:     960,
			Height:    600,
			MinWidth:  820,
			MinHeight: 520,
			Content:   ui.View(a.prefUI.view),
		})
		a.prefWin.OnBlur(func() {
			a.prefUI.cancelRecording()
		})
		a.prefWin.OnClose(func(e *mygo.CloseEvent) {
			a.prefUI.cancelRecording()
		})
	}
	a.prefWin.Show()
	a.prefWin.Focus()
}

// ---------------------------------------------------------------- 系统集成

func (a *App) registerShortcuts() {
	if !mygo.App.IsReady() {
		return
	}
	mygo.GlobalShortcut.UnregisterAll()
	a.shortcutError = ""
	s := a.settings.Get().Shortcuts
	if s.OpenClipboard != "" {
		if err := mygo.GlobalShortcut.Register(s.OpenClipboard, func() {
			a.showClipboard()
		}); err != nil {
			log.Println("register clipboard shortcut:", err)
			a.shortcutError = fmt.Sprintf("%s：%v", s.OpenClipboard, err)
		}
	}
	if s.OpenPreference != "" {
		if err := mygo.GlobalShortcut.Register(s.OpenPreference, func() {
			a.showPreferences()
		}); err != nil {
			log.Println("register preference shortcut:", err)
			if a.shortcutError != "" {
				a.shortcutError += "\n"
			}
			a.shortcutError += fmt.Sprintf("%s：%v", s.OpenPreference, err)
		}
	}
	a.invalidateAll()
}

// syncWinV 按设置启停 Win+V 接管钩子（仅 Windows）。
func (a *App) syncWinV() {
	setWinVHook(a.settings.Get().Shortcuts.WinV, func() {
		a.showClipboard()
	})
}

func (a *App) setupTray() {
	if !a.settings.Get().General.TrayIcon {
		return
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: a.t("shortcut.openClipboard"), Accelerator: a.settings.Get().Shortcuts.OpenClipboard, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showClipboard()
		}},
		{Label: a.t("settings"), Accelerator: a.settings.Get().Shortcuts.OpenPreference, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showPreferences()
		}},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon:           trayPNG,
		IconIsTemplate: false,
		ToolTip:        appDisplayName,
		Menu:           menu,
	})
	if err != nil {
		log.Println("tray:", err)
		return
	}
	a.tray = tray
}

func (a *App) rebuildTray() {
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
	a.setupTray()
}

// ---------------------------------------------------------------- 启动

func main() {
	hideConsoleWindow()
	mygo.App.SetName(appDisplayName)

	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		a := currentApp
		if a != nil {
			mygo.RunOnMain(a.showClipboard)
		}
	})

	dataDir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	dataDir = filepath.Join(dataDir, "EcoPasteGo")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		// 受限环境（例如沙箱）无法写标准目录时，退回临时目录保证应用可运行。
		dataDir = filepath.Join(os.TempDir(), "EcoPasteGoData")
	}
	settings, err := OpenSettings(dataDir)
	if err != nil {
		log.Fatal(err)
	}
	store, err := OpenStore(dataDir)
	if err != nil {
		log.Fatal(err)
	}
	applyTheme(settings.Get().Appearance.Theme)

	a := &App{version: appVersion, dataDir: dataDir, settings: settings, store: store}
	currentApp = a
	a.clipUI = newClipboardUI(a)
	a.prefUI = newPreferencesUI(a)
	a.previewUI = newPreviewUI(a)
	a.onboardingUI = newOnboardingUI(a)
	a.clip = NewClipboardService(store, settings)

	mygo.Theme.OnUpdated(func() {
		if a.settings.Get().Appearance.Theme == ThemeAuto {
			a.invalidateAll()
		}
	})

	mygo.App.WhenReady(func() {
		a.ensureClipboardWindow()
		a.setupTray()
		a.registerShortcuts()
		a.syncWinV()
		a.store.Cleanup(a.settings.Get())
		a.clip.Start(a.clipUI.handleInsert)
		if !a.settings.Get().Onboarding.Completed {
			a.showOnboarding()
		} else {
			a.showClipboard()
		}
	})
	// 关掉所有窗口后仍驻留托盘。
	mygo.App.OnWindowAllClosed(func() {})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

var currentApp *App
