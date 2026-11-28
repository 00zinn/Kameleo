package converter

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
)

// ConvertMedia handles Video and Audio conversions via hidden ffmpeg.exe using Max Quality presets.
func ConvertMedia(ctx context.Context, inputPath, target string) (string, error) {
	ffmpegPath, err := FindFFmpeg()
	if err != nil {
		return "", err
	}

	outPath := ReserveOutputPath(inputPath, target)
	defer func() {
		if _, statErr := os.Stat(outPath); statErr != nil {
			ReleaseOutputPath(outPath)
		}
	}()

	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", inputPath}

	switch target {
	case "mp4":
		// Max Quality: H.264 CRF 18, even dimensions guard for yuv420p compatibility, AAC 320kbps, faststart
		args = append(args,
			"-c:v", "libx264",
			"-crf", "18",
			"-preset", "fast",
			"-pix_fmt", "yuv420p",
			"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
			"-c:a", "aac",
			"-b:a", "320k",
			"-movflags", "+faststart",
			outPath,
		)
	case "gif":
		// Max Quality: 24fps, preserve full original resolution, 2-pass optimal 256-color palette
		args = append(args,
			"-vf", "fps=24,split[s0][s1];[s0]palettegen=max_colors=256:stats_mode=diff[p];[s1][p]paletteuse=dither=sierra2_4a",
			"-loop", "0",
			outPath,
		)
	case "mp3":
		args = append(args,
			"-vn",
			"-c:a", "libmp3lame",
			"-b:a", "320k",
			outPath,
		)
	case "wav":
		args = append(args,
			"-vn",
			"-c:a", "pcm_s16le",
			outPath,
		)
	case "flac":
		args = append(args,
			"-vn",
			"-c:a", "flac",
			"-compression_level", "8",
			outPath,
		)
	case "m4a":
		args = append(args,
			"-vn",
			"-c:a", "aac",
			"-b:a", "320k",
			"-movflags", "+faststart",
			outPath,
		)
	case "ogg":
		args = append(args,
			"-vn",
			"-c:a", "libvorbis",
			"-q:a", "9",
			outPath,
		)
	default:
		ReleaseOutputPath(outPath)
		return "", fmt.Errorf("định dạng media đích không hỗ trợ: %s", target)
	}

	var stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, ffmpegPath, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(outPath)
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("lỗi FFmpeg (%s): %s", target, msg)
	}
	return outPath, nil
}
