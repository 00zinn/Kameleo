package converter

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kameleo/internal/config"
	"kameleo/internal/formats"
)

// ConvertWithPreset executes a user-defined CustomPreset (--preset "<name>") on inputPath.
func ConvertWithPreset(ctx context.Context, inputPath, presetQuery string) (string, error) {
	absIn, err := filepath.Abs(inputPath)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(absIn)
	if err != nil || st.IsDir() {
		return "", fmt.Errorf("không tìm thấy tệp đầu vào: %s", filepath.Base(inputPath))
	}

	cfg := config.Load()
	preset, ok := cfg.FindPreset(presetQuery)
	if !ok {
		return "", fmt.Errorf("không tìm thấy Preset tùy chỉnh '%s' trong cài đặt Kameleo", presetQuery)
	}

	switch preset.Category {
	case "video":
		return runVideoPreset(ctx, absIn, preset, cfg.Defaults)
	case "audio":
		return runAudioPreset(ctx, absIn, preset, cfg.Defaults)
	case "image":
		return runImagePreset(ctx, absIn, preset, cfg.Defaults)
	default:
		return "", fmt.Errorf("nhóm Preset không hợp lệ: %s", preset.Category)
	}
}

func runVideoPreset(ctx context.Context, inputPath string, p config.CustomPreset, defs config.GeneralSettings) (string, error) {
	ffmpegPath, err := FindFFmpeg()
	if err != nil {
		return "", err
	}
	target := formats.NormalizeTarget(p.Format)

	// Audio-extraction preset applied to Video
	if target == "mp3" || target == "wav" || target == "m4a" || target == "flac" || target == "ogg" || target == "aac" || target == "opus" {
		return runAudioPreset(ctx, inputPath, p, defs)
	}

	crf := p.VideoCRF
	if crf < 18 || crf > 32 {
		crf = defs.VideoCRF
	}
	speed := p.VideoSpeed
	if speed != "fast" && speed != "medium" {
		speed = defs.VideoSpeed
	}
	audBitrate := p.AudioBitrate
	if audBitrate <= 0 {
		audBitrate = defs.AudioMP3Bitrate
	}

	var vfParts []string
	switch p.Rotate {
	case 90:
		vfParts = append(vfParts, "transpose=1")
	case 180:
		vfParts = append(vfParts, "transpose=2,transpose=2")
	case 270:
		vfParts = append(vfParts, "transpose=2")
	}
	if p.MaxWidth > 0 {
		vfParts = append(vfParts, fmt.Sprintf("scale='min(%d,iw)':-2", p.MaxWidth))
	}
	vfParts = append(vfParts, "scale=trunc(iw/2)*2:trunc(ih/2)*2")
	vf := strings.Join(vfParts, ",")

	outPath := ReserveOutputPath(inputPath, target)
	cleanup := func() {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
	}

	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", inputPath}
	if target == "gif" {
		gifVF := "fps=18"
		if p.Rotate == 90 {
			gifVF = "transpose=1," + gifVF
		} else if p.Rotate == 180 {
			gifVF = "transpose=2,transpose=2," + gifVF
		} else if p.Rotate == 270 {
			gifVF = "transpose=2," + gifVF
		}
		if p.MaxWidth > 0 {
			gifVF += fmt.Sprintf(",scale='min(%d,iw)':-1:flags=lanczos", p.MaxWidth)
		}
		gifVF += ",split[s0][s1];[s0]palettegen=max_colors=256[p];[s1][p]paletteuse=dither=sierra2_4a"
		args = append(args, "-vf", gifVF, "-loop", "0", outPath)
	} else {
		switch target {
		case "webm":
			args = append(args, "-c:v", "libvpx-vp9", "-crf", strconv.Itoa(crf), "-b:v", "0", "-vf", vf)
			if p.MuteVideo {
				args = append(args, "-an")
			} else {
				args = append(args, "-c:a", "libopus", "-b:a", fmt.Sprintf("%dk", audBitrate))
			}
		case "avi":
			args = append(args, "-c:v", "mpeg4", "-q:v", "4", "-vf", vf)
			if p.MuteVideo {
				args = append(args, "-an")
			} else {
				args = append(args, "-c:a", "libmp3lame", "-b:a", fmt.Sprintf("%dk", audBitrate))
			}
		default:
			args = append(args, "-c:v", "libx264", "-crf", strconv.Itoa(crf), "-preset", speed, "-pix_fmt", "yuv420p", "-vf", vf)
			if p.MuteVideo {
				args = append(args, "-an")
			} else {
				args = append(args, "-c:a", "aac", "-b:a", fmt.Sprintf("%dk", audBitrate))
			}
			if target == "mp4" || target == "mov" {
				args = append(args, "-movflags", "+faststart")
			}
		}
		args = append(args, outPath)
	}

	var stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, ffmpegPath, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		cleanup()
		return "", fmt.Errorf("Preset '%s' lỗi: %s", p.Name, strings.TrimSpace(stderr.String()))
	}
	return outPath, nil
}

