package converter

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// ConvertDocumentToPDF converts .docx, .xlsx, .pptx to .pdf using LibreOffice headless (if installed)
// or hidden MS Office COM automation via PowerShell.
func ConvertDocumentToPDF(ctx context.Context, inputPath string) (string, error) {
	absIn, err := filepath.Abs(inputPath)
	if err != nil {
		return "", err
	}
	ext := strings.ToLower(filepath.Ext(absIn))
	outPath := ReserveOutputPath(absIn, "pdf")
	cleanup := func() {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
	}

	// Priority 1: LibreOffice headless (fast, zero COM locks)
	if soffice, ok := findLibreOffice(); ok {
		if err := convertWithLibreOffice(ctx, soffice, absIn, outPath); err == nil {
			return outPath, nil
		}
	}

	// Priority 2: Microsoft Office COM automation
	progID := officeProgIDForExt(ext)
	if progID != "" && hasCOMProgID(progID) {
		if err := convertWithMSOfficeCOM(ctx, ext, absIn, outPath); err != nil {
			cleanup()
			return "", err
		}
		return outPath, nil
	}

	cleanup()
	return "", fmt.Errorf("máy chưa cài Microsoft Office hoặc LibreOffice. Vui lòng cài LibreOffice (miễn phí tại libreoffice.org) hoặc MS Office để chuyển %s sang PDF", ext)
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

func convertWithLibreOffice(ctx context.Context, sofficePath, inputPath, outPath string) error {
	tmpDir, err := os.MkdirTemp("", "kameleo_lo_*")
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
		"--convert-to", "pdf",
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
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".pdf") {
			srcPDF := filepath.Join(outDir, e.Name())
			return moveFile(srcPDF, outPath)
		}
	}
	return fmt.Errorf("LibreOffice không tạo ra tệp PDF đầu ra")
}

func officeProgIDForExt(ext string) string {
	switch ext {
	case ".docx", ".doc":
		return "Word.Application"
	case ".xlsx", ".xls":
		return "Excel.Application"
	case ".pptx", ".ppt":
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

func convertWithMSOfficeCOM(ctx context.Context, ext, inputPath, outPath string) error {
	var psScript string
	switch ext {
	case ".docx", ".doc":
		psScript = `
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
    $doc.ExportAsFixedFormat($env:KAMELEO_OUT, 17)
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
	case ".xlsx", ".xls":
		psScript = `
$ErrorActionPreference = 'Stop'
$excel = $null
$wb = $null
try {
    $excel = New-Object -ComObject Excel.Application
    $excel.Visible = $false
    $excel.DisplayAlerts = $false
    $wb = $excel.Workbooks.Open($env:KAMELEO_IN, 0, $true)
    $wb.ExportAsFixedFormat(0, $env:KAMELEO_OUT)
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
`
	case ".pptx", ".ppt":
		// Note: PowerPoint COM requires WithWindow = 0 (msoFalse) in Presentations.Open instead of setting Visible = $false
		psScript = `
$ErrorActionPreference = 'Stop'
$ppt = $null
$pres = $null
try {
    $ppt = New-Object -ComObject PowerPoint.Application
    $pres = $ppt.Presentations.Open($env:KAMELEO_IN, -1, 0, 0)
    $pres.SaveAs($env:KAMELEO_OUT, 32)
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
`
	default:
		return fmt.Errorf("định dạng tài liệu chưa được hỗ trợ: %s", ext)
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
		return fmt.Errorf("MS Office COM lỗi khi xuất PDF: %s", msg)
	}
	if _, err := os.Stat(outPath); err != nil {
		return fmt.Errorf("MS Office không xuất ra được tệp PDF đích")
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
