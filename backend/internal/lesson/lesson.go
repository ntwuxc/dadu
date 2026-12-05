package lesson

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// ErrNoPath is returned when saving a lesson that has never been assigned a
// path; callers should switch to SaveAs.
var ErrNoPath = errors.New("lesson has no path; use SaveAs")

// Lesson is an in-memory representation of a .dadu course file.
type Lesson struct {
	Manifest  Manifest
	Document  Document
	Published *Published
	Assets    map[string]*Asset

	path string
}

// New returns an empty lesson with a single empty section.
func New(title string) *Lesson {
	return &Lesson{
		Manifest: NewManifest(title),
		Document: NewDocument(title),
		Assets:   make(map[string]*Asset),
	}
}

// NewDefault returns the first-launch default template.
func NewDefault() *Lesson {
	lesson := New("我的第一课")
	sec := NewSectionID()
	lesson.Document.Sections = []Section{{
		ID:    sec,
		Title: "示例段落",
		Blocks: []Block{
			{ID: NewBlockID(), Kind: KindText, HTML: "<h2>欢迎使用 dadu</h2><p>这是一段<strong>就地编辑</strong>的示例文本。</p>"},
			{ID: NewBlockID(), Kind: KindCode, Language: "python", Code: "for i in range(5):\n    print('hello', i)\n", Caption: "示例代码"},
			{ID: NewBlockID(), Kind: KindTable, Rows: [][]string{{"示例座位", "得分"}, {"01", "95"}, {"02", "88"}}},
		},
	}}
	return lesson
}

// Path returns the current on-disk path, or "" when the lesson is unsaved.
func (l *Lesson) Path() string { return l.path }

// SetPath changes the on-disk path without writing.
func (l *Lesson) SetPath(path string) { l.path = path }

// Open reads and validates a .dadu file.
func Open(path string) (*Lesson, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lesson, err := Decode(data)
	if err != nil {
		return nil, err
	}
	lesson.path = path
	return lesson, nil
}

// Decode parses a .dadu container from bytes.
func Decode(data []byte) (*Lesson, error) {
	reader, err := newZipReader(data)
	if err != nil {
		return nil, err
	}
	contents, err := readContainer(reader)
	if err != nil {
		return nil, err
	}

	if contents.manifest.SchemaVersion > SchemaVersion {
		return nil, fmt.Errorf("container schema version %d is newer than supported %d",
			contents.manifest.SchemaVersion, SchemaVersion)
	}
	if contents.manifest.App != "" && contents.manifest.App != "dadu" {
		return nil, fmt.Errorf("not a dadu file (app=%q)", contents.manifest.App)
	}
	if contents.document.FormatVersion > FormatVersion {
		return nil, fmt.Errorf("document format version %d is newer than supported %d",
			contents.document.FormatVersion, FormatVersion)
	}
	if err := contents.document.Validate(); err != nil {
		return nil, fmt.Errorf("invalid document: %w", err)
	}
	if contents.published != nil && contents.published.FormatVersion > FormatVersion {
		return nil, fmt.Errorf("published format version %d is newer than supported %d",
			contents.published.FormatVersion, FormatVersion)
	}

	if contents.manifest.ID == "" {
		// Existing files get a stable identity until it is persisted on save.
		sections := contents.document.Sections
		if contents.published != nil && len(contents.published.Sections) > 0 {
			sections = contents.published.Sections
		}
		contents.manifest.ID = "legacy:" + contents.manifest.CreatedAt
		if len(sections) > 0 {
			contents.manifest.ID += ":" + sections[0].ID
		}
	}

	lesson := &Lesson{
		Manifest:  contents.manifest,
		Document:  contents.document,
		Published: contents.published,
		Assets:    contents.assets,
	}
	return lesson, nil
}

// Encode serializes the lesson into the .dadu container bytes.
func (l *Lesson) Encode() ([]byte, error) {
	manifest := l.Manifest
	if manifest.App == "" {
		manifest.App = "dadu"
	}
	if manifest.SchemaVersion == 0 {
		manifest.SchemaVersion = SchemaVersion
	}
	manifest.UpdatedAt = NowRFC3339()
	if manifest.CreatedAt == "" {
		manifest.CreatedAt = manifest.UpdatedAt
	}
	if manifest.Title == "" {
		manifest.Title = l.Document.Title
	}

	doc := l.Document
	if doc.FormatVersion == 0 {
		doc.FormatVersion = FormatVersion
	}
	if err := doc.Validate(); err != nil {
		return nil, err
	}

	buffer := &byteBuffer{}
	if err := writeContainer(buffer, manifest, doc, l.Published, l.Assets); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// Save writes the lesson to its current path (atomic replace).
func (l *Lesson) Save() error {
	if l.path == "" {
		return ErrNoPath
	}
	return l.SaveAs(l.path)
}

// SaveAs writes the lesson to the given path using a temporary file + rename.
func (l *Lesson) SaveAs(path string) error {
	data, err := l.Encode()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".dadu-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	l.path = path
	l.Manifest.UpdatedAt = NowRFC3339()
	return nil
}

// Publish snapshots the draft into Published with revision+1. The caller is
// responsible for persisting via Save afterwards.
func (l *Lesson) Publish() error {
	if err := l.Document.Validate(); err != nil {
		return err
	}
	revision := int64(0)
	if l.Published != nil {
		revision = l.Published.Revision
	}
	revision++
	l.Published = &Published{
		Revision:      revision,
		FormatVersion: l.Document.FormatVersion,
		Title:         l.Document.Title,
		Sections:      l.Document.Sections,
	}
	return nil
}

// CurrentRevision returns the published revision, or 0 when never published.
func (l *Lesson) CurrentRevision() int64 {
	if l.Published == nil {
		return 0
	}
	return l.Published.Revision
}

// ImportAsset adds or replaces a binary asset, returning a unique id.
func (l *Lesson) ImportAsset(id, mime string, data []byte) (string, error) {
	if l.Assets == nil {
		l.Assets = make(map[string]*Asset)
	}
	if id == "" {
		id = NewAssetID()
	}
	for l.Assets[id] != nil {
		id = NewAssetID()
	}
	l.Assets[id] = &Asset{ID: id, MIME: mime, Data: data}
	return id, nil
}

// SortedAssetIDs returns asset ids in deterministic order.
func (l *Lesson) SortedAssetIDs() []string {
	ids := make([]string, 0, len(l.Assets))
	for id := range l.Assets {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
