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

func findBundledTool(exeName string) (string, error) {
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates := []string{
			filepath.Join(exeDir, "bin", exeName),
			filepath.Join(exeDir, exeName),
			filepath.Join(exeDir, "..", "bin", exeName),
			filepath.Join(exeDir, "..", "..", "bin", exeName),
		}
		for _, c := range candidates {
			if st, err := os.Stat(c); err == nil && !st.IsDir() {
				return filepath.Clean(c), nil
			}
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		for _, rel := range []string{
			filepath.Join(cwd, "bin", exeName),
			filepath.Join(cwd, "..", "..", "bin", exeName),
		} {
			if st, err := os.Stat(rel); err == nil && !st.IsDir() {
				return filepath.Clean(rel), nil
			}
		}
	}
	if p, err := exec.LookPath(exeName); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("không tìm thấy công cụ %s trong thư mục bin/ của Kameleo", exeName)
}

// FindFFmpeg locates bundled bin/ffmpeg.exe next to Kameleo.exe, falling back to PATH.
func FindFFmpeg() (string, error) {
	return findBundledTool("ffmpeg.exe")
}

// FindMagick locates bundled bin/magick.exe (ImageMagick Portable) next to Kameleo.exe, falling back to PATH.
func FindMagick() (string, error) {
	return findBundledTool("magick.exe")
}

// HiddenMagickCommand builds a hidden ImageMagick command with MAGICK_HOME / MAGICK_CONFIGURE_PATH set to its portable directory.
func HiddenMagickCommand(ctx context.Context, args ...string) (*exec.Cmd, error) {
	magickPath, err := FindMagick()
	if err != nil {
		return nil, err
	}
	magickDir := filepath.Dir(magickPath)
	cmd := HiddenCommandContext(ctx, magickPath, args...)
	cmd.Env = append(os.Environ(),
		"MAGICK_HOME="+magickDir,
		"MAGICK_CONFIGURE_PATH="+magickDir,
	)
	return cmd, nil
}
