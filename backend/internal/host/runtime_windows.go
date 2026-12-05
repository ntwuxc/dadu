//go:build windows && 386

package host

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/jchv/go-webview2/webviewloader"
)

const portableWebView2Version = "109.0.1518.78"

// prepareWebView2Runtime prefers the system Evergreen runtime, then an
// adjacent webview2 directory, then an adjacent webview2.zip extracted into
// the per-user cache.
func prepareWebView2Runtime() (string, error) {
	if version, err := webviewloader.GetInstalledVersion(); err == nil && version != "" {
		return "", nil
	}
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate executable: %w", err)
	}
	exeDir := filepath.Dir(executable)

	adjacent := filepath.Join(exeDir, "webview2")
	if fileExists(filepath.Join(adjacent, "msedgewebview2.exe")) {
		return adjacent, nil
	}

	archivePath := filepath.Join(exeDir, "webview2.zip")
	if !fileExists(archivePath) {
		return "", fmt.Errorf("system WebView2 unavailable and %s was not found", archivePath)
	}
	return extractPortableRuntime(archivePath)
}

func extractPortableRuntime(archivePath string) (string, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	root := filepath.Join(cacheDir, "Dadu", "WebView2")
	dest := filepath.Join(root, portableWebView2Version)
	if fileExists(filepath.Join(dest, ".dadu-ready")) {
		return dest, nil
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	staging := fmt.Sprintf("%s.tmp-%d", dest, os.Getpid())
	_ = os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return "", err
	}
	if err := extractZip(archivePath, staging); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	if err := os.WriteFile(filepath.Join(staging, ".dadu-ready"), []byte(portableWebView2Version), 0o644); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	_ = os.RemoveAll(dest)
	if err := os.Rename(staging, dest); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	return dest, nil
}

func extractZip(archivePath, destination string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer reader.Close()

	extracted := 0
	for _, entry := range reader.File {
		name := entry.Name
		if strings.HasPrefix(name, "__MACOSX/") || strings.Contains(name, `\`) {
			continue
		}
		clean := path.Clean(name)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("unsafe runtime path %q", name)
		}
		target := filepath.Join(destination, filepath.FromSlash(clean))
		rel, err := filepath.Rel(destination, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("runtime path escapes destination: %q", name)
		}
		if entry.FileInfo().IsDir() {
			_ = os.MkdirAll(target, 0o755)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		source, err := entry.Open()
		if err != nil {
			return err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			_ = source.Close()
			return err
		}
		_, copyErr := io.Copy(output, source)
		_ = output.Close()
		_ = source.Close()
		if copyErr != nil {
			return copyErr
		}
		extracted++
	}
	if extracted == 0 {
		return errors.New("webview2.zip contains no runtime files")
	}
	if !fileExists(filepath.Join(destination, "msedgewebview2.exe")) {
		return errors.New("webview2.zip is missing msedgewebview2.exe at its root")
	}
	return nil
}

func fileExists(name string) bool {
	info, err := os.Stat(name)
	return err == nil && !info.IsDir()
}
