//go:build windows

package main

import "testing"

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
