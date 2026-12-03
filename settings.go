package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// ThemeMode 与 EcoPaste 的 appearance.theme 一致。
type ThemeMode string

const (
	ThemeAuto  ThemeMode = "auto"
	ThemeLight ThemeMode = "light"
	ThemeDark  ThemeMode = "dark"
)

// Language 是界面语言。
type Language string

const (
	LangZhCN Language = "zh-CN"
	LangEnUS Language = "en-US"
)

// AutoPaste 决定在列表里点击条目时的行为。
type AutoPaste string

const (
	AutoPasteDisabled         AutoPaste = "disabled"
	AutoPasteSingleClickPaste AutoPaste = "singleClickPaste"
	AutoPasteDoubleClickPaste AutoPaste = "doubleClickPaste"
	AutoPasteSingleClickCopy  AutoPaste = "singleClickCopy"
	AutoPasteDoubleClickCopy  AutoPaste = "doubleClickCopy"
)

type GeneralSettings struct {
	AutoStart bool `json:"autoStart"`
	TrayIcon  bool `json:"trayIcon"`
	DockIcon  bool `json:"dockIcon"`
}

type AppearanceSettings struct {
	Theme    ThemeMode `json:"theme"`
	Language Language  `json:"language"`
}

type ShortcutSettings struct {
	OpenClipboard  string         `json:"openClipboard"`
	OpenPreference string         `json:"openPreference"`
	WinV           bool           `json:"winV"`
	Panel          PanelShortcuts `json:"panel"`
}

// PanelShortcuts 是剪贴板窗口内部快捷键，可在偏好设置中修改或清空。
type PanelShortcuts struct {
	PasteSelected      string `json:"pasteSelected"`
	PasteSelectedPlain string `json:"pasteSelectedPlain"`
	PasteNth           string `json:"pasteNth"`
	CopySelected       string `json:"copySelected"`
	OpenSelected       string `json:"openSelected"`
	NoteSelected       string `json:"noteSelected"`
	FavoriteSelected   string `json:"favoriteSelected"`
	PinSelected        string `json:"pinSelected"`
	DeleteSelected     string `json:"deleteSelected"`
	SelectPrev         string `json:"selectPrev"`
	SelectNext         string `json:"selectNext"`
	FocusSearch        string `json:"focusSearch"`
	ToggleRange        string `json:"toggleRange"`
	CategoryPrev       string `json:"categoryPrev"`
	CategoryNext       string `json:"categoryNext"`
	CreateGroup        string `json:"createGroup"`
	PinWindow          string `json:"pinWindow"`
	ShowShortcuts      string `json:"showShortcuts"`
	OpenPreference     string `json:"openPreference"`
	CloseWindow        string `json:"closeWindow"`
}

// DefaultPanelShortcuts 返回与旧版硬编码一致的默认绑定。修饰键按平台取，
// macOS 上沿用旧代码的命令键（Super）。
func DefaultPanelShortcuts() PanelShortcuts {
	mod := "Ctrl"
	if runtime.GOOS == "darwin" {
		mod = "Super"
	}
	return PanelShortcuts{
		PasteSelected:      "Enter",
		PasteSelectedPlain: mod + "+Enter",
		PasteNth:           mod,
		CopySelected:       mod + "+C",
		OpenSelected:       mod + "+O",
		NoteSelected:       mod + "+M",
		FavoriteSelected:   mod + "+D",
		PinSelected:        mod + "+T",
		DeleteSelected:     mod + "+Backspace",
		SelectPrev:         "Up",
		SelectNext:         "Down",
		FocusSearch:        mod + "+F",
		ToggleRange:        mod + "+Q",
		CategoryPrev:       "Left",
		CategoryNext:       "Right",
		CreateGroup:        mod + "+N",
		PinWindow:          mod + "+P",
		ShowShortcuts:      mod + "+K",
		OpenPreference:     mod + "+,",
		CloseWindow:        "Escape",
	}
}

type ContentSettings struct {
	AutoPaste             AutoPaste `json:"autoPaste"`
	CopyPlain             bool      `json:"copyPlain"`
	CopyThenHideWindow    bool      `json:"copyThenHideWindow"`
	PastePlain            bool      `json:"pastePlain"`
	PasteFilesAsPath      bool      `json:"pasteFilesAsPath"`
	DeleteConfirm         bool      `json:"deleteConfirm"`
	DeleteFavoriteItems   bool      `json:"deleteFavoriteItems"`
	DeleteFavoriteConfirm bool      `json:"deleteFavoriteConfirm"`
	DeletePinnedItems     bool      `json:"deletePinnedItems"`
	DeletePinnedConfirm   bool      `json:"deletePinnedConfirm"`
	AutoFavorite          bool      `json:"autoFavorite"`
	UpdateOnReuse         bool      `json:"updateOnReuse"`
	Sort                  string    `json:"sort"`
}

