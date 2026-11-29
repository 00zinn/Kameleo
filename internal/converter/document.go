package converter

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/sys/windows/registry"
)

var reStripTags = regexp.MustCompile(`<[^>]*>`)

// ConvertDocument handles Text/Writer (.docx, .doc, .rtf, .odt, .md, .html, .txt),
// Spreadsheet (.xlsx, .xls, .ods, .csv, .tsv), and Presentation (.pptx, .ppt, .odp) conversions.
func ConvertDocument(ctx context.Context, inputPath, target string) (string, error) {
	absIn, err := filepath.Abs(inputPath)
	if err != nil {
		return "", err
	}
	inExt := strings.ToLower(filepath.Ext(absIn))

	// 1. Presentation slide image exports (.pptx/.ppt/.odp -> PNG/JPG)
	if target == "pres_to_png" || target == "pres_to_jpg" {
		imgFmt := "png"
		if target == "pres_to_jpg" {
			imgFmt = "jpg"
		}
		return convertPresentationToSlideImages(ctx, absIn, imgFmt)
	}

	// 2. Pro pure-Go fast paths (Markdown GFM & CSV/TSV <-> XLSX)
	if handled, out, err := tryProDocumentFastPath(ctx, absIn, inExt, target); handled {
		return out, err
	}

	// 3. Pure-Go fast paths for HTML/TXT <-> TXT/HTML
	if inExt == ".txt" && target == "html" {
		return convertTXTToHTMLPureGo(absIn)
	}
	if (inExt == ".html" || inExt == ".htm") && target == "txt" {
		return convertHTMLToTXTPureGo(absIn)
	}

	outPath := ReserveOutputPath(absIn, target)
	cleanup := func() {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
	}

	// 4. Priority 1: LibreOffice headless
	if soffice, ok := findLibreOffice(); ok {
		if err := convertWithLibreOffice(ctx, soffice, absIn, outPath, target); err == nil {
			return outPath, nil
		}
	}

	// 5. Priority 2: Microsoft Office COM Automation (Word / Excel / PowerPoint)
	progID := officeProgIDForExt(inExt)
	if progID != "" && hasCOMProgID(progID) {
		if err := convertWithMSOfficeCOM(ctx, progID, absIn, outPath, target); err == nil {
			return outPath, nil
		}
	}

	// 6. Priority 3: Headless Microsoft Edge PDF renderer for .html / .htm / .txt when Office is absent
	if target == "pdf" && (inExt == ".html" || inExt == ".htm" || inExt == ".txt") {
		if err := renderHTMLOrTextToPDFViaEdge(ctx, absIn, outPath); err == nil {
			return outPath, nil
		}
	}

	cleanup()
	return "", fmt.Errorf("máy chưa cài LibreOffice hoặc Microsoft Office phù hợp để chuyển %s sang .%s (khuyến nghị cài miễn phí LibreOffice tại libreoffice.org)", inExt, target)
}

// ConvertPDFToDOCX converts a .pdf file into an editable Word .docx document.
// Priority 1: Microsoft Word COM PDF Reflow (SaveAs2 wdFormatXMLDocument = 16).
// Priority 2: LibreOffice headless (--infilter="writer_pdf_import" --convert-to docx).
func ConvertPDFToDOCX(ctx context.Context, pdfPath string) (string, error) {
	absIn, err := filepath.Abs(pdfPath)
	if err != nil {
		return "", err
	}
	outPath := ReserveOutputPath(absIn, "docx")
	cleanup := func() {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
	}

	var wordErr, loErr error
	if hasCOMProgID("Word.Application") {
		if err := convertPDFToDOCXWithWordCOM(ctx, absIn, outPath); err == nil {
			return outPath, nil
		} else {
			wordErr = err
			_ = os.Remove(outPath)
		}
	}

	// Fallback to LibreOffice (including when MS Word hits PDF permission restrictions)
	if soffice, ok := findLibreOffice(); ok {
		if err := convertPDFToDOCXWithLibreOffice(ctx, soffice, absIn, outPath); err == nil {
			return outPath, nil
		} else {
			loErr = err
		}
	}

	cleanup()
	return "", formatPDFToDOCXError(wordErr, loErr)
}

