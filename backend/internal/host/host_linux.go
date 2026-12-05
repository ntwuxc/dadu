//go:build linux

package host

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <stdlib.h>

// Defined in shell_linux.c.
extern int dadu_run_shell(const char *title, const char *url, int width,
                          int height, int fullscreen, int maximized, int teacher);
extern void dadu_reply_string(WebKitScriptMessageReply *reply, JSCValue *value,
                              const char *text);
extern char *dadu_pick_file(GtkWindow *parent, int save, const char *suggested);
extern void dadu_window_minimize(GtkWindow *window);
extern void dadu_window_toggle(GtkWindow *window);
extern void dadu_window_close(GtkWidget *window);
extern void dadu_show_error(const char *title, const char *message);
*/
import "C"

import (
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"
)

func init() {
	// GTK must own the main OS thread.
	runtime.LockOSThread()
}

var logger = log.New(io.Discard, "", log.LstdFlags)

// Run opens a GTK3 window backed by WebKit2GTK 4.1 (distro-provided).
func Run(opts Options) int {
	closeLog, err := setupLogging()
	if err != nil {
		logger.Printf("cannot open log file: %v", err)
	}
	defer closeLog()

	if opts.URL == "" {
		logger.Printf("missing URL")
		return 2
	}
	title := opts.Title
	if title == "" {
		title = "dadu"
	}
	width, height := opts.Width, opts.Height
	if width == 0 {
		width = 1280
	}
	if height == 0 {
		height = 800
	}

	cTitle := C.CString(title)
	cURL := C.CString(opts.URL)
	defer C.free(unsafe.Pointer(cTitle))
	defer C.free(unsafe.Pointer(cURL))

	page, _, _ := strings.Cut(opts.URL, "#")
	logger.Printf("opening WebKit2GTK 4.1 window: %s", page)
	status := int(C.dadu_run_shell(cTitle, cURL, C.int(width), C.int(height),
		cBool(opts.Fullscreen), cBool(opts.Maximized), cBool(opts.TeacherMode)))
	switch status {
	case 0:
		return 0
	case 2:
		logger.Printf("GTK could not initialize; check DISPLAY/Wayland and WebKit2GTK 4.1")
		return 1
	default:
		logger.Printf("WebKit2GTK shell exited with status %d", status)
		return 1
	}
}

func cBool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// ShowError displays a blocking GTK error dialog. It is intentionally usable
// before the main shell starts, so missing student configuration is visible
// instead of looking like a double-click that did nothing.
func ShowError(title, message string) {
	cTitle := C.CString(title)
	cMessage := C.CString(message)
	defer C.free(unsafe.Pointer(cTitle))
	defer C.free(unsafe.Pointer(cMessage))
	C.dadu_show_error(cTitle, cMessage)
}

func replyString(reply *C.WebKitScriptMessageReply, value *C.JSCValue, text string) {
	cText := C.CString(text)
	defer C.free(unsafe.Pointer(cText))
	C.dadu_reply_string(reply, value, cText)
}

//export daduOnQuit
func daduOnQuit(manager *C.WebKitUserContentManager, value *C.JSCValue,
	reply *C.WebKitScriptMessageReply, data C.gpointer) C.gboolean {
	replyString(reply, value, "true")
	C.gtk_main_quit()
	return C.TRUE
}

//export daduOnPickOpen
func daduOnPickOpen(manager *C.WebKitUserContentManager, value *C.JSCValue,
	reply *C.WebKitScriptMessageReply, data C.gpointer) C.gboolean {
	replyString(reply, value, pickPath(false, "", (*C.GtkWindow)(data)))
	return C.TRUE
}

//export daduOnPickSave
func daduOnPickSave(manager *C.WebKitUserContentManager, value *C.JSCValue,
	reply *C.WebKitScriptMessageReply, data C.gpointer) C.gboolean {
	suggested := ""
	if value != nil && C.jsc_value_is_string(value) != 0 {
		cStr := C.jsc_value_to_string(value)
		suggested = C.GoString(cStr)
		C.g_free(C.gpointer(cStr))
	}
	replyString(reply, value, pickPath(true, suggested, (*C.GtkWindow)(data)))
	return C.TRUE
}

//export daduOnWin
func daduOnWin(manager *C.WebKitUserContentManager, value *C.JSCValue,
	reply *C.WebKitScriptMessageReply, data C.gpointer) C.gboolean {
	action := ""
	if value != nil && C.jsc_value_is_string(value) != 0 {
		cStr := C.jsc_value_to_string(value)
		action = C.GoString(cStr)
		C.g_free(C.gpointer(cStr))
	}
	window := (*C.GtkWindow)(data)
	switch action {
	case "minimize":
		C.dadu_window_minimize(window)
	case "toggle":
		C.dadu_window_toggle(window)
	case "close":
		C.dadu_window_close((*C.GtkWidget)(data))
	}
	replyString(reply, value, "true")
	return C.TRUE
}

// pickPath runs a native file dialog; "" means the user cancelled, matching
// the comdlg32 behavior on Windows.
func pickPath(save bool, suggested string, parent *C.GtkWindow) string {
	cSuggested := C.CString(suggested)
	defer C.free(unsafe.Pointer(cSuggested))
	cPath := C.dadu_pick_file(parent, cBool(save), cSuggested)
	if cPath == nil {
		return ""
	}
	defer C.g_free(C.gpointer(cPath))
	return C.GoString(cPath)
}

func setupLogging() (func(), error) {
	executable, _ := os.Executable()
	candidates := make([]string, 0, 3)
	if configured := os.Getenv("DADU_LOG"); configured != "" {
		candidates = append(candidates, configured)
	}
	if executable != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(executable), "dadu.log"))
	}
	if cacheDir, err := os.UserCacheDir(); err == nil {
		candidates = append(candidates, filepath.Join(cacheDir, "Dadu", "dadu.log"))
	}

	var lastErr error
	for _, candidate := range candidates {
		if err := os.MkdirAll(filepath.Dir(candidate), 0o755); err != nil {
			lastErr = err
			continue
		}
		file, err := os.OpenFile(candidate, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			lastErr = err
			continue
		}
		logger.SetOutput(file)
		return func() { _ = file.Close() }, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no log path available")
	}
	return func() {}, lastErr
}