type DisplaySettings struct {
	TextMaxLines   int `json:"textMaxLines"`
	ImageMaxHeight int `json:"imageMaxHeight"`
	FileMaxCount   int `json:"fileMaxCount"`
}

type CaptureSettings struct {
	Text       bool `json:"text"`
	HTML       bool `json:"html"`
	RTF        bool `json:"rtf"`
	Image      bool `json:"image"`
	Files      bool `json:"files"`
	MaxTextMB  int  `json:"maxTextMb"`
	MaxImageMB int  `json:"maxImageMb"`
}

type Retention struct {
	Value int    `json:"value"`
	Unit  string `json:"unit"`
}

type HistorySettings struct {
	Retention            Retention `json:"retention"`
	MaxCount             int       `json:"maxCount"`
	MaxStorageMB         int       `json:"maxStorageMb"`
	CleanupIntervalHours int       `json:"cleanupIntervalHours"`
}

type SearchSettings struct {
	DefaultFocus          bool `json:"defaultFocus"`
	SkipFocusWhileEditing bool `json:"skipFocusWhileEditing"`
	ClearOnHide           bool `json:"clearOnHide"`
}

type WindowSettings struct {
	Position          string `json:"position"`
	FollowMouse       bool   `json:"followMouse"`
	ScrollToTopOnOpen bool   `json:"scrollToTopOnOpen"`
}

type PreviewSettings struct {
	HoverEnabled bool   `json:"hoverEnabled"`
	HoverDelayMs string `json:"hoverDelayMs"`
}

type FeedbackSettings struct {
	CopySound bool `json:"copySound"`
}

type ClipboardSettings struct {
	Capture  CaptureSettings  `json:"capture"`
	Content  ContentSettings  `json:"content"`
	Display  DisplaySettings  `json:"display"`
	History  HistorySettings  `json:"history"`
	Search   SearchSettings   `json:"search"`
	Window   WindowSettings   `json:"window"`
	Preview  PreviewSettings  `json:"preview"`
	Feedback FeedbackSettings `json:"feedback"`
}

type UpdateSettings struct {
	AutoCheck bool `json:"autoCheck"`
}

type OnboardingSettings struct {
	Completed bool `json:"completed"`
	LastStep  int  `json:"lastStep"`
}

// Settings 是持久化到 settings.json 的全部设置。
type Settings struct {
	General    GeneralSettings    `json:"general"`
	Appearance AppearanceSettings `json:"appearance"`
	Shortcuts  ShortcutSettings   `json:"shortcuts"`
	Clipboard  ClipboardSettings  `json:"clipboard"`
	Update     UpdateSettings     `json:"update"`
	Onboarding OnboardingSettings `json:"onboarding"`
}

// DefaultSettings 返回与 EcoPaste 默认值一致的设置。
func DefaultSettings() Settings {
	return Settings{
		General: GeneralSettings{
			AutoStart: false,
			TrayIcon:  true,
			DockIcon:  true,
		},
		Appearance: AppearanceSettings{
			Theme:    ThemeAuto,
			Language: systemLanguage(),
		},
		Shortcuts: ShortcutSettings{
			OpenClipboard:  "Alt+C",
			OpenPreference: "Alt+X",
			Panel:          DefaultPanelShortcuts(),
		},
		Clipboard: ClipboardSettings{
			Capture: CaptureSettings{
				Text:       true,
				HTML:       true,
				RTF:        true,
				Image:      true,
				Files:      true,
				MaxTextMB:  10,
				MaxImageMB: 10,
			},
			Content: ContentSettings{
				AutoPaste:             AutoPasteDoubleClickPaste,
				CopyPlain:             false,
				CopyThenHideWindow:    true,
				PastePlain:            false,
				PasteFilesAsPath:      false,
				DeleteConfirm:         true,
				DeleteFavoriteItems:   false,
				DeleteFavoriteConfirm: true,
				DeletePinnedItems:     false,
				DeletePinnedConfirm:   true,
				AutoFavorite:          false,
				UpdateOnReuse:         true,
				Sort:                  "updatedAt",
			},
			Display: DisplaySettings{
				TextMaxLines:   3,
				ImageMaxHeight: 220,
				FileMaxCount:   3,
			},
			History: HistorySettings{
				Retention:            Retention{Value: 0, Unit: "forever"},
				MaxCount:             500,
				MaxStorageMB:         0,
				CleanupIntervalHours: 24,
			},
			Search: SearchSettings{
				DefaultFocus:          true,
				SkipFocusWhileEditing: true,
				ClearOnHide:           true,
			},
			Window: WindowSettings{
				Position:          "followCursor",
				FollowMouse:       true,
				ScrollToTopOnOpen: true,
			},
			Preview: PreviewSettings{
				HoverEnabled: false,
				HoverDelayMs: "ms500",
			},
			Feedback: FeedbackSettings{
				CopySound: false,
			},
		},
		Update: UpdateSettings{
			AutoCheck: true,
		},
	}
}

