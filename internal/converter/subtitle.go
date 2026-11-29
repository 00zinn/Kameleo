package converter

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

type subCue struct {
	Start time.Duration
	End   time.Duration
	Text  string
}

var (
	reSRTTimestamp = regexp.MustCompile(`^\s*(\d{1,2}:\d{2}:\d{2}[,\.]\d{1,3})\s*-->\s*(\d{1,2}:\d{2}:\d{2}[,\.]\d{1,3})`)
	reVTTShortTS   = regexp.MustCompile(`^\s*(\d{2}:\d{2}[,\.]\d{1,3})\s*-->\s*(\d{2}:\d{2}[,\.]\d{1,3})`)
	reMicroDVD     = regexp.MustCompile(`^\s*\{(\d+)\}\{(\d+)\}(.+)$`)
	reASSTags      = regexp.MustCompile(`\{[^}]*\}`)
	reHTMLTags     = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)
)

// ConvertSubtitle converts between .srt, .vtt, .ass, .ssa, .sub and extracts clean dialogue-only .txt.
func ConvertSubtitle(ctx context.Context, inputPath, target string) (string, error) {
	raw, err := os.ReadFile(inputPath)
	if err != nil {
		return "", fmt.Errorf("không thể đọc tệp phụ đề: %w", err)
	}
	content := decodeSubtitleText(raw)
	inExt := strings.ToLower(filepath.Ext(inputPath))

	cues := parseSubtitleCues(content, inExt)
	if len(cues) == 0 && target != "sub_txt" {
		// Fallback to FFmpeg subtitle demuxer/muxer if exotic format
		return convertSubtitleViaFFmpeg(ctx, inputPath, target)
	}
	if len(cues) == 0 {
		return "", fmt.Errorf("không tìm thấy dòng thoại hợp lệ trong tệp phụ đề %s", filepath.Base(inputPath))
	}

	outExt := target
	if target == "sub_txt" {
		outExt = "txt"
	}
	outPath := ReserveOutputPath(inputPath, outExt)

	var outContent string
	switch target {
	case "srt":
		outContent = formatAsSRT(cues)
	case "vtt":
		outContent = formatAsVTT(cues)
	case "ass":
		outContent = formatAsASS(cues)
	case "sub_txt":
		outContent = formatAsPlainDialogue(cues)
	default:
		ReleaseOutputPath(outPath)
		return "", fmt.Errorf("định dạng phụ đề đích không hỗ trợ: %s", target)
	}

	if err := os.WriteFile(outPath, []byte(outContent), 0644); err != nil {
		ReleaseOutputPath(outPath)
		return "", err
	}
	return outPath, nil
}

func decodeSubtitleText(raw []byte) string {
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return string(raw[3:])
	}
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		u16 := make([]uint16, (len(raw)-2)/2)
		for i := range u16 {
			u16[i] = binary.LittleEndian.Uint16(raw[2+i*2:])
		}
		return string(utf16.Decode(u16))
	}
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		u16 := make([]uint16, (len(raw)-2)/2)
		for i := range u16 {
			u16[i] = binary.BigEndian.Uint16(raw[2+i*2:])
		}
		return string(utf16.Decode(u16))
	}
	return string(raw)
}

func parseSubtitleCues(text, ext string) []subCue {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")

	if ext == ".ass" || ext == ".ssa" || strings.Contains(norm, "[Events]") {
		if cues := parseASS(norm); len(cues) > 0 {
			return cues
		}
	}
	if ext == ".sub" {
		if cues := parseMicroDVDOrSubViewer(norm); len(cues) > 0 {
			return cues
		}
	}
	return parseSRTOrVTT(norm)
}

