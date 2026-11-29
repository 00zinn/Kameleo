package converter

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"kameleo/internal/config"
)

func buildVideoScaleFilter(maxRes string) string {
	switch maxRes {
	case "1080":
		return "scale=-2:'min(1080,ih)',scale=trunc(iw/2)*2:trunc(ih/2)*2"
	case "720":
		return "scale=-2:'min(720,ih)',scale=trunc(iw/2)*2:trunc(ih/2)*2"
	default:
		return "scale=trunc(iw/2)*2:trunc(ih/2)*2"
	}
}

// ConvertMedia handles all 22+ Video and 20+ Audio formats plus Video/Audio Quick Actions via hidden ffmpeg.exe,
// honoring the user's configured defaults in %LOCALAPPDATA%\Kameleo\config.json.
func ConvertMedia(ctx context.Context, inputPath, target string) (string, error) {
	ffmpegPath, err := FindFFmpeg()
	if err != nil {
		return "", err
	}

	if target == "vid_mute" {
		return muteVideo(ctx, ffmpegPath, inputPath)
	}

	defs := config.Load().Defaults
	crfStr := strconv.Itoa(defs.VideoCRF)
	speed := defs.VideoSpeed
	scaleFilter := buildVideoScaleFilter(defs.VideoMaxRes)
	mp3Bitrate := fmt.Sprintf("%dk", defs.AudioMP3Bitrate)

	compressCRF := defs.VideoCRF + 3
	if compressCRF < 28 {
		compressCRF = 28
	}
	if compressCRF > 32 {
		compressCRF = 32
	}

	var outPath string
	switch target {
	case "vid_compress":
		outPath = ReserveSuffixedOutputPath(inputPath, "_compressed", "mp4")
	case "vid_720p":
		outPath = ReserveSuffixedOutputPath(inputPath, "_720p", "mp4")
	case "vid_cover":
		outPath = ReserveSuffixedOutputPath(inputPath, "_cover", "jpg")
	case "aud_mp3_128":
		outPath = ReserveSuffixedOutputPath(inputPath, "_128k", "mp3")
	default:
		outPath = ReserveOutputPath(inputPath, target)
	}

	cleanup := func() {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
	}

	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", inputPath}

	switch target {
	// --- VIDEO FORMATS ---
	case "mp4", "mov":
		args = append(args,
			"-c:v", "libx264", "-crf", crfStr, "-preset", speed,
			"-pix_fmt", "yuv420p",
			"-vf", scaleFilter,
			"-c:a", "aac", "-b:a", "192k",
			"-movflags", "+faststart",
			outPath,
		)
	case "mkv":
		args = append(args,
			"-c:v", "libx264", "-crf", crfStr, "-preset", speed,
			"-pix_fmt", "yuv420p",
			"-vf", scaleFilter,
			"-c:a", "aac", "-b:a", "192k",
			outPath,
		)
	case "webm":
		args = append(args,
			"-c:v", "libvpx-vp9", "-crf", crfStr, "-b:v", "0", "-deadline", "good", "-cpu-used", "2",
			"-vf", scaleFilter,
			"-c:a", "libopus", "-b:a", "192k",
			outPath,
		)
	case "avi":
		args = append(args,
			"-c:v", "mpeg4", "-q:v", "4",
			"-vf", scaleFilter,
			"-c:a", "libmp3lame", "-b:a", mp3Bitrate,
			outPath,
		)
	case "wmv":
		args = append(args,
			"-c:v", "wmv2", "-q:v", "4",
			"-vf", scaleFilter,
			"-c:a", "wmav2", "-b:a", "192k",
			outPath,
		)
	case "mpeg":
		args = append(args,
			"-c:v", "mpeg2video", "-q:v", "4",
			"-vf", scaleFilter,
			"-c:a", "mp2", "-b:a", "192k",
			outPath,
		)
	case "gif":
		args = append(args,
			"-vf", "fps=20,split[s0][s1];[s0]palettegen=max_colors=256:stats_mode=diff[p];[s1][p]paletteuse=dither=sierra2_4a",
			"-loop", "0",
			outPath,
		)

	// --- VIDEO QUICK ACTIONS ---
	case "vid_compress":
		args = append(args,
			"-c:v", "libx264", "-crf", strconv.Itoa(compressCRF), "-preset", "medium",
			"-pix_fmt", "yuv420p",
			"-vf", scaleFilter,
			"-c:a", "aac", "-b:a", "128k",
			"-movflags", "+faststart",
			outPath,
		)
	case "vid_720p":
		args = append(args,
			"-c:v", "libx264", "-crf", "30", "-preset", "fast",
			"-pix_fmt", "yuv420p",
			"-vf", "scale=-2:'min(720,ih)',scale=trunc(iw/2)*2:trunc(ih/2)*2",
			"-c:a", "aac", "-b:a", "96k",
			"-movflags", "+faststart",
			outPath,
		)
	case "vid_cover":
		args = append(args,
			"-vf", "thumbnail=120",
			"-frames:v", "1",
			"-q:v", "2",
			outPath,
		)

	// --- AUDIO FORMATS ---
	case "mp3":
		args = append(args, "-vn", "-c:a", "libmp3lame", "-b:a", mp3Bitrate, outPath)
	case "aud_mp3_128":
		args = append(args, "-vn", "-c:a", "libmp3lame", "-b:a", "128k", outPath)
	case "wav":
		args = append(args, "-vn", "-c:a", "pcm_s16le", outPath)
	case "flac":
		args = append(args, "-vn", "-c:a", "flac", "-compression_level", "8", outPath)
	case "m4a":
		args = append(args, "-vn", "-c:a", "aac", "-b:a", mp3Bitrate, "-movflags", "+faststart", outPath)
	case "ogg":
		args = append(args, "-vn", "-c:a", "libvorbis", "-q:a", "7", outPath)
	case "aac":
		args = append(args, "-vn", "-c:a", "aac", "-b:a", mp3Bitrate, "-f", "adts", outPath)
	case "opus":
		args = append(args, "-vn", "-c:a", "libopus", "-b:a", mp3Bitrate, outPath)
	case "wma":
		args = append(args, "-vn", "-c:a", "wmav2", "-b:a", "192k", "-f", "asf", outPath)
	case "aiff":
		args = append(args, "-vn", "-c:a", "pcm_s16be", "-f", "aiff", outPath)
	case "ac3":
		args = append(args, "-vn", "-c:a", "ac3", "-b:a", "384k", outPath)
	case "m4r":
		args = append(args, "-t", "40", "-vn", "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", "-f", "ipod", outPath)

	default:
		ReleaseOutputPath(outPath)
		return "", fmt.Errorf("định dạng media đích không hỗ trợ: %s", target)
	}

	var stderr bytes.Buffer
	cmd := HiddenCommandContext(ctx, ffmpegPath, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		cleanup()
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("lỗi FFmpeg (%s): %s", target, msg)
	}
	return outPath, nil
}