func isPDFPermissionLockedError(err error) bool {
	if err == nil {
		return false
	}
	norm := strings.ToLower(err.Error())
	norm = strings.ReplaceAll(norm, "’", "'")
	norm = strings.ReplaceAll(norm, "`", "'")
	return strings.Contains(norm, "set permissions") ||
		strings.Contains(norm, "don't allow the content to be re-used") ||
		strings.Contains(norm, "do not allow the content to be re-used")
}

func formatPDFToDOCXError(wordErr, loErr error) error {
	if isPDFPermissionLockedError(wordErr) || isPDFPermissionLockedError(loErr) {
		return fmt.Errorf("Tệp PDF này bị tác giả khóa quyền sao chép/chỉnh sửa, không thể chuyển sang Word.")
	}
	if wordErr != nil {
		return fmt.Errorf("không thể chuyển PDF sang Word (.docx): %v", wordErr)
	}
	if loErr != nil {
		return fmt.Errorf("không thể chuyển PDF sang Word (.docx): %v", loErr)
	}
	return fmt.Errorf("máy chưa cài Microsoft Word hoặc LibreOffice để chuyển PDF sang Word (.docx). Vui lòng cài MS Office hoặc LibreOffice (miễn phí tại libreoffice.org)")
}

func convertPDFToDOCXWithWordCOM(ctx context.Context, inputPDF, outDOCX string) error {
	psScript := `
$ErrorActionPreference = 'Stop'
# Suppress first-run PDF Reflow confirmation dialog across Office 2013/2016/2019/2021/365
foreach ($ver in @('16.0', '15.0')) {
    $optPath = "HKCU:\Software\Microsoft\Office\$ver\Word\Options"
    if (Test-Path "HKCU:\Software\Microsoft\Office\$ver\Word") {
        if (-not (Test-Path $optPath)) { New-Item -Path $optPath -Force | Out-Null }
        Set-ItemProperty -Path $optPath -Name 'DisableConvertPdfWarning' -Value 1 -Type DWord -ErrorAction SilentlyContinue
    }
}

$word = $null
$doc = $null
try {
    $word = New-Object -ComObject Word.Application
    $word.Visible = $false
    $word.DisplayAlerts = 0
    $inPath = $env:KAMELEO_IN
    $confirmConversions = $false
    $readOnly = $true
    $doc = $word.Documents.Open([ref]$inPath, [ref]$confirmConversions, [ref]$readOnly)
    $outPath = $env:KAMELEO_OUT
    $wdFormatXMLDocument = 16
    try {
        $doc.SaveAs2([ref]$outPath, [ref]$wdFormatXMLDocument)
    } catch {
        $doc.SaveAs([ref]$outPath, [ref]$wdFormatXMLDocument)
    }
} finally {
    $noSave = 0
    if ($doc -ne $null) {
        try { $doc.Close([ref]$noSave) } catch {}
        [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($doc)
    }
    if ($word -ne $null) {
        try { $word.Quit([ref]$noSave) } catch {}
        [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($word)
    }
    [GC]::Collect()
    [GC]::WaitForPendingFinalizers()
}
`
	var stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, "powershell.exe",
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-Command", psScript,
	)
	cmd.Env = append(os.Environ(),
		"KAMELEO_IN="+inputPDF,
		"KAMELEO_OUT="+outDOCX,
	)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("MS Word lỗi: %s", msg)
	}
	if st, err := os.Stat(outDOCX); err != nil || st.Size() == 0 {
		return fmt.Errorf("MS Word không xuất ra tệp .docx hợp lệ")
	}
	return nil
}

func convertPDFToDOCXWithLibreOffice(ctx context.Context, sofficePath, inputPDF, outDOCX string) error {
	tmpDir, err := os.MkdirTemp("", "kameleo_lo_pdf_*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	profileDir := filepath.ToSlash(filepath.Join(tmpDir, "profile"))
	outDir := filepath.Join(tmpDir, "out")
	_ = os.MkdirAll(outDir, 0755)

	var stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, sofficePath,
		"-env:UserInstallation=file:///"+strings.TrimPrefix(profileDir, "/"),
		"--headless",
		"--norestore",
		"--nolockcheck",
		"--infilter=writer_pdf_import",
		"--convert-to", "docx",
		"--outdir", outDir,
		inputPDF,
	)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("LibreOffice lỗi: %s (%v)", strings.TrimSpace(stderr.String()), err)
	}

	entries, err := os.ReadDir(outDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".docx") {
			return moveFile(filepath.Join(outDir, e.Name()), outDOCX)
		}
	}
	return fmt.Errorf("LibreOffice không tạo ra tệp .docx đầu ra")
}

