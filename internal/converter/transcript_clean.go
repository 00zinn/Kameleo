package converter

import (
	"regexp"
	"strings"
)

var reBracketTimestamp = regexp.MustCompile(`^\s*\[\d{2}:\d{2}(?::\d{2})?[\.,]\d{2,3}\s*-->\s*\d{2}:\d{2}(?::\d{2})?[\.,]\d{2,3}\]\s*`)

// postProcessTranscript cleans Whisper output:
// - For "srt": validates timestamps and normalizes CRLF.
// - For "txt": removes extra whitespace/silence markers and merges fragmented lines into seamless UTF-8 prose.
func postProcessTranscript(raw, target string) string {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")

	if target == "srt" {
		trimmed := strings.TrimSpace(norm)
		if trimmed == "" || !strings.Contains(trimmed, "-->") {
			return ""
		}
		return strings.ReplaceAll(trimmed, "\n", "\r\n") + "\r\n"
	}

	var segments []string
	for _, line := range strings.Split(norm, "\n") {
		line = reBracketTimestamp.ReplaceAllString(line, "")
		collapsed := strings.Join(strings.Fields(line), " ")
		if collapsed == "" {
			continue
		}
		lower := strings.ToLower(collapsed)
		if lower == "[blank_audio]" || lower == "(blank_audio)" || lower == "[silence]" || lower == "(silence)" {
			continue
		}
		segments = append(segments, collapsed)
	}
	if len(segments) == 0 {
		return ""
	}

	merged := strings.Join(segments, " ")
	for _, punct := range []string{" ,", " .", " !", " ?", " ;", " :"} {
		merged = strings.ReplaceAll(merged, punct, punct[1:])
	}
	return strings.TrimSpace(merged) + "\r\n"
}
