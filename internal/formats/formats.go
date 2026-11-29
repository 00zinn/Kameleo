package formats

import (
	"path/filepath"
	"strings"
)

const (
	EditionLite = "lite"
	EditionPro  = "pro"
)

var activeEdition = EditionLite

// SetActiveEdition sets the runtime edition ("lite" or "pro") injected via -ldflags "-X main.Edition=...".
func SetActiveEdition(ed string) {
	if strings.EqualFold(strings.TrimSpace(ed), EditionPro) {
		activeEdition = EditionPro
	} else {
		activeEdition = EditionLite
	}
}

// ActiveEdition returns the current edition ("lite" or "pro").
func ActiveEdition() string {
	return activeEdition
}

// IsPro returns true when running Kameleo Pro.
func IsPro() bool {
	return activeEdition == EditionPro
}

type Category string

const (
	CatImage    Category = "image"
	CatVideo    Category = "video"
	CatAudio    Category = "audio"
	CatPDF      Category = "pdf"
	CatDocText  Category = "doc_text"
	CatDocSheet Category = "doc_sheet"
	CatDocSlide Category = "doc_slide"
	CatSubtitle Category = "subtitle"
)

type TargetOption struct {
	To              string // CLI --to identifier
	Label           string // Label displayed in Windows Context Menu
	OutExt          string // Canonical output extension (without dot) to auto-hide redundant same-ext conversions
	SeparatorBefore bool   // Adds native Windows Shell separator line above this item
}

type ExtSpec struct {
	Ext      string
	Category Category
	Primary  []TargetOption // Tier 1: Direct items under "Kameleo"
	More     []TargetOption // Tier 2: Nested items under "Xem thêm..." (empty in Lite 1-tier menu)
}

func canonicalSelfExt(ext string) string {
	e := strings.TrimPrefix(strings.ToLower(ext), ".")
	switch e {
	case "jpeg", "jfif":
		return "jpg"
	case "tif":
		return "tiff"
	case "heif":
		return "heic"
	case "aif":
		return "aiff"
	case "mpg":
		return "mpeg"
	case "htm":
		return "html"
	case "ssa":
		return "ass"
	}
	return e
}

func filterOutSelf(selfCanonical string, items []TargetOption) []TargetOption {
	out := make([]TargetOption, 0, len(items))
	pendingSep := false
	for _, item := range items {
		if item.OutExt != "" && item.OutExt == selfCanonical {
			if item.SeparatorBefore {
				pendingSep = true
			}
			continue
		}
		if pendingSep {
			item.SeparatorBefore = true
			pendingSep = false
		}
		if len(out) == 0 {
			item.SeparatorBefore = false
		}
		out = append(out, item)
	}
	return out
}

// --- LITE EDITION EXTENSION LISTS (20 popular formats, clean 1-tier menu) ---
var (
	liteVideoExts = []string{".mp4", ".mkv", ".mov", ".avi", ".webm"}
	liteAudioExts = []string{".mp3", ".wav", ".m4a", ".flac", ".ogg"}
	liteImageExts = []string{".png", ".jpg", ".jpeg", ".webp", ".heic", ".bmp", ".ico"}
)

// --- PRO EDITION EXTENSION LISTS (103 formats, 2-tier menu + AI) ---
var (
	proImageExts = []string{
		// Phổ thông (11)
		".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".ico", ".jfif", ".avif", ".heic", ".heif",
		// Thiết kế & In ấn (16)
		".psd", ".svg", ".tiff", ".tif", ".tga", ".exr", ".hdr", ".dds", ".pcx", ".ppm", ".pgm", ".pbm", ".cur", ".xbm", ".xpm", ".jxl",
		// Ảnh RAW máy ảnh (12)
		".cr2", ".cr3", ".nef", ".arw", ".dng", ".orf", ".rw2", ".raf", ".pef", ".srw", ".3fr", ".raw",
	}

	proVideoExts = []string{
		".mp4", ".mkv", ".avi", ".mov", ".webm", ".flv", ".wmv", ".m4v", ".ts", ".m2ts", ".mts",
		".3gp", ".3g2", ".ogv", ".mpeg", ".mpg", ".vob", ".asf", ".rm", ".rmvb", ".divx", ".f4v",
	}

	proAudioExts = []string{
		".mp3", ".wav", ".flac", ".m4a", ".ogg", ".aac", ".wma", ".opus", ".aiff", ".aif",
		".amr", ".ac3", ".mka", ".alac", ".ape", ".wv", ".m4r", ".caf", ".mp2", ".au",
	}

	proDocTextExts  = []string{".docx", ".doc", ".rtf", ".odt", ".md", ".html", ".htm", ".txt"}
	proDocSheetExts = []string{".xlsx", ".xls", ".ods", ".csv", ".tsv"}
	proDocSlideExts = []string{".pptx", ".ppt", ".odp"}
	proSubtitleExts = []string{".srt", ".vtt", ".ass", ".ssa", ".sub"}
)

