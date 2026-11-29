package formats

import "testing"

func TestLiteAndProEditionSpecs(t *testing.T) {
	// 1. Verify Lite Edition: 21 popular formats (including .pdf -> .docx), strictly 1-tier (More is empty), no AI targets, self hidden
	liteSpecs := SpecsForEdition(EditionLite)
	if len(liteSpecs) != 21 {
		t.Fatalf("expected exactly 21 Lite extensions, got %d", len(liteSpecs))
	}
	hasLitePDFToDOCX := false
	for _, s := range liteSpecs {
		if s.Ext == ".pdf" && len(s.Primary) == 1 && s.Primary[0].To == "docx" && s.Primary[0].Label == "Sang Word (DOCX)" {
			hasLitePDFToDOCX = true
		}
		if len(s.Primary) == 0 {
			t.Fatalf("Lite extension %s has empty Primary menu", s.Ext)
		}
		if len(s.More) != 0 {
			t.Fatalf("Lite extension %s must be 1-tier (expected 0 More items, got %d)", s.Ext, len(s.More))
		}
		self := canonicalSelfExt(s.Ext)
		for _, p := range s.Primary {
			if p.OutExt != "" && p.OutExt == self {
				t.Fatalf("Lite extension %s failed to hide redundant target %s", s.Ext, p.To)
			}
			if p.To == "srt" || p.To == "txt" {
				t.Fatalf("Lite extension %s should not include AI target %s", s.Ext, p.To)
			}
		}
	}
	if !hasLitePDFToDOCX {
		t.Fatalf("Lite edition missing .pdf -> Sang Word (DOCX)")
	}

	// 2. Verify Pro Edition: >= 100 formats, 2-tier menu, AI SRT & TXT present with exact labels on Video & Audio
	proSpecs := SpecsForEdition(EditionPro)
	if len(proSpecs) < 100 {
		t.Fatalf("expected >= 100 Pro extensions, got %d", len(proSpecs))
	}

	seen := make(map[string]bool)
	for _, s := range proSpecs {
		if seen[s.Ext] {
			t.Fatalf("duplicate Pro extension: %s", s.Ext)
		}
		seen[s.Ext] = true
		self := canonicalSelfExt(s.Ext)

		var srtLabel, txtLabel string
		for _, p := range s.Primary {
			if p.OutExt != "" && p.OutExt == self {
				t.Fatalf("Pro extension %s failed to hide redundant Primary target %s", s.Ext, p.To)
			}
			if p.To == "srt" {
				srtLabel = p.Label
			}
			if p.To == "txt" {
				txtLabel = p.Label
			}
		}
		if s.Category == CatVideo || s.Category == CatAudio {
			if srtLabel != "Tạo phụ đề có mốc thời gian (SRT)" {
				t.Fatalf("Pro %s unexpected SRT label: %q", s.Ext, srtLabel)
			}
			if txtLabel != "Ghi chép toàn bộ lời thoại (TXT)" {
				t.Fatalf("Pro %s unexpected TXT label: %q", s.Ext, txtLabel)
			}
		}
		for _, m := range s.More {
			if m.OutExt != "" && m.OutExt == self {
				t.Fatalf("Pro extension %s failed to hide redundant More target %s", s.Ext, m.To)
			}
		}
	}
}
