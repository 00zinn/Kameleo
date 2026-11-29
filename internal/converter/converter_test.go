package converter

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kameleo/internal/config"
)

func TestReserveOutputPathAndSuffixCollision(t *testing.T) {
	tmp := t.TempDir()
	inFile := filepath.Join(tmp, "sample.mkv")
	if err := os.WriteFile(inFile, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	p0 := ReserveOutputPath(inFile, "mp4")
	defer ReleaseOutputPath(p0)
	if filepath.Base(p0) != "sample.mp4" {
		t.Fatalf("expected sample.mp4, got %s", filepath.Base(p0))
	}

	p1 := ReserveOutputPath(inFile, "mp4")
	defer ReleaseOutputPath(p1)
	if filepath.Base(p1) != "sample_1.mp4" {
		t.Fatalf("expected sample_1.mp4, got %s", filepath.Base(p1))
	}

	ps0 := ReserveSuffixedOutputPath(inFile, "_compressed", "mp4")
	defer ReleaseOutputPath(ps0)
	if filepath.Base(ps0) != "sample_compressed.mp4" {
		t.Fatalf("expected sample_compressed.mp4, got %s", filepath.Base(ps0))
	}
}

func TestCoreLiteImagePDFSubtitleAndWhisperProse(t *testing.T) {
	tmp := t.TempDir()
	srcImg := image.NewNRGBA(image.Rect(0, 0, 200, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 200; x++ {
			srcImg.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 255), G: uint8(y * 2 % 255), B: 160, A: 255})
		}
	}

	png1 := filepath.Join(tmp, "lite1.png")
	f, err := os.Create(png1)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, srcImg)
	_ = f.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Test Lite-compatible image & FFmpeg WebP fallback directly
	webpViaFF, err := convertImageToWebPViaFFmpeg(ctx, png1, 80, "_ff")
	if err != nil || fileSize(webpViaFF) == 0 {
		t.Fatalf("Lite FFmpeg WebP fallback failed: %v", err)
	}

	jpgOut, err := ConvertSingle(ctx, png1, "jpg")
	if err != nil || fileSize(jpgOut) == 0 {
		t.Fatalf("PNG -> JPG failed: %v", err)
	}

	icoOut, err := ConvertSingle(ctx, png1, "ico")
	if err != nil || fileSize(icoOut) == 0 {
		t.Fatalf("PNG -> ICO failed: %v", err)
	}

	mergedPDF, err := ConvertMergeImagesToPDF(ctx, []string{png1, jpgOut})
	if err != nil || !bytes.HasPrefix(mustRead(t, mergedPDF), []byte("%PDF-")) {
		t.Fatalf("ConvertMergeImagesToPDF failed: %v", err)
	}

	// Verify PDF -> Word (.docx) conversion when MS Word or LibreOffice is available on host
	if hasCOMProgID("Word.Application") {
		docxFromPDF, err := ConvertSingle(ctx, mergedPDF, "docx")
		if err != nil || fileSize(docxFromPDF) == 0 {
			t.Fatalf("PDF -> DOCX failed: %v", err)
		}
		// Valid .docx is a PKZIP OOXML archive starting with "PK"
		if !bytes.HasPrefix(mustRead(t, docxFromPDF), []byte("PK")) {
			t.Fatalf("generated .docx is not a valid OOXML ZIP container")
		}
	}

	// Subtitle round-trip + dialogue-only TXT
	srtPath := filepath.Join(tmp, "movie.srt")
	srtContent := "1\r\n00:00:01,000 --> 00:00:03,500\r\nXin chào <i>Kameleo</i>!\r\n\r\n2\r\n00:00:04,000 --> 00:00:06,000\r\nPhiên bản Lite và Pro.\r\n"
	_ = os.WriteFile(srtPath, []byte(srtContent), 0644)

	vttPath, err := ConvertSingle(ctx, srtPath, "vtt")
	if err != nil || !strings.Contains(string(mustRead(t, vttPath)), "WEBVTT") {
		t.Fatalf("SRT -> VTT failed: %v", err)
	}
	assPath, err := ConvertSingle(ctx, vttPath, "ass")
	if err != nil || !strings.Contains(string(mustRead(t, assPath)), "[Events]") {
		t.Fatalf("VTT -> ASS failed: %v", err)
	}
	txtSubPath, err := ConvertSingle(ctx, assPath, "sub_txt")
	if err != nil || !strings.Contains(string(mustRead(t, txtSubPath)), "Xin chào Kameleo!") {
		t.Fatalf("ASS -> sub_txt failed: %v", err)
	}

	// Verify continuous UTF-8 prose post-processing for Whisper -otxt -nt
	fragmented := " [BLANK_AUDIO] \n  Xin chào   các bạn \n hôm nay chúng ta  \n tìm hiểu về   Kameleo Pro . \n [silence] \n"
	prose := postProcessTranscript(fragmented, "txt")
	want := "Xin chào các bạn hôm nay chúng ta tìm hiểu về Kameleo Pro.\r\n"
	if prose != want {
		t.Fatalf("expected seamless UTF-8 prose %q, got %q", want, prose)
	}

	// Verify friendly Vietnamese error message for permission-locked PDFs (both straight ' and curly ’)
	comLockedErr1 := errors.New("MS Word lỗi: Sorry, the author of this file has set permissions that don't allow the content to be re-used in other applications.")
	comLockedErr2 := errors.New("Exception calling Open: author has set permissions that don’t allow the content to be re-used.")
	const wantLockedMsg = "Tệp PDF này bị tác giả khóa quyền sao chép/chỉnh sửa, không thể chuyển sang Word."
	if got := formatPDFToDOCXError(comLockedErr1, nil).Error(); got != wantLockedMsg {
		t.Fatalf("unexpected locked PDF error (1): %q", got)
	}
	if got := formatPDFToDOCXError(comLockedErr2, errors.New("LibreOffice failed")).Error(); got != wantLockedMsg {
		t.Fatalf("unexpected locked PDF error (2): %q", got)
	}

	// Verify Custom Preset execution (--preset) & Auto-Delete safety guard
	cfgPath := config.ConfigPath()
	origCfg, hadCfg := os.ReadFile(cfgPath)
	defer func() {
		if hadCfg == nil {
			_ = os.WriteFile(cfgPath, origCfg, 0644)
		} else {
			_ = os.Remove(cfgPath)
		}
	}()

	testCfg := config.DefaultConfig()
	testCfg.Presets = []config.CustomPreset{
		{
			Name:         "Ảnh WebP Thu Nhỏ 100px",
			Category:     "image",
			Format:       "webp",
			ImageQuality: 80,
			MaxWidth:     100,
			Rotate:       90,
		},
	}
	if err := config.Save(testCfg); err != nil {
		t.Fatalf("save test config failed: %v", err)
	}

	presetOut, err := ConvertWithPreset(ctx, png1, "Ảnh WebP Thu Nhỏ 100px")
	if err != nil || fileSize(presetOut) == 0 {
		t.Fatalf("ConvertWithPreset failed: %v", err)
	}
	presetImg, err := DecodeImageFile(ctx, presetOut)
	if err != nil || presetImg.Bounds().Dx() != 100 {
		t.Fatalf("expected preset output width 100px, got %v (err=%v)", presetImg.Bounds(), err)
	}

	if ShouldAutoDeleteOriginal("D:\\a.mp4", "D:\\a.srt", "srt") {
		t.Fatalf("ShouldAutoDeleteOriginal must NOT delete video when extracting SRT")
	}
	if ShouldAutoDeleteOriginal("D:\\a.mp4", "D:\\a_cover.jpg", "vid_cover") {
		t.Fatalf("ShouldAutoDeleteOriginal must NOT delete video when extracting cover image")
	}
	if !ShouldAutoDeleteOriginal("D:\\a.mkv", "D:\\a.mp4", "mp4") {
		t.Fatalf("ShouldAutoDeleteOriginal expected true for MKV -> MP4")
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fileSize(p string) int64 {
	st, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return st.Size()
}
