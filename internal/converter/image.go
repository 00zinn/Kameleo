package converter

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/bmp"
	"golang.org/x/image/webp"
)

// DecodeImageFile decodes .png, .jpg, .jpeg, .bmp, .ico, .webp, and .heic into an image.Image,
// applying EXIF auto-orientation and falling back seamlessly to FFmpeg or Windows WIC when needed.
func DecodeImageFile(ctx context.Context, inputPath string) (image.Image, error) {
	ext := strings.ToLower(filepath.Ext(inputPath))
	raw, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, fmt.Errorf("không thể đọc tệp ảnh: %w", err)
	}

	switch ext {
	case ".jpg", ".jpeg":
		img, err := jpeg.Decode(bytes.NewReader(raw))
		if err == nil {
			orient := ReadJPEGExifOrientation(raw)
			return ApplyExifOrientation(img, orient), nil
		}
		return decodeViaFFmpegPipe(ctx, inputPath)

	case ".png":
		if img, err := png.Decode(bytes.NewReader(raw)); err == nil {
			return img, nil
		}
		return decodeViaFFmpegPipe(ctx, inputPath)

	case ".bmp":
		if img, err := bmp.Decode(bytes.NewReader(raw)); err == nil {
			return img, nil
		}
		return decodeViaFFmpegPipe(ctx, inputPath)

	case ".webp":
		if img, err := webp.Decode(bytes.NewReader(raw)); err == nil {
			return img, nil
		}
		return decodeViaFFmpegPipe(ctx, inputPath)

	case ".ico":
		if img, err := DecodeICO(raw); err == nil {
			return img, nil
		}
		return decodeViaFFmpegPipe(ctx, inputPath)

	case ".heic":
		if img, err := decodeViaFFmpegPipe(ctx, inputPath); err == nil {
			return img, nil
		}
		return decodeViaWinRTWIC(ctx, inputPath)

	default:
		if img, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
			return img, nil
		}
		return decodeViaFFmpegPipe(ctx, inputPath)
	}
}

func decodeViaFFmpegPipe(ctx context.Context, inputPath string) (image.Image, error) {
	ffmpegPath, err := FindFFmpeg()
	if err != nil {
		return nil, err
	}
	var stdout, stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error",
		"-i", inputPath,
		"-frames:v", "1",
		"-f", "image2pipe",
		"-vcodec", "png",
		"pipe:1",
	)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("FFmpeg giải mã ảnh thất bại: %s (%v)", strings.TrimSpace(stderr.String()), err)
	}
	return png.Decode(&stdout)
}

// decodeViaWinRTWIC decodes multi-tile HEIC images via Windows Imaging Component / WinRT BitmapDecoder.
func decodeViaWinRTWIC(ctx context.Context, inputPath string) (image.Image, error) {
	tmpPNG, err := os.CreateTemp("", "kameleo_heic_*.png")
	if err != nil {
		return nil, err
	}
	tmpPath := tmpPNG.Name()
	_ = tmpPNG.Close()
	defer os.Remove(tmpPath)

	psScript := `
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$asTaskGeneric = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`1" + `' })[0]
function Await($WinRtTask, $ResultType) {
    $asTask = $asTaskGeneric.MakeGenericMethod($ResultType)
    $netTask = $asTask.Invoke($null, @($WinRtTask))
    $netTask.Wait(-1) | Out-Null
    $netTask.Result
}
[Windows.Storage.StorageFile,Windows.Storage,ContentType=WindowsRuntime] | Out-Null
[Windows.Graphics.Imaging.BitmapDecoder,Windows.Graphics.Imaging,ContentType=WindowsRuntime] | Out-Null
[Windows.Graphics.Imaging.BitmapEncoder,Windows.Graphics.Imaging,ContentType=WindowsRuntime] | Out-Null
[Windows.Graphics.Imaging.SoftwareBitmap,Windows.Graphics.Imaging,ContentType=WindowsRuntime] | Out-Null

$inFile = Await ([Windows.Storage.StorageFile]::GetFileFromPathAsync($env:KAMELEO_IN)) ([Windows.Storage.StorageFile])
$inStream = Await ($inFile.OpenAsync([Windows.Storage.FileAccessMode]::Read)) ([Windows.Storage.Streams.IRandomAccessStream])
$decoder = Await ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($inStream)) ([Windows.Graphics.Imaging.BitmapDecoder])
$bitmap = Await ($decoder.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])