// SystemLanguage 供外部读取当前系统语言。
func SystemLanguage() Language { return systemLanguage() }

func systemLanguage() Language {
	if v := os.Getenv("ECOPASTE_LANG"); v != "" {
		if strings.HasPrefix(strings.ToLower(v), "en") {
			return LangEnUS
		}
		return LangZhCN
	}
	name := ""
	if runtime.GOOS == "windows" {
		name = windowsUILanguage()
	} else {
		name = os.Getenv("LC_ALL")
		if name == "" {
			name = os.Getenv("LANG")
		}
	}
	if strings.HasPrefix(strings.ToLower(name), "zh") {
		return LangZhCN
	}
	if name == "" {
		return LangZhCN
	}
	return LangEnUS
}

// SettingsStore 读写 settings.json。
type SettingsStore struct {
	mu   sync.Mutex
	path string
	data Settings
}

// OpenSettings 读取设置；文件不存在时写入默认设置。
func OpenSettings(dir string) (*SettingsStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &SettingsStore{path: filepath.Join(dir, "settings.json"), data: DefaultSettings()}
	if b, err := os.ReadFile(s.path); err == nil {
		// 以默认值为底，避免旧版本缺失字段读出零值。
		_ = json.Unmarshal(b, &s.data)
		s.normalize()
	} else {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Get 返回设置的副本。
func (s *SettingsStore) Get() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data
}

// Update 在锁内修改设置并落盘。
func (s *SettingsStore) Update(fn func(*Settings)) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.data)
	s.normalize()
	return s.data, s.saveLocked()
}

func (s *SettingsStore) saveLocked() error {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *SettingsStore) normalize() {
	d := DefaultSettings()
	if s.data.Appearance.Theme != ThemeLight && s.data.Appearance.Theme != ThemeDark {
		s.data.Appearance.Theme = ThemeAuto
	}
	if s.data.Appearance.Language != LangZhCN && s.data.Appearance.Language != LangEnUS {
		s.data.Appearance.Language = d.Appearance.Language
	}
	// 快捷键允许为空：空字符串表示用户主动解除了该绑定。
	if s.data.Clipboard.Display.TextMaxLines < 1 {
		s.data.Clipboard.Display.TextMaxLines = 3
	}
	if s.data.Clipboard.Display.TextMaxLines > 5 {
		s.data.Clipboard.Display.TextMaxLines = 5
	}
	if s.data.Clipboard.Display.ImageMaxHeight < 60 {
		s.data.Clipboard.Display.ImageMaxHeight = 220
	}
	if s.data.Clipboard.Display.FileMaxCount < 1 {
		s.data.Clipboard.Display.FileMaxCount = 3
	}
	if s.data.Clipboard.History.MaxCount < 20 {
		s.data.Clipboard.History.MaxCount = 500
	}
	if s.data.Clipboard.History.CleanupIntervalHours < 1 {
		s.data.Clipboard.History.CleanupIntervalHours = 24
	}
	if s.data.Clipboard.History.MaxStorageMB < 0 {
		s.data.Clipboard.History.MaxStorageMB = 0
	}
	if s.data.Clipboard.Capture.MaxTextMB <= 0 {
		s.data.Clipboard.Capture.MaxTextMB = 10
	}
	if s.data.Clipboard.Capture.MaxImageMB <= 0 {
		s.data.Clipboard.Capture.MaxImageMB = 10
	}
	if s.data.Clipboard.Window.Position == "" {
		s.data.Clipboard.Window.Position = "followCursor"
	}
	if s.data.Clipboard.Content.AutoPaste == "" {
		s.data.Clipboard.Content.AutoPaste = AutoPasteDoubleClickPaste
	}
}