// --- LITE SPEC BUILDERS (1-Tier) ---

func buildLiteVideoSpec(ext string) ExtSpec {
	self := canonicalSelfExt(ext)
	return ExtSpec{
		Ext:      ext,
		Category: CatVideo,
		Primary: filterOutSelf(self, []TargetOption{
			{To: "mp4", Label: "Sang MP4", OutExt: "mp4"},
			{To: "mp3", Label: "Sang MP3 (Tách nhạc)", OutExt: "mp3"},
			{To: "gif", Label: "Sang GIF", OutExt: "gif"},
			{To: "vid_compress", Label: "Nén nhẹ dung lượng", SeparatorBefore: true},
		}),
	}
}

func buildLiteAudioSpec(ext string) ExtSpec {
	self := canonicalSelfExt(ext)
	return ExtSpec{
		Ext:      ext,
		Category: CatAudio,
		Primary: filterOutSelf(self, []TargetOption{
			{To: "mp3", Label: "Sang MP3", OutExt: "mp3"},
			{To: "wav", Label: "Sang WAV", OutExt: "wav"},
			{To: "m4a", Label: "Sang M4A", OutExt: "m4a"},
		}),
	}
}

func buildLiteImageSpec(ext string) ExtSpec {
	self := canonicalSelfExt(ext)
	return ExtSpec{
		Ext:      ext,
		Category: CatImage,
		Primary: filterOutSelf(self, []TargetOption{
			{To: "jpg", Label: "Sang JPG", OutExt: "jpg"},
			{To: "png", Label: "Sang PNG", OutExt: "png"},
			{To: "webp", Label: "Sang WebP", OutExt: "webp"},
			{To: "pdf", Label: "Sang PDF", OutExt: "pdf", SeparatorBefore: true},
			{To: "pdf_merge", Label: "Gộp các ảnh chọn thành 1 PDF"},
			{To: "img_compress", Label: "Nén nhẹ dung lượng", SeparatorBefore: true},
		}),
	}
}

// --- PRO SPEC BUILDERS (2-Tier + AI Speech-to-Text) ---

func buildProImageSpec(ext string) ExtSpec {
	self := canonicalSelfExt(ext)
	primary := filterOutSelf(self, []TargetOption{
		{To: "jpg", Label: "Sang JPG", OutExt: "jpg"},
		{To: "png", Label: "Sang PNG", OutExt: "png"},
		{To: "webp", Label: "Sang WebP", OutExt: "webp"},
		{To: "pdf", Label: "Sang PDF", OutExt: "pdf", SeparatorBefore: true},
		{To: "pdf_merge", Label: "Gộp các ảnh chọn thành 1 PDF"},
		{To: "img_compress", Label: "Nén nhẹ dung lượng", SeparatorBefore: true},
	})
	more := filterOutSelf(self, []TargetOption{
		{To: "avif", Label: "Sang AVIF", OutExt: "avif"},
		{To: "ico", Label: "Sang ICO", OutExt: "ico"},
		{To: "tiff", Label: "Sang TIFF", OutExt: "tiff"},
		{To: "bmp", Label: "Sang BMP", OutExt: "bmp"},
		{To: "tga", Label: "Sang TGA", OutExt: "tga"},
		{To: "gif", Label: "Sang GIF", OutExt: "gif"},
		{To: "psd", Label: "Sang PSD", OutExt: "psd"},
		{To: "svg", Label: "Sang SVG (Nhúng)", OutExt: "svg"},
		{To: "img_rot_left", Label: "Xoay trái 90°", SeparatorBefore: true},
		{To: "img_rot_right", Label: "Xoay phải 90°"},
		{To: "img_scale_50", Label: "Thu nhỏ 50% kích thước"},
	})
	return ExtSpec{Ext: ext, Category: CatImage, Primary: primary, More: more}
}

