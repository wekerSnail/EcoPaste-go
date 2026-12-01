package main

import "testing"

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
