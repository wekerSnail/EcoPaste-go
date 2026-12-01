package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

// ClipboardService 监听系统剪贴板并写入历史。
type ClipboardService struct {
	store    *Store
	settings *SettingsStore

	mu          sync.Mutex
	ignoreHash  string
	ignoreUntil time.Time

	lastHash string
	lastAt   time.Time

	paused atomic.Bool

	ch chan *captured

	onInsert func()

	stopWatch func()
}

func NewClipboardService(store *Store, settings *SettingsStore) *ClipboardService {
	return &ClipboardService{store: store, settings: settings, ch: make(chan *captured, 32)}
}

// Start 注册剪贴板监听；onInsert 在主线程被调用，用于刷新列表。
func (s *ClipboardService) Start(onInsert func()) {
	s.onInsert = onInsert
	go s.worker()
	s.stopWatch = mygo.Clipboard.OnChanged(func() {
		s.handleChange()
	})
}

// worker 串行落库，避免一次剪贴板变化被系统通知两次时并发插入重复记录。
func (s *ClipboardService) worker() {
	for c := range s.ch {
		s.ingest(c)
	}
}

func (s *ClipboardService) Stop() {
	if s.stopWatch != nil {
		s.stopWatch()
		s.stopWatch = nil
	}
}

// SetPaused 暂停或恢复剪贴板采集（不影响已有历史与粘贴）。
func (s *ClipboardService) SetPaused(paused bool) { s.paused.Store(paused) }

// Paused 返回当前是否暂停采集。
func (s *ClipboardService) Paused() bool { return s.paused.Load() }

// suppress 让接下来的一次剪贴板变化不被采集（自己写回剪贴板时使用）。
func (s *ClipboardService) suppress(hash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ignoreHash = hash
	s.ignoreUntil = time.Now().Add(600 * time.Millisecond)
}

func (s *ClipboardService) suppressed(hash string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().After(s.ignoreUntil) {
		return false
	}
	return s.ignoreHash == "" || s.ignoreHash == hash
}

// 保存整组原生表示时的上限：单个格式与每条记录的总量。
const (
	maxStoredFormatBytes  = 16 << 20
	maxStoredFormatsTotal = 32 << 20
)

// handleChange 在主线程读取剪贴板，随后在后台落库。
func (s *ClipboardService) handleChange() {
	if s.paused.Load() {
		return
	}
	settings := s.settings.Get()
	capture := settings.Clipboard.Capture
	formats := mygo.Clipboard.Formats()
	if len(formats) == 0 {
		return
	}

	has := func(want transfer.Format) bool {
		for _, f := range formats {
			if strings.EqualFold(string(f), string(want)) {
				return true
			}
		}
		return false
	}

	hasImage := has(transfer.PNG) || has(transfer.Format("PNG"))
	hasText := has(transfer.Text)
	hasHTML := has(transfer.HTML)

	appName, appPath := foregroundApp()

	// 图片存在时面板与预览优先展示图片；Excel/WPS 这类复制还会附带文本族
	// 表示，下面单独把整组格式存下来，粘贴时仍能还原成表格。
	var payload *captured
	if capture.Files && has(transfer.FileList) {
		payload = s.captureFiles(capture)
	}
	if payload == nil && capture.Image && hasImage {
		payload = s.captureImage(capture)
	}
	if payload == nil && capture.HTML && hasHTML {
		payload = s.captureHTML(capture)
	}
	if payload == nil && capture.Text && hasText {
		payload = s.captureText(capture)
	}
	if payload == nil || payload.empty() {
		return
	}
	// 文件条目按路径还原，不保存整组格式：其中 Preferred DropEffect 等
	// 会改变粘贴语义（复制/移动），不应由历史记录决定。
	switch payload.kind {
	case KindImage:
		if capture.Text && hasText {
			plain := mygo.Clipboard.ReadText()
			maxText := int64(capture.MaxTextMB) * 1024 * 1024
			if strings.TrimSpace(plain) != "" && int64(len(plain)) <= maxText {
				payload.search = plain
				payload.sensitive = looksSensitive(plain)
				html := ""
				if capture.HTML && hasHTML {
					if h := mygo.Clipboard.ReadHTML(); int64(len(h)) <= maxText {
						html = h
					}
				}
				payload.formats = s.captureFormats(formats, capture, plain, html, false)
			}
		}
	case KindText:
		html, plain := "", payload.content
		if payload.subKind == SubHTML {
			html, plain = payload.content, payload.search
		}
		payload.formats = s.captureFormats(formats, capture, plain, html, true)
	}
	if s.suppressed(payload.hash) {
		return
	}
	payload.appName = appName
	payload.appPath = appPath
	select {
	case s.ch <- payload:
	default:
	}
}

