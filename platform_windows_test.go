//go:build windows

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestClipKeyFromVK(t *testing.T) {
	cases := []struct {
		vk   uint32
		want ui.Key
		ok   bool
	}{
		{vkDown, ui.KeyDown, true},
		{vkUp, ui.KeyUp, true},
		{vkReturn, ui.KeyEnter, true},
		{vkEscape, ui.KeyEscape, true},
		{vkSpace, ui.KeySpace, true},
		{'A', ui.KeyA, true},
		{'0', ui.Key0, true},
		{vkF1, ui.KeyF1, true},
		{vkControl, 0, false},
		{vkShift, 0, false},
		{vkMenu, 0, false},
		{vkLWin, 0, false},
		{0xFF, 0, false},
	}
	for _, c := range cases {
		got, ok := clipKeyFromVK(c.vk)
		if ok != c.ok || (ok && got != c.want) {
			t.Fatalf("clipKeyFromVK(%#x) = %v, %v; want %v, %v", c.vk, got, ok, c.want, c.ok)
		}
	}
}

func TestQuickPasteDigit(t *testing.T) {
	cases := map[uint32]int{
		'1': 0, '2': 1, '5': 4, '9': 8, '0': 9,
		'A': -1, 0x70: -1,
	}
	for vk, want := range cases {
		if got := quickPasteDigit(vk); got != want {
			t.Fatalf("quickPasteDigit(%#x) = %d, want %d", vk, got, want)
		}
	}
}

func TestSetClipboardQuickPastePrefix(t *testing.T) {
	fn := func(int) {}
	cases := []struct {
		prefix string
		want   uint32
	}{
		{"Ctrl", vkControl},
		{"Alt", vkMenu},
		{"Shift", vkShift},
		{"Win", vkLWin},
		{"", 0},
		{"Ctrl+1", 0},
	}
	for _, c := range cases {
		setClipboardQuickPaste(fn, c.prefix)
		if got := clipQuickPrefix.Load(); got != c.want {
			t.Fatalf("prefix %q = %#x, want %#x", c.prefix, got, c.want)
		}
	}
}
