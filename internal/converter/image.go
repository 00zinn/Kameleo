package converter

import (
	"bytes"
	"context"
	"encoding/base64"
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
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"

	"kameleo/internal/config"
	"kameleo/internal/formats"
)

// DecodeImageFile decodes 40+ image formats (standard raster, RAW, PSD, SVG, AVIF, HEIC, EXR, HDR, TGA, DDS, etc.)
// into a standard Go image.Image, leveraging pure Go fast paths first and ImageMagick Q16-HDRI / FFmpeg as needed.
func DecodeImageFile(ctx context.Context, inputPath string) (image.Image, error) {
	ext := strings.ToLower(filepath.Ext(inputPath))

	switch ext {
	case ".jpg", ".jpeg", ".jfif":
		if raw, err := os.ReadFile(inputPath); err == nil {
			if img, err := jpeg.Decode(bytes.NewReader(raw)); err == nil {
				return ApplyExifOrientation(img, ReadJPEGExifOrientation(raw)), nil
			}
		}
	case ".png":
		if raw, err := os.ReadFile(inputPath); err == nil {
			if img, err := png.Decode(bytes.NewReader(raw)); err == nil {
				return img, nil
			}
		}
	case ".bmp":
		if raw, err := os.ReadFile(inputPath); err == nil {
			if img, err := bmp.Decode(bytes.NewReader(raw)); err == nil {
				return img, nil
			}
		}
	case ".webp":
		if raw, err := os.ReadFile(inputPath); err == nil {
			if img, err := webp.Decode(bytes.NewReader(raw)); err == nil {
				return img, nil
			}
		}
	case ".ico":
		if raw, err := os.ReadFile(inputPath); err == nil {
			if img, err := DecodeICO(raw); err == nil {
				return img, nil
			}
		}
	}

	// Primary advanced decoder: ImageMagick Q16-HDRI Portable (handles RAW, PSD[0], SVG, AVIF, HEIC, EXR, HDR, TIFF, TGA, DDS...)
	if img, err := decodeViaMagickPipe(ctx, inputPath); err == nil {
		return img, nil
	}
	if img, err := decodeViaFFmpegPipe(ctx, inputPath); err == nil {
		return img, nil
	}
	if ext == ".heic" || ext == ".heif" {
		return decodeViaWinRTWIC(ctx, inputPath)
	}
	return nil, fmt.Errorf("không thể giải mã tệp ảnh %s", filepath.Base(inputPath))
}

func magickSingleFrameInput(inputPath string) string {
	ext := strings.ToLower(filepath.Ext(inputPath))
	switch ext {
	case ".psd", ".tiff", ".tif", ".ico", ".cur", ".gif":
		// Layer/frame [0] in PSD/TIFF/ICO/GIF represents the merged composite master frame
		return inputPath + "[0]"
	}
	return inputPath
}