$outFolder = Await ([Windows.Storage.StorageFolder]::GetFolderFromPathAsync([System.IO.Path]::GetDirectoryName($env:KAMELEO_OUT))) ([Windows.Storage.StorageFolder])
$outFile = Await ($outFolder.CreateFileAsync([System.IO.Path]::GetFileName($env:KAMELEO_OUT), [Windows.Storage.CreationCollisionOption]::ReplaceExisting)) ([Windows.Storage.StorageFile])
$outStream = Await ($outFile.OpenAsync([Windows.Storage.FileAccessMode]::ReadWrite)) ([Windows.Storage.Streams.IRandomAccessStream])
$encoder = Await ([Windows.Graphics.Imaging.BitmapEncoder]::CreateAsync([Windows.Graphics.Imaging.BitmapEncoder]::PngEncoderId, $outStream)) ([Windows.Graphics.Imaging.BitmapEncoder])
$encoder.SetSoftwareBitmap($bitmap)
$asAction = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction' })[0]
$asAction.Invoke($null, @($encoder.FlushAsync())).Wait(-1) | Out-Null
$outStream.Dispose()
$inStream.Dispose()
`
	var stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", psScript)
	cmd.Env = append(os.Environ(), "KAMELEO_IN="+inputPath, "KAMELEO_OUT="+tmpPath)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("không thể đọc tệp HEIC (cần cài HEIF Image Extensions từ Microsoft Store nếu ảnh dùng chuẩn nén đặc biệt): %s", strings.TrimSpace(stderr.String()))
	}
	f, err := os.Open(tmpPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

func flattenOntoWhite(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	return dst
}

// ConvertImage converts a single image to png, jpg, webp, bmp, ico, or single-file pdf (Max Quality).
func ConvertImage(ctx context.Context, inputPath, target string) (string, error) {
	if target == "pdf" {
		outPath := ReserveOutputPath(inputPath, "pdf")
		if err := RenderImagesToPDF(ctx, []string{inputPath}, outPath); err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		return outPath, nil
	}

	img, err := DecodeImageFile(ctx, inputPath)
	if err != nil {
		return "", err
	}

	outPath := ReserveOutputPath(inputPath, target)
	cleanup := func() {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
	}

	switch target {
	case "png":
		f, err := os.Create(outPath)
		if err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		err = enc.Encode(f, img)
		_ = f.Close()
		if err != nil {
			cleanup()
			return "", err
		}
		return outPath, nil

	case "jpg":
		f, err := os.Create(outPath)
		if err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		flat := flattenOntoWhite(img)
		err = jpeg.Encode(f, flat, &jpeg.Options{Quality: 95})
		_ = f.Close()
		if err != nil {
			cleanup()
			return "", err
		}
		return outPath, nil

	case "bmp":
		f, err := os.Create(outPath)
		if err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		err = bmp.Encode(f, img)
		_ = f.Close()
		if err != nil {
			cleanup()
			return "", err
		}
		return outPath, nil

	case "ico":
		f, err := os.Create(outPath)
		if err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		err = EncodeMultiICO(f, img, StandardIconSizes)
		_ = f.Close()
		if err != nil {
			cleanup()
			return "", err
		}
		return outPath, nil

	case "webp":
		ffmpegPath, err := FindFFmpeg()
		if err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		var pngBuf bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&pngBuf, img); err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		var stderr bytes.Buffer
		cmd := HiddenCommandContext(ctx, ffmpegPath,
			"-hide_banner", "-loglevel", "error", "-y",
			"-f", "png_pipe", "-i", "pipe:0",
			"-c:v", "libwebp",
			"-quality", "95",
			"-compression_level", "6",
			outPath,
		)
		cmd.Stdin = &pngBuf
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			cleanup()
			return "", fmt.Errorf("lỗi xuất WebP: %s", strings.TrimSpace(stderr.String()))
		}
		return outPath, nil

	default:
		ReleaseOutputPath(outPath)
		return "", fmt.Errorf("định dạng ảnh đích không hỗ trợ: %s", target)
	}
}

// RenderImagesToPDF writes one or more images into a PDF where each page matches the exact original pixel dimensions.
func RenderImagesToPDF(ctx context.Context, inputPaths []string, outPath string) error {
	if len(inputPaths) == 0 {
		return fmt.Errorf("không có tệp ảnh nào để xuất PDF")
	}

	sorted := append([]string(nil), inputPaths...)
	if len(sorted) > 1 {
		sort.Slice(sorted, func(i, j int) bool {
			return strings.ToLower(sorted[i]) < strings.ToLower(sorted[j])
		})
	}

	pdf := fpdf.New("P", "pt", "A4", "")
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)

	for idx, p := range sorted {
		img, err := DecodeImageFile(ctx, p)
		if err != nil {
			return fmt.Errorf("lỗi đọc ảnh %s: %w", filepath.Base(p), err)
		}
		b := img.Bounds()
		wPx, hPx := b.Dx(), b.Dy()
		if wPx <= 0 || hPx <= 0 {
			return fmt.Errorf("kích thước ảnh không hợp lệ: %s", filepath.Base(p))
		}

		// Preserve 100% original resolution in points (96 DPI -> 72 pt/in = 0.75 pt/px)
		ptW := float64(wPx) * 0.75
		ptH := float64(hPx) * 0.75

		ori := "P"
		sz := fpdf.SizeType{Wd: ptW, Ht: ptH}
		if ptW > ptH {
			ori = "L"
			sz = fpdf.SizeType{Wd: ptH, Ht: ptW}
		}
		pdf.AddPageFormat(ori, sz)
		pageW, pageH := pdf.GetPageSize()

		ext := strings.ToLower(filepath.Ext(p))
		var imgBuf bytes.Buffer
		imgType := "JPG"
		if ext == ".png" || ext == ".ico" {
			// Keep crisp lossless vector-like edges for PNG/ICO flattened onto white page
			flat := flattenOntoWhite(img)
			if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&imgBuf, flat); err != nil {
				return err
			}
			imgType = "PNG"
		} else {
			flat := flattenOntoWhite(img)
			if err := jpeg.Encode(&imgBuf, flat, &jpeg.Options{Quality: 95}); err != nil {
				return err
			}
			imgType = "JPG"
		}

		imgName := fmt.Sprintf("img_%d", idx)
		opts := fpdf.ImageOptions{ImageType: imgType, ReadDpi: false}
		pdf.RegisterImageOptionsReader(imgName, opts, &imgBuf)
		pdf.ImageOptions(imgName, 0, 0, pageW, pageH, false, opts, 0, "")
	}

	if err := pdf.OutputFileAndClose(outPath); err != nil {
		_ = os.Remove(outPath)
		return fmt.Errorf("không thể ghi tệp PDF: %w", err)
	}
	return nil
}
