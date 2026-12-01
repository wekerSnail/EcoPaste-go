package main

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// OnboardingUI 是首次启动的欢迎窗口。
type OnboardingUI struct {
	app *App
}

func newOnboardingUI(a *App) *OnboardingUI { return &OnboardingUI{app: a} }

func (o *OnboardingUI) view(c *ui.Context) {
	t, _ := o.app.theme()
	c.SetTheme(t)
	s := o.app.settings.Get()

	ui.Column(c).Fill().Padding(36, 32, 28, 32).Center().Gap(10).Background(t.Background).Children(func() {
		ui.Image(c, appLogo()).Size(72, 72)
		ui.Text(c, o.app.t("onboarding.title")).FontSize(22).Bold()
		ui.Text(c, o.app.t("onboarding.subtitle")).FontSize(13).TextColor(t.TextMuted)

		ui.Column(c).Width(420).Padding(18, 0, 4, 0).Gap(8).AlignItems(ui.Start).Children(func() {
			for _, key := range []string{"onboarding.feature.capture", "onboarding.feature.hotkey", "onboarding.feature.local"} {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconCheck).FontSize(14).TextColor(t.Success)
					ui.Text(c, o.app.t(key)).FontSize(13).TextColor(t.Text)
				})
			}
		})

		ui.Column(c).Width(420).Padding(16).Gap(8).Radius(10).Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Text(c, o.app.t("onboarding.shortcuts")).FontSize(13).Bold()
			onboardingShortcutRow(c, o.app.t("pref.shortcut.openClipboard"), s.Shortcuts.OpenClipboard)
			onboardingShortcutRow(c, o.app.t("pref.shortcut.openPreference"), s.Shortcuts.OpenPreference)
		})

		ui.Box(c).Height(8)

		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c, o.app.t("onboarding.later")).Clicked() {
				o.finish()
			}
			if ui.PrimaryButton(c, o.app.t("onboarding.start")).Width(140).Clicked() {
				o.finish()
			}
		})

		ui.Textf(c, "%s v%s", appDisplayName, o.app.version).FontSize(11).TextColor(t.TextMuted)
	})
	_ = s
}

func onboardingShortcutRow(c *ui.Context, label, shortcut string) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Grow(1)
		if strings.TrimSpace(shortcut) == "" {
			ui.Text(c, "—").FontSize(12).TextColor(t.TextMuted)
			return
		}
		for _, part := range strings.Split(shortcut, "+") {
			keyBadge(c, strings.TrimSpace(part))
		}
	})
}

// finish 记录引导完成，打开剪贴板窗口后关闭欢迎窗口。
func (o *OnboardingUI) finish() {
	_, _ = o.app.settings.Update(func(s *Settings) {
		s.Onboarding.Completed = true
	})
	o.app.showClipboard()
	if o.app.onboardingWin != nil && !o.app.onboardingWin.IsDestroyed() {
		o.app.onboardingWin.Close()
	}
}

func (a *App) showOnboarding() {
	if a.onboardingWin == nil || a.onboardingWin.IsDestroyed() {
		a.onboardingWin = mygo.NewWindow(mygo.WindowOptions{
			Title:     appDisplayName,
			Width:     560,
			Height:    520,
			MinWidth:  560,
			MinHeight: 520,
			Content:   ui.View(a.onboardingUI.view),
		})
	}
	a.onboardingWin.Show()
	a.onboardingWin.Focus()
}