func decodeViaMagickPipe(ctx context.Context, inputPath string) (image.Image, error) {
	ext := strings.ToLower(filepath.Ext(inputPath))
	args := []string{}
	if ext == ".svg" {
		args = append(args, "-density", "300", "-background", "none")
	}
	args = append(args, magickSingleFrameInput(inputPath), "-auto-orient")
	if ext == ".exr" || ext == ".hdr" {
		args = append(args, "-colorspace", "sRGB")
	}
	args = append(args, "png:-")

	cmd, err := HiddenMagickCommand(ctx, args...)
	if err != nil {
		return nil, err
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ImageMagick decode lỗi: %s (%v)", strings.TrimSpace(stderr.String()), err)
	}
	return png.Decode(&stdout)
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

func decodeViaWinRTWIC(ctx context.Context, inputPath string) (image.Image, error) {
	tmpPNG, err := os.CreateTemp("", "kameleo_wic_*.png")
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
$decoder = Await ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($inStream)) ([Windows.Storage.Streams.IRandomAccessStream])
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
		return nil, fmt.Errorf("không thể giải mã ảnh HEIC: %s", strings.TrimSpace(stderr.String()))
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

// ConvertImage handles all 40+ image format conversions, embedded SVG export, single-image PDF, and image Quick Actions.
func ConvertImage(ctx context.Context, inputPath, target string) (string, error) {
	switch target {
	case "pdf":
		outPath := ReserveOutputPath(inputPath, "pdf")
		if err := RenderImagesToPDF(ctx, []string{inputPath}, outPath); err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		return outPath, nil

	case "ico":
		img, err := DecodeImageFile(ctx, inputPath)
		if err != nil {
			return "", err
		}
		outPath := ReserveOutputPath(inputPath, "ico")
		f, err := os.Create(outPath)
		if err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		err = EncodeMultiICO(f, img, StandardIconSizes)
		_ = f.Close()
		if err != nil {
			_ = os.Remove(outPath)
			ReleaseOutputPath(outPath)
			return "", err
		}
		return outPath, nil

	case "svg":
		return convertImageToEmbeddedSVG(ctx, inputPath)

	case "img_compress":
		return compressImageSmart(ctx, inputPath)

	case "img_rot_left":
		return transformImageMagick(ctx, inputPath, "_rotLeft90", "-rotate", "-90")

	case "img_rot_right":
		return transformImageMagick(ctx, inputPath, "_rot90", "-rotate", "90")

	case "img_scale_50":
		return transformImageMagick(ctx, inputPath, "_50pct", "-resize", "50%")
	}

	// Fast pure-Go / FFmpeg path for common targets (works in BOTH Lite without magick.exe and Pro!)
	defs := config.Load().Defaults
	inExt := strings.ToLower(filepath.Ext(inputPath))
	isLiteCompatibleIn := inExt == ".png" || inExt == ".jpg" || inExt == ".jpeg" || inExt == ".jfif" || inExt == ".bmp" || inExt == ".ico" || inExt == ".webp" || inExt == ".heic" || inExt == ".heif"
	if isLiteCompatibleIn && (target == "png" || target == "jpg" || target == "bmp") {
		if img, err := DecodeImageFile(ctx, inputPath); err == nil {
			img = resizeMaxWidthPureGo(img, defs.ImageMaxWidth)
			outPath := ReserveOutputPath(inputPath, target)
			if err := writePureGoImageWithQuality(img, outPath, target, defs.ImageQuality); err == nil {
				return outPath, nil
			}
			_ = os.Remove(outPath)
			ReleaseOutputPath(outPath)
		}
	}
	if target == "webp" {
		if _, magickErr := FindMagick(); magickErr != nil {
			return convertImageToWebPViaFFmpegOpts(ctx, inputPath, defs.ImageQuality, defs.ImageMaxWidth, 0, "")
		}
	}

	// General ImageMagick Q16-HDRI conversion (Pro: AVIF, WebP, TIFF, TGA, GIF, PSD, PNG, JPG, BMP from RAW/PSD/SVG/EXR/etc.)
	return convertViaMagick(ctx, inputPath, target)
}

func resizeMaxWidthPureGo(src image.Image, maxWidth int) image.Image {
	if maxWidth <= 0 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxWidth || w <= 0 || h <= 0 {
		return src
	}
	newH := (h*maxWidth + w/2) / w
	if newH < 1 {
		newH = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, maxWidth, newH))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

func rotateClockwisePureGo(src image.Image, degrees int) image.Image {
	switch ((degrees % 360) + 360) % 360 {
	case 90:
		return ApplyExifOrientation(src, 6)
	case 180:
		return ApplyExifOrientation(src, 3)
	case 270:
		return ApplyExifOrientation(src, 8)
	default:
		return src
	}
}

func convertImageToWebPViaFFmpeg(ctx context.Context, inputPath string, quality int, suffix string) (string, error) {
	return convertImageToWebPViaFFmpegOpts(ctx, inputPath, quality, 0, 0, suffix)
}

func convertImageToWebPViaFFmpegOpts(ctx context.Context, inputPath string, quality, maxWidth, rotateDeg int, suffix string) (string, error) {
	img, err := DecodeImageFile(ctx, inputPath)
	if err != nil {
		return "", err
	}
	if rotateDeg != 0 {
		img = rotateClockwisePureGo(img, rotateDeg)
	}
	img = resizeMaxWidthPureGo(img, maxWidth)

	ffmpegPath, err := FindFFmpeg()
	if err != nil {
		return "", err
	}
	var pngBuf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&pngBuf, img); err != nil {
		return "", err
	}
	outPath := ReserveSuffixedOutputPath(inputPath, suffix, "webp")
	var stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "png_pipe", "-i", "pipe:0",
		"-c:v", "libwebp",
		"-quality", fmt.Sprintf("%d", quality),
		"-compression_level", "6",
		outPath,
	)
	cmd.Stdin = &pngBuf
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
		return "", fmt.Errorf("lỗi xuất WebP: %s", strings.TrimSpace(stderr.String()))
	}
	return outPath, nil
}

