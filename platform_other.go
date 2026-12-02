//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

// skipPassthroughFormat 在非 Windows 平台不过滤原生表示。
func skipPassthroughFormat(transfer.Format) bool { return false }

func platformName() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}

func windowsUILanguage() string { return "" }

// foregroundApp 在非 Windows 平台返回空，界面显示 EcoPaste 自身的图标。
func foregroundApp() (name, path string) {
	if runtime.GOOS != "darwin" {
		return "", ""
	}
	out, err := exec.Command("osascript", "-e", `tell application "System Events" to get name of first application process whose frontmost is true`).Output()
	if err != nil {
		return "", ""
	}
	return strings.TrimSpace(string(out)), ""
}

// sendPasteKeystroke 在 macOS 上通过辅助功能模拟 Command+V。
func sendPasteKeystroke() {
	if runtime.GOOS != "darwin" {
		return
	}
	_ = exec.Command("osascript", "-e", `tell application "System Events" to keystroke "v" using command down`).Run()
}

func setAutoStart(enabled bool) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	plist := filepath.Join(os.Getenv("HOME"), "Library", "LaunchAgents", "com.ecopaste.desktop.plist")
	if !enabled {
		_ = exec.Command("launchctl", "unload", plist).Run()
		return os.Remove(plist)
	}
	content := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>com.ecopaste.desktop</string>
<key>ProgramArguments</key><array><string>` + exe + `</string><string>` + silentFlag + `</string></array>
<key>RunAtLoad</key><true/>
</dict></plist>`
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		return err
	}
	if cur, err := os.ReadFile(plist); err == nil && string(cur) == content {
		return nil
	}
	if err := os.WriteFile(plist, []byte(content), 0o644); err != nil {
		return err
	}
	return exec.Command("launchctl", "load", plist).Run()
}

func isAutoStart() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	_, err := os.Stat(filepath.Join(os.Getenv("HOME"), "Library", "LaunchAgents", "com.ecopaste.desktop.plist"))
	return err == nil
}

// setWinVHook 在非 Windows 平台不接管 Win+V。
func setWinVHook(enabled bool, toggle func()) {}

// setClipboardPassiveHooks 在非 Windows 平台不需要被动钩子：窗口焦点由系统管理。
func setClipboardPassiveHooks(win *mygo.Window, onOutsideClick func()) {}

func clearClipboardPassiveHooks() {}

// setClipboardQuickPaste 在非 Windows 平台没有被动键盘钩子，无需触发通道。
func setClipboardQuickPaste(fn func(int), prefix string) {}

// foregroundTextEditing 只在 Windows 上识别；其它平台不跳过聚焦。
func foregroundTextEditing() bool { return false }

// foregroundUIAEditing 只在 Windows 上使用 UI Automation；其它平台视为未编辑。
func foregroundUIAEditing() bool { return false }

func hideConsoleWindow() {}

var _ = time.Second
