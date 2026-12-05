package lesson

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultAssetLoads(t *testing.T) {
	path := filepath.Join("..", "..", "..", "assets", "default.dadu")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("default asset not present: %v", err)
	}
	lesson, err := Open(path)
	if err != nil {
		t.Fatalf("Open default.dadu: %v", err)
	}
	// default.dadu is a live document the teacher may edit and save, so only
	// assert that it still loads as a valid non-empty lesson.
	if lesson.Document.Title == "" || len(lesson.Document.Sections) == 0 {
		t.Fatalf("default asset is empty: %+v", lesson.Document)
	}
}

func TestNewDefaultTemplate(t *testing.T) {
	lesson := NewDefault()
	if lesson.Document.Title != "我的第一课" {
		t.Fatalf("default title = %q", lesson.Document.Title)
	}
	if len(lesson.Document.Sections) != 1 || len(lesson.Document.Sections[0].Blocks) != 3 {
		t.Fatalf("default template structure unexpected: %+v", lesson.Document)
	}
}

func TestSaveOpenRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "课程 测试.dadu")

	lesson := New("第一课")
	lesson.Document.Sections[0].Blocks = []Block{
		{ID: NewBlockID(), Kind: KindText, HTML: "<p>你好</p>"},
		{ID: NewBlockID(), Kind: KindCode, Language: "python", Code: "print(1)\n"},
		{ID: NewBlockID(), Kind: KindTable, Rows: [][]string{{"a", "b"}, {"1", "2"}}},
	}
	assetID, err := lesson.ImportAsset("", "image/png", []byte{0x89, 'P', 'N', 'G'})
	if err != nil {
		t.Fatalf("ImportAsset: %v", err)
	}
	lesson.Document.Sections[0].Blocks = append(lesson.Document.Sections[0].Blocks,
		Block{ID: NewBlockID(), Kind: KindImage, AssetID: assetID, MIME: "image/png"})

	if err := lesson.SaveAs(path); err != nil {
		t.Fatalf("SaveAs: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("saved file missing: %v", err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if reopened.Document.Title != "第一课" {
		t.Fatalf("title = %q", reopened.Document.Title)
	}
	if len(reopened.Document.Sections) != 1 || len(reopened.Document.Sections[0].Blocks) != 4 {
		t.Fatalf("unexpected structure: %+v", reopened.Document)
	}
	if got := reopened.Assets[assetID]; got == nil || !bytes.Equal(got.Data, []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("asset not round-tripped: %v", reopened.Assets)
	}
}

func TestOpenRejectsTraversal(t *testing.T) {
	data := craftZip(t, []zipEntry{
		{name: "manifest.json", data: []byte(`{"schemaVersion":1,"app":"dadu","title":"x"}`)},
		{name: "document.json", data: []byte(`{"formatVersion":1,"title":"x","sections":[]}`)},
		{name: "../evil.txt", data: []byte("boom")},
	})
	if _, err := Decode(data); err == nil {
		t.Fatal("expected traversal rejection")
	}
}

func TestOpenRejectsZipBomb(t *testing.T) {
	data := craftZip(t, []zipEntry{
		{name: "manifest.json", data: []byte(`{"schemaVersion":1,"app":"dadu","title":"x"}`)},
		{name: "document.json", data: []byte(`{"formatVersion":1,"title":"x","sections":[]}`)},
		{name: "assets/big", data: []byte("tiny"), uncompressedSize: 300 << 20},
	})
	if _, err := Decode(data); err == nil {
		t.Fatal("expected zip bomb rejection")
	}
}

func TestOpenRejectsNewerSchema(t *testing.T) {
	data := craftZip(t, []zipEntry{
		{name: "manifest.json", data: []byte(`{"schemaVersion":99,"app":"dadu","title":"x"}`)},
		{name: "document.json", data: []byte(`{"formatVersion":1,"title":"x","sections":[]}`)},
	})
	if _, err := Decode(data); err == nil {
		t.Fatal("expected newer schema rejection")
	}
}

func TestOpenRejectsMissingManifest(t *testing.T) {
	data := craftZip(t, []zipEntry{
		{name: "document.json", data: []byte(`{"formatVersion":1,"title":"x","sections":[]}`)},
	})
	if _, err := Decode(data); err == nil {
		t.Fatal("expected missing manifest rejection")
	}
}

