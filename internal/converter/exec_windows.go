package converter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

const createNoWindow = 0x08000000

// HiddenCommandContext creates an exec.Cmd configured so Windows never flashes a black console window.
func HiddenCommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	return cmd
}

// FindFFmpeg locates bundled bin/ffmpeg.exe next to Kameleo.exe, falling back to PATH.
func FindFFmpeg() (string, error) {
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates := []string{
			filepath.Join(exeDir, "bin", "ffmpeg.exe"),
			filepath.Join(exeDir, "ffmpeg.exe"),
			filepath.Join(exeDir, "..", "bin", "ffmpeg.exe"),
		}
		for _, c := range candidates {
			if st, err := os.Stat(c); err == nil && !st.IsDir() {
				return filepath.Clean(c), nil
			}
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		c := filepath.Join(cwd, "bin", "ffmpeg.exe")
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, nil
		}
	}
	if p, err := exec.LookPath("ffmpeg.exe"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("không tìm thấy bin/ffmpeg.exe đi kèm Kameleo")
}
