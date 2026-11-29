package whisper

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"kameleo/internal/logger"
	"kameleo/internal/notify"
)

type ModelSpec struct {
	ID       string
	FileName string
	Label    string
	SizeMB   int
	URL      string
}

var AvailableModels = []ModelSpec{
	{
		ID:       "base",
		FileName: "ggml-base.bin",
		Label:    "Nhanh & Nhẹ — Base (~142 MB, Mặc định)",
		SizeMB:   142,
		URL:      "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.bin",
	},
	{
		ID:       "small",
		FileName: "ggml-small-q5_1.bin",
		Label:    "Chính xác cao — Small Q5 (~181 MB, Khuyên dùng Tiếng Việt)",
		SizeMB:   181,
		URL:      "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small-q5_1.bin",
	},
	{
		ID:       "turbo",
		FileName: "ggml-large-v3-turbo-q5_0.bin",
		Label:    "Siêu chuẩn — Large-v3-Turbo Q5 (~547 MB)",
		SizeMB:   547,
		URL:      "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-large-v3-turbo-q5_0.bin",
	},
}

const (
	settingsKey           = `Software\Kameleo`
	modelValueName        = "WhisperModel"
	fallbackWhisperZipURL = "https://github.com/ggml-org/whisper.cpp/releases/download/b5907/whisper-bin-x64.zip"
)

// WhisperDir returns %LOCALAPPDATA%\Kameleo\whisper.
func WhisperDir() string {
	dir := filepath.Join(logger.AppDataDir(), "whisper")
	_ = os.MkdirAll(dir, 0755)
	return dir
}

// GetSelectedModel returns the user's chosen Whisper ModelSpec (defaults to "base").
func GetSelectedModel() ModelSpec {
	id := "base"
	if k, err := registry.OpenKey(registry.CURRENT_USER, settingsKey, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetStringValue(modelValueName); err == nil && v != "" {
			id = strings.ToLower(strings.TrimSpace(v))
		}
		_ = k.Close()
	}
	for _, m := range AvailableModels {
		if m.ID == id {
			return m
		}
	}
	return AvailableModels[0]
}

// SetSelectedModel persists the chosen Whisper model ID ("base", "small", "turbo") in HKCU\Software\Kameleo.
func SetSelectedModel(id string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, settingsKey, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(modelValueName, id)
}

// IsModelDownloaded checks if whisper-cli.exe and the specified model file already exist locally.
func IsModelDownloaded(m ModelSpec) bool {
	dir := WhisperDir()
	cliOk := fileValid(filepath.Join(dir, "whisper-cli.exe"), 50*1024)
	dllOk := fileValid(filepath.Join(dir, "whisper.dll"), 50*1024)
	modOk := fileValid(filepath.Join(dir, m.FileName), 20*1024*1024)
	return cliOk && dllOk && modOk
}

func fileValid(p string, minBytes int64) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Size() >= minBytes
}

// EnsureReady verifies that whisper-cli.exe (+ required ggml/whisper DLLs) and the active model exist
// in %LOCALAPPDATA%\Kameleo\whisper\, downloading them automatically on first use if missing.
func EnsureReady(ctx context.Context, iconPngPath string) (cliPath string, modelPath string, err error) {
	dir := WhisperDir()
	model := GetSelectedModel()
	cliPath = filepath.Join(dir, "whisper-cli.exe")
	modelPath = filepath.Join(dir, model.FileName)

	if IsModelDownloaded(model) {
		return cliPath, modelPath, nil
	}

	// Cross-process mutex so simultaneous jobs don't download twice
	mPtr, _ := syscall.UTF16PtrFromString(`Local\KameleoWhisperDownloadMutex`)
	hMutex, mErr := windows.CreateMutex(nil, false, mPtr)
	if mErr == nil && hMutex != 0 {
		defer windows.CloseHandle(hMutex)
		_, _ = windows.WaitForSingleObject(hMutex, windows.INFINITE)
		defer windows.ReleaseMutex(hMutex)
	}

	// Re-check after acquiring mutex
	if IsModelDownloaded(model) {
		return cliPath, modelPath, nil
	}

	needCLI := !fileValid(cliPath, 50*1024) || !fileValid(filepath.Join(dir, "whisper.dll"), 50*1024)
	needModel := !fileValid(modelPath, 20*1024*1024)

	totalApproxMB := 0
	if needCLI {
		totalApproxMB += 9
	}
	if needModel {
		totalApproxMB += model.SizeMB
	}
	if totalApproxMB < 145 && model.ID == "base" && needCLI && needModel {
		totalApproxMB = 145
	}

	notify.SendToast(
		"Kameleo — Tải AI nhận diện giọng nói",
		fmt.Sprintf("Đang tải mô hình AI nhận diện giọng nói lần đầu (~%d MB)...", totalApproxMB),
		iconPngPath,
		"",
		"",
	)
	logger.Info("Bắt đầu tải gói AI Whisper (needCLI=%v, model=%s)...", needCLI, model.FileName)

	if needCLI {
		if err := downloadAndExtractWhisperCLI(ctx, dir); err != nil {
			return "", "", fmt.Errorf("không thể tải bộ chạy whisper-cli.exe (kiểm tra kết nối mạng): %w", err)
		}
	}

	if needModel {
		if err := downloadFileAtomic(ctx, model.URL, modelPath); err != nil {
			return "", "", fmt.Errorf("không thể tải mô hình AI %s (kiểm tra kết nối mạng): %w", model.FileName, err)
		}
	}

	logger.Info("Đã tải xong bộ AI Whisper tại %s", dir)
	return cliPath, modelPath, nil
}

