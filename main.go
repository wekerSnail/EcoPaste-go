package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	appVersion     = "1.2.2"
	appDisplayName = "EcoPaste Go"
	projectURL     = "https://github.com/wekerSnail/EcoPaste-go"
	// silentFlag 由开机启动项传入，表示启动后不弹出剪贴板面板。
	silentFlag = "--silent"
)

func hasArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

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
	trayMenuWin   *mygo.Window
	trayMenuUI    *TrayMenuUI
	previewUI     *PreviewUI
	onboardingUI  *OnboardingUI

	shortcutError string
	quitting      bool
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
		a.syncClipboardQuickPaste()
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
		if a.quitting {
			return
		}
		e.PreventDefault()
		a.hideClipboard()
	})
	win.OnBlur(func() {
		if a.clipUI.pinned {
			a.clipUI.setPassive(true)
			setClipboardPassiveHooks(a.clipboardWin, a.passiveHandlers())
			a.syncClipboardQuickPaste()
			return
		}
		a.hideClipboard()
	})
	win.OnFocus(func() {
		clearClipboardPassiveHooks()
		a.clipUI.onFocus()
	})
	a.clipboardWin = win
}

const clipboardCursorGap = 12

// clipboardPosition 计算剪贴板窗口左上角位置。跟随鼠标时出现在光标右侧，
// 空间不足则放到左侧，仍越界则贴住工作区边缘。
func clipboardPosition(cursor mygo.Point, width, height int, wa mygo.Rectangle, followMouse, centerY bool) (int, int) {
	if followMouse {
		x := cursor.X + clipboardCursorGap
		if x+width > wa.X+wa.Width {
			if left := cursor.X - clipboardCursorGap - width; left >= wa.X {
				x = left
			} else {
				x = wa.X + wa.Width - width
			}
		}
		if x < wa.X {
			x = wa.X
		}
		y := cursor.Y
		if y+height > wa.Y+wa.Height {
			y = wa.Y + wa.Height - height
		}
		if y < wa.Y {
			y = wa.Y
		}
		return x, y
	}

	x := wa.X + (wa.Width-width)/2
	y := wa.Y + wa.Height - height - 8
	if centerY {
		y = wa.Y + (wa.Height-height)/2
	}
	return x, y
}

func (a *App) positionClipboard() {
	win := a.clipboardWin
	if win == nil {
		return
	}
	width, height := win.Size()
	cursor := mygo.Screen.CursorScreenPoint()
	wa := mygo.Screen.DisplayNearestPoint(cursor).WorkArea
	s := a.settings.Get().Clipboard.Window
	x, y := clipboardPosition(cursor, width, height, wa, s.FollowMouse, s.Position == "center")
	win.SetPosition(x, y)
}

func (a *App) showClipboard() {
	a.ensureClipboardWindow()
	if a.clipboardWin.IsVisible() {
		a.hideClipboard()
		return
	}
	search := a.settings.Get().Clipboard.Search
	a.clipUI.prepareOpen()
	a.positionClipboard()
	switch {
	case !search.DefaultFocus:
		a.showClipboardInactive()
	case search.SkipFocusWhileEditing:
		// 先以不激活方式显示，检测完前台是否在编辑再决定是否聚焦。
		a.showClipboardInactive()
		a.maybeFocusClipboardSearch()
	default:
		a.clipboardWin.Show()
		a.clipboardWin.Focus()
		clearClipboardPassiveHooks()
		a.clipUI.setPassive(false)
		a.clipUI.focusSearch()
	}
	a.clipUI.afterShow()
}

// clipPassiveHandlers 是被动模式（窗口不激活显示）下钩子用到的回调。
// ShouldHandle 在钩子线程调用，只能读设置这类线程安全的数据。
type clipPassiveHandlers struct {
	OutsideClick func()
	InsideClick  func()
	Takeover     func()
	ShouldHandle func(mods ui.Modifiers, key ui.Key, takeover bool) bool
	Handle       func(mods ui.Modifiers, key ui.Key)
}

