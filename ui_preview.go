package main

import (
	"os"
	"strings"

	"github.com/egoist/mygo/ui"
)

// PreviewUI 是选中项的系统级预览窗口。
type PreviewUI struct {
	app    *App
	item   *Item
	bitmap *ui.Bitmap
	scroll ui.ScrollState
}

func newPreviewUI(a *App) *PreviewUI { return &PreviewUI{app: a} }

// SetItem 切换预览内容。
func (p *PreviewUI) SetItem(it *Item) {
	p.item = it
	p.bitmap = nil
	p.scroll = ui.ScrollState{}
	if it == nil {
		return
	}
	if it.Kind == KindImage {
		if data, err := os.ReadFile(it.ImageFile); err == nil {
			p.bitmap, _ = ui.DecodeBitmap(data)
		}
	} else if it.Kind == KindFiles {
		if paths := it.ParseFiles(); len(paths) == 1 && isImagePath(paths[0]) {
			if data, err := os.ReadFile(paths[0]); err == nil {
				p.bitmap, _ = ui.DecodeBitmap(data)
			}
		}
	}
}

func (p *PreviewUI) view(c *ui.Context) {
	t, _ := p.app.theme()
	c.SetTheme(t)
	it := p.item
	ui.Column(c).Fill().Background(t.Background).Radius(10).Border(1, t.Border).Clip().Children(func() {
		ui.Row(c).Padding(12, 12, 8, 12).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, p.app.t("preview.title")).FontSize(13).Bold().Grow(1)
			if it != nil {
				ui.Text(c, it.CreatedAtText).FontSize(11).TextColor(t.TextMuted)
			}
			if b := iconButton(c, iconX, p.app.t("preview.close"), false); b.Clicked() {
				p.app.hidePreview()
			}
		})
		ui.Box(c).FillWidth().Height(1).Background(t.Border)

		if it == nil {
			return
		}

		switch {
		case p.bitmap != nil:
			ui.Column(c).Grow(1).Padding(12).Children(func() {
				ui.Image(c, p.bitmap).FillWidth().MaxHeight(400).Fit(ui.Contain)
			})
		case it.Kind == KindImage:
			ui.Column(c).Grow(1).Padding(12).Children(func() {
				ui.Text(c, p.app.t("preview.missing")).FontSize(12).TextColor(t.TextMuted)
			})
		case it.Kind == KindFiles:
			ui.Scroll(c).TrackScroll(&p.scroll).Grow(1).Padding(12).Children(func() {
				ui.Column(c).Gap(6).Children(func() {
					paths := it.ParseFiles()
					for _, path := range paths {
						entry := fileEntryOf(path)
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, iconFileText).FontSize(14).TextColor(t.TextMuted)
							name := ui.Text(c, entry.Name).FontSize(13).SingleLine().Grow(1)
							if !entry.Exists {
								name.Strikethrough()
							}
						})
					}
				})
			})
		default:
			body := it.SearchText
			if body == "" {
				body = it.Content
			}
			ui.Scroll(c).TrackScroll(&p.scroll).Grow(1).Padding(12).Children(func() {
				if it.SubKind == SubColor {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						sw := ui.Box(c).Size(22, 22).Radius(4).Border(1, t.Border)
						if col, ok := parseCSSColor(body); ok {
							sw.Background(col)
						}
						ui.Text(c, strings.TrimSpace(body)).FontSize(14).SingleLine()
					})
					return
				}
				ui.Text(c, body).FontSize(13).Width(392).Selectable()
			})
		}

		ui.Box(c).FillWidth().Height(1).Background(t.Border)
		ui.Row(c).Padding(12, 10, 10, 12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, p.app.t("preview.hint")).FontSize(11).TextColor(t.TextMuted)
		})
	})
}