type ghRelease struct {
	Assets []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func resolveWhisperZipURL(ctx context.Context) string {
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "https://api.github.com/repos/ggml-org/whisper.cpp/releases?per_page=15", nil)
	if err != nil {
		return fallbackWhisperZipURL
	}
	req.Header.Set("User-Agent", "Kameleo-Converter/2.1")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fallbackWhisperZipURL
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fallbackWhisperZipURL
	}

	var releases []ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return fallbackWhisperZipURL
	}
	for _, r := range releases {
		for _, a := range r.Assets {
			if strings.EqualFold(a.Name, "whisper-bin-x64.zip") && a.BrowserDownloadURL != "" {
				return a.BrowserDownloadURL
			}
		}
	}
	return fallbackWhisperZipURL
}

func downloadAndExtractWhisperCLI(ctx context.Context, destDir string) error {
	zipURL := resolveWhisperZipURL(ctx)
	tmpZip := filepath.Join(destDir, "whisper-bin-x64.zip.part")
	defer os.Remove(tmpZip)

	if err := downloadFileAtomic(ctx, zipURL, tmpZip); err != nil {
		if zipURL != fallbackWhisperZipURL {
			if err2 := downloadFileAtomic(ctx, fallbackWhisperZipURL, tmpZip); err2 != nil {
				return err2
			}
		} else {
			return err
		}
	}

	zr, err := zip.OpenReader(tmpZip)
	if err != nil {
		return err
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := strings.ToLower(filepath.Base(f.Name))
		// Extract whisper-cli.exe and all required runtime DLLs (whisper.dll, ggml*.dll)
		keep := base == "whisper-cli.exe" || base == "main.exe" ||
			base == "whisper.dll" || strings.HasPrefix(base, "ggml") && strings.HasSuffix(base, ".dll")
		if !keep {
			continue
		}

		outName := filepath.Base(f.Name)
		if base == "main.exe" {
			// Legacy whisper.cpp fallback only if whisper-cli.exe doesn't exist
			if _, err := os.Stat(filepath.Join(destDir, "whisper-cli.exe")); err == nil {
				continue
			}
			outName = "whisper-cli.exe"
		}
		dstPath := filepath.Join(destDir, outName)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		outFile, err := os.Create(dstPath)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(outFile, rc)
		_ = outFile.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
	}

	if !fileValid(filepath.Join(destDir, "whisper-cli.exe"), 50*1024) {
		return fmt.Errorf("gói tải về không chứa whisper-cli.exe hợp lệ")
	}
	return nil
}

func downloadFileAtomic(ctx context.Context, urlStr, finalPath string) error {
	partPath := finalPath + ".download"
	_ = os.Remove(partPath)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Kameleo-Converter/2.1")

	client := &http.Client{Timeout: 45 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("máy chủ trả về mã HTTP %d", resp.StatusCode)
	}

	out, err := os.Create(partPath)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, resp.Body)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(partPath)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(partPath)
		return closeErr
	}
	_ = os.Remove(finalPath)
	return os.Rename(partPath, finalPath)
}
