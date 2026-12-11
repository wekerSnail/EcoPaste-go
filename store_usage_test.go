package main

import (
	"os"
	"path/filepath"
	"testing"
)

func openUsageStore(t *testing.T) (*Store, string) {
	t.Helper()
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store, filepath.Join(filepath.Dir(store.DBPath()), "settings.json")
}

func TestUsageBreakdown(t *testing.T) {
	store, settingsPath := openUsageStore(t)
	if err := os.WriteFile(settingsPath, []byte(`{"theme":"auto"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	const text = "你好世界"
	formats := []StoredFormat{
		{Format: "text/html", Data: []byte("<b>你好世界</b>")},
		{Format: "text/plain", Data: []byte(text)},
	}
	if err := store.InsertItemWithFormats(&Item{
		ID: "t1", Kind: KindText, Content: text, ContentHash: "h-text", Platform: "windows",
	}, formats); err != nil {
		t.Fatal(err)
	}

	imgData := []byte("fake-png-bytes")
	if err := os.WriteFile(filepath.Join(store.ImagesDir(), "cover.png"), imgData, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertItem(&Item{
		ID: "i1", Kind: KindImage, Content: "cover.png", ContentHash: "h-img",
		Size: int64(len(imgData)), Platform: "windows",
	}); err != nil {
		t.Fatal(err)
	}

	const filesBytes int64 = 12345
	if err := store.InsertItem(&Item{
		ID: "f1", Kind: KindFiles, Content: `["C:\\a.bin"]`, ContentHash: "h-files",
		Size: filesBytes, Platform: "windows",
	}); err != nil {
		t.Fatal(err)
	}

	u := store.Usage(settingsPath)

	if u.TextCount != 1 || u.TextBytes != int64(len(text)) {
		t.Fatalf("text = %d/%d, want 1/%d", u.TextCount, u.TextBytes, len(text))
	}
	if u.ImageCount != 1 || u.ImageBytes != int64(len(imgData)) {
		t.Fatalf("image = %d/%d, want 1/%d", u.ImageCount, u.ImageBytes, len(imgData))
	}
	if u.FilesCount != 1 || u.FilesBytes != filesBytes {
		t.Fatalf("files = %d/%d, want 1/%d", u.FilesCount, u.FilesBytes, filesBytes)
	}
	wantFormats := int64(len(formats[0].Data) + len(formats[1].Data))
	if u.FormatsCount != 2 || u.FormatsBytes != wantFormats {
		t.Fatalf("formats = %d/%d, want 2/%d", u.FormatsCount, u.FormatsBytes, wantFormats)
	}
	if u.ResourcesFiles != 1 || u.ResourcesBytes != int64(len(imgData)) {
		t.Fatalf("resources = %d/%d, want 1/%d", u.ResourcesFiles, u.ResourcesBytes, len(imgData))
	}
	if u.SettingsBytes != int64(len(`{"theme":"auto"}`)) {
		t.Fatalf("settings = %d, want %d", u.SettingsBytes, len(`{"theme":"auto"}`))
	}
	if u.Incomplete {
		t.Fatal("usage should be complete")
	}

	sum := u.DatabaseBytes + u.DatabaseWALBytes + u.DatabaseSHMBytes + u.TempBytes +
		u.ResourcesBytes + u.SettingsBytes
	if u.TotalBytes != sum {
		t.Fatalf("total = %d, want sum of parts %d", u.TotalBytes, sum)
	}
	if fi, err := os.Stat(store.DBPath() + "-wal"); err == nil && u.DatabaseWALBytes != fi.Size() {
		t.Fatalf("wal = %d, want %d", u.DatabaseWALBytes, fi.Size())
	}
}

func TestUsageTotalIsSumOfParts(t *testing.T) {
	store, settingsPath := openUsageStore(t)
	u := store.Usage(settingsPath)

	sum := u.DatabaseBytes + u.DatabaseWALBytes + u.DatabaseSHMBytes + u.TempBytes +
		u.ResourcesBytes + u.SettingsBytes
	if u.TotalBytes != sum {
		t.Fatalf("total = %d, want sum of parts %d", u.TotalBytes, sum)
	}
	if u.TextCount != 0 || u.ImageCount != 0 || u.FilesCount != 0 || u.FormatsCount != 0 {
		t.Fatalf("empty store should have no items: %+v", u)
	}
}

func TestListFrequentItems(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	insert := func(id string, useCount int, favorite bool) {
		t.Helper()
		if err := store.InsertItem(&Item{
			ID: id, Kind: KindText, Content: id, ContentHash: "h-" + id,
			UseCount: useCount, IsFavorite: favorite, Platform: "windows",
		}); err != nil {
			t.Fatal(err)
		}
	}
	insert("once", 1, false)
	insert("often", 5, false)
	insert("second", 3, false)
	insert("fav", 9, true)

	items, err := store.ListFrequentItems(20)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != "often" || items[1].ID != "second" {
		t.Fatalf("frequent items = %+v, want often then second", items)
	}

	limited, err := store.ListFrequentItems(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 1 || limited[0].ID != "often" {
		t.Fatalf("limited items = %+v, want only often", limited)
	}
}

func TestUsageTracksDeletes(t *testing.T) {
	store, settingsPath := openUsageStore(t)

	if err := store.InsertItemWithFormats(&Item{
		ID: "t1", Kind: KindText, Content: "hello", ContentHash: "h1", Platform: "windows",
	}, []StoredFormat{{Format: "text/plain", Data: []byte("hello")}}); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertItem(&Item{
		ID: "t2", Kind: KindText, Content: "world!", ContentHash: "h2", Platform: "windows",
	}); err != nil {
		t.Fatal(err)
	}

	before := store.Usage(settingsPath)
	if before.TextCount != 2 || before.FormatsCount != 1 {
		t.Fatalf("before delete = %+v", before)
	}

	if err := store.DeleteItem("t1"); err != nil {
		t.Fatal(err)
	}

	after := store.Usage(settingsPath)
	if after.TextCount != 1 || after.TextBytes != int64(len("world!")) {
		t.Fatalf("after delete = %d/%d, want 1/%d", after.TextCount, after.TextBytes, len("world!"))
	}
	if after.FormatsCount != 0 || after.FormatsBytes != 0 {
		t.Fatalf("formats after delete = %d/%d, want 0/0", after.FormatsCount, after.FormatsBytes)
	}
}