func (a *App) passiveHandlers() clipPassiveHandlers {
	return clipPassiveHandlers{
		OutsideClick: a.hideClipboardOutside,
		InsideClick:  func() { a.activateClipboardWindow() },
		Takeover:     a.clipUI.onPassiveTakeover,
		ShouldHandle: a.clipUI.passiveShouldHandle,
		Handle:       a.clipUI.handlePassiveKey,
	}
}

// showClipboardInactive 显示窗口但不激活，并接管键盘导航与外部点击关闭。
func (a *App) showClipboardInactive() {
	a.clipboardWin.ShowInactive()
	a.clipUI.setPassive(true)
	setClipboardPassiveHooks(a.clipboardWin, a.passiveHandlers())
	a.syncClipboardQuickPaste()
}

// quickPaste 供被动模式键盘钩子调用：粘贴第 index 项并触发重绘。
func (a *App) quickPaste(index int) {
	win := a.clipboardWin
	if win == nil || win.IsDestroyed() || !win.IsVisible() {
		return
	}
	a.clipUI.pasteNthItem(index)
	win.Invalidate()
}

// syncClipboardQuickPaste 把当前的快捷粘贴前缀同步给被动模式钩子。
func (a *App) syncClipboardQuickPaste() {
	if a.clipUI == nil {
		return
	}
	setClipboardQuickPaste(a.quickPaste, a.settings.Get().Shortcuts.Panel.PasteNth)
}

// activateClipboard 把不激活显示的窗口升级为聚焦窗口并聚焦搜索框。钩子不在此
// 撤销：激活失败时窗口仍需键盘导航，成功时 OnFocus 会撤销。
func (a *App) activateClipboard() {
	if !a.activateClipboardWindow() {
		return
	}
	a.clipUI.focusSearch()
}

// activateClipboardWindow 只把窗口升级为真焦点，不动内部焦点，交给触发它的
// 那次点击或弹窗自己决定焦点落在哪里。
func (a *App) activateClipboardWindow() bool {
	win := a.clipboardWin
	if win == nil || win.IsDestroyed() || !win.IsVisible() || win.IsFocused() {
		return false
	}
	win.Focus()
	return true
}

// maybeFocusClipboardSearch 在前台未编辑文本时聚焦搜索框。原生编辑控件
// 同步判断；现代应用（Electron/Chromium 等）走 UI Automation，异步且有
// 超时，期间用户若已点击面板则不再抢焦点。
func (a *App) maybeFocusClipboardSearch() {
	if foregroundTextEditing() {
		return
	}
	win := a.clipboardWin
	go func() {
		if foregroundUIAEditing() {
			return
		}
		mygo.RunOnMain(func() {
			if win != a.clipboardWin {
				return
			}
			a.activateClipboard()
		})
	}()
}

func (a *App) hideClipboard() {
	a.hidePreview()
	clearClipboardPassiveHooks()
	if a.clipboardWin == nil || !a.clipboardWin.IsVisible() {
		return
	}
	a.clipUI.onHide()
	a.clipboardWin.Hide()
}

// hideClipboardOutside 处理被动模式下点击窗口外的关闭。延迟复核一次，
// 避免与托盘点击的显隐切换在同一次事件里相互抵消。
func (a *App) hideClipboardOutside() {
	go func() {
		time.Sleep(60 * time.Millisecond)
		mygo.RunOnMain(func() {
			win := a.clipboardWin
			if a.clipUI.pinned || win == nil || !win.IsVisible() || win.IsFocused() {
				return
			}
			a.hideClipboard()
		})
	}()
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
	a.previewUI.SetItem(nil)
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
	if a.prefUI != nil {
		a.prefUI.invalidateUsage()
		a.prefUI.invalidateFrequent()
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
	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon:           trayPNG,
		IconIsTemplate: false,
		ToolTip:        fmt.Sprintf("%s v%s", appDisplayName, a.version),
	})
	if err != nil {
		log.Println("tray:", err)
		return
	}
	a.tray = tray
	tray.OnClick(func() {
		a.showClipboard()
	})
	tray.OnRightClick(func() {
		a.showTrayMenu()
	})
}

