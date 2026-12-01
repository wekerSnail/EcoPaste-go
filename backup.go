package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 备份文件是一个 zip 包：
//
//	manifest.json  版本与导出信息
//	settings.json  设置原文
//	data.json      分组、来源应用与历史记录
//	images/        图片条目引用的图片文件
//	formats/       条目保存的原始剪贴板格式
const backupFormatVersion = 1

type backupManifest struct {
	App        string    `json:"app"`
	AppVersion string    `json:"appVersion"`
	Format     int       `json:"format"`
	ExportedAt time.Time `json:"exportedAt"`
	ItemCount  int       `json:"itemCount"`
}

type backupFormatRef struct {
	Format string `json:"format"`
	File   string `json:"file"`
}

type backupItem struct {
	Item
	Formats []backupFormatRef `json:"formats,omitempty"`
}

type backupData struct {
	Groups []Group      `json:"groups"`
	Apps   []AppInfo    `json:"apps"`
	Items  []backupItem `json:"items"`
}

// BackupStats 描述一次导出结果。
type BackupStats struct {
	Items  int
	Images int
	Bytes  int64
}

// RestoreStats 描述一次导入结果。
type RestoreStats struct {
	Items    int
	Skipped  int
	Images   int
	Groups   int
	Apps     int
	Settings bool
}

// backupDefaultPath 返回导出对话框的默认路径，优先放到下载目录。
func backupDefaultPath() string {
	name := "ecopaste-backup-" + time.Now().Format("20060102-150405") + ".zip"
	home, err := os.UserHomeDir()
	if err != nil {
		return name
	}
	downloads := filepath.Join(home, "Downloads")
	if fi, err := os.Stat(downloads); err == nil && fi.IsDir() {
		return filepath.Join(downloads, name)
	}
	return filepath.Join(home, name)
}

// safeBackupName 判断图片文件名能否安全地写入图片目录。
func safeBackupName(name string) bool {
	return name != "" && name != "." && name != ".." &&
		filepath.Base(name) == name && !strings.ContainsAny(name, `/\:`)
}

func zipWrite(zw *zip.Writer, name string, data []byte) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func zipWriteJSON(zw *zip.Writer, name string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return zipWrite(zw, name, b)
}

