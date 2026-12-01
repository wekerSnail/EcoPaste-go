package main

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/transfer"
)

func TestStoredFormatsDataPreservesOrderAndDedupes(t *testing.T) {
	fmts := []StoredFormat{
		{Format: string(transfer.HTML), Data: []byte("<b>x</b>")},
		{Format: string(transfer.Text), Data: []byte("x")},
		{Format: "XML Spreadsheet", Data: []byte("<xml/>")},
		{Format: string(transfer.HTML), Data: []byte("duplicate")},
	}
	data, ok := storedFormatsData(fmts)
	if !ok {
		t.Fatal("storedFormatsData returned no data")
	}
	want := []transfer.Format{transfer.HTML, transfer.Text, "XML Spreadsheet"}
	got := data.Formats()
	if len(got) != len(want) {
		t.Fatalf("formats = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("formats = %v, want %v", got, want)
		}
	}
	b, err := data.Read("XML Spreadsheet")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, []byte("<xml/>")) {
		t.Fatalf("XML Spreadsheet data = %q", b)
	}
}

func TestStoredFormatsDataSkipsEmpty(t *testing.T) {
	if _, ok := storedFormatsData(nil); ok {
		t.Fatal("empty formats should not produce data")
	}
	if _, ok := storedFormatsData([]StoredFormat{{Format: ""}}); ok {
		t.Fatal("empty format name should not produce data")
	}
}

func TestStoreItemFormatsRoundTrip(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	it := &Item{ID: "fmt-1", Kind: KindText, Content: "hello", SearchText: "hello",
		ContentHash: "h1", UseCount: 1, Platform: "windows"}
	formats := []StoredFormat{
		{Format: string(transfer.HTML), Data: []byte("<b>hello</b>")},
		{Format: "XML Spreadsheet", Data: []byte("<xml/>")},
	}
	if err := store.InsertItemWithFormats(it, formats); err != nil {
		t.Fatal(err)
	}
	got, err := store.ItemFormats(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(formats) {
		t.Fatalf("formats = %d, want %d", len(got), len(formats))
	}
	for i := range formats {
		if got[i].Format != formats[i].Format || !bytes.Equal(got[i].Data, formats[i].Data) {
			t.Fatalf("format %d = %+v, want %+v", i, got[i], formats[i])
		}
	}

	if err := store.DeleteItem(it.ID); err != nil {
		t.Fatal(err)
	}
	got, err = store.ItemFormats(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("formats after delete = %d, want 0", len(got))
	}
}
