package converter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"kameleo/internal/config"
)

var (
	nameMu       sync.Mutex
	reservedPath = make(map[string]struct{})
)

func resolveOutputDir(inputPath string) string {
	cfg := config.Load()
	if cfg.Defaults.OutputDirMode == "custom" && cfg.Defaults.CustomOutputDir != "" {
		custom := filepath.Clean(cfg.Defaults.CustomOutputDir)
		if err := os.MkdirAll(custom, 0755); err == nil {
			return custom
		}
	}
	return filepath.Dir(inputPath)
}

// ReserveOutputPath returns a collision-free output path in the configured output directory,
// automatically appending _1, _2, ... when a file already exists or is reserved.
func ReserveOutputPath(inputPath, targetExt string) string {
	return ReserveSuffixedOutputPath(inputPath, "", targetExt)
}

// ReserveSuffixedOutputPath returns a collision-free output path with an optional descriptive suffix.
func ReserveSuffixedOutputPath(inputPath, suffix, targetExt string) string {
	dir := resolveOutputDir(inputPath)
	return reserveInDir(dir, inputPath, suffix, targetExt)
}

// ReserveOutputPathInDir reserves a collision-free output path inside an explicit directory (useful for isolated tests).
func ReserveOutputPathInDir(dir, inputPath, suffix, targetExt string) string {
	return reserveInDir(dir, inputPath, suffix, targetExt)
}

func reserveInDir(dir, inputPath, suffix, targetExt string) string {
	nameMu.Lock()
	defer nameMu.Unlock()

	ext := "." + strings.TrimPrefix(strings.ToLower(targetExt), ".")
	base := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath)) + suffix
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
	suffix := "_merged"
	if count == 1 {
		suffix = ""
	}
	return ReserveSuffixedOutputPath(firstInputPath, suffix, "pdf")
}

// ReservePagesDir creates and reserves a collision-free directory (<base>_pages, <base>_pages_1, ...)
// for multi-page PDF or presentation slide image exports.
func ReservePagesDir(inputPath string) (string, error) {
	dir := resolveOutputDir(inputPath)

	nameMu.Lock()
	defer nameMu.Unlock()

	base := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath)) + "_pages"

	for i := 0; ; i++ {
		var candidate string
		if i == 0 {
			candidate = filepath.Join(dir, base)
		} else {
			candidate = filepath.Join(dir, fmt.Sprintf("%s_%d", base, i))
		}
		key := strings.ToLower(filepath.Clean(candidate))
		if _, busy := reservedPath[key]; busy {
			continue
		}
		if _, err := os.Stat(candidate); err == nil {
			continue
		}
		if err := os.MkdirAll(candidate, 0755); err != nil {
			return "", err
		}
		reservedPath[key] = struct{}{}
		return candidate, nil
	}
}

// ReleaseOutputPath removes a path from the active reservation map.
func ReleaseOutputPath(path string) {
	nameMu.Lock()
	defer nameMu.Unlock()
	delete(reservedPath, strings.ToLower(filepath.Clean(path)))
}
