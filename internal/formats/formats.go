package formats

import (
	"path/filepath"
	"strings"
)

type Category string

const (
	CatVideo    Category = "video"
	CatAudio    Category = "audio"
	CatImage    Category = "image"
	CatDocument Category = "document"
)

type TargetOption struct {
	To    string // CLI --to value, e.g. "mp3", "pdf", "pdf_merge"
	Label string // Vietnamese label shown in Windows right-click menu
}

type ExtSpec struct {
	Ext      string
	Category Category
	Targets  []TargetOption
}

var videoTargetsForMP4 = []TargetOption{
	{To: "mp3", Label: "Sang MP3 (320kbps)"},
	{To: "wav", Label: "Sang WAV (Lossless)"},
	{To: "gif", Label: "Sang GIF (24fps Nét)"},
	{To: "mp4", Label: "Chuẩn hóa MP4 (H.264)"},
}

var videoTargetsGeneral = []TargetOption{
	{To: "mp4", Label: "Sang MP4 (Chất lượng tối đa)"},
	{To: "mp3", Label: "Sang MP3 (320kbps)"},
	{To: "wav", Label: "Sang WAV (Lossless)"},
	{To: "gif", Label: "Sang GIF (24fps Nét)"},
}

func audioTargetsExcluding(self string) []TargetOption {
	all := []TargetOption{
		{To: "mp3", Label: "Sang MP3 (320kbps)"},
		{To: "wav", Label: "Sang WAV (Lossless)"},
		{To: "flac", Label: "Sang FLAC (Lossless)"},
		{To: "m4a", Label: "Sang M4A (AAC 320kbps)"},
		{To: "ogg", Label: "Sang OGG (Vorbis Q9)"},
	}
	out := make([]TargetOption, 0, len(all))
	for _, t := range all {
		if t.To != self {
			out = append(out, t)
		}
	}
	return out
}

func imageTargetsExcluding(self string) []TargetOption {
	all := []TargetOption{
		{To: "png", Label: "Sang PNG (Không nén mất nét)"},
		{To: "jpg", Label: "Sang JPG (Chất lượng 95%)"},
		{To: "webp", Label: "Sang WEBP (Chất lượng 95%)"},
		{To: "bmp", Label: "Sang BMP"},
		{To: "ico", Label: "Sang ICO (Đa kích thước 16-256px)"},
		{To: "pdf", Label: "Xuất sang PDF (Từng tệp)"},
		{To: "pdf_merge", Label: "Gộp các ảnh chọn thành 1 PDF"},
	}
	out := make([]TargetOption, 0, len(all))
	for _, t := range all {
		if t.To == self || (self == "jpeg" && t.To == "jpg") {
			continue
		}
		out = append(out, t)
	}
	return out
}

var documentTargets = []TargetOption{
	{To: "pdf", Label: "Xuất sang PDF"},
}

// AllSpecs returns the ordered list of every file extension supported by Kameleo.
func AllSpecs() []ExtSpec {
	return []ExtSpec{
		// Video
		{Ext: ".mp4", Category: CatVideo, Targets: videoTargetsForMP4},
		{Ext: ".mkv", Category: CatVideo, Targets: videoTargetsGeneral},
		{Ext: ".avi", Category: CatVideo, Targets: videoTargetsGeneral},
		{Ext: ".mov", Category: CatVideo, Targets: videoTargetsGeneral},
		{Ext: ".webm", Category: CatVideo, Targets: videoTargetsGeneral},

		// Audio
		{Ext: ".mp3", Category: CatAudio, Targets: audioTargetsExcluding("mp3")},
		{Ext: ".wav", Category: CatAudio, Targets: audioTargetsExcluding("wav")},
		{Ext: ".flac", Category: CatAudio, Targets: audioTargetsExcluding("flac")},
		{Ext: ".m4a", Category: CatAudio, Targets: audioTargetsExcluding("m4a")},
		{Ext: ".ogg", Category: CatAudio, Targets: audioTargetsExcluding("ogg")},

		// Image (.heic is input-only -> converts to all raster formats + PDF)
		{Ext: ".png", Category: CatImage, Targets: imageTargetsExcluding("png")},
		{Ext: ".jpg", Category: CatImage, Targets: imageTargetsExcluding("jpg")},
		{Ext: ".jpeg", Category: CatImage, Targets: imageTargetsExcluding("jpeg")},
		{Ext: ".webp", Category: CatImage, Targets: imageTargetsExcluding("webp")},
		{Ext: ".heic", Category: CatImage, Targets: imageTargetsExcluding("heic")},
		{Ext: ".bmp", Category: CatImage, Targets: imageTargetsExcluding("bmp")},
		{Ext: ".ico", Category: CatImage, Targets: imageTargetsExcluding("ico")},

		// Office Documents
		{Ext: ".docx", Category: CatDocument, Targets: documentTargets},
		{Ext: ".xlsx", Category: CatDocument, Targets: documentTargets},
		{Ext: ".pptx", Category: CatDocument, Targets: documentTargets},
	}
}

// LookupExt returns the category and spec for a file path or extension.
func LookupExt(pathOrExt string) (ExtSpec, bool) {
	ext := strings.ToLower(pathOrExt)
	if !strings.HasPrefix(ext, ".") {
		ext = strings.ToLower(filepath.Ext(pathOrExt))
	}
	for _, s := range AllSpecs() {
		if s.Ext == ext {
			return s, true
		}
	}
	return ExtSpec{}, false
}

// NormalizeTarget normalizes CLI --to values.
func NormalizeTarget(to string) string {
	t := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(to, ".")))
	if t == "jpeg" {
		return "jpg"
	}
	return t
}
