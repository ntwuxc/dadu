//go:build windows && 386

package host

import (
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	webview "github.com/jchv/go-webview2"
)

var logger = log.New(io.Discard, "", log.LstdFlags)

// Run opens a WebView2 window, optionally enabling teacher file dialogs.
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

	runtimeDir, err := prepareWebView2Runtime()
	if err != nil {
		logger.Printf("cannot prepare WebView2 runtime: %v", err)
		return 1
	}
	if runtimeDir != "" {
		if err := os.Setenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER", runtimeDir); err != nil {
			logger.Printf("cannot select portable WebView2 runtime: %v", err)
			return 1
		}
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
	if opts.Maximized && !opts.Fullscreen {
		// Keep the restored size usable on displays smaller than the default window.
		var workArea winRect
		if ok, _, _ := procSystemParams.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&workArea)), 0); ok != 0 {
			if maxWidth := int(workArea.right - workArea.left); width > maxWidth {
				width = maxWidth
			}
			if maxHeight := int(workArea.bottom - workArea.top); height > maxHeight {
				height = maxHeight
			}
		}
	}

	window := webview.NewWithOptions(webview.WebViewOptions{
		AutoFocus: true,
		WindowOptions: webview.WindowOptions{
			Title:  title,
			Width:  uint(width),
			Height: uint(height),
			Center: true,
		},
	})
	if window == nil || window.Window() == nil {
		logger.Printf("cannot create WebView2 window; verify WebView2 Runtime is installed")
		return 1
	}
	defer window.Destroy()

	if opts.Fullscreen {
		if err := enterFullscreen(window.Window()); err != nil {
			logger.Printf("cannot enter fullscreen mode: %v", err)
		}
	} else if opts.Maximized {
		procShowWindow.Call(uintptr(window.Window()), swMaximize)
	}

	if opts.TeacherMode {
		if err := window.Bind("__daduQuit", func() (bool, error) {
			window.Dispatch(window.Terminate)
			return true, nil
		}); err != nil {
			logger.Printf("cannot register quit binding: %v", err)
			return 1
		}
		fullscreen := opts.Fullscreen
		if err := window.Bind("__daduWin", func(action string) (bool, error) {
			hwnd := window.Window()
			switch action {
			case "minimize":
				procShowWindow.Call(uintptr(hwnd), swMinimize)
			case "toggle":
				if fullscreen {
					if err := exitFullscreen(hwnd, width, height); err != nil {
						return false, err
					}
					fullscreen = false
				} else {
					if err := enterFullscreen(hwnd); err != nil {
						return false, err
					}
					fullscreen = true
				}
			case "close":
				window.Dispatch(window.Terminate)
			}
			return true, nil
		}); err != nil {
			logger.Printf("cannot register window control binding: %v", err)
			return 1
		}
		if err := window.Bind("__daduPickOpen", func() (string, error) {
			path, err := pickOpenPath()
			if err != nil {
				logger.Printf("open dialog: %v", err)
				return "", err
			}
			return path, nil
		}); err != nil {
			logger.Printf("cannot register open dialog binding: %v", err)
			return 1
		}
		if err := window.Bind("__daduPickSave", func(suggested string) (string, error) {
			path, err := pickSavePath(suggested)
			if err != nil {
				logger.Printf("save dialog: %v", err)
				return "", err
			}
			return path, nil
		}); err != nil {
			logger.Printf("cannot register save dialog binding: %v", err)
			return 1
		}
	}

	window.Navigate(opts.URL)
	window.Run()
	return 0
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

const (
	gwlStyle        = ^uint32(15)
	wsCaption       = 0x00C00000
	wsThickFrame    = 0x00040000
	wsMinimizeBox   = 0x00020000
	wsMaximizeBox   = 0x00010000
	wsSystemMenu    = 0x00080000
	swpFrameChanged = 0x0020
	swpShowWindow   = 0x0040
	monitorNearest  = 0x00000002
	spiGetWorkArea  = 0x0030
	swMaximize      = 3
	swMinimize      = 6
	swRestore       = 9
)

type winRect struct {
	left, top, right, bottom int32
}

type monitorInfo struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
}

var (
	user32             = syscall.NewLazyDLL("user32.dll")
	procGetWindowLong  = user32.NewProc("GetWindowLongW")
	procSetWindowLong  = user32.NewProc("SetWindowLongW")
	procMonitorFromWin = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfo = user32.NewProc("GetMonitorInfoW")
	procSetWindowPos   = user32.NewProc("SetWindowPos")
	procShowWindow     = user32.NewProc("ShowWindow")
	procSystemParams   = user32.NewProc("SystemParametersInfoW")
)

func enterFullscreen(nativeWindow unsafe.Pointer) error {
	if nativeWindow == nil {
		return errors.New("native window is nil")
	}
	hwnd := uintptr(nativeWindow)
	style, _, _ := procGetWindowLong.Call(hwnd, uintptr(gwlStyle))
	borderless := style &^ uintptr(wsCaption|wsThickFrame|wsMinimizeBox|wsMaximizeBox|wsSystemMenu)
	procSetWindowLong.Call(hwnd, uintptr(gwlStyle), borderless)

	monitor, _, _ := procMonitorFromWin.Call(hwnd, monitorNearest)
	if monitor == 0 {
		return errors.New("MonitorFromWindow returned zero")
	}
	info := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ret, _, _ := procGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ret == 0 {
		return errors.New("GetMonitorInfoW failed")
	}
	width := info.rcMonitor.right - info.rcMonitor.left
	height := info.rcMonitor.bottom - info.rcMonitor.top
	procSetWindowPos.Call(
		hwnd, 0,
		uintptr(info.rcMonitor.left), uintptr(info.rcMonitor.top),
		uintptr(width), uintptr(height),
		uintptr(swpFrameChanged|swpShowWindow),
	)
	procShowWindow.Call(hwnd, swMaximize)
	return nil
}

// exitFullscreen restores the title bar and returns to a centered window of the
// configured size.
func exitFullscreen(nativeWindow unsafe.Pointer, width, height int) error {
	if nativeWindow == nil {
		return errors.New("native window is nil")
	}
	hwnd := uintptr(nativeWindow)
	style, _, _ := procGetWindowLong.Call(hwnd, uintptr(gwlStyle))
	procSetWindowLong.Call(hwnd, uintptr(gwlStyle),
		style|uintptr(wsCaption|wsThickFrame|wsMinimizeBox|wsMaximizeBox|wsSystemMenu))
	procShowWindow.Call(hwnd, swRestore)

	left, top := int32(0), int32(0)
	if monitor, _, _ := procMonitorFromWin.Call(hwnd, monitorNearest); monitor != 0 {
		info := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
		if ret, _, _ := procGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ret != 0 {
			left = info.rcWork.left + (info.rcWork.right-info.rcWork.left-int32(width))/2
			top = info.rcWork.top + (info.rcWork.bottom-info.rcWork.top-int32(height))/2
		}
	}
	procSetWindowPos.Call(
		hwnd, 0,
		uintptr(left), uintptr(top),
		uintptr(width), uintptr(height),
		uintptr(swpFrameChanged|swpShowWindow),
	)
	return nil
}
