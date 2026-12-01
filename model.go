package main

import (
	"encoding/json"
	"time"
)

// Kind 是剪贴板条目的主类型，与 EcoPaste 的数据库保持同名。
type Kind string

const (
	KindText  Kind = "text"
	KindImage Kind = "image"
	KindFiles Kind = "files"
)

// SubKind 是文本条目的细分类型。
type SubKind string

const (
	SubHTML  SubKind = "html"
	SubRTF   SubKind = "rtf"
	SubURL   SubKind = "url"
	SubEmail SubKind = "email"
	SubColor SubKind = "color"
	SubPath  SubKind = "path"
)

// Item 是一条剪贴板历史记录。
type Item struct {
	ID            string    `json:"id"`
	Kind          Kind      `json:"kind"`
	SubKind       SubKind   `json:"subKind,omitempty"`
	GroupID       string    `json:"groupId,omitempty"`
	SourceAppID   string    `json:"sourceAppId,omitempty"`
	Content       string    `json:"content"`
	ContentHash   string    `json:"contentHash"`
	SearchText    string    `json:"searchText"`
	Summary       string    `json:"summary"`
	FileTypes     string    `json:"fileTypes,omitempty"`
	Size          int64     `json:"size"`
	Width         int       `json:"width,omitempty"`
	Height        int       `json:"height,omitempty"`
	UseCount      int       `json:"useCount"`
	IsFavorite    bool      `json:"isFavorite"`
	IsPinned      bool      `json:"isPinned"`
	IsSensitive   bool      `json:"isSensitive"`
	Platform      string    `json:"platform"`
	Note          string    `json:"note,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
	CreatedAtText string    `json:"displayCreatedAt,omitempty"`

	// 运行时字段：不落库，查询时按需填充。
	SourceAppName string `json:"sourceAppName,omitempty"`
	SourceAppPath string `json:"sourceAppPath,omitempty"`
	ImageFile     string `json:"imageFile,omitempty"`
}

// Group 是自定义分组。
type Group struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Icon      string    `json:"icon"`
	IsHidden  bool      `json:"isHidden"`
	SortOrder int       `json:"sortOrder"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// AppInfo 是剪贴板条目的来源应用。
type AppInfo struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// FileEntry 是文件类条目在界面上展示的一行。
type FileEntry struct {
	Path    string
	Name    string
	IsDir   bool
	IsImage bool
	Exists  bool
	Size    int64
	Icon    string // 运行时缓存键
}

// ParseFiles 解析文件条目的 content（JSON 路径数组）。
func (it *Item) ParseFiles() []string {
	if it.Kind != KindFiles {
		return nil
	}
	var paths []string
	_ = json.Unmarshal([]byte(it.Content), &paths)
	return paths
}

// Filter 是列表查询条件。
type Filter struct {
	Keyword  string
	Range    string // all | favorite
	Category string // "" | text | image | files
	GroupID  string
	Limit    int
	Offset   int
}

// ItemPage 是一页查询结果。
type ItemPage struct {
	Items []Item
	Total int
}