func buildProVideoSpec(ext string) ExtSpec {
	self := canonicalSelfExt(ext)
	primary := filterOutSelf(self, []TargetOption{
		{To: "mp4", Label: "Sang MP4", OutExt: "mp4"},
		{To: "mp3", Label: "Sang MP3 (Tách nhạc)", OutExt: "mp3"},
		{To: "gif", Label: "Sang GIF", OutExt: "gif"},
		{To: "vid_compress", Label: "Nén nhẹ dung lượng", SeparatorBefore: true},
		{To: "srt", Label: "Tạo phụ đề có mốc thời gian (SRT)", OutExt: "srt", SeparatorBefore: true},
		{To: "txt", Label: "Ghi chép toàn bộ lời thoại (TXT)", OutExt: "txt"},
	})
	more := filterOutSelf(self, []TargetOption{
		{To: "mkv", Label: "Sang MKV", OutExt: "mkv"},
		{To: "webm", Label: "Sang WebM", OutExt: "webm"},
		{To: "mov", Label: "Sang MOV", OutExt: "mov"},
		{To: "avi", Label: "Sang AVI", OutExt: "avi"},
		{To: "wmv", Label: "Sang WMV", OutExt: "wmv"},
		{To: "mpeg", Label: "Sang MPEG", OutExt: "mpeg"},
		{To: "wav", Label: "Sang WAV", OutExt: "wav", SeparatorBefore: true},
		{To: "flac", Label: "Sang FLAC", OutExt: "flac"},
		{To: "m4a", Label: "Sang M4A", OutExt: "m4a"},
		{To: "ogg", Label: "Sang OGG", OutExt: "ogg"},
		{To: "aac", Label: "Sang AAC", OutExt: "aac"},
		{To: "opus", Label: "Sang Opus", OutExt: "opus"},
		{To: "vid_cover", Label: "Tách ảnh bìa (JPG)", SeparatorBefore: true},
		{To: "vid_mute", Label: "Tắt tiếng video (Mute MP4)"},
		{To: "vid_720p", Label: "Nén siêu nhẹ (720p)"},
	})
	return ExtSpec{Ext: ext, Category: CatVideo, Primary: primary, More: more}
}

func buildProAudioSpec(ext string) ExtSpec {
	self := canonicalSelfExt(ext)
	primary := filterOutSelf(self, []TargetOption{
		{To: "mp3", Label: "Sang MP3", OutExt: "mp3"},
		{To: "wav", Label: "Sang WAV", OutExt: "wav"},
		{To: "m4a", Label: "Sang M4A", OutExt: "m4a"},
		{To: "srt", Label: "Tạo phụ đề có mốc thời gian (SRT)", OutExt: "srt", SeparatorBefore: true},
		{To: "txt", Label: "Ghi chép toàn bộ lời thoại (TXT)", OutExt: "txt"},
	})
	more := filterOutSelf(self, []TargetOption{
		{To: "flac", Label: "Sang FLAC", OutExt: "flac"},
		{To: "ogg", Label: "Sang OGG", OutExt: "ogg"},
		{To: "aac", Label: "Sang AAC", OutExt: "aac"},
		{To: "opus", Label: "Sang Opus", OutExt: "opus"},
		{To: "wma", Label: "Sang WMA", OutExt: "wma"},
		{To: "aiff", Label: "Sang AIFF", OutExt: "aiff"},
		{To: "ac3", Label: "Sang AC3", OutExt: "ac3"},
		{To: "m4r", Label: "Sang M4R (Nhạc chuông iPhone)", OutExt: "m4r"},
		{To: "aud_mp3_128", Label: "Nén nhẹ (MP3 128kbps)", SeparatorBefore: true},
	})
	return ExtSpec{Ext: ext, Category: CatAudio, Primary: primary, More: more}
}

