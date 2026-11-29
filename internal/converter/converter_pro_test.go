//go:build pro

package converter

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProAdvancedImagePDFMarkdownAndSpreadsheet(t *testing.T) {
	tmp := t.TempDir()
	srcImg := image.NewNRGBA(image.Rect(0, 0, 240, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 240; x++ {
			srcImg.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 255), G: uint8(y * 2 % 255), B: 180, A: 255})
		}
	}

	png1 := filepath.Join(tmp, "img1.png")
	f, err := os.Create(png1)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, srcImg)
	_ = f.Close()
	png2 := filepath.Join(tmp, "img2.png")
	_ = os.WriteFile(png2, mustRead(t, png1), 0644)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	// PSD, AVIF, Embedded SVG, Rotate 90, Scale 50%
	psdOut, err := ConvertSingle(ctx, png1, "psd")
	if err != nil {
		t.Fatalf("PNG -> PSD failed: %v", err)
	}
	webpFromPSD, err := ConvertSingle(ctx, psdOut, "webp")
	if err != nil || fileSize(webpFromPSD) == 0 {
		t.Fatalf("PSD -> WebP failed: %v", err)
	}
	avifOut, err := ConvertSingle(ctx, png1, "avif")
	if err != nil || fileSize(avifOut) == 0 {
		t.Fatalf("PNG -> AVIF failed: %v", err)
	}
	svgOut, err := ConvertSingle(ctx, png1, "svg")
	if err != nil || fileSize(svgOut) == 0 {
		t.Fatalf("PNG -> Embedded SVG failed: %v", err)
	}
	rotOut, err := ConvertSingle(ctx, png1, "img_rot_right")
	if err != nil {
		t.Fatalf("Rotate right 90 failed: %v", err)
	}
	rotDecoded, err := DecodeImageFile(ctx, rotOut)
	if err != nil || rotDecoded.Bounds().Dx() != 120 || rotDecoded.Bounds().Dy() != 240 {
		t.Fatalf("expected rotated 120x240, got %v", rotDecoded.Bounds())
	}

	// Single & Multi-page PDF -> Images
	singlePDF, err := ConvertSingle(ctx, png1, "pdf")
	if err != nil {
		t.Fatalf("PNG -> PDF failed: %v", err)
	}
	if jpgPage, err := ConvertSingle(ctx, singlePDF, "pdf_to_jpg"); err != nil || fileSize(jpgPage) == 0 {
		t.Fatalf("1-page PDF -> JPG failed: %v", err)
	}
	mergedPDF, err := ConvertMergeImagesToPDF(ctx, []string{png1, png2})
	if err != nil {
		t.Fatalf("Merge PDF failed: %v", err)
	}
	pagesDir, err := ConvertSingle(ctx, mergedPDF, "pdf_to_png")
	if err != nil {
		t.Fatalf("2-page PDF -> PNG failed: %v", err)
	}
	if entries, err := os.ReadDir(pagesDir); err != nil || len(entries) != 2 {
		t.Fatalf("expected 2 page PNGs, got %d", len(entries))
	}

	// Markdown GFM -> HTML & CSV <-> XLSX pure Go
	mdPath := filepath.Join(tmp, "guide.md")
	_ = os.WriteFile(mdPath, []byte("# Kameleo Pro\n\n| Bản | Định dạng |\n|---|---|\n| Pro | 100+ |\n"), 0644)
	htmlOut, err := ConvertSingle(ctx, mdPath, "html")
	if err != nil || !strings.Contains(string(mustRead(t, htmlOut)), "<table>") {
		t.Fatalf("MD -> HTML GFM table failed: %v", err)
	}

	csvPath := filepath.Join(tmp, "data.csv")
	_ = os.WriteFile(csvPath, []byte("Phiên bản,Đặc điểm\r\nKameleo Pro,Hơn 100 định dạng & AI\r\n"), 0644)
	xlsxOut, err := ConvertSingle(ctx, csvPath, "xlsx")
	if err != nil || fileSize(xlsxOut) == 0 {
		t.Fatalf("CSV -> XLSX failed: %v", err)
	}
	csvBack, err := ConvertSingle(ctx, xlsxOut, "csv")
	if err != nil || !strings.Contains(string(mustRead(t, csvBack)), "Hơn 100 định dạng & AI") {
		t.Fatalf("XLSX -> CSV round-trip failed: %v", err)
	}
}
