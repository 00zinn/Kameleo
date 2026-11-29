package converter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kameleo/assets"
	"kameleo/internal/formats"
)

// ConvertSingle dispatches any of the 100+ supported input extensions, Quick Actions, and AI Speech-to-Text jobs.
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
	case formats.CatImage:
		switch target {
		case "jpg", "png", "webp", "avif", "ico", "tiff", "bmp", "tga", "gif", "psd", "svg", "pdf",
			"img_compress", "img_rot_left", "img_rot_right", "img_scale_50":
			return ConvertImage(ctx, absIn, target)
		}

	case formats.CatVideo:
		switch target {
		case "srt", "txt":
			return ConvertSpeechToText(ctx, absIn, target, assets.EnsureCachedIconPNG())
		case "mp4", "mkv", "webm", "mov", "avi", "wmv", "mpeg", "gif",
			"mp3", "wav", "flac", "m4a", "ogg", "aac", "opus",
			"vid_compress", "vid_cover", "vid_mute", "vid_720p":
			return ConvertMedia(ctx, absIn, target)
		}

	case formats.CatAudio:
		switch target {
		case "srt", "txt":
			return ConvertSpeechToText(ctx, absIn, target, assets.EnsureCachedIconPNG())
		case "mp3", "wav", "m4a", "flac", "ogg", "aac", "opus", "wma", "aiff", "ac3", "m4r", "aud_mp3_128":
			return ConvertMedia(ctx, absIn, target)
		}

	case formats.CatPDF:
		if target == "docx" {
			return ConvertPDFToDOCX(ctx, absIn)
		}
		if strings.HasPrefix(target, "pdf_to_") {
			imgExt := strings.TrimPrefix(target, "pdf_to_")
			return ConvertPDFToImages(ctx, absIn, imgExt)
		}
		if target == "png" || target == "jpg" || target == "webp" || target == "tiff" {
			return ConvertPDFToImages(ctx, absIn, target)
		}

	case formats.CatDocText:
		switch target {
		case "pdf", "docx", "txt", "html":
			return ConvertDocument(ctx, absIn, target)
		}

	case formats.CatDocSheet:
		switch target {
		case "pdf", "xlsx", "csv":
			return ConvertDocument(ctx, absIn, target)
		}

	case formats.CatDocSlide:
		switch target {
		case "pdf", "pptx", "pres_to_png", "pres_to_jpg":
			return ConvertDocument(ctx, absIn, target)
		}

	case formats.CatSubtitle:
		switch target {
		case "srt", "vtt", "ass", "sub_txt":
			return ConvertSubtitle(ctx, absIn, target)
		}
	}

	return "", fmt.Errorf("không hỗ trợ thao tác '%s' cho tệp %s", target, spec.Ext)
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
