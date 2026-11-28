package converter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	nameMu       sync.Mutex
	reservedPath = make(map[string]struct{})
)

// ReserveOutputPath returns a collision-free output path next to inputPath,
// automatically appending _1, _2, ... when a file already exists or is reserved
// by another concurrent worker in the same batch.
func ReserveOutputPath(inputPath, targetExt string) string {
	nameMu.Lock()
	defer nameMu.Unlock()

	ext := "." + strings.TrimPrefix(strings.ToLower(targetExt), ".")
	dir := filepath.Dir(inputPath)
	base := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
	inClean := strings.ToLower(filepath.Clean(inputPath))

	for i := 0; ; i++ {
		var candidate string
		if i == 0 {
			candidate = filepath.Join(dir, base+ext)
		} else {
			candidate = filepath.Join(dir, fmt.Sprintf("%s_%d%s", base, i, ext))
		}
		key := strings.ToLower(filepath.Clean(candidate))
		if key == inClean {
			continue
		}
		if _, busy := reservedPath[key]; busy {
			continue
		}
		if _, err := os.Stat(candidate); err == nil {
			continue
		}
		reservedPath[key] = struct{}{}
		return candidate
	}
}

// ReserveMergedPDFPath picks a collision-free output path for multi-image merged PDF.
func ReserveMergedPDFPath(firstInputPath string, count int) string {
	nameMu.Lock()
	defer nameMu.Unlock()

	dir := filepath.Dir(firstInputPath)
	base := strings.TrimSuffix(filepath.Base(firstInputPath), filepath.Ext(firstInputPath))
	suffix := "_merged"
	if count == 1 {
		suffix = ""
	}

	for i := 0; ; i++ {
		var candidate string
		if i == 0 {
			candidate = filepath.Join(dir, base+suffix+".pdf")
		} else {
			candidate = filepath.Join(dir, fmt.Sprintf("%s%s_%d.pdf", base, suffix, i))
		}
		key := strings.ToLower(filepath.Clean(candidate))
		if _, busy := reservedPath[key]; busy {
			continue
		}
		if _, err := os.Stat(candidate); err == nil {
			continue
		}
		reservedPath[key] = struct{}{}
		return candidate
	}
}

// ReleaseOutputPath removes a path from the active reservation map.
func ReleaseOutputPath(path string) {
	nameMu.Lock()
	defer nameMu.Unlock()
	delete(reservedPath, strings.ToLower(filepath.Clean(path)))
}
