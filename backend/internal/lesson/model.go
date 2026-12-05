package lesson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// SchemaVersion is the container structure version for the .dadu ZIP layout.
const SchemaVersion = 1

// FormatVersion is the document/published content format version.
const FormatVersion = 1

// Block kinds known to dadu v1.
const (
	KindText  = "text"
	KindImage = "image"
	KindTable = "table"
	KindCode  = "code"
)

// Manifest is manifest.json.
type Manifest struct {
	SchemaVersion int    `json:"schemaVersion"`
	ID            string `json:"id,omitempty"`
	App           string `json:"app"`
	Title         string `json:"title"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

// Section is one teaching section containing an ordered block list.
type Section struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Blocks []Block `json:"blocks"`
}

// Document is the content of document.json.
type Document struct {
	FormatVersion int       `json:"formatVersion"`
	Title         string    `json:"title"`
	Sections      []Section `json:"sections"`
}

// Block is a typed content block. Unknown kinds keep their payload in Extra so
// they survive a round trip instead of failing the whole document.
type Block struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`

	// text
	HTML string `json:"html,omitempty"`

	// image
	AssetID string `json:"assetId,omitempty"`
	MIME    string `json:"mime,omitempty"`
	Alt     string `json:"alt,omitempty"`
	Caption string `json:"caption,omitempty"`

	// table
	Rows [][]string `json:"rows,omitempty"`

	// code
	Language string `json:"language,omitempty"`
	Code     string `json:"code,omitempty"`

	// Extra holds fields we do not recognise (future block kinds), preserving
	// data while rendering a degraded placeholder.
	Extra map[string]any `json:"-"`
}

// Published is the published snapshot written to published.json. Its content
// mirrors a Document plus the monotonic revision.
type Published struct {
	Revision      int64     `json:"revision"`
	FormatVersion int       `json:"formatVersion"`
	Title         string    `json:"title"`
	Sections      []Section `json:"sections"`
}

// Asset is one binary resource stored under assets/ in the container.
type Asset struct {
	ID   string
	MIME string
	Data []byte
}

// NowRFC3339 returns the current UTC time formatted for manifest fields.
func NowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }

// NewManifest returns a manifest with the given title.
func NewManifest(title string) Manifest {
	now := NowRFC3339()
	return Manifest{
		SchemaVersion: SchemaVersion,
		ID:            newID("lesson"),
		App:           "dadu",
		Title:         title,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}

// NewDocument returns an empty document with a single empty section.
func NewDocument(title string) Document {
	return Document{
		FormatVersion: FormatVersion,
		Title:         title,
		Sections:      []Section{{ID: NewSectionID()}},
	}
}

// Document returns the published content as a Document.
func (p *Published) Document() Document {
	if p == nil {
		return Document{}
	}
	return Document{
		FormatVersion: p.FormatVersion,
		Title:         p.Title,
		Sections:      p.Sections,
	}
}

// UnmarshalJSON implements custom decoding so unknown block kinds are preserved
// in Extra rather than silently dropped.
func (b *Block) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return err
	}

	b.ID = stringField(raw, "id")
	b.Kind = stringField(raw, "kind")
	b.HTML = stringField(raw, "html")
	b.AssetID = stringField(raw, "assetId")
	b.MIME = stringField(raw, "mime")
	b.Alt = stringField(raw, "alt")
	b.Caption = stringField(raw, "caption")
	b.Language = stringField(raw, "language")
	b.Code = stringField(raw, "code")
	b.Rows = rowsField(raw["rows"])

	b.Extra = make(map[string]any)
	for key, value := range raw {
		switch key {
		case "id", "kind", "html", "assetId", "mime", "alt", "caption", "language", "code", "rows":
			continue
		default:
			b.Extra[key] = value
		}
	}
	return nil
}

// MarshalJSON re-emits the block with known fields and any preserved Extra.
func (b Block) MarshalJSON() ([]byte, error) {
	out := make(map[string]any, 8+len(b.Extra))
	out["id"] = b.ID
	out["kind"] = b.Kind
	if b.HTML != "" {
		out["html"] = b.HTML
	}
	if b.AssetID != "" {
		out["assetId"] = b.AssetID
	}
	if b.MIME != "" {
		out["mime"] = b.MIME
	}
	if b.Alt != "" {
		out["alt"] = b.Alt
	}
	if b.Caption != "" {
		out["caption"] = b.Caption
	}
	if b.Rows != nil {
		out["rows"] = b.Rows
	}
	if b.Language != "" {
		out["language"] = b.Language
	}
	if b.Code != "" {
		out["code"] = b.Code
	}
	for key, value := range b.Extra {
		out[key] = value
	}
	return json.Marshal(out)
}

func stringField(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func rowsField(v any) [][]string {
	outer, ok := v.([]any)
	if !ok {
		return nil
	}
	rows := make([][]string, 0, len(outer))
	for _, r := range outer {
		row, ok := r.([]any)
		if !ok {
			continue
		}
		cells := make([]string, 0, len(row))
		for _, c := range row {
			cells = append(cells, fmt.Sprintf("%v", c))
		}
		rows = append(rows, cells)
	}
	return rows
}

// Validate checks structural invariants and returns a human-readable error.
func (d Document) Validate() error {
	seenBlock := make(map[string]bool)
	seenSection := make(map[string]bool)
	for _, sec := range d.Sections {
		if sec.ID == "" {
			return fmt.Errorf("section id is required")
		}
		if seenSection[sec.ID] {
			return fmt.Errorf("duplicate section id %q", sec.ID)
		}
		seenSection[sec.ID] = true
		for _, block := range sec.Blocks {
			if err := block.Validate(); err != nil {
				return fmt.Errorf("section %q: %w", sec.ID, err)
			}
			if seenBlock[block.ID] {
				return fmt.Errorf("duplicate block id %q", block.ID)
			}
			seenBlock[block.ID] = true
		}
	}
	return nil
}

// Validate checks a single block's per-kind invariants.
func (b Block) Validate() error {
	if b.ID == "" {
		return fmt.Errorf("block id is required")
	}
	switch b.Kind {
	case KindText:
		return nil
	case KindImage:
		if b.AssetID == "" {
			return fmt.Errorf("image block %q is missing assetId", b.ID)
		}
		return nil
	case KindTable:
		return nil
	case KindCode:
		return nil
	default:
		if strings.TrimSpace(b.Kind) == "" {
			return fmt.Errorf("block %q is missing kind", b.ID)
		}
		return nil // unknown kinds are allowed and preserved
	}
}

// CollectAssetIDs returns the set of asset ids referenced by the document.
func (d Document) CollectAssetIDs() map[string]bool {
	ids := make(map[string]bool)
	for _, sec := range d.Sections {
		for _, block := range sec.Blocks {
			if block.Kind == KindImage && block.AssetID != "" {
				ids[block.AssetID] = true
			}
		}
	}
	return ids
}
