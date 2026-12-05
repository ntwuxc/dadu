//go:build windows && 386

package host

import (
	"syscall"
	"unsafe"
)

var (
	user32Dialog    = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW = user32Dialog.NewProc("MessageBoxW")
)

const mbOKIconError = 0x00000000 | 0x00000010

// ShowError displays a blocking native error dialog so double-click launches
// never fail silently when configuration is missing.
func ShowError(title, message string) {
	titlePtr, _ := syscall.UTF16PtrFromString(title)
	messagePtr, _ := syscall.UTF16PtrFromString(message)
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(messagePtr)), uintptr(unsafe.Pointer(titlePtr)), mbOKIconError)
}

// Native open/save dialogs via comdlg32. Layout below matches the 32-bit
// OPENFILENAMEW structure (all pointers are 4 bytes on 386).
type openFileName struct {
	structSize      uint32
	owner           uintptr
	instance        uintptr
	filter          *uint16
	customFilter    *uint16
	maxCustomFilter uint32
	filterIndex     uint32
	file            *uint16
	maxFile         uint32
	fileTitle       *uint16
	maxFileTitle    uint32
	initialDir      *uint16
	title           *uint16
	flags           uint32
	fileOffset      uint16
	fileExtension   uint16
	defExt          *uint16
	custData        uintptr
	hook            uintptr
	templateName    *uint16
	reserved        uintptr
	flagsEx         uint32
}

var (
	comdlg32            = syscall.NewLazyDLL("comdlg32.dll")
	procGetOpenFileName = comdlg32.NewProc("GetOpenFileNameW")
	procGetSaveFileName = comdlg32.NewProc("GetSaveFileNameW")
)

const daduFilter = "dadu 课程文件 (*.dadu)\x00*.dadu\x00所有文件 (*.*)\x00*.*\x00\x00"

func pickOpenPath() (string, error) {
	buffer := make([]uint16, 1024)
	title, _ := syscall.UTF16PtrFromString("打开课程")
	filter, _ := syscall.UTF16PtrFromString(daduFilter)
	ofn := openFileName{
		structSize:  uint32(unsafe.Sizeof(openFileName{})),
		filter:      filter,
		filterIndex: 1,
		file:        &buffer[0],
		maxFile:     uint32(len(buffer)),
		title:       title,
		flags:       0x00080000 | 0x00001000, // OFN_FILEMUSTEXIST | OFN_NOCHANGEDIR
	}
	ret, _, _ := procGetOpenFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return "", nil // user cancelled
	}
	return syscall.UTF16ToString(buffer), nil
}

func pickSavePath(suggested string) (string, error) {
	buffer := make([]uint16, 1024)
	for i, c := range suggested {
		if i >= len(buffer)-1 {
			break
		}
		buffer[i] = uint16(c)
	}
	title, _ := syscall.UTF16PtrFromString("保存课程")
	filter, _ := syscall.UTF16PtrFromString(daduFilter)
	defExt, _ := syscall.UTF16PtrFromString("dadu")
	ofn := openFileName{
		structSize:  uint32(unsafe.Sizeof(openFileName{})),
		filter:      filter,
		filterIndex: 1,
		file:        &buffer[0],
		maxFile:     uint32(len(buffer)),
		title:       title,
		defExt:      defExt,
		flags:       0x00000002 | 0x00001000, // OFN_OVERWRITEPROMPT | OFN_NOCHANGEDIR
	}
	ret, _, _ := procGetSaveFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return "", nil // user cancelled
	}
	return syscall.UTF16ToString(buffer), nil
}