func TestOpenRejectsCorruptZip(t *testing.T) {
	if _, err := Decode([]byte("this is not a zip")); err == nil {
		t.Fatal("expected corrupt zip rejection")
	}
}

func TestUnknownBlockPreserved(t *testing.T) {
	raw := []byte(`{"id":"blk_1","kind":"futurekind","futureField":"keepme","nested":{"x":1}}`)
	var block Block
	if err := block.UnmarshalJSON(raw); err != nil {
		t.Fatalf("UnmarshalJSON: %v", err)
	}
	if block.Kind != "futurekind" {
		t.Fatalf("kind = %q", block.Kind)
	}
	if block.Extra["futureField"] != "keepme" {
		t.Fatalf("extra not preserved: %+v", block.Extra)
	}

	out, err := block.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	var round Block
	if err := round.UnmarshalJSON(out); err != nil {
		t.Fatalf("round UnmarshalJSON: %v", err)
	}
	if round.Extra["futureField"] != "keepme" || round.Kind != "futurekind" {
		t.Fatalf("round trip lost data: %+v", round)
	}
}

func TestPublishRevisionMonotonic(t *testing.T) {
	lesson := New("课")
	if lesson.CurrentRevision() != 0 {
		t.Fatalf("initial revision = %d", lesson.CurrentRevision())
	}
	if err := lesson.Publish(); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if lesson.CurrentRevision() != 1 {
		t.Fatalf("first revision = %d", lesson.CurrentRevision())
	}
	if err := lesson.Publish(); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if lesson.CurrentRevision() != 2 {
		t.Fatalf("second revision = %d", lesson.CurrentRevision())
	}
}

type zipEntry struct {
	name             string
	data             []byte
	uncompressedSize uint64
}

// craftZip builds a stored (uncompressed) zip with full control over entry
// names and header sizes, which lets tests inject traversal and bomb payloads.
func craftZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, entry := range entries {
		header := &zip.FileHeader{
			Name:   entry.name,
			Method: zip.Store,
		}
		writer, err := zw.CreateHeader(header)
		if err != nil {
			t.Fatalf("CreateHeader: %v", err)
		}
		if _, err := writer.Write(entry.data); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}

	// For entries that request a fake uncompressed size, rewrite the central
	// directory field. We locate the central header by scanning for its
	// signature after the local data; since all our entries use Store and we
	// only fake one entry, we patch in place.
	if needsFakeSize(entries) {
		return patchUncompressedSize(t, out.Bytes(), entries)
	}
	return out.Bytes()
}

func needsFakeSize(entries []zipEntry) bool {
	for _, e := range entries {
		if e.uncompressedSize != 0 {
			return true
		}
	}
	return false
}

func patchUncompressedSize(t *testing.T, data []byte, entries []zipEntry) []byte {
	t.Helper()
	// Locate each central directory file header (sig 0x02014b50). The
	// uncompressed size is at offset +24 within that header.
	const cenSig = 0x02014b50
	want := make(map[string]uint64)
	for _, e := range entries {
		if e.uncompressedSize != 0 {
			want[e.name] = e.uncompressedSize
		}
	}
	patched := append([]byte(nil), data...)
	for i := 0; i+46 <= len(patched); {
		if binary.LittleEndian.Uint32(patched[i:]) != cenSig {
			i++
			continue
		}
		nameLen := int(binary.LittleEndian.Uint16(patched[i+28:]))
		name := string(patched[i+46 : i+46+nameLen])
		if size, ok := want[name]; ok {
			binary.LittleEndian.PutUint32(patched[i+24:], uint32(size))
			// Keep a valid CRC for the (short) stored payload.
			binary.LittleEndian.PutUint32(patched[i+16:], crc32.ChecksumIEEE(entryData(entries, name)))
		}
		// Advance past this central header plus variable fields.
		extraLen := int(binary.LittleEndian.Uint16(patched[i+30:]))
		commentLen := int(binary.LittleEndian.Uint16(patched[i+32:]))
		i += 46 + nameLen + extraLen + commentLen
	}
	return patched
}

func entryData(entries []zipEntry, name string) []byte {
	for _, e := range entries {
		if e.name == name {
			return e.data
		}
	}
	return nil
}
