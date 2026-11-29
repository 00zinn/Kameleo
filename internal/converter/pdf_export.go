package converter

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ConvertPDFToImages renders all pages of a PDF at 200 DPI using Windows 10/11 built-in WinRT
// Windows.Data.Pdf (requiring zero Ghostscript installation) and converts pages to png, jpg, webp, or tiff.
// - Single-page PDF -> outputs <name>.<ext> directly next to the PDF.
// - Multi-page PDF  -> outputs <name>_pages/page_001.<ext>, page_002.<ext>, ...
func ConvertPDFToImages(ctx context.Context, pdfPath, imgFormat string) (string, error) {
	absPDF, err := filepath.Abs(pdfPath)
	if err != nil {
		return "", err
	}
	imgFormat = strings.ToLower(strings.TrimPrefix(imgFormat, "."))

	stageDir, err := os.MkdirTemp("", "kameleo_pdf_stage_*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stageDir)

	if err := renderPDFPagesWinRT(ctx, absPDF, stageDir); err != nil {
		return "", err
	}

	entries, err := os.ReadDir(stageDir)
	if err != nil {
		return "", err
	}
	var pngPages []string
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".png") {
			pngPages = append(pngPages, filepath.Join(stageDir, e.Name()))
		}
	}
	sort.Strings(pngPages)
	if len(pngPages) == 0 {
		return "", fmt.Errorf("tệp PDF không có trang nào hoặc bị khóa mật khẩu")
	}

	// Single-page PDF -> save directly next to source file
	if len(pngPages) == 1 {
		outPath := ReserveOutputPath(absPDF, imgFormat)
		if err := exportRenderedPage(ctx, pngPages[0], outPath, imgFormat); err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		return outPath, nil
	}

	// Multi-page PDF -> save into <name>_pages/ directory
	pagesDir, err := ReservePagesDir(absPDF)
	if err != nil {
		return "", err
	}
	for i, srcPNG := range pngPages {
		dstFile := filepath.Join(pagesDir, fmt.Sprintf("page_%03d.%s", i+1, imgFormat))
		if err := exportRenderedPage(ctx, srcPNG, dstFile, imgFormat); err != nil {
			return "", err
		}
	}
	return pagesDir, nil
}

func exportRenderedPage(ctx context.Context, srcPNG, dstPath, imgFormat string) error {
	if imgFormat == "png" {
		return moveFile(srcPNG, dstPath)
	}

	args := []string{srcPNG}
	switch imgFormat {
	case "jpg":
		args = append(args, "-background", "white", "-alpha", "remove", "-alpha", "off", "-quality", "92")
	case "webp":
		args = append(args, "-quality", "90", "-define", "webp:method=6")
	case "tiff":
		args = append(args, "-compress", "lzw")
	default:
		return fmt.Errorf("định dạng trang ảnh PDF không hỗ trợ: %s", imgFormat)
	}
	args = append(args, dstPath)

	cmd, err := HiddenMagickCommand(ctx, args...)
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(dstPath)
		return fmt.Errorf("lỗi xuất trang PDF sang %s: %s", imgFormat, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func renderPDFPagesWinRT(ctx context.Context, pdfPath, outDir string) error {
	psScript := `
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Runtime.WindowsRuntime

$asTaskGeneric = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
    $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`1" + `'
})[0]
$asAction = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
    $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction'
})[0]

function Await($WinRtTask, $ResultType) {
    $asTask = $asTaskGeneric.MakeGenericMethod($ResultType)
    $netTask = $asTask.Invoke($null, @($WinRtTask))
    $netTask.Wait(-1) | Out-Null
    return $netTask.Result
}
function AwaitAction($WinRtAction) {
    $netTask = $asAction.Invoke($null, @($WinRtAction))
    $netTask.Wait(-1) | Out-Null
}

[Windows.Storage.StorageFile, Windows.Storage, ContentType=WindowsRuntime] | Out-Null
[Windows.Storage.StorageFolder, Windows.Storage, ContentType=WindowsRuntime] | Out-Null
[Windows.Data.Pdf.PdfDocument, Windows.Data.Pdf, ContentType=WindowsRuntime] | Out-Null
[Windows.Data.Pdf.PdfPageRenderOptions, Windows.Data.Pdf, ContentType=WindowsRuntime] | Out-Null
[Windows.UI.ColorHelper, Windows.UI, ContentType=WindowsRuntime] | Out-Null

$pdfFile = Await ([Windows.Storage.StorageFile]::GetFileFromPathAsync($env:KAMELEO_IN)) ([Windows.Storage.StorageFile])
$pdfDoc = Await ([Windows.Data.Pdf.PdfDocument]::LoadFromFileAsync($pdfFile)) ([Windows.Data.Pdf.PdfDocument])
$destFolder = Await ([Windows.Storage.StorageFolder]::GetFolderFromPathAsync($env:KAMELEO_OUTDIR)) ([Windows.Storage.StorageFolder])

$scale = 200.0 / 96.0
for ($i = 0; $i -lt $pdfDoc.PageCount; $i++) {
    $page = $pdfDoc.GetPage($i)
    $fileName = ('page_{0:D3}.png' -f ($i + 1))
    $outFile = Await ($destFolder.CreateFileAsync($fileName, [Windows.Storage.CreationCollisionOption]::ReplaceExisting)) ([Windows.Storage.StorageFile])
    $stream = Await ($outFile.OpenAsync([Windows.Storage.FileAccessMode]::ReadWrite)) ([Windows.Storage.Streams.IRandomAccessStream])

    $opts = New-Object Windows.Data.Pdf.PdfPageRenderOptions
    $opts.DestinationWidth = [uint32][Math]::Max(1, [Math]::Round($page.Size.Width * $scale))
    $opts.DestinationHeight = [uint32][Math]::Max(1, [Math]::Round($page.Size.Height * $scale))
    $opts.BackgroundColor = [Windows.UI.ColorHelper]::FromArgb(255, 255, 255, 255)

    AwaitAction ($page.RenderToStreamAsync($stream, $opts))
    $stream.Dispose()
    $page.Dispose()
}
`
	var stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, "powershell.exe",
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-Command", psScript,
	)
	cmd.Env = append(os.Environ(),
		"KAMELEO_IN="+pdfPath,
		"KAMELEO_OUTDIR="+outDir,
	)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("không thể dựng trang PDF: %s", msg)
	}
	return nil
}
