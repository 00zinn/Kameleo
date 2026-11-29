package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"kameleo/internal/logger"
)

type GeneralSettings struct {
	VideoCRF        int    `json:"video_crf"`          // 18..32, default 26
	VideoMaxRes     string `json:"video_max_res"`      // "original", "1080", "720"
	VideoSpeed      string `json:"video_speed"`        // "fast", "medium"
	AudioMP3Bitrate int    `json:"audio_mp3_bitrate"`  // 128, 192, 320
	ImageQuality    int    `json:"image_quality"`      // 50..100, default 82
	ImageMaxWidth   int    `json:"image_max_width"`    // 0 = original, >0 = max px width
	OutputDirMode   string `json:"output_dir_mode"`    // "same" or "custom"
	CustomOutputDir string `json:"custom_output_dir"`  // path when output_dir_mode == "custom"
	DeleteOriginal  bool   `json:"delete_original"`    // send source file to Windows Recycle Bin after success
}

type CustomPreset struct {
	ID           string `json:"id"`
	Name         string `json:"name"`          // Display label on Windows Context Menu & --preset value
	Category     string `json:"category"`      // "video", "audio", "image"
	Format       string `json:"format"`        // e.g. "mp4", "mp3", "jpg", "webp", "png", "gif"...
	VideoCRF     int    `json:"video_crf"`     // 18..32 (0 = use default)
	VideoSpeed   string `json:"video_speed"`   // "fast", "medium"
	AudioBitrate int    `json:"audio_bitrate"` // kbps: 64, 128, 192, 256, 320
	ImageQuality int    `json:"image_quality"` // 50..100
	MaxWidth     int    `json:"max_width"`     // 0 = keep original, >0 = max width px
	Rotate       int    `json:"rotate"`        // 0, 90, 180, 270 degrees clockwise
	MuteVideo    bool   `json:"mute_video"`    // strip audio track (-an)
}

type AppConfig struct {
	Defaults GeneralSettings `json:"defaults"`
	Presets  []CustomPreset  `json:"presets"`
}

var cfgMu sync.Mutex

// ConfigPath returns %LOCALAPPDATA%\Kameleo\config.json.
func ConfigPath() string {
	return filepath.Join(logger.AppDataDir(), "config.json")
}

// DefaultConfig returns balanced optimal defaults when config.json does not exist yet.
func DefaultConfig() AppConfig {
	return AppConfig{
		Defaults: GeneralSettings{
			VideoCRF:        26,
			VideoMaxRes:     "original",
			VideoSpeed:      "fast",
			AudioMP3Bitrate: 192,
			ImageQuality:    82,
			ImageMaxWidth:   0,
			OutputDirMode:   "same",
			CustomOutputDir: "",
			DeleteOriginal:  false,
		},
		Presets: []CustomPreset{},
	}
}

// Sanitize normalizes and clamps out-of-range fields on an AppConfig.
func (c *AppConfig) Sanitize() {
	if c.Defaults.VideoCRF < 18 || c.Defaults.VideoCRF > 32 {
		c.Defaults.VideoCRF = 26
	}
	switch c.Defaults.VideoMaxRes {
	case "original", "1080", "720":
	default:
		c.Defaults.VideoMaxRes = "original"
	}
	if c.Defaults.VideoSpeed != "fast" && c.Defaults.VideoSpeed != "medium" {
		c.Defaults.VideoSpeed = "fast"
	}
	switch c.Defaults.AudioMP3Bitrate {
	case 128, 192, 320:
	default:
		c.Defaults.AudioMP3Bitrate = 192
	}
	if c.Defaults.ImageQuality < 50 || c.Defaults.ImageQuality > 100 {
		c.Defaults.ImageQuality = 82
	}
	if c.Defaults.ImageMaxWidth < 0 {
		c.Defaults.ImageMaxWidth = 0
	}
	if c.Defaults.OutputDirMode != "custom" {
		c.Defaults.OutputDirMode = "same"
	}
	c.Defaults.CustomOutputDir = strings.TrimSpace(c.Defaults.CustomOutputDir)
	if c.Defaults.OutputDirMode == "custom" && c.Defaults.CustomOutputDir == "" {
		c.Defaults.OutputDirMode = "same"
	}

	cleaned := make([]CustomPreset, 0, len(c.Presets))
	seenNames := make(map[string]bool)
	for i, p := range c.Presets {
		p.Name = strings.TrimSpace(strings.ReplaceAll(p.Name, `"`, `'`))
		if p.Name == "" {
			continue
		}
		nameKey := strings.ToLower(p.Name)
		if seenNames[nameKey] {
			continue
		}
		seenNames[nameKey] = true

		p.Category = strings.ToLower(strings.TrimSpace(p.Category))
		if p.Category != "video" && p.Category != "audio" && p.Category != "image" {
			continue
		}
		p.Format = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p.Format), "."))
		if p.Format == "" {
			continue
		}
		if strings.TrimSpace(p.ID) == "" {
			p.ID = fmt.Sprintf("preset_%d", i+1)
		}
		if p.VideoCRF != 0 && (p.VideoCRF < 18 || p.VideoCRF > 32) {
			p.VideoCRF = c.Defaults.VideoCRF
		}
		if p.VideoSpeed != "fast" && p.VideoSpeed != "medium" {
			p.VideoSpeed = c.Defaults.VideoSpeed
		}
		if p.AudioBitrate <= 0 {
			p.AudioBitrate = c.Defaults.AudioMP3Bitrate
		}
		if p.ImageQuality < 50 || p.ImageQuality > 100 {
			p.ImageQuality = c.Defaults.ImageQuality
		}
		if p.MaxWidth < 0 {
			p.MaxWidth = 0
		}
		switch p.Rotate {
		case 0, 90, 180, 270:
		default:
			p.Rotate = 0
		}
		cleaned = append(cleaned, p)
	}
	c.Presets = cleaned
}

// Load reads %LOCALAPPDATA%\Kameleo\config.json, returning DefaultConfig() if missing or unreadable.
func Load() AppConfig {
	cfgMu.Lock()
	defer cfgMu.Unlock()

	cfg := DefaultConfig()
	raw, err := os.ReadFile(ConfigPath())
	if err != nil {
		return cfg
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		logger.Error("Đọc config.json lỗi, dùng cấu hình mặc định: %v", err)
		return DefaultConfig()
	}
	cfg.Sanitize()
	return cfg
}

// Save atomically writes AppConfig to %LOCALAPPDATA%\Kameleo\config.json.
func Save(cfg AppConfig) error {
	cfgMu.Lock()
	defer cfgMu.Unlock()

	cfg.Sanitize()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	p := ConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	_ = os.Remove(p)
	return os.Rename(tmp, p)
}

// PresetsForCategory returns custom presets matching "video", "audio", or "image".
func (c AppConfig) PresetsForCategory(cat string) []CustomPreset {
	cat = strings.ToLower(strings.TrimSpace(cat))
	var out []CustomPreset
	for _, p := range c.Presets {
		if p.Category == cat {
			out = append(out, p)
		}
	}
	return out
}

// FindPreset locates a CustomPreset by exact Name (case-insensitive) or ID.
func (c AppConfig) FindPreset(nameOrID string) (CustomPreset, bool) {
	q := strings.TrimSpace(nameOrID)
	if q == "" {
		return CustomPreset{}, false
	}
	for _, p := range c.Presets {
		if strings.EqualFold(p.Name, q) || strings.EqualFold(p.ID, q) {
			return p, true
		}
	}
	return CustomPreset{}, false
}
