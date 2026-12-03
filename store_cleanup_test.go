package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeleteByKindKeepsProtected(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	insert := func(it *Item) {
		t.Helper()
		if err := store.InsertItem(it); err != nil {
			t.Fatal(err)
		}
	}
	insert(&Item{ID: "t-fav", Kind: KindText, Content: "keep me", ContentHash: "h1",
		IsFavorite: true, Platform: "windows"})
	insert(&Item{ID: "t-del", Kind: KindText, Content: "delete me", ContentHash: "h2", Platform: "windows"})

	const imgName = "pic.png"
	if err := os.WriteFile(filepath.Join(store.ImagesDir(), imgName), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	insert(&Item{ID: "i1", Kind: KindImage, Content: imgName, ContentHash: "h3", Platform: "windows"})
	insert(&Item{ID: "f1", Kind: KindFiles, Content: `["C:\\x.bin"]`, ContentHash: "h4", Platform: "windows"})

	removed, err := store.DeleteByKind(KindText, true)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed text = %d, want 1", removed)
	}
	if _, err := store.GetItem("t-fav"); err != nil {
		t.Fatalf("favorite text should be kept: %v", err)
	}
	if _, err := store.GetItem("t-del"); err == nil {
		t.Fatal("unprotected text should be deleted")
	}

	if removed, err = store.DeleteByKind(KindImage, true); err != nil || removed != 1 {
		t.Fatalf("removed image = %d, err = %v, want 1", removed, err)
	}
	if _, err := os.Stat(filepath.Join(store.ImagesDir(), imgName)); !os.IsNotExist(err) {
		t.Fatalf("image file should be removed, stat err = %v", err)
	}

	if removed, err = store.DeleteByKind(KindFiles, true); err != nil || removed != 1 {
		t.Fatalf("removed files = %d, err = %v, want 1", removed, err)
	}
}

func TestCleanupMaxStorageDeletesOldest(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	const itemSize = 600 * 1024
	insert := func(id string) {
		t.Helper()
		if err := store.InsertItem(&Item{
			ID: id, Kind: KindText, Content: strings.Repeat("a", itemSize),
			ContentHash: "h-" + id, Platform: "windows",
		}); err != nil {
			t.Fatal(err)
		}
	}
	insert("fav")
	insert("old")
	insert("new")
	if _, err := store.db.Exec(`UPDATE clipboard_items SET is_favorite = 1 WHERE id = 'fav'`); err != nil {
		t.Fatal(err)
	}

	settings := DefaultSettings()
	settings.Clipboard.History.MaxCount = 0
	settings.Clipboard.History.MaxStorageMB = 1
	removed := store.Cleanup(settings)
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}

	var count int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM clipboard_items`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("remaining items = %d, want 1", count)
	}
	if _, err := store.GetItem("fav"); err != nil {
		t.Fatalf("favorite item should survive the size limit: %v", err)
	}
}

func TestVacuumReclaimsSpace(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	for i := 0; i < 100; i++ {
		if err := store.InsertItem(&Item{
			ID: string(rune('a'+i%26)) + string(rune('a'+i/26)), Kind: KindText,
			Content: strings.Repeat("x", 4096), ContentHash: "h" + string(rune('a'+i%26)), Platform: "windows",
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.ClearItems(true, true); err != nil {
		t.Fatal(err)
	}
	before := store.Usage(filepath.Join(filepath.Dir(store.DBPath()), "settings.json"))

	beforeBytes, afterBytes, err := store.Vacuum()
	if err != nil {
		t.Fatalf("vacuum: %v", err)
	}
	if afterBytes > beforeBytes {
		t.Fatalf("vacuum grew storage: before %d, after %d", beforeBytes, afterBytes)
	}

	after := store.Usage(filepath.Join(filepath.Dir(store.DBPath()), "settings.json"))
	if after.TotalBytes > before.TotalBytes {
		t.Fatalf("usage grew after vacuum: before %d, after %d", before.TotalBytes, after.TotalBytes)
	}
	if after.TextCount != 0 {
		t.Fatalf("text items = %d, want 0", after.TextCount)
	}
}
