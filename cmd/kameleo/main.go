package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"

	"kameleo/assets"
	"kameleo/internal/batch"
	"kameleo/internal/formats"
	"kameleo/internal/logger"
	"kameleo/internal/settings"
	"kameleo/internal/tray"
	"kameleo/internal/winreg"
)

// Edition is injected at compile time via -ldflags="-H windowsgui -s -w -X main.Edition=lite|pro".
var Edition = "lite"

func main() {
	formats.SetActiveEdition(Edition)

	// Allow bare `--batch-ui` without argument as well as `--batch-ui "file"`
	args := os.Args[1:]
	if len(args) > 0 {
		last := strings.ToLower(args[len(args)-1])
		if last == "--batch-ui" || last == "-batch-ui" {
			os.Args = append(os.Args, "")
		}
	}

	var (
		inputFlag      string
		toFlag         string
		presetFlag     string
		batchUIFlag    string
		trayFlag       bool
		settingsFlag   bool
		registerMenu   bool
		unregisterMenu bool
		protocolURI    string
	)

	flag.StringVar(&inputFlag, "input", "", "Đường dẫn tệp đầu vào cần chuyển đổi")
	flag.StringVar(&toFlag, "to", "", "Định dạng đích hoặc mã tác vụ nhanh")
	flag.StringVar(&presetFlag, "preset", "", "Tên Preset tùy chỉnh do người dùng thiết lập")
	flag.StringVar(&batchUIFlag, "batch-ui", "\x00", "Thêm tệp vào giao diện Chuyển đổi hàng loạt trên System Tray")
	flag.BoolVar(&trayFlag, "tray", false, "Chạy ở chế độ khay hệ thống (System Tray)")
	flag.BoolVar(&settingsFlag, "settings", false, "Mở cửa sổ Cài đặt & Tùy chỉnh Preset")
	flag.BoolVar(&registerMenu, "register-menu", false, "Đăng ký Menu ngữ cảnh chuột phải Windows theo phiên bản Lite/Pro")
	flag.BoolVar(&unregisterMenu, "unregister-menu", false, "Gỡ bỏ sạch 100% Menu ngữ cảnh chuột phải Windows")
	flag.StringVar(&protocolURI, "protocol", "", "Xử lý callback kameleo:// từ nút Mở thư mục trên Toast")
	flag.Parse()

	exePath, err := os.Executable()
	if err != nil {
		exePath = os.Args[0]
	}
	exePath, _ = filepath.Abs(exePath)

	if protocolURI != "" {
		winreg.HandleProtocolURI(protocolURI)
		return
	}

	if registerMenu {
		iconPngPath := assets.EnsureCachedIconPNG()
		winreg.EnsureUserIntegration(exePath, iconPngPath)
		if err := winreg.RegisterContextMenus(exePath); err != nil {
			logger.Error("Đăng ký menu chuột phải (%s) lỗi: %v", formats.ActiveEdition(), err)
			os.Exit(1)
		}
		logger.Info("Đã đăng ký Menu ngữ cảnh Kameleo (%s) cho %s", formats.ActiveEdition(), exePath)
		return
	}

	if unregisterMenu {
		if err := winreg.UnregisterContextMenus(); err != nil {
			logger.Error("Gỡ menu chuột phải lỗi: %v", err)
			os.Exit(1)
		}
		logger.Info("Đã gỡ sạch 100%% Menu ngữ cảnh chuột phải Kameleo")
		return
	}

	// Mixed-format Batch Convert UI (`Kameleo.exe --batch-ui "%1"`)
	if batchUIFlag != "\x00" {
		_ = tray.SendBatchFileToTray(exePath, batchUIFlag)
		return
	}

	if settingsFlag {
		_ = settings.Open(exePath, nil, nil, true)
		return
	}

	iconPngPath := assets.EnsureCachedIconPNG()

	if inputFlag != "" && (toFlag != "" || presetFlag != "") {
		_ = batch.SubmitOrCoordinate(exePath, iconPngPath, inputFlag, toFlag, presetFlag)
		return
	}

	tray.Run(exePath, iconPngPath)
}