func convertTXTToHTMLPureGo(txtPath string) (string, error) {
	raw, err := os.ReadFile(txtPath)
	if err != nil {
		return "", err
	}
	text := decodeSubtitleText(raw)
	doc := fmt.Sprintf(`<!DOCTYPE html>
<html lang="vi"><head><meta charset="UTF-8"><title>%s</title>
<style>body{font-family:"Segoe UI",sans-serif;max-width:860px;margin:36px auto;padding:0 24px;white-space:pre-wrap;line-height:1.6;}</style>
</head><body>%s</body></html>`, html.EscapeString(filepath.Base(txtPath)), html.EscapeString(text))

	outPath := ReserveOutputPath(txtPath, "html")
	if err := os.WriteFile(outPath, []byte(doc), 0644); err != nil {
		ReleaseOutputPath(outPath)
		return "", err
	}
	return outPath, nil
}

func convertHTMLToTXTPureGo(htmlPath string) (string, error) {
	raw, err := os.ReadFile(htmlPath)
	if err != nil {
		return "", err
	}
	text := decodeSubtitleText(raw)
	plain := html.UnescapeString(reStripTags.ReplaceAllString(text, ""))
	outPath := ReserveOutputPath(htmlPath, "txt")
	if err := os.WriteFile(outPath, []byte(strings.TrimSpace(plain)+"\r\n"), 0644); err != nil {
		ReleaseOutputPath(outPath)
		return "", err
	}
	return outPath, nil
}

func convertPresentationToSlideImages(ctx context.Context, presPath, imgFmt string) (string, error) {
	tmpDir, err := os.MkdirTemp("", "kameleo_pres_*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	baseName := strings.TrimSuffix(filepath.Base(presPath), filepath.Ext(presPath))
	tmpPDF := filepath.Join(tmpDir, baseName+".pdf")

	converted := false
	if soffice, ok := findLibreOffice(); ok {
		if err := convertWithLibreOffice(ctx, soffice, presPath, tmpPDF, "pdf"); err == nil {
			converted = true
		}
	}
	if !converted && hasCOMProgID("PowerPoint.Application") {
		if err := convertWithMSOfficeCOM(ctx, "PowerPoint.Application", presPath, tmpPDF, "pdf"); err == nil {
			converted = true
		}
	}
	if !converted {
		return "", fmt.Errorf("cần LibreOffice hoặc Microsoft PowerPoint để xuất slide %s sang ảnh", filepath.Ext(presPath))
	}

	stageDir := filepath.Join(tmpDir, "stage")
	_ = os.MkdirAll(stageDir, 0755)
	if err := renderPDFPagesWinRT(ctx, tmpPDF, stageDir); err != nil {
		return "", err
	}

	entries, err := os.ReadDir(stageDir)
	if err != nil || len(entries) == 0 {
		return "", fmt.Errorf("không trích xuất được slide nào từ bài thuyết trình")
	}

	if len(entries) == 1 {
		outPath := ReserveOutputPath(presPath, imgFmt)
		srcPNG := filepath.Join(stageDir, entries[0].Name())
		if err := exportRenderedPage(ctx, srcPNG, outPath, imgFmt); err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		return outPath, nil
	}

	pagesDir, err := ReservePagesDir(presPath)
	if err != nil {
		return "", err
	}
	for i, e := range entries {
		srcPNG := filepath.Join(stageDir, e.Name())
		dstSlide := filepath.Join(pagesDir, fmt.Sprintf("slide_%03d.%s", i+1, imgFmt))
		if err := exportRenderedPage(ctx, srcPNG, dstSlide, imgFmt); err != nil {
			return "", err
		}
	}
	return pagesDir, nil
}

func renderHTMLOrTextToPDFViaEdge(ctx context.Context, inputPath, outPath string) error {
	edgeCandidates := []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
	}
	var edgeExe string
	for _, c := range edgeCandidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			edgeExe = c
			break
		}
	}
	if edgeExe == "" {
		if p, err := exec.LookPath("msedge.exe"); err == nil {
			edgeExe = p
		} else {
			return fmt.Errorf("không tìm thấy Microsoft Edge")
		}
	}

	srcForEdge := inputPath
	if strings.EqualFold(filepath.Ext(inputPath), ".txt") {
		tmpHTML, err := os.CreateTemp("", "kameleo_txt_*.html")
		if err != nil {
			return err
		}
		raw, _ := os.ReadFile(inputPath)
		_, _ = fmt.Fprintf(tmpHTML, `<!DOCTYPE html><html><head><meta charset="UTF-8"><style>body{font-family:"Segoe UI",sans-serif;white-space:pre-wrap;margin:32px;line-height:1.5;}</style></head><body>%s</body></html>`, html.EscapeString(decodeSubtitleText(raw)))
		tmpPath := tmpHTML.Name()
		_ = tmpHTML.Close()
		defer os.Remove(tmpPath)
		srcForEdge = tmpPath
	}

	fileURL := "file:///" + strings.TrimPrefix(filepath.ToSlash(srcForEdge), "/")
	cmd := HiddenCommandContext(ctx, edgeExe,
		"--headless",
		"--disable-gpu",
		"--no-pdf-header-footer",
		"--print-to-pdf="+outPath,
		fileURL,
	)
	if err := cmd.Run(); err != nil {
		return err
	}
	if st, err := os.Stat(outPath); err != nil || st.Size() == 0 {
		return fmt.Errorf("Edge không tạo ra tệp PDF")
	}
	return nil
}