func parseSRTOrVTT(norm string) []subCue {
	lines := strings.Split(norm, "\n")
	var cues []subCue
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		var startStr, endStr string
		if m := reSRTTimestamp.FindStringSubmatch(line); len(m) == 3 {
			startStr, endStr = m[1], m[2]
		} else if m := reVTTShortTS.FindStringSubmatch(line); len(m) == 3 {
			startStr, endStr = "00:"+m[1], "00:"+m[2]
		} else {
			continue
		}

		st := parseTimestamp(startStr)
		en := parseTimestamp(endStr)
		var textLines []string
		for i+1 < len(lines) {
			i++
			t := strings.TrimSpace(lines[i])
			if t == "" {
				break
			}
			cleaned := cleanSubtitleLine(t)
			if cleaned != "" {
				textLines = append(textLines, cleaned)
			}
		}
		if len(textLines) > 0 {
			cues = append(cues, subCue{Start: st, End: en, Text: strings.Join(textLines, "\n")})
		}
	}
	return cues
}

func parseASS(norm string) []subCue {
	lines := strings.Split(norm, "\n")
	inEvents := false
	startIdx, endIdx, textIdx, totalFields := 1, 2, 9, 10
	var cues []subCue

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if strings.EqualFold(line, "[Events]") {
			inEvents = true
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inEvents = false
			continue
		}
		if !inEvents {
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "format:") {
			spec := strings.TrimSpace(line[len("format:"):])
			parts := strings.Split(spec, ",")
			totalFields = len(parts)
			for idx, p := range parts {
				switch strings.ToLower(strings.TrimSpace(p)) {
				case "start":
					startIdx = idx
				case "end":
					endIdx = idx
				case "text":
					textIdx = idx
				}
			}
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "dialogue:") {
			payload := strings.TrimSpace(line[len("dialogue:"):])
			parts := strings.SplitN(payload, ",", totalFields)
			if len(parts) <= textIdx || len(parts) <= endIdx || len(parts) <= startIdx {
				continue
			}
			st := parseTimestamp(parts[startIdx])
			en := parseTimestamp(parts[endIdx])
			txt := parts[textIdx]
			txt = strings.ReplaceAll(txt, `\N`, "\n")
			txt = strings.ReplaceAll(txt, `\n`, "\n")
			txt = strings.ReplaceAll(txt, `\h`, " ")
			txt = cleanSubtitleLine(txt)
			if txt != "" {
				cues = append(cues, subCue{Start: st, End: en, Text: txt})
			}
		}
	}
	return cues
}

func parseMicroDVDOrSubViewer(norm string) []subCue {
	lines := strings.Split(norm, "\n")
	var cues []subCue
	const fps = 23.976

	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if m := reMicroDVD.FindStringSubmatch(line); len(m) == 4 {
			fStart, _ := strconv.ParseFloat(m[1], 64)
			fEnd, _ := strconv.ParseFloat(m[2], 64)
			st := time.Duration((fStart / fps) * float64(time.Second))
			en := time.Duration((fEnd / fps) * float64(time.Second))
			txt := strings.ReplaceAll(m[3], "|", "\n")
			txt = cleanSubtitleLine(txt)
			if txt != "" {
				cues = append(cues, subCue{Start: st, End: en, Text: txt})
			}
			continue
		}
		// SubViewer format: 00:00:10.00,00:00:13.50
		if parts := strings.Split(line, ","); len(parts) == 2 && strings.Count(parts[0], ":") == 2 && strings.Count(parts[1], ":") == 2 {
			st := parseTimestamp(parts[0])
			en := parseTimestamp(parts[1])
			var textLines []string
			for i+1 < len(lines) {
				i++
				t := strings.TrimSpace(lines[i])
				if t == "" {
					break
				}
				t = strings.ReplaceAll(t, "[br]", "\n")
				cleaned := cleanSubtitleLine(t)
				if cleaned != "" {
					textLines = append(textLines, cleaned)
				}
			}
			if len(textLines) > 0 {
				cues = append(cues, subCue{Start: st, End: en, Text: strings.Join(textLines, "\n")})
			}
		}
	}
	return cues
}

