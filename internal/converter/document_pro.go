//go:build pro

package converter

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"

	"github.com/xuri/excelize/v2"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"
)

func tryProDocumentFastPath(ctx context.Context, absIn, inExt, target string) (bool, string, error) {
	if inExt == ".md" {
		out, err := convertMarkdownPro(ctx, absIn, target)
		return true, out, err
	}
	if (inExt == ".csv" || inExt == ".tsv") && target == "xlsx" {
		out, err := convertCSVToXLSXPureGo(absIn, inExt == ".tsv")
		return true, out, err
	}
	if inExt == ".xlsx" && target == "csv" {
		out, err := convertXLSXToCSVPureGo(absIn)
		return true, out, err
	}
	return false, "", nil
}

func convertMarkdownPro(ctx context.Context, mdPath, target string) (string, error) {
	rawMD, err := os.ReadFile(mdPath)
	if err != nil {
		return "", err
	}
	htmlDoc, err := renderMarkdownGFMToHTML(rawMD, filepath.Base(mdPath))
	if err != nil {
		return "", err
	}

	switch target {
	case "html":
		outPath := ReserveOutputPath(mdPath, "html")
		if err := os.WriteFile(outPath, []byte(htmlDoc), 0644); err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		return outPath, nil

	case "txt":
		plain := html.UnescapeString(reStripTags.ReplaceAllString(htmlDoc, ""))
		outPath := ReserveOutputPath(mdPath, "txt")
		if err := os.WriteFile(outPath, []byte(strings.TrimSpace(plain)+"\r\n"), 0644); err != nil {
			ReleaseOutputPath(outPath)
			return "", err
		}
		return outPath, nil

	case "pdf", "docx":
		tmpHTML, err := os.CreateTemp("", "kameleo_md_*.html")
		if err != nil {
			return "", err
		}
		tmpHTMLPath := tmpHTML.Name()
		_, _ = tmpHTML.WriteString(htmlDoc)
		_ = tmpHTML.Close()
		defer os.Remove(tmpHTMLPath)

		outPath := ReserveOutputPath(mdPath, target)
		cleanup := func() {
			_ = os.Remove(outPath)
			ReleaseOutputPath(outPath)
		}

		if target == "pdf" {
			if err := renderHTMLOrTextToPDFViaEdge(ctx, tmpHTMLPath, outPath); err == nil {
				return outPath, nil
			}
		}
		if soffice, ok := findLibreOffice(); ok {
			if err := convertWithLibreOffice(ctx, soffice, tmpHTMLPath, outPath, target); err == nil {
				return outPath, nil
			}
		}
		if hasCOMProgID("Word.Application") {
			if err := convertWithMSOfficeCOM(ctx, "Word.Application", tmpHTMLPath, outPath, target); err == nil {
				return outPath, nil
			}
		}
		cleanup()
		return "", fmt.Errorf("không thể chuyển Markdown sang .%s (cần Microsoft Edge, LibreOffice hoặc MS Word)", target)
	}

	return "", fmt.Errorf("định dạng đích chưa hỗ trợ cho Markdown: %s", target)
}

func renderMarkdownGFMToHTML(mdBytes []byte, title string) (string, error) {
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(gmhtml.WithUnsafe()),
	)
	var body bytes.Buffer
	if err := md.Convert(mdBytes, &body); err != nil {
		return "", err
	}
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="vi">
<head>
<meta charset="UTF-8">
<title>%s</title>
<style>
  body { font-family: "Segoe UI", system-ui, -apple-system, Arial, sans-serif; line-height: 1.65; color: #1e293b; max-width: 860px; margin: 36px auto; padding: 0 24px; }
  h1, h2, h3, h4 { color: #0f172a; margin-top: 1.4em; margin-bottom: 0.5em; }
  h1 { border-bottom: 2px solid #e2e8f0; padding-bottom: 0.3em; }
  code { font-family: Consolas, "Cascadia Mono", monospace; background: #f1f5f9; padding: 2px 6px; border-radius: 4px; font-size: 0.92em; }
  pre { background: #0f172a; color: #f8fafc; padding: 14px 18px; border-radius: 8px; overflow-x: auto; }
  pre code { background: none; color: inherit; padding: 0; }
  table { border-collapse: collapse; width: 100%%; margin: 16px 0; }
  th, td { border: 1px solid #cbd5e1; padding: 8px 12px; text-align: left; }
  th { background: #f8fafc; font-weight: 600; }
  blockquote { border-left: 4px solid #10b981; margin: 16px 0; padding: 4px 16px; color: #475569; background: #f8fafc; }
  img { max-width: 100%%; }
</style>
</head>
<body>
%s
</body>
</html>`, html.EscapeString(title), body.String()), nil
}

func convertCSVToXLSXPureGo(csvPath string, isTSV bool) (string, error) {
	raw, err := os.ReadFile(csvPath)
	if err != nil {
		return "", err
	}
	text := decodeSubtitleText(raw)
	r := csv.NewReader(strings.NewReader(text))
	if isTSV {
		r.Comma = '\t'
	}
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil {
		return "", fmt.Errorf("không thể phân tích tệp CSV: %w", err)
	}

	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	for rowIdx, row := range records {
		for colIdx, val := range row {
			cell, err := excelize.CoordinatesToCellName(colIdx+1, rowIdx+1)
			if err == nil {
				_ = f.SetCellValue(sheet, cell, val)
			}
		}
	}

	outPath := ReserveOutputPath(csvPath, "xlsx")
	if err := f.SaveAs(outPath); err != nil {
		ReleaseOutputPath(outPath)
		return "", err
	}
	return outPath, nil
}

func convertXLSXToCSVPureGo(xlsxPath string) (string, error) {
	f, err := excelize.OpenFile(xlsxPath)
	if err != nil {
		return "", fmt.Errorf("không thể đọc tệp XLSX: %w", err)
	}
	defer f.Close()

	sheet := f.GetSheetName(0)
	rows, err := f.GetRows(sheet)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	for _, row := range rows {
		if err := w.Write(row); err != nil {
			return "", err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}

	outPath := ReserveOutputPath(xlsxPath, "csv")
	if err := os.WriteFile(outPath, buf.Bytes(), 0644); err != nil {
		ReleaseOutputPath(outPath)
		return "", err
	}
	return outPath, nil
}
