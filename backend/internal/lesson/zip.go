package lesson

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

const (
	maxTotalUncompressed = 200 << 20 // 200 MiB
	maxEntries           = 4096
	maxCompressionRatio  = 1000
)

var errPathEscape = errors.New("unsafe archive path")

// byteBuffer is a minimal write buffer used when encoding a container.
type byteBuffer struct {
	bytes.Buffer
}

// Bytes returns a copy of the written data.
func (b *byteBuffer) Bytes() []byte { return b.Buffer.Bytes() }

// newZipReader wraps raw container bytes in a zip.Reader.
func newZipReader(data []byte) (*zip.Reader, error) {
	return zip.NewReader(bytes.NewReader(data), int64(len(data)))
}

// container represents the parsed contents of a .dadu file.
type container struct {
	manifest  Manifest
	document  Document
	published *Published
	assets    map[string]*Asset
}

// safeZipPath validates a zip entry name and returns its cleaned slash path.
// It rejects backslashes, absolute paths and any traversal outside the root.
func safeZipPath(name string) (string, error) {
	if strings.Contains(name, `\`) {
		return "", fmt.Errorf("%w: backslash in %q", errPathEscape, name)
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return "", fmt.Errorf("%w: %q", errPathEscape, name)
	}
	return clean, nil
}

func readContainer(r *zip.Reader) (*container, error) {
	if len(r.File) == 0 {
		return nil, errors.New("empty archive")
	}
	if len(r.File) > maxEntries {
		return nil, fmt.Errorf("archive has too many entries (%d > %d)", len(r.File), maxEntries)
	}

	out := &container{assets: make(map[string]*Asset)}
	var totalUncompressed uint64
	readFile := func(entry *zip.File) ([]byte, error) {
		if entry.UncompressedSize64 > maxTotalUncompressed {
			return nil, fmt.Errorf("entry %q exceeds size limit", entry.Name)
		}
		if entry.UncompressedSize64 > 0 && entry.CompressedSize64 > 0 &&
			entry.UncompressedSize64/entry.CompressedSize64 > maxCompressionRatio {
			return nil, fmt.Errorf("entry %q has suspicious compression ratio", entry.Name)
		}
		rc, err := entry.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		// LimitReader guards entries that lie about their uncompressed size.
		data, err := io.ReadAll(io.LimitReader(rc, maxTotalUncompressed+1))
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > maxTotalUncompressed {
			return nil, fmt.Errorf("entry %q exceeds size limit", entry.Name)
		}
		totalUncompressed += uint64(len(data))
		if totalUncompressed > maxTotalUncompressed {
			return nil, errors.New("archive total uncompressed size exceeds limit")
		}
		return data, nil
	}

	for _, entry := range r.File {
		clean, err := safeZipPath(entry.Name)
		if err != nil {
			return nil, err
		}
		switch {
		case clean == "manifest.json":
			data, err := readFile(entry)
			if err != nil {
				return nil, fmt.Errorf("read manifest.json: %w", err)
			}
			if err := json.Unmarshal(data, &out.manifest); err != nil {
				return nil, fmt.Errorf("decode manifest.json: %w", err)
			}
		case clean == "document.json":
			data, err := readFile(entry)
			if err != nil {
				return nil, fmt.Errorf("read document.json: %w", err)
			}
			if err := json.Unmarshal(data, &out.document); err != nil {
				return nil, fmt.Errorf("decode document.json: %w", err)
			}
		case clean == "published.json":
			data, err := readFile(entry)
			if err != nil {
				return nil, fmt.Errorf("read published.json: %w", err)
			}
			var pub Published
			if err := json.Unmarshal(data, &pub); err != nil {
				return nil, fmt.Errorf("decode published.json: %w", err)
			}
			out.published = &pub
		case strings.HasPrefix(clean, "assets/"):
			id := strings.TrimPrefix(clean, "assets/")
			if id == "" || strings.Contains(id, "/") {
				return nil, fmt.Errorf("%w: asset must be a single-level file: %q", errPathEscape, entry.Name)
			}
			if entry.FileInfo().IsDir() {
				continue
			}
			data, err := readFile(entry)
			if err != nil {
				return nil, fmt.Errorf("read asset %q: %w", id, err)
			}
			if _, exists := out.assets[id]; exists {
				return nil, fmt.Errorf("duplicate asset id %q", id)
			}
			out.assets[id] = &Asset{ID: id, Data: data}
		case strings.HasSuffix(clean, "/"):
			// Allow directory entries (including the assets/ dir marker).
			continue
		default:
			return nil, fmt.Errorf("unexpected archive entry %q", entry.Name)
		}
	}

	if out.manifest.SchemaVersion == 0 && out.manifest.App == "" {
		return nil, errors.New("missing manifest.json")
	}
	if out.document.FormatVersion == 0 && len(out.document.Sections) == 0 && out.document.Title == "" {
		return nil, errors.New("missing document.json")
	}
	return out, nil
}

func writeContainer(w io.Writer, m Manifest, doc Document, pub *Published, assets map[string]*Asset) error {
	zw := zip.NewWriter(w)
	addJSON := func(name string, value any) error {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o644)
		writer, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		data, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return err
		}
		_, err = writer.Write(data)
		return err
	}

	if err := addJSON("manifest.json", m); err != nil {
		return err
	}
	if err := addJSON("document.json", doc); err != nil {
		return err
	}
	if pub != nil {
		if err := addJSON("published.json", pub); err != nil {
			return err
		}
	}
	for id, asset := range assets {
		if id == "" || strings.Contains(id, "/") || strings.Contains(id, `\`) || id == "." || id == ".." {
			return fmt.Errorf("invalid asset id %q", id)
		}
		header := &zip.FileHeader{Name: "assets/" + id, Method: zip.Deflate}
		header.SetMode(0o644)
		writer, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		if _, err := writer.Write(asset.Data); err != nil {
			return err
		}
	}
	return zw.Close()
}