func parseTimestamp(s string) time.Duration {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0
	}
	h, _ := strconv.Atoi(parts[0])
	m, _ := strconv.Atoi(parts[1])
	secParts := strings.SplitN(parts[2], ".", 2)
	sec, _ := strconv.Atoi(secParts[0])
	ms := 0
	if len(secParts) == 2 {
		frac := secParts[1]
		for len(frac) < 3 {
			frac += "0"
		}
		if len(frac) > 3 {
			frac = frac[:3]
		}
		ms, _ = strconv.Atoi(frac)
	}
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(sec)*time.Second + time.Duration(ms)*time.Millisecond
}

func cleanSubtitleLine(s string) string {
	s = reASSTags.ReplaceAllString(s, "")
	s = reHTMLTags.ReplaceAllString(s, "")
	lines := strings.Split(s, "\n")
	var out []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, "\n")
}

func fmtSRTTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	d -= m * time.Minute
	s := d / time.Second
	ms := (d - s*time.Second) / time.Millisecond
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, ms)
}

func fmtVTTTime(d time.Duration) string {
	return strings.ReplaceAll(fmtSRTTime(d), ",", ".")
}

func fmtASSTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	d -= m * time.Minute
	s := d / time.Second
	cs := (d - s*time.Second) / (10 * time.Millisecond)
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, s, cs)
}

func formatAsSRT(cues []subCue) string {
	var b strings.Builder
	for i, c := range cues {
		fmt.Fprintf(&b, "%d\r\n%s --> %s\r\n%s\r\n\r\n", i+1, fmtSRTTime(c.Start), fmtSRTTime(c.End), strings.ReplaceAll(c.Text, "\n", "\r\n"))
	}
	return b.String()
}

func formatAsVTT(cues []subCue) string {
	var b strings.Builder
	b.WriteString("WEBVTT\r\n\r\n")
	for _, c := range cues {
		fmt.Fprintf(&b, "%s --> %s\r\n%s\r\n\r\n", fmtVTTTime(c.Start), fmtVTTTime(c.End), strings.ReplaceAll(c.Text, "\n", "\r\n"))
	}
	return b.String()
}

func formatAsASS(cues []subCue) string {
	var b strings.Builder
	b.WriteString("[Script Info]\r\nScriptType: v4.00+\r\nPlayResX: 1920\r\nPlayResY: 1080\r\nWrapStyle: 0\r\nScaledBorderAndShadow: yes\r\n\r\n")
	b.WriteString("[V4+ Styles]\r\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\r\n")
	b.WriteString("Style: Default,Arial,54,&H00FFFFFF,&H000000FF,&H00000000,&H64000000,0,0,0,0,100,100,0,0,1,2.5,1,2,30,30,40,1\r\n\r\n")
	b.WriteString("[Events]\r\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\r\n")
	for _, c := range cues {
		assTxt := strings.ReplaceAll(c.Text, "\n", `\N`)
		fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Default,,0,0,0,,%s\r\n", fmtASSTime(c.Start), fmtASSTime(c.End), assTxt)
	}
	return b.String()
}

func formatAsPlainDialogue(cues []subCue) string {
	var b strings.Builder
	prev := ""
	for _, c := range cues {
		for _, line := range strings.Split(c.Text, "\n") {
			t := strings.TrimSpace(line)
			if t != "" && t != prev {
				b.WriteString(t)
				b.WriteString("\r\n")
				prev = t
			}
		}
	}
	return b.String()
}

func convertSubtitleViaFFmpeg(ctx context.Context, inputPath, target string) (string, error) {
	ffmpegPath, err := FindFFmpeg()
	if err != nil {
		return "", err
	}
	outPath := ReserveOutputPath(inputPath, target)
	var stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", inputPath,
		outPath,
	)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
		return "", fmt.Errorf("lỗi chuyển đổi phụ đề (%s): %s", target, strings.TrimSpace(stderr.String()))
	}
	return outPath, nil
}