type captured struct {
	kind      Kind
	subKind   SubKind
	content   string
	search    string
	summary   string
	fileTypes string
	size      int64
	width     int
	height    int
	sensitive bool
	image     []byte
	formats   []StoredFormat
	hash      string
	appName   string
	appPath   string
}

func (c *captured) empty() bool {
	if c.kind == KindImage {
		return len(c.image) == 0
	}
	return strings.TrimSpace(c.content) == ""
}

func (s *ClipboardService) captureText(capture CaptureSettings) *captured {
	text := mygo.Clipboard.ReadText()
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if int64(len(text)) > int64(capture.MaxTextMB)*1024*1024 {
		return nil
	}
	c := &captured{kind: KindText, content: text, search: text, summary: summarize(text)}
	c.subKind = detectSubKind(text)
	c.sensitive = looksSensitive(text)
	c.hash = hashBytes([]byte("text:" + text))
	return c
}

func (s *ClipboardService) captureHTML(capture CaptureSettings) *captured {
	htmlText := mygo.Clipboard.ReadHTML()
	if strings.TrimSpace(htmlText) == "" {
		return nil
	}
	if int64(len(htmlText)) > int64(capture.MaxTextMB)*1024*1024 {
		return nil
	}
	plain := mygo.Clipboard.ReadText()
	if strings.TrimSpace(plain) == "" {
		plain = stripTags(htmlText)
	}
	c := &captured{
		kind:    KindText,
		subKind: SubHTML,
		content: htmlText,
		search:  plain,
		summary: summarize(plain),
		hash:    hashBytes([]byte("html:" + htmlText)),
	}
	return c
}

// captureFormats 读取剪贴板提供的整组原生表示，供粘贴时原样还原。
// 与 Ditto 的做法一致：保存的格式集比“主类型”更完整，目标应用（如 Excel）
// 才能按自己的优先级选中表格/富文本表示，而不是只剩位图。
// wantImage 为 false 时跳过图片格式（图片条目由原图文件负责还原）。
func (s *ClipboardService) captureFormats(offered []transfer.Format, capture CaptureSettings, plain, html string, wantImage bool) []StoredFormat {
	var out []StoredFormat
	seen := map[string]bool{}
	total := 0
	add := func(name string, data []byte) bool {
		if name == "" || seen[name] || len(data) == 0 || len(data) > maxStoredFormatBytes {
			return false
		}
		if total+len(data) > maxStoredFormatsTotal {
			return false
		}
		seen[name] = true
		total += len(data)
		out = append(out, StoredFormat{Format: name, Data: data})
		return true
	}

	if html != "" {
		add(string(transfer.HTML), []byte(html))
	}
	if plain != "" {
		add(string(transfer.Text), []byte(plain))
	}

	for _, f := range offered {
		switch f {
		case transfer.Text, transfer.HTML, transfer.FileList:
			continue
		case transfer.PNG, transfer.Format("PNG"):
			if !wantImage || !capture.Image || seen[string(transfer.PNG)] {
				continue
			}
			b, err := mygo.Clipboard.ReadFormat(f)
			if err != nil || int64(len(b)) > int64(capture.MaxImageMB)*1024*1024 {
				continue
			}
			if _, err := png.DecodeConfig(bytes.NewReader(b)); err != nil {
				continue
			}
			add(string(transfer.PNG), b)
			continue
		case transfer.Format("text/rtf"):
			if !capture.RTF || seen["Rich Text Format"] {
				continue
			}
			if b, err := mygo.Clipboard.ReadFormat(f); err == nil {
				// mygo 把 Rich Text Format 映射为 text/rtf，写回时必须用
				// Windows 注册名，否则目标应用读不到 RTF。
				add("Rich Text Format", b)
			}
			continue
		case transfer.URIList:
			if !capture.Text && !capture.HTML {
				continue
			}
		default:
			if !capture.HTML || skipPassthroughFormat(f) {
				continue
			}
		}
		if b, err := mygo.Clipboard.ReadFormat(f); err == nil {
			add(string(f), b)
		}
	}
	return out
}

