package converter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"kameleo/internal/formats"
)

// ConvertSingle dispatches a single input file conversion to the appropriate engine.
func ConvertSingle(ctx context.Context, inputPath, rawTarget string) (string, error) {
	absIn, err := filepath.Abs(inputPath)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(absIn)
	if err != nil || st.IsDir() {
		return "", fmt.Errorf("không tìm thấy tệp đầu vào: %s", filepath.Base(inputPath))
	}

	spec, ok := formats.LookupExt(absIn)
	if !ok {
		return "", fmt.Errorf("định dạng tệp đầu vào chưa hỗ trợ: %s", filepath.Ext(absIn))
	}

	target := formats.NormalizeTarget(rawTarget)
	if target == "pdf_merge" {
		target = "pdf"
	}

	switch spec.Category {
	case formats.CatVideo:
		switch target {
		case "mp4", "mp3", "wav", "gif":
			return ConvertMedia(ctx, absIn, target)
		}
	case formats.CatAudio:
		switch target {
		case "mp3", "wav", "flac", "m4a", "ogg":
			return ConvertMedia(ctx, absIn, target)
		}
	case formats.CatImage:
		switch target {
		case "png", "jpg", "webp", "bmp", "ico", "pdf":
			return ConvertImage(ctx, absIn, target)
		}
	case formats.CatDocument:
		if target == "pdf" {
			return ConvertDocumentToPDF(ctx, absIn)
		}
	}

	return "", fmt.Errorf("không hỗ trợ chuyển từ %s sang %s", spec.Ext, target)
}

// ConvertMergeImagesToPDF merges multiple image paths into one multi-page PDF at full resolution.
func ConvertMergeImagesToPDF(ctx context.Context, inputPaths []string) (string, error) {
	if len(inputPaths) == 0 {
		return "", fmt.Errorf("không có ảnh nào được chọn")
	}
	absList := make([]string, 0, len(inputPaths))
	for _, p := range inputPaths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", err
		}
		absList = append(absList, abs)
	}
	outPath := ReserveMergedPDFPath(absList[0], len(absList))
	if err := RenderImagesToPDF(ctx, absList, outPath); err != nil {
		ReleaseOutputPath(outPath)
		return "", err
	}
	return outPath, nil
}
