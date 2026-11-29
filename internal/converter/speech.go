//go:build pro

package converter

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"kameleo/internal/notify"
	"kameleo/internal/whisper"
)

// ConvertSpeechToText transcribes spoken audio from any Video or Audio file into .srt or continuous UTF-8 .txt
// using local offline whisper.cpp (downloading whisper-cli.exe + ggml-base.bin on first use if needed).
func ConvertSpeechToText(ctx context.Context, inputPath, target, iconPngPath string) (string, error) {
	target = strings.ToLower(strings.TrimPrefix(target, "."))
	if target != "srt" && target != "txt" {
		return "", fmt.Errorf("định dạng nhận diện giọng nói không hợp lệ: %s", target)
	}

	ffmpegPath, err := FindFFmpeg()
	if err != nil {
		return "", err
	}

	// 1. Ensure whisper-cli.exe + selected ggml model exist locally (downloads on first use with Toast)
	cliPath, modelPath, err := whisper.EnsureReady(ctx, iconPngPath)
	if err != nil {
		return "", err
	}

	// 2. Notify user that AI transcription is actively running
	notify.SendToast(
		"Kameleo Pro — Đang nhận diện giọng nói AI",
		fmt.Sprintf("Đang tạo tệp .%s cho: %s", strings.ToUpper(target), filepath.Base(inputPath)),
		iconPngPath,
		"",
		"",
	)

	// 3. Create ASCII-safe staging directory in TEMP so C++ fopen() works on all Unicode/Vietnamese filenames
	stageDir, err := os.MkdirTemp("", "kameleo_stt_*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stageDir)

	wavPath := filepath.Join(stageDir, "audio_16k.wav")

	// Extract 16kHz, mono, 16-bit PCM WAV required by whisper.cpp
	var ffStderr bytes.Buffer
	ffCmd := HiddenCommandContext(ctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", inputPath,
		"-vn",
		"-ar", "16000",
		"-ac", "1",
		"-c:a", "pcm_s16le",
		wavPath,
	)
	ffCmd.Stderr = &ffStderr
	if err := ffCmd.Run(); err != nil {
		errTxt := strings.ToLower(ffStderr.String())
		if strings.Contains(errTxt, "does not contain any stream") || strings.Contains(errTxt, "output file is empty") {
			return "", fmt.Errorf("video/tệp này không có kênh âm thanh để nhận diện giọng nói")
		}
		return "", fmt.Errorf("không thể trích xuất âm thanh từ tệp gốc: %s", strings.TrimSpace(ffStderr.String()))
	}

	if st, err := os.Stat(wavPath); err != nil || st.Size() < 8044 {
		return "", fmt.Errorf("âm thanh trong tệp quá ngắn (dưới 0.3 giây) hoặc rỗng, không thể tạo phụ đề")
	}

	// 4. Run whisper-cli.exe completely hidden
	outPrefix := filepath.Join(stageDir, "transcript")
	threads := runtime.NumCPU() / 2
	if threads < 2 {
		threads = 2
	}
	if threads > 8 {
		threads = 8
	}

	args := []string{
		"-m", modelPath,
		"-f", wavPath,
		"-l", "auto",
		"-t", strconv.Itoa(threads),
		"-of", outPrefix,
		"-np",
	}
	if target == "srt" {
		// Timed subtitle output (.srt) with word-boundary line wrapping
		args = append(args, "-ml", "42", "-sow", "-osrt")
	} else {
		// Continuous prose transcript (.txt) with -otxt -nt -l auto (no timestamps)
		args = append(args, "-otxt", "-nt")
	}

	var wStderr bytes.Buffer
	wCmd := HiddenCommandContext(ctx, cliPath, args...)
	wCmd.Dir = filepath.Dir(cliPath)
	wCmd.Stderr = &wStderr
	if err := wCmd.Run(); err != nil {
		return "", fmt.Errorf("AI Whisper xử lý thất bại: %s (%v)", strings.TrimSpace(wStderr.String()), err)
	}

	_ = os.Remove(wavPath)

	generatedPath := outPrefix + "." + target
	rawOut, err := os.ReadFile(generatedPath)
	if err != nil {
		return "", fmt.Errorf("AI Whisper không tạo ra tệp kết quả .%s", target)
	}

	cleaned := postProcessTranscript(string(rawOut), target)
	if strings.TrimSpace(cleaned) == "" {
		return "", fmt.Errorf("không phát hiện được giọng nói trong tệp âm thanh/video này")
	}

	// Write standard UTF-8 output next to original media file
	finalOut := ReserveOutputPath(inputPath, target)
	if err := os.WriteFile(finalOut, []byte(cleaned), 0644); err != nil {
		ReleaseOutputPath(finalOut)
		return "", err
	}
	return finalOut, nil
}