func findLibreOffice() (string, bool) {
	if p, err := exec.LookPath("soffice.exe"); err == nil {
		return p, true
	}
	candidates := []string{
		`C:\Program Files\LibreOffice\program\soffice.exe`,
		`C:\Program Files (x86)\LibreOffice\program\soffice.exe`,
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, true
		}
	}
	return "", false
}

func convertWithLibreOffice(ctx context.Context, sofficePath, inputPath, outPath, target string) error {
	tmpDir, err := os.MkdirTemp("", "kameleo_lo_*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	profileDir := filepath.ToSlash(filepath.Join(tmpDir, "profile"))
	outDir := filepath.Join(tmpDir, "out")
	_ = os.MkdirAll(outDir, 0755)

	convertSpec := target
	if target == "txt" {
		convertSpec = "txt:Text (encoded):UTF8"
	}

	var stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, sofficePath,
		"-env:UserInstallation=file:///"+strings.TrimPrefix(profileDir, "/"),
		"--headless",
		"--norestore",
		"--nolockcheck",
		"--convert-to", convertSpec,
		"--outdir", outDir,
		inputPath,
	)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("LibreOffice lỗi: %s (%v)", strings.TrimSpace(stderr.String()), err)
	}

	entries, err := os.ReadDir(outDir)
	if err != nil {
		return err
	}
	wantExt := "." + target
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), wantExt) {
			return moveFile(filepath.Join(outDir, e.Name()), outPath)
		}
	}
	return fmt.Errorf("LibreOffice không tạo ra tệp .%s đầu ra", target)
}

func officeProgIDForExt(ext string) string {
	switch ext {
	case ".docx", ".doc", ".rtf", ".odt", ".html", ".htm", ".txt":
		return "Word.Application"
	case ".xlsx", ".xls", ".ods", ".csv", ".tsv":
		return "Excel.Application"
	case ".pptx", ".ppt", ".odp":
		return "PowerPoint.Application"
	default:
		return ""
	}
}

