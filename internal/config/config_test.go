package config

import (
	"os"
	"testing"
)

func TestDefaultAndSaveLoadPresets(t *testing.T) {
	cfgFile := ConfigPath()
	origBytes, hadOrig := os.ReadFile(cfgFile)
	_ = os.Remove(cfgFile)
	defer func() {
		if hadOrig == nil {
			_ = os.WriteFile(cfgFile, origBytes, 0644)
		} else {
			_ = os.Remove(cfgFile)
		}
	}()

	// 1. Missing config.json -> optimal defaults
	def := Load()
	if def.Defaults.VideoCRF != 26 || def.Defaults.ImageQuality != 82 || def.Defaults.AudioMP3Bitrate != 192 || def.Defaults.DeleteOriginal {
		t.Fatalf("unexpected default settings: %+v", def.Defaults)
	}

	// 2. Save & Load with Custom Presets + Sanitize clamping
	custom := DefaultConfig()
	custom.Defaults.VideoCRF = 99 // should clamp back to 26
	custom.Presets = []CustomPreset{
		{
			Name:         "Video gửi Zalo 720p",
			Category:     "video",
			Format:       "mp4",
			VideoCRF:     28,
			VideoSpeed:   "fast",
			AudioBitrate: 128,
			MaxWidth:     1280,
		},
		{
			Name:         "Ảnh đăng web 1080px WebP",
			Category:     "image",
			Format:       "webp",
			ImageQuality: 80,
			MaxWidth:     1080,
		},
	}
	if err := Save(custom); err != nil {
		t.Fatalf("Save config failed: %v", err)
	}

	loaded := Load()
	if loaded.Defaults.VideoCRF != 26 {
		t.Fatalf("expected sanitized VideoCRF 26, got %d", loaded.Defaults.VideoCRF)
	}
	if len(loaded.PresetsForCategory("video")) != 1 || len(loaded.PresetsForCategory("image")) != 1 {
		t.Fatalf("unexpected category preset count: %+v", loaded.Presets)
	}
	p, ok := loaded.FindPreset("Ảnh đăng web 1080px WebP")
	if !ok || p.Format != "webp" || p.MaxWidth != 1080 {
		t.Fatalf("FindPreset failed: ok=%v, p=%+v", ok, p)
	}
}