// ensureTrayMenuWindow 创建托盘菜单窗口：菜单自绘，失焦（点击别处）即关闭，
// 不走 Win32 原生菜单的模态循环，因此不会阻塞其他界面。
func (a *App) ensureTrayMenuWindow() *mygo.Window {
	if a.trayMenuWin != nil && !a.trayMenuWin.IsDestroyed() {
		return a.trayMenuWin
	}
	a.trayMenuWin = mygo.NewWindow(mygo.WindowOptions{
		Title:             appDisplayName,
		Width:             trayMenuWidth,
		Height:            trayMenuHeight(a.trayMenuUI.entries),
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
		Content:           ui.View(a.trayMenuUI.view),
	})
	a.trayMenuWin.OnBlur(func() {
		a.hideTrayMenu()
	})
	a.trayMenuWin.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting {
			return
		}
		e.PreventDefault()
		a.hideTrayMenu()
	})
	return a.trayMenuWin
}

func (a *App) showTrayMenu() {
	a.trayMenuUI.prepare()
	win := a.ensureTrayMenuWindow()
	h := trayMenuHeight(a.trayMenuUI.entries)

	pt := mygo.Screen.CursorScreenPoint()
	d := mygo.Screen.DisplayNearestPoint(pt)
	wa := d.WorkArea

	// 托盘通常贴着屏幕边缘，菜单向上、向左展开并保持在工作区内。
	x := int(pt.X) - trayMenuWidth + 12
	y := int(pt.Y) - h - 12
	if x+trayMenuWidth > wa.X+wa.Width-4 {
		x = wa.X + wa.Width - trayMenuWidth - 4
	}
	if x < wa.X+4 {
		x = wa.X + 4
	}
	if y < wa.Y+4 {
		y = int(pt.Y) + 12
	}
	if y+h > wa.Y+wa.Height-4 {
		y = wa.Y + wa.Height - h - 4
	}

	win.SetSize(trayMenuWidth, h)
	win.SetPosition(x, y)
	win.Invalidate()
	win.Show()
	win.Focus()
}

func (a *App) hideTrayMenu() {
	if a.trayMenuWin == nil || a.trayMenuWin.IsDestroyed() || !a.trayMenuWin.IsVisible() {
		return
	}
	a.trayMenuWin.Hide()
}

// quit 允许窗口关闭并结束应用；托盘退出与重启都走这里。
func (a *App) quit() {
	if a.quitting {
		return
	}
	a.quitting = true
	a.clip.Stop()
	setWinVHook(false, nil)
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
	for _, w := range []*mygo.Window{a.trayMenuWin, a.previewWin, a.prefWin, a.onboardingWin, a.clipboardWin} {
		if w != nil && !w.IsDestroyed() {
			w.Destroy()
		}
	}
	mygo.App.Quit()
}

func (a *App) relaunch() {
	if exe, err := os.Executable(); err == nil {
		cmd := exec.Command(exe)
		cmd.Dir = filepath.Dir(exe)
		if cmd.Start() == nil {
			a.quit()
			return
		}
	}
	a.quit()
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
		// 开机启动项触发的第二实例保持静默，不弹出面板。
		if a == nil || hasArg(args, silentFlag) {
			return
		}
		mygo.RunOnMain(a.showClipboard)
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
	a.trayMenuUI = newTrayMenuUI(a)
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
		if a.settings.Get().General.AutoStart {
			// 刷新启动项，让旧版本写入的条目也带上 --silent。
			if err := setAutoStart(true); err != nil {
				log.Println("autostart:", err)
			}
		}
		a.store.Cleanup(a.settings.Get())
		a.clip.Start(a.clipUI.handleInsert)
		if !a.settings.Get().Onboarding.Completed {
			a.showOnboarding()
		} else if !hasArg(os.Args[1:], silentFlag) {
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