func hasCOMProgID(progID string) bool {
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Classes\`+progID, registry.QUERY_VALUE); err == nil {
		_ = k.Close()
		return true
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `SOFTWARE\Classes\`+progID, registry.QUERY_VALUE); err == nil {
		_ = k.Close()
		return true
	}
	return false
}

func convertWithMSOfficeCOM(ctx context.Context, progID, inputPath, outPath, target string) error {
	var psScript string

	switch progID {
	case "Word.Application":
		var saveCmd string
		switch target {
		case "pdf":
			saveCmd = `$doc.ExportAsFixedFormat($env:KAMELEO_OUT, 17)`
		case "docx":
			saveCmd = `$outRef = $env:KAMELEO_OUT; $fmt = 16; $doc.SaveAs([ref]$outRef, [ref]$fmt)`
		case "html":
			saveCmd = `$outRef = $env:KAMELEO_OUT; $fmt = 10; $doc.SaveAs([ref]$outRef, [ref]$fmt)`
		case "txt":
			saveCmd = `
    $tmpTxt = $env:KAMELEO_OUT + '.utf16.tmp'
    $fmt = 7
    $doc.SaveAs([ref]$tmpTxt, [ref]$fmt)
    $doc.Close([ref]([int]0))
    $doc = $null
    $txtContent = Get-Content -LiteralPath $tmpTxt -Raw
    Remove-Item -LiteralPath $tmpTxt -Force -ErrorAction SilentlyContinue
    [System.IO.File]::WriteAllText($env:KAMELEO_OUT, $txtContent, [System.Text.UTF8Encoding]::new($false))`
		default:
			return fmt.Errorf("MS Word không hỗ trợ xuất sang .%s", target)
		}

		psScript = fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
$word = $null
$doc = $null
try {
    $word = New-Object -ComObject Word.Application
    $word.Visible = $false
    $word.DisplayAlerts = 0
    $inPath = $env:KAMELEO_IN
    $confirmConv = $false
    $readOnly = $true
    $doc = $word.Documents.Open([ref]$inPath, [ref]$confirmConv, [ref]$readOnly)
    %s
} finally {
    $noSave = 0
    if ($doc -ne $null) {
        try { $doc.Close([ref]$noSave) } catch {}
        [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($doc)
    }
    if ($word -ne $null) {
        try { $word.Quit([ref]$noSave) } catch {}
        [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($word)
    }
    [GC]::Collect()
    [GC]::WaitForPendingFinalizers()
}
`, saveCmd)

	case "Excel.Application":
		var saveCmd string
		switch target {
		case "pdf":
			saveCmd = `$wb.ExportAsFixedFormat(0, $env:KAMELEO_OUT)`
		case "xlsx":
			saveCmd = `$wb.SaveAs($env:KAMELEO_OUT, 51)`
		case "csv":
			saveCmd = `try { $wb.SaveAs($env:KAMELEO_OUT, 62) } catch { $wb.SaveAs($env:KAMELEO_OUT, 6) }`
		default:
			return fmt.Errorf("MS Excel không hỗ trợ xuất sang .%s", target)
		}

		psScript = fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
$excel = $null
$wb = $null
try {
    $excel = New-Object -ComObject Excel.Application
    $excel.Visible = $false
    $excel.DisplayAlerts = $false
    $wb = $excel.Workbooks.Open($env:KAMELEO_IN, 0, $true)
    %s
} finally {
    if ($wb -ne $null) {
        try { $wb.Close($false) } catch {}
        [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($wb)
    }
    if ($excel -ne $null) {
        try { $excel.Quit() } catch {}
        [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($excel)
    }
    [GC]::Collect()
    [GC]::WaitForPendingFinalizers()
}
`, saveCmd)

	case "PowerPoint.Application":
		var ppFormat int
		switch target {
		case "pdf":
			ppFormat = 32
		case "pptx":
			ppFormat = 24
		default:
			return fmt.Errorf("MS PowerPoint không hỗ trợ xuất sang .%s", target)
		}

		psScript = fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
$ppt = $null
$pres = $null
try {
    $ppt = New-Object -ComObject PowerPoint.Application
    $pres = $ppt.Presentations.Open($env:KAMELEO_IN, -1, 0, 0)
    $pres.SaveAs($env:KAMELEO_OUT, %d)
} finally {
    if ($pres -ne $null) {
        try { $pres.Close() } catch {}
        [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($pres)
    }
    if ($ppt -ne $null) {
        try { $ppt.Quit() } catch {}
        [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($ppt)
    }
    [GC]::Collect()
    [GC]::WaitForPendingFinalizers()
}
`, ppFormat)
	}

	var stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, "powershell.exe",
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-Command", psScript,
	)
	cmd.Env = append(os.Environ(),
		"KAMELEO_IN="+inputPath,
		"KAMELEO_OUT="+outPath,
	)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("MS Office COM lỗi: %s", msg)
	}
	if _, err := os.Stat(outPath); err != nil {
		return fmt.Errorf("MS Office không tạo ra tệp đích")
	}
	return nil
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, data, 0644); err != nil {
		return err
	}
	_ = os.Remove(src)
	return nil
}