func buildProPDFSpec() ExtSpec {
	return ExtSpec{
		Ext:      ".pdf",
		Category: CatPDF,
		Primary: []TargetOption{
			{To: "docx", Label: "Sang Word (DOCX)", OutExt: "docx"},
			{To: "pdf_to_png", Label: "Xuất các trang sang PNG", SeparatorBefore: true},
			{To: "pdf_to_jpg", Label: "Xuất các trang sang JPG"},
		},
		More: []TargetOption{
			{To: "pdf_to_webp", Label: "Xuất sang WebP"},
			{To: "pdf_to_tiff", Label: "Xuất sang TIFF"},
		},
	}
}

func buildProDocTextSpec(ext string) ExtSpec {
	self := canonicalSelfExt(ext)
	return ExtSpec{
		Ext:      ext,
		Category: CatDocText,
		Primary:  []TargetOption{{To: "pdf", Label: "Sang PDF", OutExt: "pdf"}},
		More: filterOutSelf(self, []TargetOption{
			{To: "docx", Label: "Sang DOCX", OutExt: "docx"},
			{To: "txt", Label: "Sang TXT", OutExt: "txt"},
			{To: "html", Label: "Sang HTML", OutExt: "html"},
		}),
	}
}

func buildProDocSheetSpec(ext string) ExtSpec {
	self := canonicalSelfExt(ext)
	return ExtSpec{
		Ext:      ext,
		Category: CatDocSheet,
		Primary:  []TargetOption{{To: "pdf", Label: "Sang PDF", OutExt: "pdf"}},
		More: filterOutSelf(self, []TargetOption{
			{To: "xlsx", Label: "Sang XLSX", OutExt: "xlsx"},
			{To: "csv", Label: "Sang CSV", OutExt: "csv"},
		}),
	}
}

func buildProDocSlideSpec(ext string) ExtSpec {
	self := canonicalSelfExt(ext)
	return ExtSpec{
		Ext:      ext,
		Category: CatDocSlide,
		Primary:  []TargetOption{{To: "pdf", Label: "Sang PDF", OutExt: "pdf"}},
		More: filterOutSelf(self, []TargetOption{
			{To: "pptx", Label: "Sang PPTX", OutExt: "pptx"},
			{To: "pres_to_png", Label: "Xuất các slide sang PNG", SeparatorBefore: true},
			{To: "pres_to_jpg", Label: "Xuất các slide sang JPG"},
		}),
	}
}

func buildProSubtitleSpec(ext string) ExtSpec {
	self := canonicalSelfExt(ext)
	return ExtSpec{
		Ext:      ext,
		Category: CatSubtitle,
		Primary: filterOutSelf(self, []TargetOption{
			{To: "srt", Label: "Sang SRT", OutExt: "srt"},
			{To: "vtt", Label: "Sang VTT", OutExt: "vtt"},
		}),
		More: filterOutSelf(self, []TargetOption{
			{To: "ass", Label: "Sang ASS", OutExt: "ass"},
			{To: "sub_txt", Label: "Sang TXT (Chỉ lấy lời thoại)", SeparatorBefore: true},
		}),
	}
}

var (
	cachedLiteSpecs []ExtSpec
	cachedProSpecs  []ExtSpec
	proSpecMap      map[string]ExtSpec
)

