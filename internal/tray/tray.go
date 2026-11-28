package tray

import (
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/energye/systray"
	"golang.org/x/sys/windows"

	"kameleo/assets"
	"kameleo/internal/logger"
	"kameleo/internal/notify"
	"kameleo/internal/winreg"
)

var (
	kernel32                    = windows.NewLazySystemDLL("kernel32.dll")
	procEmptyWorkingSet         = kernel32.NewProc("K32EmptyWorkingSet")
	procSetProcessWorkingSetSz  = kernel32.NewProc("SetProcessWorkingSetSize")
	procGetCurrentProcess       = kernel32.NewProc("GetCurrentProcess")
)

func trimMemoryWorkingSet() {
	runtime.GC()
	debug.FreeOSMemory()
	hProc, _, _ := procGetCurrentProcess.Call()
	if err := procSetProcessWorkingSetSz.Find(); err == nil {
		_, _, _ = procSetProcessWorkingSetSz.Call(hProc, ^uintptr(0), ^uintptr(0))
	}
	if err := procEmptyWorkingSet.Find(); err == nil {
		_, _, _ = procEmptyWorkingSet.Call(hProc)
	}
}

func singleInstanceMutexName() string {
	user := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return '_'
	}, os.Getenv("USERNAME"))
	if user == "" {
		user = "default"
	}
	return `Local\KameleoTraySingleInstance_` + user
}

// Run starts the ultra-lightweight Kameleo System Tray daemon (<15MB RAM).
func Run(exePath, iconPngPath string) {
	// Ensure single tray instance per logged-in user
	mPtr, _ := syscall.UTF16PtrFromString(singleInstanceMutexName())
	hMutex, err := windows.CreateMutex(nil, true, mPtr)
	if err != nil {
		if err == windows.ERROR_ALREADY_EXISTS {
			if hMutex != 0 {
				_ = windows.CloseHandle(hMutex)
			}
			return
		}
	}
	defer func() {
		if hMutex != 0 {
			_ = windows.ReleaseMutex(hMutex)
			_ = windows.CloseHandle(hMutex)
		}
	}()

	// Aggressive Go runtime tuning for minimal idle memory footprint (<10MB RAM)
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(30)
	debug.SetMemoryLimit(8 * 1024 * 1024)

	winreg.EnsureUserIntegration(exePath, iconPngPath)

	systray.Run(func() {
		onReady(exePath, iconPngPath)
	}, func() {
		logger.Info("Kameleo System Tray đã thoát.")
	})
}

func onReady(exePath, iconPngPath string) {
	systray.SetIcon(assets.IconICO)
	systray.SetTitle("Kameleo")
	systray.SetTooltip("Kameleo — Chuyển đổi định dạng tệp siêu nhẹ (Sẵn sàng)")

	mStatus := systray.AddMenuItem("● Trạng thái: Sẵn sàng", "Kameleo đang trực sẵn trên Menu chuột phải")
	mStatus.Disable()

	systray.AddSeparator()

	autoEnabled := winreg.IsAutoStartEnabled()
	mAutoStart := systray.AddMenuItemCheckbox(
		"Khởi động cùng Windows",
		"Tự động mở biểu tượng Kameleo khi đăng nhập Windows",
		autoEnabled,
	)
	mAutoStart.Click(func() {
		next := !mAutoStart.Checked()
		if err := winreg.SetAutoStart(next, exePath); err != nil {
			logger.Error("Cập nhật Khởi động cùng Windows lỗi: %v", err)
			return
		}
		if next {
			mAutoStart.Check()
		} else {
			mAutoStart.Uncheck()
		}
		trimMemoryWorkingSet()
	})

	if winreg.IsWindows11() {
		classicEnabled := winreg.IsWin11ClassicMenuEnabled()
		mWin11 := systray.AddMenuItemCheckbox(
			"Menu chuột phải nhanh Win11",
			"Hiện trực tiếp Kameleo ở tầng đầu tiên khi bấm chuột phải trên Windows 11",
			classicEnabled,
		)
		mWin11.Click(func() {
			next := !mWin11.Checked()
			if err := winreg.SetWin11ClassicMenu(next, true); err != nil {
				logger.Error("Chuyển chế độ Menu Win11 lỗi: %v", err)
				return
			}
			if next {
				mWin11.Check()
				notify.SendToast("Kameleo", "Đã bật Menu chuột phải nhanh trên Windows 11.", iconPngPath, "", "")
			} else {
				mWin11.Uncheck()
				notify.SendToast("Kameleo", "Đã khôi phục Menu chuột phải mặc định của Windows 11.", iconPngPath, "", "")
			}
			trimMemoryWorkingSet()
		})
	}

	systray.AddSeparator()

	mRepair := systray.AddMenuItem("Sửa nhanh Menu chuột phải", "Đăng ký lại Menu chuột phải Kameleo cho toàn bộ định dạng")
	mRepair.Click(func() {
		if err := winreg.RegisterContextMenus(exePath); err != nil {
			_ = winreg.RunElevatedRegisterMenu(exePath)
		}
		notify.SendToast("Kameleo", "Đã làm mới Menu ngữ cảnh chuột phải thành công.", iconPngPath, "", "")
		trimMemoryWorkingSet()
	})

	mLog := systray.AddMenuItem("Xem nhật ký (Log)", "Mở tệp nhật ký hoạt động của Kameleo")
	mLog.Click(func() {
		logFile := logger.LogPath()
		if _, err := os.Stat(logFile); os.IsNotExist(err) {
			logger.Info("Khởi tạo tệp nhật ký Kameleo.")
		}
		_ = exec.Command("notepad.exe", logFile).Start()
	})

	systray.AddSeparator()

	mQuit := systray.AddMenuItem("Thoát", "Đóng biểu tượng Kameleo ở khay hệ thống")
	mQuit.Click(func() {
		systray.Quit()
	})

	logger.Info("Kameleo System Tray đã sẵn sàng.")

	// Trim working set right after initialization and periodically while idle
	go func() {
		time.Sleep(500 * time.Millisecond)
		trimMemoryWorkingSet()
		ticker := time.NewTicker(2 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			trimMemoryWorkingSet()
		}
	}()
}