func runAudioPreset(ctx context.Context, inputPath string, p config.CustomPreset, defs config.GeneralSettings) (string, error) {
	ffmpegPath, err := FindFFmpeg()
	if err != nil {
		return "", err
	}
	target := formats.NormalizeTarget(p.Format)
	br := p.AudioBitrate
	if br <= 0 {
		br = defs.AudioMP3Bitrate
	}
	brStr := fmt.Sprintf("%dk", br)

	outPath := ReserveOutputPath(inputPath, target)
	cleanup := func() {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
	}

	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", inputPath, "-vn"}
	switch target {
	case "mp3":
		args = append(args, "-c:a", "libmp3lame", "-b:a", brStr)
	case "wav":
		args = append(args, "-c:a", "pcm_s16le")
	case "flac":
		args = append(args, "-c:a", "flac", "-compression_level", "8")
	case "m4a":
		args = append(args, "-c:a", "aac", "-b:a", brStr, "-movflags", "+faststart")
	case "ogg":
		args = append(args, "-c:a", "libvorbis", "-b:a", brStr)
	case "aac":
		args = append(args, "-c:a", "aac", "-b:a", brStr, "-f", "adts")
	case "opus":
		args = append(args, "-c:a", "libopus", "-b:a", brStr)
	case "m4r":
		args = append(args, "-t", "40", "-c:a", "aac", "-b:a", brStr, "-movflags", "+faststart", "-f", "ipod")
	default:
		ReleaseOutputPath(outPath)
		return "", fmt.Errorf("định dạng âm thanh trong Preset chưa hỗ trợ: %s", target)
	}
	args = append(args, outPath)

	var stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, ffmpegPath, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		cleanup()
		return "", fmt.Errorf("Preset '%s' lỗi: %s", p.Name, strings.TrimSpace(stderr.String()))
	}
	return outPath, nil
}

func runImagePreset(ctx context.Context, inputPath string, p config.CustomPreset, defs config.GeneralSettings) (string, error) {
	target := formats.NormalizeTarget(p.Format)
	qual := p.ImageQuality
	if qual < 50 || qual > 100 {
		qual = defs.ImageQuality
	}

	// Pure-Go / FFmpeg path when magick.exe is absent (Lite Edition!) or target is ico/pdf
	_, magickErr := FindMagick()
	if target == "ico" || target == "pdf" || magickErr != nil {
		if target == "webp" {
			return convertImageToWebPViaFFmpegOpts(ctx, inputPath, qual, p.MaxWidth, p.Rotate, "")
		}
		img, err := DecodeImageFile(ctx, inputPath)
		if err != nil {
			return "", err
		}
		if p.Rotate != 0 {
			img = rotateClockwisePureGo(img, p.Rotate)
		}
		img = resizeMaxWidthPureGo(img, p.MaxWidth)

		outPath := ReserveOutputPath(inputPath, target)
		cleanup := func() {
			_ = os.Remove(outPath)
			ReleaseOutputPath(outPath)
		}
		if target == "ico" {
			f, err := os.Create(outPath)
			if err != nil {
				ReleaseOutputPath(outPath)
				return "", err
			}
			err = EncodeMultiICO(f, img, StandardIconSizes)
			_ = f.Close()
			if err != nil {
				cleanup()
				return "", err
			}
			return outPath, nil
		}
		if target == "pdf" {
			tmpPNG, err := os.CreateTemp("", "kameleo_preset_*.png")
			if err != nil {
				ReleaseOutputPath(outPath)
				return "", err
			}
			tmpPath := tmpPNG.Name()
			_ = tmpPNG.Close()
			defer os.Remove(tmpPath)
			if err := writePureGoImageWithQuality(img, tmpPath, "png", 100); err != nil {
				cleanup()
				return "", err
			}
			if err := RenderImagesToPDF(ctx, []string{tmpPath}, outPath); err != nil {
				cleanup()
				return "", err
			}
			return outPath, nil
		}
		if target == "jpg" || target == "png" || target == "bmp" {
			if err := writePureGoImageWithQuality(img, outPath, target, qual); err != nil {
				cleanup()
				return "", err
			}
			return outPath, nil
		}
		cleanup()
		return "", fmt.Errorf("định dạng '%s' cần phiên bản Kameleo Pro", target)
	}

	// Pro ImageMagick path
	outPath := ReserveOutputPath(inputPath, target)
	cleanup := func() {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
	}

	args := []string{magickSingleFrameInput(inputPath), "-auto-orient"}
	if p.Rotate != 0 {
		args = append(args, "-rotate", strconv.Itoa(p.Rotate))
	}
	if p.MaxWidth > 0 {
		args = append(args, "-resize", fmt.Sprintf("%dx>", p.MaxWidth))
	}
	if target == "jpg" {
		args = append(args, "-background", "white", "-alpha", "remove", "-alpha", "off", "-quality", strconv.Itoa(qual))
	} else if target == "webp" || target == "avif" {
		args = append(args, "-quality", strconv.Itoa(qual))
	} else if target == "png" {
		args = append(args, "-define", "png:compression-level=9")
	}
	args = append(args, outPath)

	cmd, err := HiddenMagickCommand(ctx, args...)
	if err != nil {
		ReleaseOutputPath(outPath)
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		cleanup()
		return "", fmt.Errorf("Preset '%s' lỗi: %s", p.Name, strings.TrimSpace(stderr.String()))
	}
	return outPath, nil
}
