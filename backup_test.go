package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestApp(t *testing.T, dir string) *App {
	t.Helper()
	settings, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return &App{version: appVersion, dataDir: dir, settings: settings, store: store}
}

func TestBackupRoundTrip(t *testing.T) {
	src := newTestApp(t, t.TempDir())

	group, err := src.store.CreateGroup("工作", "icon-work")
	if err != nil {
		t.Fatal(err)
	}
	appID := src.store.EnsureApp("记事本", `C:\Windows\notepad.exe`)
	base := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

	text := &Item{
		ID: "t1", Kind: KindText, SubKind: SubHTML, GroupID: group.ID, SourceAppID: appID,
		Content: "<b>你好</b>", ContentHash: "hash-text", SearchText: "你好", Summary: "你好",
		Platform: "windows", IsFavorite: true, CreatedAt: base, UpdatedAt: base,
	}
	if err := src.store.InsertItemWithFormats(text, []StoredFormat{
		{Format: "text/html", Data: []byte("<b>你好</b>")},
		{Format: "text/plain", Data: []byte("你好")},
	}); err != nil {
		t.Fatal(err)
	}

	imgName := "cover.png"
	if err := os.WriteFile(filepath.Join(src.store.ImagesDir(), imgName), []byte("fake-png"), 0o644); err != nil {
		t.Fatal(err)
	}
	img := &Item{
		ID: "i1", Kind: KindImage, Content: imgName, ContentHash: "hash-image",
		SearchText: "图片", Summary: "图片", Platform: "windows",
		CreatedAt: base, UpdatedAt: base,
	}
	if err := src.store.InsertItem(img); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "backup.zip")
	exported, err := src.ExportBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	if exported.Items != 2 || exported.Images != 1 {
		t.Fatalf("export stats = %+v, want 2 items and 1 image", exported)
	}

	dst := newTestApp(t, t.TempDir())
	restored, err := dst.ImportBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Items != 2 || restored.Skipped != 0 || restored.Images != 1 {
		t.Fatalf("restore stats = %+v, want 2 items, 0 skipped, 1 image", restored)
	}
	if restored.Groups != 1 || restored.Apps != 1 || !restored.Settings {
		t.Fatalf("restore stats = %+v, want 1 group, 1 app and settings", restored)
	}

	got, err := dst.store.GetItem("t1")
	if err != nil {
		t.Fatal(err)
	}
	want, err := src.store.GetItem("t1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Content != text.Content || !got.IsFavorite || got.GroupID != group.ID || got.SourceAppID != appID {
		t.Fatalf("restored item = %+v", got)
	}
	if got.CreatedAt.Unix() != want.CreatedAt.Unix() {
		t.Fatalf("created at = %v, want %v", got.CreatedAt, want.CreatedAt)
	}
	formats, err := dst.store.ItemFormats("t1")
	if err != nil {
		t.Fatal(err)
	}
	if len(formats) != 2 || formats[0].Format != "text/html" || string(formats[0].Data) != "<b>你好</b>" {
		t.Fatalf("restored formats = %+v", formats)
	}
	if _, err := os.Stat(filepath.Join(dst.store.ImagesDir(), imgName)); err != nil {
		t.Fatalf("image not restored: %v", err)
	}

	again, err := dst.ImportBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	if again.Items != 0 || again.Skipped != 2 {
		t.Fatalf("second import = %+v, want 0 items and 2 skipped", again)
	}
}

func TestImportRejectsInvalidBackup(t *testing.T) {
	dir := t.TempDir()
	app := newTestApp(t, dir)
	path := filepath.Join(dir, "not-a-backup.zip")
	if err := os.WriteFile(path, []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ImportBackup(path); err == nil {
		t.Fatal("expected an error for a non-zip backup")
	}
}