func muteVideo(ctx context.Context, ffmpegPath, inputPath string) (string, error) {
	outPath := ReserveSuffixedOutputPath(inputPath, "_muted", "mp4")
	copyCmd := HiddenCommandContext(ctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", inputPath,
		"-an", "-c:v", "copy", "-movflags", "+faststart",
		outPath,
	)
	if err := copyCmd.Run(); err == nil {
		if st, err := os.Stat(outPath); err == nil && st.Size() > 0 {
			return outPath, nil
		}
	}

	defs := config.Load().Defaults
	var stderr bytes.Buffer
	encCmd := HiddenCommandContext(ctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", inputPath,
		"-an", "-c:v", "libx264", "-crf", strconv.Itoa(defs.VideoCRF), "-preset", defs.VideoSpeed,
		"-pix_fmt", "yuv420p", "-vf", buildVideoScaleFilter(defs.VideoMaxRes),
		"-movflags", "+faststart",
		outPath,
	)
	encCmd.Stderr = &stderr
	if err := encCmd.Run(); err != nil {
		_ = os.Remove(outPath)
		ReleaseOutputPath(outPath)
		return "", fmt.Errorf("lỗi tắt tiếng video: %s", strings.TrimSpace(stderr.String()))
	}
	return outPath, nil
}