func init() {
	// Build Lite Specs (21 popular formats including .pdf -> .docx, 1-tier)
	lite := make([]ExtSpec, 0, 21)
	for _, e := range liteVideoExts {
		lite = append(lite, buildLiteVideoSpec(e))
	}
	for _, e := range liteAudioExts {
		lite = append(lite, buildLiteAudioSpec(e))
	}
	for _, e := range liteImageExts {
		lite = append(lite, buildLiteImageSpec(e))
	}
	lite = append(lite,
		ExtSpec{Ext: ".pdf", Category: CatPDF, Primary: []TargetOption{{To: "docx", Label: "Sang Word (DOCX)", OutExt: "docx"}}},
		ExtSpec{Ext: ".docx", Category: CatDocText, Primary: []TargetOption{{To: "pdf", Label: "Sang PDF", OutExt: "pdf"}}},
		ExtSpec{Ext: ".xlsx", Category: CatDocSheet, Primary: []TargetOption{{To: "pdf", Label: "Sang PDF", OutExt: "pdf"}}},
		ExtSpec{Ext: ".pptx", Category: CatDocSlide, Primary: []TargetOption{{To: "pdf", Label: "Sang PDF", OutExt: "pdf"}}},
	)
	cachedLiteSpecs = lite

	// Build Pro Specs (103 formats, 2-tier)
	pro := make([]ExtSpec, 0, 108)
	for _, e := range proImageExts {
		pro = append(pro, buildProImageSpec(e))
	}
	for _, e := range proVideoExts {
		pro = append(pro, buildProVideoSpec(e))
	}
	for _, e := range proAudioExts {
		pro = append(pro, buildProAudioSpec(e))
	}
	pro = append(pro, buildProPDFSpec())
	for _, e := range proDocTextExts {
		pro = append(pro, buildProDocTextSpec(e))
	}
	for _, e := range proDocSheetExts {
		pro = append(pro, buildProDocSheetSpec(e))
	}
	for _, e := range proDocSlideExts {
		pro = append(pro, buildProDocSlideSpec(e))
	}
	for _, e := range proSubtitleExts {
		pro = append(pro, buildProSubtitleSpec(e))
	}
	cachedProSpecs = pro

	proSpecMap = make(map[string]ExtSpec, len(pro))
	for _, s := range pro {
		proSpecMap[s.Ext] = s
	}
}

// SpecsForEdition returns the context-menu specifications for "lite" or "pro".
func SpecsForEdition(edition string) []ExtSpec {
	if strings.EqualFold(strings.TrimSpace(edition), EditionPro) {
		return cachedProSpecs
	}
	return cachedLiteSpecs
}

// AllSpecs returns the specifications for the currently active runtime edition.
func AllSpecs() []ExtSpec {
	return SpecsForEdition(activeEdition)
}

// AllKnownExtensions returns every extension across Pro & Lite (used to clean stale keys when switching Pro <-> Lite).
func AllKnownExtensions() []string {
	out := make([]string, 0, len(cachedProSpecs))
	for _, s := range cachedProSpecs {
		out = append(out, s.Ext)
	}
	return out
}

// LookupExt returns the ExtSpec for a given file path or extension (uses full superset for CLI routing).
func LookupExt(pathOrExt string) (ExtSpec, bool) {
	ext := strings.ToLower(strings.TrimSpace(pathOrExt))
	if !strings.HasPrefix(ext, ".") {
		ext = strings.ToLower(filepath.Ext(ext))
	}
	s, ok := proSpecMap[ext]
	return s, ok
}

// IsRawCameraExt returns true if ext is a proprietary digital camera RAW format.
func IsRawCameraExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".cr2", ".cr3", ".nef", ".arw", ".dng", ".orf", ".rw2", ".raf", ".pef", ".srw", ".3fr", ".raw":
		return true
	}
	return false
}

// IsDocumentCategory returns true if the category uses Office/LibreOffice automation.
func IsDocumentCategory(cat Category) bool {
	return cat == CatDocText || cat == CatDocSheet || cat == CatDocSlide
}

// NormalizeTarget normalizes CLI --to values.
func NormalizeTarget(to string) string {
	t := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(to, ".")))
	switch t {
	case "jpeg", "jfif":
		return "jpg"
	case "tif":
		return "tiff"
	case "aif":
		return "aiff"
	case "mpg":
		return "mpeg"
	case "htm":
		return "html"
	case "ssa":
		return "ass"
	}
	return t
}
