package converter

import (
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32DLL            = windows.NewLazySystemDLL("shell32.dll")
	procSHFileOperationW  = shell32DLL.NewProc("SHFileOperationW")
)

// shFileOpStructW matches Win32 SHFILEOPSTRUCTW on 64-bit Windows (no 32-bit packing gap).
type shFileOpStructW struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

const (
	foDelete          = 0x0003
	fofSilent         = 0x0004
	fofNoConfirmation = 0x0010
	fofAllowUndo      = 0x0040
	fofNoErrorUI      = 0x0400
)

// MoveToRecycleBin safely moves a file to the Windows Recycle Bin (FOF_ALLOWUNDO)
// instead of permanently deleting it from disk.
func MoveToRecycleBin(filePath string) error {
	abs, err := filepath.Abs(filePath)
	if err != nil {
		return err
	}
	// SHFileOperationW requires double-null-terminated UTF-16 string
	u16, err := syscall.UTF16FromString(abs)
	if err != nil {
		return err
	}
	u16 = append(u16, 0)

	op := shFileOpStructW{
		wFunc:  foDelete,
		pFrom:  &u16[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofNoErrorUI | fofSilent,
	}
	ret, _, _ := procSHFileOperationW.Call(uintptr(unsafe.Pointer(&op)))
	if ret != 0 {
		return fmt.Errorf("SHFileOperationW trả về mã %d", ret)
	}
	return nil
}

// ShouldAutoDeleteOriginal returns false for auxiliary extraction tasks (AI subtitles/transcripts, video cover thumbnail)
// so enabling "Delete original file" never deletes a source video when only extracting a subtitle or thumbnail.
func ShouldAutoDeleteOriginal(inputPath, outPath, target string) bool {
	if inputPath == "" || outPath == "" {
		return false
	}
	if strings.EqualFold(filepath.Clean(inputPath), filepath.Clean(outPath)) {
		return false
	}
	t := strings.ToLower(strings.TrimSpace(target))
	inExt := strings.ToLower(filepath.Ext(inputPath))
	// Never delete a video/audio file when extracting .srt, .txt, or cover image
	if t == "vid_cover" {
		return false
	}
	if (t == "srt" || t == "txt") && inExt != ".srt" && inExt != ".vtt" && inExt != ".ass" && inExt != ".ssa" && inExt != ".sub" &&
		inExt != ".docx" && inExt != ".doc" && inExt != ".rtf" && inExt != ".odt" && inExt != ".md" && inExt != ".html" && inExt != ".htm" {
		return false
	}
	return true
}
