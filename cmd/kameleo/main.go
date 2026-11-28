package main

import (
	"flag"
	"os"
	"path/filepath"

	"kameleo/assets"
	"kameleo/internal/batch"
	"kameleo/internal/logger"
	"kameleo/internal/tray"
	"kameleo/internal/winreg"
)

func main() {
	var (
		inputFlag      string
		toFlag         string
		trayFlag       bool
		registerMenu   bool
		unregisterMenu bool
		protocolURI    string
	)

	flag.StringVar(&inputFlag, "input", "", "Đường dẫn tệp đầu vào cần chuyển đổi")
	flag.StringVar(&toFlag, "to", "", "Định dạng đích (mp4, mp3, wav, gif, flac, m4a, ogg, png, jpg, webp, bmp, ico, pdf, pdf_merge)")
	flag.BoolVar(&trayFlag, "tray", false, "Chạy ở chế độ khay hệ thống (System Tray)")
	flag.BoolVar(&registerMenu, "register-menu", false, "Đăng ký Menu ngữ cảnh chuột phải Windows")
	flag.BoolVar(&unregisterMenu, "unregister-menu", false, "Gỡ bỏ Menu ngữ cảnh chuột phải Windows")
	flag.StringVar(&protocolURI, "protocol", "", "Xử lý callback kameleo:// từ nút Mở thư mục trên Toast")
	flag.Parse()

	exePath, err := os.Executable()
	if err != nil {
		exePath = os.Args[0]
	}
	exePath, _ = filepath.Abs(exePath)

	// 1. Toast protocol callback ("Mở thư mục" button -> explorer /select)
	if protocolURI != "" {
		winreg.HandleProtocolURI(protocolURI)
		return
	}

	// 2. Installer / Administrative Registry hooks
	if registerMenu {
		iconPngPath := assets.EnsureCachedIconPNG()
		winreg.EnsureUserIntegration(exePath, iconPngPath)
		if err := winreg.RegisterContextMenus(exePath); err != nil {
			logger.Error("Đăng ký menu chuột phải lỗi: %v", err)
			os.Exit(1)
		}
		logger.Info("Đã đăng ký Menu ngữ cảnh chuột phải cho %s", exePath)
		return
	}

	if unregisterMenu {
		if err := winreg.UnregisterContextMenus(); err != nil {
			logger.Error("Gỡ menu chuột phải lỗi: %v", err)
			os.Exit(1)
		}
		logger.Info("Đã gỡ sạch Menu ngữ cảnh chuột phải Kameleo")
		return
	}

	iconPngPath := assets.EnsureCachedIconPNG()

	// 3. Headless CLI conversion mode (invoked from Windows Right-Click Context Menu)
	if inputFlag != "" && toFlag != "" {
		_ = batch.SubmitOrCoordinate(exePath, iconPngPath, inputFlag, toFlag)
		return
	}

	// 4. Default / --tray mode: Ultra-lightweight System Tray daemon
	tray.Run(exePath, iconPngPath)
}
