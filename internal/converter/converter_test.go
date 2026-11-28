package converter

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReserveOutputPathCollision(t *testing.T) {
	tmp := t.TempDir()
	inFile := filepath.Join(tmp, "sample.mkv")
	if err := os.WriteFile(inFile, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	// First output -> sample.mp4
	p0 := ReserveOutputPath(inFile, "mp4")
	defer ReleaseOutputPath(p0)
	if filepath.Base(p0) != "sample.mp4" {
		t.Fatalf("expected sample.mp4, got %s", filepath.Base(p0))
	}

	// Second concurrent reservation while sample.mp4 is reserved -> sample_1.mp4
	p1 := ReserveOutputPath(inFile, "mp4")
	defer ReleaseOutputPath(p1)
	if filepath.Base(p1) != "sample_1.mp4" {
		t.Fatalf("expected sample_1.mp4, got %s", filepath.Base(p1))
	}

	// Create sample_2.mp4 on disk, next should skip to sample_3.mp4 after sample_2 is seen
	if err := os.WriteFile(filepath.Join(tmp, "sample_2.mp4"), []byte("y"), 0644); err != nil {
		t.Fatal(err)
	}
	p3 := ReserveOutputPath(inFile, "mp4")
	defer ReleaseOutputPath(p3)
	if filepath.Base(p3) != "sample_3.mp4" {
		t.Fatalf("expected sample_3.mp4, got %s", filepath.Base(p3))
	}
}

func TestICORoundTripAndImageConversions(t *testing.T) {
	tmp := t.TempDir()
	srcImg := image.NewNRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			srcImg.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 255), G: uint8(y % 255), B: 160, A: 255})
		}
	}

	pngPath := filepath.Join(tmp, "hero.png")
	f, err := os.Create(pngPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, srcImg); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// PNG -> ICO -> BMP -> JPG -> PDF
	icoPath, err := ConvertImage(ctx, pngPath, "ico")
	if err != nil {
		t.Fatalf("PNG -> ICO failed: %v", err)
	}
	rawICO, err := os.ReadFile(icoPath)
	if err != nil {
		t.Fatal(err)
	}
	decodedICO, err := DecodeICO(rawICO)
	if err != nil {
		t.Fatalf("DecodeICO failed: %v", err)
	}
	if decodedICO.Bounds().Dx() != 256 || decodedICO.Bounds().Dy() != 256 {
		t.Fatalf("expected 256x256 top ICO frame, got %v", decodedICO.Bounds())
	}

	jpgPath, err := ConvertImage(ctx, pngPath, "jpg")
	if err != nil {
		t.Fatalf("PNG -> JPG failed: %v", err)
	}
	bmpPath, err := ConvertImage(ctx, jpgPath, "bmp")
	if err != nil {
		t.Fatalf("JPG -> BMP failed: %v", err)
	}
	pdfSingle, err := ConvertImage(ctx, bmpPath, "pdf")
	if err != nil {
		t.Fatalf("BMP -> PDF failed: %v", err)
	}
	if st, err := os.Stat(pdfSingle); err != nil || st.Size() < 500 {
		t.Fatalf("invalid single PDF output: %v", err)
	}

	// Multi-image merged PDF
	mergedPath, err := ConvertMergeImagesToPDF(ctx, []string{pngPath, jpgPath})
	if err != nil {
		t.Fatalf("ConvertMergeImagesToPDF failed: %v", err)
	}
	pdfBytes, err := os.ReadFile(mergedPath)
	if err != nil || !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatalf("invalid merged PDF file")
	}
}