func writePureGoImage(img image.Image, outPath, target string) error {
	return writePureGoImageWithQuality(img, outPath, target, 82)
}

func writePureGoImageWithQuality(img image.Image, outPath, target string, jpgQuality int) error {
	if jpgQuality < 50 || jpgQuality > 100 {
		jpgQuality = 82
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	var encErr error
	switch target {
	case "png":
		encErr = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(f, img)
	case "jpg":
		encErr = jpeg.Encode(f, flattenOntoWhite(img), &jpeg.Options{Quality: jpgQuality})
	case "bmp":
		encErr = bmp.Encode(f, img)
	}
	closeErr := f.Close()
	if encErr != nil {
		return encErr
	}
	return closeErr
}

func convertImageToEmbeddedSVG(ctx context.Context, inputPath string) (string, error) {
	img, err := DecodeImageFile(ctx, inputPath)
	if err != nil {
		return "", err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	var pngBuf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&pngBuf, img); err != nil {
		return "", err
	}
	b64 := base64.StdEncoding.EncodeToString(pngBuf.Bytes())
	svgDoc := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d">
  <image x="0" y="0" width="%d" height="%d" href="data:image/png;base64,%s"/>
</svg>
`, w, h, w, h, w, h, b64)

	outPath := ReserveOutputPath(inputPath, "svg")
	if err := os.WriteFile(outPath, []byte(svgDoc), 0644); err != nil {
		ReleaseOutputPath(outPath)
		return "", err
	}
	return outPath, nil
}

func convertViaMagick(ctx context.Context, inputPath, target string) (string, error) {
	inExt := strings.ToLower(filepath.Ext(inputPath))
	outPath := ReserveOutputPath(inputPath, target)
	cleanup := func() {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
	}

	args := []string{}
	if inExt == ".svg" {
		args = append(args, "-density", "300", "-background", "none")
	}

	inSpec := inputPath
	if target != "gif" && target != "psd" && target != "tiff" {
		inSpec = magickSingleFrameInput(inputPath)
	}
	args = append(args, inSpec, "-auto-orient")

	if inExt == ".exr" || inExt == ".hdr" {
		args = append(args, "-colorspace", "sRGB")
	}

	defs := config.Load().Defaults
	qualStr := fmt.Sprintf("%d", defs.ImageQuality)
	if defs.ImageMaxWidth > 0 && target != "psd" {
		args = append(args, "-resize", fmt.Sprintf("%dx>", defs.ImageMaxWidth))
	}

	switch target {
	case "jpg":
		args = append(args, "-background", "white", "-alpha", "remove", "-alpha", "off", "-quality", qualStr)
	case "png":
		args = append(args, "-define", "png:compression-level=9")
	case "webp":
		args = append(args, "-quality", qualStr, "-define", "webp:method=6")
	case "avif":
		args = append(args, "-quality", qualStr)
	case "tiff":
		args = append(args, "-compress", "lzw")
	case "bmp", "tga", "psd", "gif":
		// ImageMagick selects optimal format coder from output extension
	default:
		ReleaseOutputPath(outPath)
		return "", fmt.Errorf("định dạng ảnh đích chưa hỗ trợ: %s", target)
	}

	args = append(args, outPath)
	cmd, err := HiddenMagickCommand(ctx, args...)
	if err != nil {
		ReleaseOutputPath(outPath)
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		cleanup()
		return "", fmt.Errorf("ImageMagick lỗi (%s): %s", target, strings.TrimSpace(stderr.String()))
	}
	return outPath, nil
}

func editableOutputExtForImage(inputPath string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(inputPath)), ".")
	if formats.IsRawCameraExt("." + ext) {
		return "jpg"
	}
	switch ext {
	case "png", "jpg", "webp", "avif", "gif", "tiff", "bmp", "tga":
		return ext
	case "jpeg", "jfif":
		return "jpg"
	case "tif":
		return "tiff"
	default:
		return "png"
	}
}

func compressImageSmart(ctx context.Context, inputPath string) (string, error) {
	inExt := strings.ToLower(filepath.Ext(inputPath))
	outExt := editableOutputExtForImage(inputPath)
	// Heavy formats (BMP, TIFF, TGA, PSD, EXR, HDR, RAW, HEIC, ICO) compress dramatically best to JPG
	switch inExt {
	case ".bmp", ".tiff", ".tif", ".tga", ".psd", ".exr", ".hdr", ".heic", ".heif", ".ico":
		outExt = "jpg"
	}

	// Lite Edition fallback when magick.exe is not bundled: use Pure Go + FFmpeg seamlessly!
	if _, magickErr := FindMagick(); magickErr != nil {
		if outExt == "webp" {
			return convertImageToWebPViaFFmpeg(ctx, inputPath, 75, "_compressed")
		}
		img, err := DecodeImageFile(ctx, inputPath)
		if err != nil {
			return "", err
		}
		if outExt != "png" {
			outExt = "jpg"
		}
		outPath := ReserveSuffixedOutputPath(inputPath, "_compressed", outExt)
		f, err := os.Create(outPath)
		if err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		var encErr error
		if outExt == "png" {
			encErr = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(f, img)
		} else {
			encErr = jpeg.Encode(f, flattenOntoWhite(img), &jpeg.Options{Quality: 75})
		}
		_ = f.Close()
		if encErr != nil {
			_ = os.Remove(outPath)
			ReleaseOutputPath(outPath)
			return "", encErr
		}
		return outPath, nil
	}

	outPath := ReserveSuffixedOutputPath(inputPath, "_compressed", outExt)
	cleanup := func() {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
	}

	args := []string{magickSingleFrameInput(inputPath), "-auto-orient", "-strip"}
	switch outExt {
	case "jpg":
		args = append(args, "-background", "white", "-alpha", "remove", "-alpha", "off", "-interlace", "Plane", "-sampling-factor", "4:2:0", "-quality", "75")
	case "png":
		args = append(args, "-colors", "256", "-define", "png:compression-level=9")
	case "webp":
		args = append(args, "-quality", "75", "-define", "webp:method=6")
	case "avif":
		args = append(args, "-quality", "62")
	case "gif":
		args = []string{inputPath, "-layers", "Optimize", "-fuzz", "4%"}
	}
	args = append(args, outPath)

	cmd, err := HiddenMagickCommand(ctx, args...)
	if err != nil {
		ReleaseOutputPath(outPath)
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		cleanup()
		return "", fmt.Errorf("nén ảnh lỗi: %s", strings.TrimSpace(stderr.String()))
	}
	return outPath, nil
}

func transformImageMagick(ctx context.Context, inputPath, suffix string, opArgs ...string) (string, error) {
	outExt := editableOutputExtForImage(inputPath)
	outPath := ReserveSuffixedOutputPath(inputPath, suffix, outExt)
	cleanup := func() {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
	}

	args := []string{magickSingleFrameInput(inputPath), "-auto-orient"}
	args = append(args, opArgs...)
	if outExt == "jpg" {
		args = append(args, "-quality", "92")
	}
	args = append(args, outPath)

	cmd, err := HiddenMagickCommand(ctx, args...)
	if err != nil {
		ReleaseOutputPath(outPath)
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		cleanup()
		return "", fmt.Errorf("biến đổi ảnh lỗi: %s", strings.TrimSpace(stderr.String()))
	}
	return outPath, nil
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
		if ext == ".png" || ext == ".ico" || ext == ".svg" {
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
