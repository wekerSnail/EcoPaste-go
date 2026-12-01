package main

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestDetectSubKind(t *testing.T) {
	cases := []struct {
		text string
		want SubKind
	}{
		{"https://example.com/a?b=1", SubURL},
		{"www.example.com", SubURL},
		{"hello@example.com", SubEmail},
		{"#1677ff", SubColor},
		{"rgb(22, 119, 255)", SubColor},
		{"just some text", ""},
	}
	for _, c := range cases {
		if got := detectSubKind(c.text); got != c.want {
			t.Fatalf("detectSubKind(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}

func TestSummarize(t *testing.T) {
	long := make([]rune, 600)
	for i := range long {
		long[i] = 'a'
	}
	got := summarize(string(long))
	if len([]rune(got)) != 501 {
		t.Fatalf("summarize length = %d, want 501", len([]rune(got)))
	}
}

func TestRetentionDuration(t *testing.T) {
	if retentionDuration(1, "days").Hours() != 24 {
		t.Fatal("one day should be 24 hours")
	}
	if retentionDuration(1, "weeks").Hours() != 7*24 {
		t.Fatal("one week should be 168 hours")
	}
}

func TestClipboardPosition(t *testing.T) {
	dir := t.TempDir()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !settings.Get().Clipboard.Window.FollowMouse {
		t.Fatal("clipboard should follow the mouse by default")
	}

	wa := mygo.Rectangle{Width: 1000, Height: 800}
	narrow := mygo.Rectangle{Width: 300, Height: 800}
	const w, h = 360, 600
	cases := []struct {
		name          string
		cursor        mygo.Point
		wa            mygo.Rectangle
		follow, centY bool
		wantX, wantY  int
	}{
		{"right of cursor", mygo.Point{X: 100, Y: 100}, wa, true, false, 112, 100},
		{"flip to the left", mygo.Point{X: 900, Y: 100}, wa, true, false, 528, 100},
		{"clamp at the top left", mygo.Point{X: 20, Y: -10}, narrow, true, false, 0, 0},
		{"clamp at the bottom", mygo.Point{X: 100, Y: 700}, wa, true, false, 112, 200},
		{"fixed bottom", mygo.Point{X: 100, Y: 100}, wa, false, false, 320, 192},
		{"fixed center", mygo.Point{X: 100, Y: 100}, wa, false, true, 320, 100},
	}
	for _, c := range cases {
		x, y := clipboardPosition(c.cursor, w, h, c.wa, c.follow, c.centY)
		if x != c.wantX || y != c.wantY {
			t.Fatalf("%s: position = (%d, %d), want (%d, %d)", c.name, x, y, c.wantX, c.wantY)
		}
	}
}