func (s *ClipboardService) captureImage(capture CaptureSettings) *captured {
	data := mygo.Clipboard.ReadImage()
	if len(data) == 0 {
		return nil
	}
	if len(data) > capture.MaxImageMB*1024*1024 {
		return nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	c := &captured{
		kind:   KindImage,
		size:   int64(len(data)),
		width:  cfg.Width,
		height: cfg.Height,
		image:  data,
		hash:   hashBytes(append([]byte("image:"), data...)),
	}
	c.summary = "图片"
	return c
}

func (s *ClipboardService) captureFiles(capture CaptureSettings) *captured {
	paths, err := mygo.Clipboard.ReadFiles()
	if err != nil || len(paths) == 0 {
		return nil
	}
	var kept []string
	for _, p := range paths {
		if strings.TrimSpace(p) != "" {
			kept = append(kept, p)
		}
	}
	if len(kept) == 0 {
		return nil
	}
	names := make([]string, 0, len(kept))
	var total int64
	for _, p := range kept {
		names = append(names, filepath.Base(p))
		if fi, err := os.Stat(p); err == nil {
			total += fi.Size()
		}
	}
	content := FilesContent(kept)
	c := &captured{
		kind:    KindFiles,
		content: content,
		search:  strings.Join(kept, "\n"),
		summary: strings.Join(names, "\n"),
		size:    total,
		hash:    hashBytes([]byte("files:" + content)),
	}
	return c
}

func (s *ClipboardService) ingest(c *captured) {
	// 系统可能对一次复制发出两次通知：短时间内相同内容只处理一次。
	if c.hash == s.lastHash && time.Since(s.lastAt) < 700*time.Millisecond {
		return
	}
	s.lastHash, s.lastAt = c.hash, time.Now()

	existing, err := s.store.FindByHash(c.hash)
	if err == nil && existing != nil {
		if s.settings.Get().Clipboard.Content.UpdateOnReuse {
			_ = s.store.TouchItem(existing.ID)
			s.refresh()
		}
		return
	}

	it := &Item{
		ID:          newID(),
		Kind:        c.kind,
		SubKind:     c.subKind,
		Content:     c.content,
		ContentHash: c.hash,
		SearchText:  c.search,
		Summary:     c.summary,
		FileTypes:   c.fileTypes,
		Size:        c.size,
		Width:       c.width,
		Height:      c.height,
		UseCount:    1,
		IsSensitive: c.sensitive,
		Platform:    platformName(),
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	if c.kind == KindImage {
		name := hashBytes(c.image)[:32] + ".png"
		if err := os.WriteFile(filepath.Join(s.store.ImagesDir(), name), c.image, 0o644); err != nil {
			return
		}
		it.Content = name
	}
	if c.appPath != "" {
		it.SourceAppID = s.store.EnsureApp(c.appName, c.appPath)
	}
	if err := s.store.InsertItemWithFormats(it, c.formats); err != nil {
		return
	}
	s.store.Cleanup(s.settings.Get())
	s.refresh()
}

func (s *ClipboardService) refresh() {
	if s.onInsert == nil {
		return
	}
	mygo.RunOnMain(s.onInsert)
}

// WriteItem 把历史记录写回剪贴板。
func (s *ClipboardService) WriteItem(it *Item, plain bool) error {
	settings := s.settings.Get().Clipboard
	usePlain := plain || settings.Content.CopyPlain
	switch it.Kind {
	case KindImage:
		data, err := os.ReadFile(it.ImageFile)
		if err != nil {
			return err
		}
		if !usePlain {
			if fmts, err := s.store.ItemFormats(it.ID); err == nil && len(fmts) > 0 {
				all := make([]StoredFormat, 0, len(fmts)+1)
				all = append(all, fmts...)
				all = append(all, StoredFormat{Format: string(transfer.PNG), Data: data})
				if combined, ok := storedFormatsData(all); ok {
					s.suppress(it.ContentHash)
					return mygo.Clipboard.Write(combined)
				}
			}
		}
		if err := mygo.Clipboard.WriteImage(data); err != nil {
			return err
		}
	case KindFiles:
		paths := it.ParseFiles()
		if plain || settings.Content.PasteFilesAsPath {
			s.suppress(hashBytes([]byte("text:" + strings.Join(paths, "\n"))))
			mygo.Clipboard.WriteText(strings.Join(paths, "\n"))
			return nil
		}
		s.suppress(hashBytes([]byte("files:" + it.Content)))
		return mygo.Clipboard.WriteFiles(paths...)
	default:
		if !usePlain {
			if fmts, err := s.store.ItemFormats(it.ID); err == nil && len(fmts) > 0 {
				if data, ok := storedFormatsData(fmts); ok {
					s.suppress(it.ContentHash)
					return mygo.Clipboard.Write(data)
				}
			}
		}
		if !usePlain && it.SubKind == SubHTML && it.Content != "" {
			data := transfer.New(transfer.NewItem(
				transfer.Bytes(transfer.HTML, []byte(it.Content)),
				transfer.Bytes(transfer.Text, []byte(it.SearchText)),
			))
			s.suppress(hashBytes([]byte("html:" + it.Content)))
			return mygo.Clipboard.Write(data)
		}
		s.suppress(hashBytes([]byte("text:" + it.Content)))
		mygo.Clipboard.WriteText(it.Content)
		return nil
	}
	s.suppress(it.ContentHash)
	return nil
}

// storedFormatsData 把保存的原生表示组合成一次整组写回。
func storedFormatsData(fmts []StoredFormat) (transfer.Data, bool) {
	reps := make([]transfer.Representation, 0, len(fmts))
	seen := map[transfer.Format]bool{}
	for _, f := range fmts {
		name := transfer.Format(f.Format)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		reps = append(reps, transfer.Bytes(name, f.Data))
	}
	if len(reps) == 0 {
		return transfer.Data{}, false
	}
	return transfer.New(transfer.NewItem(reps...)), true
}

var (
	urlRe       = regexp.MustCompile(`(?i)^(https?|ftp|file)://[^\s]+$|^www\.[^\s]+\.[^\s]+$`)
	emailRe     = regexp.MustCompile(`^[A-Za-z0-9._%+\-\p{Han}]+@[a-zA-Z0-9_-]+(\.[a-zA-Z0-9_-]+)+$`)
	colorRe     = regexp.MustCompile(`(?i)^#([0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6}|[0-9a-f]{8})$`)
	funcColorRe = regexp.MustCompile(`(?i)^(rgba?|hsla?|hwb|lab|lch|oklab|oklch|color|color-mix)\(.+\)$`)
)

// detectSubKind 复刻 EcoPaste 的文本子类型判定顺序：url > email > color > path。
func detectSubKind(text string) SubKind {
	v := strings.TrimSpace(text)
	if v == "" {
		return ""
	}
	if urlRe.MatchString(v) {
		return SubURL
	}
	if emailRe.MatchString(v) {
		return SubEmail
	}
	if colorRe.MatchString(v) || funcColorRe.MatchString(v) {
		return SubColor
	}
	if isAbsolutePath(v) {
		if _, err := os.Stat(v); err == nil {
			return SubPath
		}
	}
	return ""
}

func isAbsolutePath(v string) bool {
	if strings.HasPrefix(v, `\\`) {
		return true
	}
	if len(v) >= 3 && v[1] == ':' && (v[2] == '\\' || v[2] == '/') {
		return true
	}
	return strings.HasPrefix(v, "/")
}

func looksSensitive(text string) bool {
	if strings.Contains(text, "PRIVATE KEY-----") && strings.Contains(text, "-----BEGIN") {
		return true
	}
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "sk-") && len(t) > 30 && !strings.ContainsAny(t, " \n") {
		return true
	}
	if strings.HasPrefix(t, "ghp_") || strings.HasPrefix(t, "github_pat_") {
		return true
	}
	return false
}

func summarize(text string) string {
	const limit = 500
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	r := []rune(text)
	return string(r[:limit]) + "…"
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

func stripTags(html string) string {
	return strings.TrimSpace(tagRe.ReplaceAllString(html, " "))
}