func zipRead(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func zipReadJSON(f *zip.File, v any) error {
	if f == nil {
		return errors.New("entry not found")
	}
	b, err := zipRead(f)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// ExportBackup 把设置、历史记录、图片与原始剪贴板格式写入 zip 备份文件。
func (a *App) ExportBackup(path string) (BackupStats, error) {
	var stats BackupStats
	items, err := a.store.AllItems()
	if err != nil {
		return stats, err
	}
	groups, err := a.store.ListGroups()
	if err != nil {
		return stats, err
	}
	apps, err := a.store.ListApps()
	if err != nil {
		return stats, err
	}

	f, err := os.Create(path)
	if err != nil {
		return stats, err
	}
	zw := zip.NewWriter(f)
	fail := func(err error) (BackupStats, error) {
		zw.Close()
		f.Close()
		os.Remove(path)
		return BackupStats{}, err
	}

	data := backupData{Groups: groups, Apps: apps}
	for i := range items {
		it := items[i]
		bi := backupItem{Item: it}
		bi.ImageFile = ""
		formats, err := a.store.ItemFormats(it.ID)
		if err != nil {
			return fail(err)
		}
		for j, fm := range formats {
			name := fmt.Sprintf("formats/%d/%d", i, j)
			if err := zipWrite(zw, name, fm.Data); err != nil {
				return fail(err)
			}
			bi.Formats = append(bi.Formats, backupFormatRef{Format: fm.Format, File: name})
		}
		if it.Kind == KindImage && safeBackupName(it.Content) {
			if b, err := os.ReadFile(filepath.Join(a.store.ImagesDir(), it.Content)); err == nil {
				if err := zipWrite(zw, "images/"+it.Content, b); err != nil {
					return fail(err)
				}
				stats.Images++
			}
		}
		data.Items = append(data.Items, bi)
		stats.Items++
	}

	manifest := backupManifest{
		App:        appDisplayName,
		AppVersion: a.version,
		Format:     backupFormatVersion,
		ExportedAt: time.Now(),
		ItemCount:  len(items),
	}
	if err := zipWriteJSON(zw, "manifest.json", manifest); err != nil {
		return fail(err)
	}
	if b, err := os.ReadFile(filepath.Join(a.dataDir, "settings.json")); err == nil {
		if err := zipWrite(zw, "settings.json", b); err != nil {
			return fail(err)
		}
	}
	if err := zipWriteJSON(zw, "data.json", data); err != nil {
		return fail(err)
	}

	if err := zw.Close(); err != nil {
		f.Close()
		os.Remove(path)
		return BackupStats{}, err
	}
	if fi, err := f.Stat(); err == nil {
		stats.Bytes = fi.Size()
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return BackupStats{}, err
	}
	return stats, nil
}

// ImportBackup 从 zip 备份还原设置与历史记录；相同内容的记录会被跳过。
func (a *App) ImportBackup(path string) (RestoreStats, error) {
	var stats RestoreStats
	zr, err := zip.OpenReader(path)
	if err != nil {
		return stats, err
	}
	defer zr.Close()

	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		entries[f.Name] = f
	}

	var manifest backupManifest
	if err := zipReadJSON(entries["manifest.json"], &manifest); err != nil {
		return stats, fmt.Errorf("%s: %v", a.t("pref.storage.import.invalid"), err)
	}
	if manifest.Format < 1 || manifest.Format > backupFormatVersion {
		return stats, fmt.Errorf("%s: %d", a.t("pref.storage.import.unsupported"), manifest.Format)
	}

	var data backupData
	if err := zipReadJSON(entries["data.json"], &data); err != nil {
		return stats, fmt.Errorf("%s: %v", a.t("pref.storage.import.invalid"), err)
	}

	for _, g := range data.Groups {
		if ok, err := a.store.UpsertGroup(g); err == nil && ok {
			stats.Groups++
		}
	}
	for _, app := range data.Apps {
		if ok, err := a.store.UpsertApp(app); err == nil && ok {
			stats.Apps++
		}
	}

	for i := range data.Items {
		bi := &data.Items[i]
		it := &bi.Item
		it.ImageFile = ""
		formats := make([]StoredFormat, 0, len(bi.Formats))
		for _, ref := range bi.Formats {
			zf, ok := entries[ref.File]
			if !ok {
				continue
			}
			b, err := zipRead(zf)
			if err != nil {
				continue
			}
			formats = append(formats, StoredFormat{Format: ref.Format, Data: b})
		}
		inserted, err := a.store.ImportItem(it, formats)
		if err != nil {
			return stats, err
		}
		if !inserted {
			stats.Skipped++
			continue
		}
		stats.Items++
		if it.Kind == KindImage && safeBackupName(it.Content) {
			zf, ok := entries["images/"+it.Content]
			if !ok {
				continue
			}
			target := filepath.Join(a.store.ImagesDir(), it.Content)
			if _, err := os.Stat(target); err == nil {
				continue
			}
			if b, err := zipRead(zf); err == nil {
				if err := os.WriteFile(target, b, 0o644); err == nil {
					stats.Images++
				}
			}
		}
	}

	if zf, ok := entries["settings.json"]; ok {
		if b, err := zipRead(zf); err == nil {
			// 以默认值为底，兼容缺少字段的旧备份。
			imported := DefaultSettings()
			if err := json.Unmarshal(b, &imported); err == nil {
				old := a.settings.Get()
				if next, err := a.settings.Update(func(st *Settings) { *st = imported }); err == nil {
					a.afterSettingsChange(old, next)
					stats.Settings = true
				}
			}
		}
	}
	return stats, nil
}
