package main

import (
	"crypto/rand"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

// Store 提供历史记录、分组与来源应用的本地持久化。
type Store struct {
	db  *sql.DB
	dir string

	// storageBytes 是全部记录的逻辑内容大小（口径同 logicalSizeExpr），
	// 在内存中增量维护，避免每次插入都做全表聚合。
	storageBytes atomic.Int64
}

func newID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func hashBytes(b []byte) string {
	sum := sha1.Sum(b)
	return hex.EncodeToString(sum[:])
}

// OpenStore 打开（或创建）数据库并建表。
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "images"), 0o755); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.ToSlash(filepath.Join(dir, "ecopaste.db")) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, dir: dir}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	s.recalcStorageBytes()
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ImagesDir 是图片资源目录。
func (s *Store) ImagesDir() string { return filepath.Join(s.dir, "images") }

// DBPath 返回数据库文件路径。
func (s *Store) DBPath() string { return filepath.Join(s.dir, "ecopaste.db") }

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS clipboard_groups (
	id          TEXT PRIMARY KEY,
	name        TEXT NOT NULL,
	icon        TEXT NOT NULL,
	is_hidden   INTEGER NOT NULL DEFAULT 0,
	sort_order  INTEGER NOT NULL DEFAULT 0,
	created_at  TEXT NOT NULL,
	updated_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS clipboard_apps (
	id          TEXT PRIMARY KEY,
	name        TEXT NOT NULL,
	path        TEXT NOT NULL DEFAULT '',
	platform    TEXT NOT NULL,
	created_at  TEXT NOT NULL,
	updated_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS clipboard_items (
	id            TEXT PRIMARY KEY,
	kind          TEXT NOT NULL,
	sub_kind      TEXT,
	group_id      TEXT REFERENCES clipboard_groups(id) ON DELETE SET NULL,
	source_app_id TEXT REFERENCES clipboard_apps(id) ON DELETE SET NULL,
	content       TEXT NOT NULL,
	content_hash  TEXT NOT NULL,
	search_text   TEXT,
	summary       TEXT,
	file_types    TEXT,
	size          INTEGER,
	width         INTEGER,
	height        INTEGER,
	use_count     INTEGER NOT NULL DEFAULT 1,
	is_favorite   INTEGER NOT NULL DEFAULT 0,
	is_pinned     INTEGER NOT NULL DEFAULT 0,
	is_sensitive  INTEGER NOT NULL DEFAULT 0,
	platform      TEXT NOT NULL,
	note          TEXT,
	created_at    TEXT NOT NULL,
	updated_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_clipboard_items_hash ON clipboard_items (content_hash);
CREATE INDEX IF NOT EXISTS idx_clipboard_items_updated ON clipboard_items (updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_clipboard_items_kind ON clipboard_items (kind);

CREATE TABLE IF NOT EXISTS clipboard_item_formats (
	item_id  TEXT NOT NULL REFERENCES clipboard_items(id) ON DELETE CASCADE,
	position INTEGER NOT NULL,
	format   TEXT NOT NULL,
	data     BLOB NOT NULL,
	PRIMARY KEY (item_id, format)
);

CREATE INDEX IF NOT EXISTS idx_clipboard_item_formats_item ON clipboard_item_formats (item_id, position);
`)
	return err
}

func nowText() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func parseTime(v string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return time.Time{}
	}
	return t
}

// StoredFormat 是一次复制里某个剪贴板格式的原始表示。
type StoredFormat struct {
	Format string
	Data   []byte
}

// InsertItem 写入一条记录。
func (s *Store) InsertItem(it *Item) error {
	return s.InsertItemWithFormats(it, nil)
}

// InsertItemWithFormats 写入记录及其整组原生表示，作为一次事务提交。
func (s *Store) InsertItemWithFormats(it *Item, formats []StoredFormat) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
INSERT INTO clipboard_items
(id, kind, sub_kind, group_id, source_app_id, content, content_hash, search_text, summary,
 file_types, size, width, height, use_count, is_favorite, is_pinned, is_sensitive,
 platform, note, created_at, updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		it.ID, it.Kind, nullString(string(it.SubKind)), nullString(it.GroupID), nullString(it.SourceAppID),
		it.Content, it.ContentHash, it.SearchText, it.Summary, nullString(it.FileTypes),
		it.Size, it.Width, it.Height, it.UseCount, boolInt(it.IsFavorite), boolInt(it.IsPinned),
		boolInt(it.IsSensitive), it.Platform, nullString(it.Note), nowText(), nowText()); err != nil {
		return err
	}
	for i, f := range formats {
		if f.Format == "" {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO clipboard_item_formats (item_id, position, format, data) VALUES (?,?,?,?)`,
			it.ID, i, f.Format, f.Data); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.storageBytes.Add(itemLogicalSize(it.Kind, it.Content, it.Size, formats))
	return nil
}

// ItemFormats 按采集顺序返回记录保存的原生表示。
func (s *Store) ItemFormats(id string) ([]StoredFormat, error) {
	rows, err := s.db.Query(`SELECT format, data FROM clipboard_item_formats WHERE item_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoredFormat
	for rows.Next() {
		var f StoredFormat
		if err := rows.Scan(&f.Format, &f.Data); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// TouchItem 更新使用次数与更新时间（重复复制时）。
func (s *Store) TouchItem(id string) error {
	_, err := s.db.Exec(`UPDATE clipboard_items SET use_count = use_count + 1, updated_at = ? WHERE id = ?`, nowText(), id)
	return err
}

// FindByHash 返回内容哈希对应的最近一条记录。
func (s *Store) FindByHash(hash string) (*Item, error) {
	row := s.db.QueryRow(`SELECT id, kind, COALESCE(sub_kind,''), content, is_favorite, is_pinned
		FROM clipboard_items WHERE content_hash = ? ORDER BY updated_at DESC LIMIT 1`, hash)
	var it Item
	if err := row.Scan(&it.ID, &it.Kind, &it.SubKind, &it.Content, &it.IsFavorite, &it.IsPinned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &it, nil
}

func (s *Store) where(f Filter) (string, []any) {
	var clauses []string
	var args []any
	if f.Range == "favorite" {
		clauses = append(clauses, "i.is_favorite = 1")
	}
	switch f.Category {
	case "text":
		clauses = append(clauses, "i.kind = 'text'")
	case "image":
		clauses = append(clauses, "i.kind = 'image'")
	case "files":
		clauses = append(clauses, "i.kind = 'files'")
	}
	if f.GroupID != "" {
		clauses = append(clauses, "i.group_id = ?")
		args = append(args, f.GroupID)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		clauses = append(clauses, "(i.search_text LIKE ? OR i.note LIKE ?)")
		like := "%" + kw + "%"
		args = append(args, like, like)
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// ListItems 返回一页记录与当前过滤下的总数。
func (s *Store) ListItems(f Filter) (ItemPage, error) {
	where, args := s.where(f)
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM clipboard_items i`+where, args...).Scan(&total); err != nil {
		return ItemPage{}, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	q := `SELECT i.id, i.kind, COALESCE(i.sub_kind,''), COALESCE(i.group_id,''), COALESCE(i.source_app_id,''),
		i.content, i.content_hash, COALESCE(i.search_text,''), COALESCE(i.summary,''), COALESCE(i.file_types,''),
		COALESCE(i.size,0), COALESCE(i.width,0), COALESCE(i.height,0), i.use_count,
		i.is_favorite, i.is_pinned, i.is_sensitive, i.platform, COALESCE(i.note,''),
		i.created_at, i.updated_at, COALESCE(a.name,''), COALESCE(a.path,'')
		FROM clipboard_items i LEFT JOIN clipboard_apps a ON a.id = i.source_app_id` + where +
		` ORDER BY i.is_pinned DESC, i.updated_at DESC LIMIT ? OFFSET ?`
	rows, err := s.db.Query(q, append(args, limit, f.Offset)...)
	if err != nil {
		return ItemPage{}, err
	}
	defer rows.Close()

	items := make([]Item, 0, limit)
	for rows.Next() {
		var it Item
		var fav, pin, sensitive int
		var created, updated string
		if err := rows.Scan(&it.ID, &it.Kind, &it.SubKind, &it.GroupID, &it.SourceAppID,
			&it.Content, &it.ContentHash, &it.SearchText, &it.Summary, &it.FileTypes,
			&it.Size, &it.Width, &it.Height, &it.UseCount, &fav, &pin, &sensitive,
			&it.Platform, &it.Note, &created, &updated, &it.SourceAppName, &it.SourceAppPath); err != nil {
			return ItemPage{}, err
		}
		it.IsFavorite = fav != 0
		it.IsPinned = pin != 0
		it.IsSensitive = sensitive != 0
		it.CreatedAt = parseTime(created)
		it.UpdatedAt = parseTime(updated)
		it.CreatedAtText = formatItemTime(it.CreatedAt)
		if it.Kind == KindImage {
			it.ImageFile = filepath.Join(s.ImagesDir(), it.Content)
		}
		items = append(items, it)
	}
	return ItemPage{Items: items, Total: total}, rows.Err()
}

// frequentLimit 是设置页常用粘贴模块展示的条数上限。
const frequentLimit = 20

// ListFrequentItems 返回粘贴次数最多的未收藏记录，按次数从高到低排列。
func (s *Store) ListFrequentItems(limit int) ([]Item, error) {
	if limit <= 0 {
		limit = frequentLimit
	}
	rows, err := s.db.Query(`SELECT i.id, i.kind, COALESCE(i.sub_kind,''), COALESCE(i.group_id,''), COALESCE(i.source_app_id,''),
		i.content, i.content_hash, COALESCE(i.search_text,''), COALESCE(i.summary,''), COALESCE(i.file_types,''),
		COALESCE(i.size,0), COALESCE(i.width,0), COALESCE(i.height,0), i.use_count,
		i.is_favorite, i.is_pinned, i.is_sensitive, i.platform, COALESCE(i.note,''),
		i.created_at, i.updated_at, COALESCE(a.name,''), COALESCE(a.path,'')
		FROM clipboard_items i LEFT JOIN clipboard_apps a ON a.id = i.source_app_id
		WHERE i.is_favorite = 0 AND i.use_count > 1
		ORDER BY i.use_count DESC, i.updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Item, 0, limit)
	for rows.Next() {
		var it Item
		var fav, pin, sensitive int
		var created, updated string
		if err := rows.Scan(&it.ID, &it.Kind, &it.SubKind, &it.GroupID, &it.SourceAppID,
			&it.Content, &it.ContentHash, &it.SearchText, &it.Summary, &it.FileTypes,
			&it.Size, &it.Width, &it.Height, &it.UseCount, &fav, &pin, &sensitive,
			&it.Platform, &it.Note, &created, &updated, &it.SourceAppName, &it.SourceAppPath); err != nil {
			return nil, err
		}
		it.IsFavorite = fav != 0
		it.IsPinned = pin != 0
		it.IsSensitive = sensitive != 0
		it.CreatedAt = parseTime(created)
		it.UpdatedAt = parseTime(updated)
		it.CreatedAtText = formatItemTime(it.CreatedAt)
		if it.Kind == KindImage {
			it.ImageFile = filepath.Join(s.ImagesDir(), it.Content)
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// GetItem 按 ID 读取一条记录。
func (s *Store) GetItem(id string) (*Item, error) {
	var it Item
	var fav, pin, sensitive int
	var created, updated string
	row := s.db.QueryRow(`SELECT i.id, i.kind, COALESCE(i.sub_kind,''), COALESCE(i.group_id,''), COALESCE(i.source_app_id,''),
		i.content, i.content_hash, COALESCE(i.search_text,''), COALESCE(i.summary,''), COALESCE(i.file_types,''),
		COALESCE(i.size,0), COALESCE(i.width,0), COALESCE(i.height,0), i.use_count,
		i.is_favorite, i.is_pinned, i.is_sensitive, i.platform, COALESCE(i.note,''),
		i.created_at, i.updated_at, COALESCE(a.name,''), COALESCE(a.path,'')
		FROM clipboard_items i LEFT JOIN clipboard_apps a ON a.id = i.source_app_id WHERE i.id = ?`, id)
	if err := row.Scan(&it.ID, &it.Kind, &it.SubKind, &it.GroupID, &it.SourceAppID,
		&it.Content, &it.ContentHash, &it.SearchText, &it.Summary, &it.FileTypes,
		&it.Size, &it.Width, &it.Height, &it.UseCount, &fav, &pin, &sensitive,
		&it.Platform, &it.Note, &created, &updated, &it.SourceAppName, &it.SourceAppPath); err != nil {
		return nil, err
	}
	it.IsFavorite = fav != 0
	it.IsPinned = pin != 0
	it.IsSensitive = sensitive != 0
	it.CreatedAt = parseTime(created)
	it.UpdatedAt = parseTime(updated)
	it.CreatedAtText = formatItemTime(it.CreatedAt)
	if it.Kind == KindImage {
		it.ImageFile = filepath.Join(s.ImagesDir(), it.Content)
	}
	return &it, nil
}

// AllItems 返回全部记录，用于数据备份。
func (s *Store) AllItems() ([]Item, error) {
	rows, err := s.db.Query(`SELECT i.id, i.kind, COALESCE(i.sub_kind,''), COALESCE(i.group_id,''), COALESCE(i.source_app_id,''),
		i.content, i.content_hash, COALESCE(i.search_text,''), COALESCE(i.summary,''), COALESCE(i.file_types,''),
		COALESCE(i.size,0), COALESCE(i.width,0), COALESCE(i.height,0), i.use_count,
		i.is_favorite, i.is_pinned, i.is_sensitive, i.platform, COALESCE(i.note,''),
		i.created_at, i.updated_at
		FROM clipboard_items i ORDER BY i.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		var fav, pin, sensitive int
		var created, updated string
		if err := rows.Scan(&it.ID, &it.Kind, &it.SubKind, &it.GroupID, &it.SourceAppID,
			&it.Content, &it.ContentHash, &it.SearchText, &it.Summary, &it.FileTypes,
			&it.Size, &it.Width, &it.Height, &it.UseCount, &fav, &pin, &sensitive,
			&it.Platform, &it.Note, &created, &updated); err != nil {
			return nil, err
		}
		it.IsFavorite = fav != 0
		it.IsPinned = pin != 0
		it.IsSensitive = sensitive != 0
		it.CreatedAt = parseTime(created)
		it.UpdatedAt = parseTime(updated)
		if it.Kind == KindImage {
			it.ImageFile = filepath.Join(s.ImagesDir(), it.Content)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ListApps 返回全部来源应用，用于数据备份。
func (s *Store) ListApps() ([]AppInfo, error) {
	rows, err := s.db.Query(`SELECT id, name, path, created_at, updated_at FROM clipboard_apps ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AppInfo
	for rows.Next() {
		var a AppInfo
		var created, updated string
		if err := rows.Scan(&a.ID, &a.Name, &a.Path, &created, &updated); err != nil {
			return nil, err
		}
		a.CreatedAt = parseTime(created)
		a.UpdatedAt = parseTime(updated)
		out = append(out, a)
	}
	return out, rows.Err()
}

func backupTimeText(t time.Time) string {
	if t.IsZero() {
		return nowText()
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// UpsertGroup 以备份中的原始 ID 写入分组；已存在时保留现有数据。
func (s *Store) UpsertGroup(g Group) (bool, error) {
	if g.ID == "" {
		return false, nil
	}
	res, err := s.db.Exec(`INSERT INTO clipboard_groups (id, name, icon, is_hidden, sort_order, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`,
		g.ID, g.Name, g.Icon, boolInt(g.IsHidden), g.SortOrder,
		backupTimeText(g.CreatedAt), backupTimeText(g.UpdatedAt))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// UpsertApp 以备份中的原始 ID 写入来源应用；已存在时保留现有数据。
func (s *Store) UpsertApp(a AppInfo) (bool, error) {
	if a.ID == "" {
		return false, nil
	}
	res, err := s.db.Exec(`INSERT INTO clipboard_apps (id, name, path, platform, created_at, updated_at)
		VALUES (?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`,
		a.ID, a.Name, a.Path, platformName(), backupTimeText(a.CreatedAt), backupTimeText(a.UpdatedAt))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ImportItem 还原一条备份记录；内容哈希已存在时跳过，ID 冲突时换用新 ID。
// 返回值表示是否真的写入了记录。
func (s *Store) ImportItem(it *Item, formats []StoredFormat) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var dup int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM clipboard_items WHERE content_hash = ?`, it.ContentHash).Scan(&dup); err != nil {
		return false, err
	}
	if dup > 0 {
		return false, nil
	}

	// 备份可能来自另一份数据，外键指向的分组或应用不一定存在。
	if it.GroupID != "" {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM clipboard_groups WHERE id = ?`, it.GroupID).Scan(&n); err != nil {
			return false, err
		}
		if n == 0 {
			it.GroupID = ""
		}
	}
	if it.SourceAppID != "" {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM clipboard_apps WHERE id = ?`, it.SourceAppID).Scan(&n); err != nil {
			return false, err
		}
		if n == 0 {
			it.SourceAppID = ""
		}
	}

	id := it.ID
	if id == "" {
		id = newID()
	} else {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM clipboard_items WHERE id = ?`, id).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			id = newID()
		}
	}
	created, updated := it.CreatedAt, it.UpdatedAt
	if created.IsZero() {
		created = time.Now()
	}
	if updated.IsZero() {
		updated = created
	}
	useCount := it.UseCount
	if useCount <= 0 {
		useCount = 1
	}
	if it.Platform == "" {
		it.Platform = platformName()
	}
	if _, err := tx.Exec(`
INSERT INTO clipboard_items
(id, kind, sub_kind, group_id, source_app_id, content, content_hash, search_text, summary,
 file_types, size, width, height, use_count, is_favorite, is_pinned, is_sensitive,
 platform, note, created_at, updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, it.Kind, nullString(string(it.SubKind)), nullString(it.GroupID), nullString(it.SourceAppID),
		it.Content, it.ContentHash, it.SearchText, it.Summary, nullString(it.FileTypes),
		it.Size, it.Width, it.Height, useCount, boolInt(it.IsFavorite), boolInt(it.IsPinned),
		boolInt(it.IsSensitive), it.Platform, nullString(it.Note),
		backupTimeText(created), backupTimeText(updated)); err != nil {
		return false, err
	}
	for i, f := range formats {
		if f.Format == "" {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO clipboard_item_formats (item_id, position, format, data) VALUES (?,?,?,?)`,
			id, i, f.Format, f.Data); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	s.storageBytes.Add(itemLogicalSize(it.Kind, it.Content, it.Size, formats))
	it.ID = id
	return true, nil
}

// SetFavorite 设置收藏状态并返回新状态。
func (s *Store) SetFavorite(id string, favorite bool) (bool, error) {
	_, err := s.db.Exec(`UPDATE clipboard_items SET is_favorite = ?, updated_at = ? WHERE id = ?`, boolInt(favorite), nowText(), id)
	return favorite, err
}

// SetPinned 设置置顶状态并返回新状态。
func (s *Store) SetPinned(id string, pinned bool) (bool, error) {
	_, err := s.db.Exec(`UPDATE clipboard_items SET is_pinned = ?, updated_at = ? WHERE id = ?`, boolInt(pinned), nowText(), id)
	return pinned, err
}

// SetNote 更新备注。
func (s *Store) SetNote(id, note string) error {
	_, err := s.db.Exec(`UPDATE clipboard_items SET note = ?, updated_at = ? WHERE id = ?`, nullString(note), nowText(), id)
	return err
}

// SetGroup 把条目移动到分组。
func (s *Store) SetGroup(id, groupID string) error {
	_, err := s.db.Exec(`UPDATE clipboard_items SET group_id = ?, updated_at = ? WHERE id = ?`, nullString(groupID), nowText(), id)
	return err
}

// DeleteItem 删除一条记录，并删除其图片资源。
func (s *Store) DeleteItem(id string) error {
	it, err := s.GetItem(id)
	if err != nil {
		return err
	}
	size := s.itemStorageBytes(id)
	res, err := s.db.Exec(`DELETE FROM clipboard_items WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		s.storageBytes.Add(-size)
	}
	if it.Kind == KindImage {
		_ = os.Remove(filepath.Join(s.ImagesDir(), it.Content))
	}
	return nil
}

// ClearItems 清空历史；受保护条目按参数决定是否删除。
func (s *Store) ClearItems(deleteFavorites, deletePinned bool) (int, error) {
	var clauses []string
	if !deleteFavorites {
		clauses = append(clauses, "is_favorite = 0")
	}
	if !deletePinned {
		clauses = append(clauses, "is_pinned = 0")
	}
	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}
	rows, err := s.db.Query(`SELECT id, kind, content, ` + logicalSizeExpr + ` FROM clipboard_items` + where)
	if err != nil {
		return 0, err
	}
	victims := scanVictims(rows)
	rows.Close()
	return s.deleteVictims(victims), nil
}

// cleanupVictim 是一条待删除记录的最小信息，size 为逻辑内容大小。
type cleanupVictim struct {
	id, kind, content string
	size              int64
}

// deleteVictims 在单个事务里批量删除记录，并移除对应图片文件。
func (s *Store) deleteVictims(victims []cleanupVictim) int {
	if len(victims) == 0 {
		return 0
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0
	}
	defer tx.Rollback()

	removed := 0
	var freed int64
	var images []string
	for _, v := range victims {
		res, err := tx.Exec(`DELETE FROM clipboard_items WHERE id = ?`, v.id)
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		removed++
		freed += v.size
		if v.kind == string(KindImage) {
			images = append(images, v.content)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0
	}
	s.storageBytes.Add(-freed)
	for _, name := range images {
		_ = os.Remove(filepath.Join(s.ImagesDir(), name))
	}
	return removed
}

func scanVictims(rows *sql.Rows) []cleanupVictim {
	var victims []cleanupVictim
	for rows.Next() {
		var v cleanupVictim
		if rows.Scan(&v.id, &v.kind, &v.content, &v.size) == nil {
			victims = append(victims, v)
		}
	}
	return victims
}

// DeleteByKind 删除某一类型的记录；keepProtected 时保留收藏与置顶。返回删除条数。
func (s *Store) DeleteByKind(kind Kind, keepProtected bool) (int, error) {
	query := `SELECT id, kind, content, ` + logicalSizeExpr + ` FROM clipboard_items WHERE kind = ?`
	if keepProtected {
		query += ` AND is_favorite = 0 AND is_pinned = 0`
	}
	rows, err := s.db.Query(query, string(kind))
	if err != nil {
		return 0, err
	}
	victims := scanVictims(rows)
	rows.Close()
	return s.deleteVictims(victims), nil
}

// Cleanup 按保留策略清理历史，返回删除条数。
func (s *Store) Cleanup(settings Settings) int {
	removed := 0
	h := settings.Clipboard.History
	if h.Retention.Value > 0 && h.Retention.Unit != "" && h.Retention.Unit != "forever" {
		cutoff := time.Now().Add(-retentionDuration(h.Retention.Value, h.Retention.Unit))
		rows, err := s.db.Query(`SELECT id, kind, content, `+logicalSizeExpr+` FROM clipboard_items
			WHERE is_favorite = 0 AND is_pinned = 0 AND updated_at < ?`, cutoff.UTC().Format(time.RFC3339Nano))
		if err == nil {
			victims := scanVictims(rows)
			rows.Close()
			removed += s.deleteVictims(victims)
		}
	}
	if h.MaxCount > 0 {
		rows, err := s.db.Query(`SELECT id, kind, content, `+logicalSizeExpr+` FROM clipboard_items
			WHERE is_favorite = 0 AND is_pinned = 0
			ORDER BY updated_at DESC LIMIT -1 OFFSET ?`, h.MaxCount)
		if err == nil {
			victims := scanVictims(rows)
			rows.Close()
			removed += s.deleteVictims(victims)
		}
	}
	removed += s.cleanupMaxStorage(h.MaxStorageMB)
	return removed
}

// logicalSizeExpr 是单条记录在本地的内容字节数：文本按 UTF-8 字节，
// 图片按 PNG 大小，文件只算路径 JSON，另加该条保存的原始格式 BLOB。
const logicalSizeExpr = `(CASE kind
	WHEN 'text' THEN LENGTH(CAST(content AS BLOB))
	WHEN 'image' THEN COALESCE(size, 0)
	ELSE LENGTH(CAST(content AS BLOB))
END + (SELECT COALESCE(SUM(LENGTH(data)), 0) FROM clipboard_item_formats f
	WHERE f.item_id = clipboard_items.id))`

// itemLogicalSize 用内存数据计算单条记录的逻辑大小，口径与 logicalSizeExpr 一致。
func itemLogicalSize(kind Kind, content string, size int64, formats []StoredFormat) int64 {
	n := int64(len(content))
	if kind == KindImage {
		n = size
	}
	for _, f := range formats {
		if f.Format != "" {
			n += int64(len(f.Data))
		}
	}
	return n
}

// recalcStorageBytes 按数据库重算逻辑总量，用于启动时校准内存计数。
func (s *Store) recalcStorageBytes() {
	var total int64
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(` + logicalSizeExpr + `), 0) FROM clipboard_items`).Scan(&total); err == nil {
		s.storageBytes.Store(total)
	}
}

// itemStorageBytes 返回单条记录的逻辑大小；记录不存在时返回 0。
func (s *Store) itemStorageBytes(id string) int64 {
	var n int64
	if err := s.db.QueryRow(`SELECT `+logicalSizeExpr+` FROM clipboard_items WHERE id = ?`, id).Scan(&n); err != nil {
		return 0
	}
	return n
}

// cleanupMaxStorage 在总内容超过容量上限时，从最旧的非收藏/置顶记录开始删除。
func (s *Store) cleanupMaxStorage(maxMB int) int {
	if maxMB <= 0 {
		return 0
	}
	limit := int64(maxMB) * 1024 * 1024
	total := s.storageBytes.Load()
	if total <= limit {
		return 0
	}
	rows, err := s.db.Query(`SELECT id, kind, content, ` + logicalSizeExpr + ` FROM clipboard_items
		WHERE is_favorite = 0 AND is_pinned = 0 ORDER BY updated_at ASC`)
	if err != nil {
		return 0
	}
	var victims []cleanupVictim
	for rows.Next() {
		var v cleanupVictim
		if rows.Scan(&v.id, &v.kind, &v.content, &v.size) != nil {
			continue
		}
		if total <= limit {
			break
		}
		total -= v.size
		victims = append(victims, v)
	}
	rows.Close()
	return s.deleteVictims(victims)
}

// Vacuum 压缩数据库并截断 WAL，返回压缩前后主库与 WAL 的字节数。
func (s *Store) Vacuum() (int64, int64, error) {
	size := func() int64 {
		var n int64
		if fi, err := os.Stat(s.DBPath()); err == nil {
			n += fi.Size()
		}
		if fi, err := os.Stat(s.DBPath() + "-wal"); err == nil {
			n += fi.Size()
		}
		return n
	}
	before := size()
	if err := s.checkpointWAL(); err != nil {
		return before, before, err
	}
	if _, err := s.db.Exec(`VACUUM`); err != nil {
		return before, before, err
	}
	if err := s.checkpointWAL(); err != nil {
		return before, before, err
	}
	return before, size(), nil
}

func (s *Store) checkpointWAL() error {
	var busy, logFrames, checkpointed int
	return s.db.QueryRow(`PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logFrames, &checkpointed)
}

func retentionDuration(value int, unit string) time.Duration {
	switch unit {
	case "hours":
		return time.Duration(value) * time.Hour
	case "days":
		return time.Duration(value) * 24 * time.Hour
	case "weeks":
		return time.Duration(value) * 7 * 24 * time.Hour
	case "months":
		return time.Duration(value) * 30 * 24 * time.Hour
	}
	return 365 * 24 * time.Hour
}

// RemoveOrphanImages 删除没有被任何记录引用的图片文件。
func (s *Store) RemoveOrphanImages() (removed int, bytes int64) {
	referenced := map[string]bool{}
	rows, err := s.db.Query(`SELECT content FROM clipboard_items WHERE kind = 'image'`)
	if err == nil {
		for rows.Next() {
			var name string
			if rows.Scan(&name) == nil {
				referenced[name] = true
			}
		}
		rows.Close()
	}
	entries, err := os.ReadDir(s.ImagesDir())
	if err != nil {
		return 0, 0
	}
	for _, e := range entries {
		if e.IsDir() || referenced[e.Name()] {
			continue
		}
		full := filepath.Join(s.ImagesDir(), e.Name())
		if fi, err := e.Info(); err == nil {
			bytes += fi.Size()
		}
		if os.Remove(full) == nil {
			removed++
		}
	}
	return removed, bytes
}

// EnsureApp 记录来源应用并返回其 ID。
func (s *Store) EnsureApp(name, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	id := hashBytes([]byte(strings.ToLower(path)))[:16]
	now := nowText()
	_, _ = s.db.Exec(`INSERT INTO clipboard_apps (id, name, path, platform, created_at, updated_at)
		VALUES (?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, path = excluded.path, updated_at = excluded.updated_at`,
		id, name, path, platformName(), now, now)
	return id
}

// GetApp 读取来源应用。
func (s *Store) GetApp(id string) *AppInfo {
	if id == "" {
		return nil
	}
	row := s.db.QueryRow(`SELECT id, name, path, created_at, updated_at FROM clipboard_apps WHERE id = ?`, id)
	var a AppInfo
	var created, updated string
	if err := row.Scan(&a.ID, &a.Name, &a.Path, &created, &updated); err != nil {
		return nil
	}
	a.CreatedAt = parseTime(created)
	a.UpdatedAt = parseTime(updated)
	return &a
}

// ListGroups 返回全部分组。
func (s *Store) ListGroups() ([]Group, error) {
	rows, err := s.db.Query(`SELECT id, name, icon, is_hidden, sort_order, created_at, updated_at
		FROM clipboard_groups ORDER BY sort_order, created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Group
	for rows.Next() {
		var g Group
		var hidden int
		var created, updated string
		if err := rows.Scan(&g.ID, &g.Name, &g.Icon, &hidden, &g.SortOrder, &created, &updated); err != nil {
			return nil, err
		}
		g.IsHidden = hidden != 0
		g.CreatedAt = parseTime(created)
		g.UpdatedAt = parseTime(updated)
		out = append(out, g)
	}
	return out, rows.Err()
}

// CreateGroup 新建分组。
func (s *Store) CreateGroup(name, icon string) (*Group, error) {
	var maxOrder int
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(sort_order),0) FROM clipboard_groups`).Scan(&maxOrder)
	g := &Group{ID: newID(), Name: strings.TrimSpace(name), Icon: icon, SortOrder: maxOrder + 1}
	now := nowText()
	_, err := s.db.Exec(`INSERT INTO clipboard_groups (id, name, icon, is_hidden, sort_order, created_at, updated_at)
		VALUES (?,?,?,0,?,?,?)`, g.ID, g.Name, g.Icon, g.SortOrder, now, now)
	if err != nil {
		return nil, err
	}
	return g, nil
}

// UpdateGroup 更新分组名称与图标。
func (s *Store) UpdateGroup(id, name, icon string) error {
	_, err := s.db.Exec(`UPDATE clipboard_groups SET name = ?, icon = ?, updated_at = ? WHERE id = ?`,
		strings.TrimSpace(name), icon, nowText(), id)
	return err
}

// DeleteGroup 删除分组，条目回到未分组。
func (s *Store) DeleteGroup(id string) error {
	_, err := s.db.Exec(`DELETE FROM clipboard_groups WHERE id = ?`, id)
	return err
}

// StorageUsage 统计数据占用。
type StorageUsage struct {
	// 物理占用：按磁盘文件划分，各项之和等于 TotalBytes。
	TotalBytes       int64 `json:"totalBytes"`
	DatabaseBytes    int64 `json:"databaseBytes"`    // ecopaste.db 主文件
	DatabaseWALBytes int64 `json:"databaseWalBytes"` // ecopaste.db-wal
	DatabaseSHMBytes int64 `json:"databaseShmBytes"` // ecopaste.db-shm
	TempBytes        int64 `json:"tempBytes"`        // 其它 ecopaste.db-*，如遗留的 -journal
	ResourcesBytes   int64 `json:"resourcesBytes"`   // images/ 目录
	ResourcesFiles   int   `json:"resourcesFiles"`
	SettingsBytes    int64 `json:"settingsBytes"` // settings.json

	// 逻辑内容构成：来自数据库聚合，不参与 TotalBytes。
	TextCount    int   `json:"textCount"`
	TextBytes    int64 `json:"textBytes"` // content 实际字节（含 html/rtf 子类型）
	ImageCount   int   `json:"imageCount"`
	ImageBytes   int64 `json:"imageBytes"` // size 列，即 PNG 字节，与 ResourcesBytes 近似
	FilesCount   int   `json:"filesCount"`
	FilesBytes   int64 `json:"filesBytes"`   // 外部原文件大小之和，不占应用目录
	FormatsCount int   `json:"formatsCount"` // clipboard_item_formats 行数
	FormatsBytes int64 `json:"formatsBytes"` // BLOB 字节，已包含在 DatabaseBytes 内

	// Incomplete 表示有文件或查询读失败，数字可能不完整。
	Incomplete bool `json:"incomplete"`
}

// Usage 计算存储占用。
func (s *Store) Usage(settingsPath string) StorageUsage {
	var u StorageUsage
	if fi, err := os.Stat(s.DBPath()); err == nil {
		u.DatabaseBytes = fi.Size()
	} else {
		u.Incomplete = true
	}

	// WAL 模式下的 -wal/-shm，以及可能遗留的 -journal，一次目录枚举全部拿到。
	if entries, err := os.ReadDir(s.dir); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasPrefix(e.Name(), "ecopaste.db-") {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue
			}
			switch strings.TrimPrefix(e.Name(), "ecopaste.db-") {
			case "wal":
				u.DatabaseWALBytes = fi.Size()
			case "shm":
				u.DatabaseSHMBytes = fi.Size()
			default:
				u.TempBytes += fi.Size()
			}
		}
	} else {
		u.Incomplete = true
	}

	// images/ 只有一层文件，ReadDir 比 WalkDir 便宜。
	if entries, err := os.ReadDir(s.ImagesDir()); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if fi, err := e.Info(); err == nil {
				u.ResourcesBytes += fi.Size()
				u.ResourcesFiles++
			}
		}
	} else {
		u.Incomplete = true
	}

	if fi, err := os.Stat(settingsPath); err == nil {
		u.SettingsBytes = fi.Size()
	}

	if err := s.usageByKind(&u); err != nil {
		log.Println("usage by kind:", err)
		u.Incomplete = true
	}
	if err := s.usageFormats(&u); err != nil {
		log.Println("usage formats:", err)
		u.Incomplete = true
	}

	u.TotalBytes = u.DatabaseBytes + u.DatabaseWALBytes + u.DatabaseSHMBytes + u.TempBytes +
		u.ResourcesBytes + u.SettingsBytes
	return u
}

// usageByKind 累加各类型的条数与内容字节。
func (s *Store) usageByKind(u *StorageUsage) error {
	rows, err := s.db.Query(`
SELECT kind, COUNT(*),
       COALESCE(SUM(CASE WHEN kind = 'text' THEN LENGTH(CAST(content AS BLOB))
                         ELSE COALESCE(size, 0) END), 0)
FROM clipboard_items GROUP BY kind`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var n int
		var b int64
		if err := rows.Scan(&kind, &n, &b); err != nil {
			return err
		}
		switch Kind(kind) {
		case KindText:
			u.TextCount, u.TextBytes = n, b
		case KindImage:
			u.ImageCount, u.ImageBytes = n, b
		case KindFiles:
			u.FilesCount, u.FilesBytes = n, b
		}
	}
	return rows.Err()
}

// usageFormats 统计原始格式（formats BLOB）的行数与字节数。
func (s *Store) usageFormats(u *StorageUsage) error {
	return s.db.QueryRow(
		`SELECT COUNT(*), COALESCE(SUM(LENGTH(data)), 0) FROM clipboard_item_formats`).
		Scan(&u.FormatsCount, &u.FormatsBytes)
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func nullString(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}

// FilesContent 把路径数组编码为数据库存储格式。
func FilesContent(paths []string) string {
	b, _ := json.Marshal(paths)
	return string(b)
}

func formatItemTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	local := t.Local()
	now := time.Now()
	sameDay := local.Year() == now.Year() && local.YearDay() == now.YearDay()
	if sameDay {
		return local.Format("15:04")
	}
	if local.Year() == now.Year() {
		return local.Format("01-02 15:04")
	}
	return local.Format("2006-01-02 15:04")
}
