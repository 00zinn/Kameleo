package winreg

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"kameleo/internal/formats"
)

const (
	AppID           = "Kameleo.Converter"
	AutoStartVal    = "Kameleo"
	Win11ClassicKey = `Software\Classes\CLSID\{86ca1aa0-34aa-4e8b-a509-50c905bae2a2}`
)

var (
	shell32            = windows.NewLazySystemDLL("shell32.dll")
	procSHChangeNotify = shell32.NewProc("SHChangeNotify")
	ntdll              = windows.NewLazySystemDLL("ntdll.dll")
	procRtlGetVersion  = ntdll.NewProc("RtlGetNtVersionNumbers")
)

// NotifyShellAssocChanged tells Windows Explorer to refresh context menu & file associations immediately.
func NotifyShellAssocChanged() {
	const (
		shcneAssocChanged = 0x08000000
		shcnfIDList       = 0x0000
	)
	_, _, _ = procSHChangeNotify.Call(shcneAssocChanged, shcnfIDList, 0, 0)
}

// IsWindows11 returns true on Windows 11 (build >= 22000).
func IsWindows11() bool {
	var major, minor, build uint32
	if err := procRtlGetVersion.Find(); err != nil {
		return false
	}
	_, _, _ = procRtlGetVersion.Call(
		uintptr(unsafe.Pointer(&major)),
		uintptr(unsafe.Pointer(&minor)),
		uintptr(unsafe.Pointer(&build)),
	)
	build &= 0xFFFF
	return major >= 10 && build >= 22000
}

// RegisterContextMenus writes cascading Kameleo right-click menus for every supported file extension.
// Tries HKLM first (system-wide, 100% reliable for SystemFileAssociations), falling back to HKCU if unprivileged.
func RegisterContextMenus(exePath string) error {
	absExe, err := filepath.Abs(exePath)
	if err != nil {
		return err
	}
	root := registry.LOCAL_MACHINE
	if testKey, _, err := registry.CreateKey(registry.LOCAL_MACHINE, `Software\Classes\SystemFileAssociations\.mp4\shell\Kameleo`, registry.SET_VALUE); err == nil {
		_ = testKey.Close()
	} else {
		root = registry.CURRENT_USER
	}

	iconVal := fmt.Sprintf(`"%s",0`, absExe)

	for _, spec := range formats.AllSpecs() {
		basePath := fmt.Sprintf(`Software\Classes\SystemFileAssociations\%s\shell\Kameleo`, spec.Ext)
		_ = deleteKeyRecursive(root, basePath)

		k, _, err := registry.CreateKey(root, basePath, registry.ALL_ACCESS)
		if err != nil {
			return fmt.Errorf("không thể tạo khóa Registry %s: %w", basePath, err)
		}
		_ = k.SetStringValue("MUIVerb", "Kameleo — Chuyển đổi sang")
		_ = k.SetStringValue("Icon", iconVal)
		_ = k.SetStringValue("SubCommands", "")
		_ = k.Close()

		for idx, target := range spec.Targets {
			subKeyPath := fmt.Sprintf(`%s\shell\%02d_%s`, basePath, idx+1, target.To)
			sk, _, err := registry.CreateKey(root, subKeyPath, registry.ALL_ACCESS)
			if err != nil {
				return err
			}
			_ = sk.SetStringValue("MUIVerb", target.Label)
			// Add native separator line right above PDF options in Image menu
			if spec.Category == formats.CatImage && target.To == "pdf" {
				_ = sk.SetDWordValue("CommandFlags", 0x20) // ECF_SEPARATORBEFORE
			}
			_ = sk.Close()

			cmdKey, _, err := registry.CreateKey(root, subKeyPath+`\command`, registry.ALL_ACCESS)
			if err != nil {
				return err
			}
			cmdStr := fmt.Sprintf(`"%s" --input "%%1" --to %s`, absExe, target.To)
			_ = cmdKey.SetStringValue("", cmdStr)
			_ = cmdKey.Close()
		}
	}

	NotifyShellAssocChanged()
	return nil
}

// UnregisterContextMenus removes all Kameleo context menu keys, URL protocol, and AppUserModelId.
func UnregisterContextMenus() error {
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		for _, spec := range formats.AllSpecs() {
			basePath := fmt.Sprintf(`Software\Classes\SystemFileAssociations\%s\shell\Kameleo`, spec.Ext)
			_ = deleteKeyRecursive(root, basePath)
		}
		_ = deleteKeyRecursive(root, `Software\Classes\kameleo`)
		_ = deleteKeyRecursive(root, `Software\Classes\AppUserModelId\`+AppID)
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(AutoStartVal)
		_ = k.Close()
	}
	NotifyShellAssocChanged()
	return nil
}

func deleteKeyRecursive(root registry.Key, keyPath string) error {
	k, err := registry.OpenKey(root, keyPath, registry.READ|registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return err
	}
	subNames, _ := k.ReadSubKeyNames(-1)
	_ = k.Close()
	for _, sub := range subNames {
		_ = deleteKeyRecursive(root, keyPath+`\`+sub)
	}
	return registry.DeleteKey(root, keyPath)
}

// EnsureUserIntegration registers HKCU kameleo:// protocol (for Toast "Mở thư mục" button)
// and AppUserModelId (for branded Windows 10/11 Toast notifications). Requires zero admin rights.
func EnsureUserIntegration(exePath, iconPngPath string) {
	absExe, err := filepath.Abs(exePath)
	if err != nil {
		return
	}

	// 1. Custom URL protocol kameleo://
	if pk, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\kameleo`, registry.ALL_ACCESS); err == nil {
		_ = pk.SetStringValue("", "URL:Kameleo Action Protocol")
		_ = pk.SetStringValue("URL Protocol", "")
		_ = pk.Close()
	}
	if ck, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\kameleo\shell\open\command`, registry.ALL_ACCESS); err == nil {
		_ = ck.SetStringValue("", fmt.Sprintf(`"%s" --protocol "%%1"`, absExe))
		_ = ck.Close()
	}

	// 2. Branded AUMID for Windows 10/11 Toast Notifications
	if ak, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId\`+AppID, registry.ALL_ACCESS); err == nil {
		_ = ak.SetStringValue("DisplayName", "Kameleo")
		if iconPngPath != "" {
			_ = ak.SetStringValue("IconUri", iconPngPath)
		}
		_ = ak.SetStringValue("IconBackgroundColor", "FF10B981")
		_ = ak.Close()
	}
}

// BuildSelectURI creates a kameleo:// URI that opens Explorer and highlights filePath.
func BuildSelectURI(filePath string) string {
	return "kameleo://select?path=" + url.QueryEscape(filePath)
}

// BuildFolderURI creates a kameleo:// URI that opens folderPath in Explorer.
func BuildFolderURI(folderPath string) string {
	return "kameleo://folder?path=" + url.QueryEscape(folderPath)
}

// HandleProtocolURI executes the Explorer action encoded in a kameleo:// Toast callback URI.
func HandleProtocolURI(rawURI string) {
	u, err := url.Parse(strings.TrimSpace(rawURI))
	if err != nil || !strings.EqualFold(u.Scheme, "kameleo") {
		return
	}
	action := strings.ToLower(strings.Trim(u.Host+u.Path, "/"))
	target := u.Query().Get("path")
	if target == "" {
		return
	}
	clean := filepath.Clean(target)

	switch action {
	case "select":
		if _, err := os.Stat(clean); err == nil {
			cmd := exec.Command("explorer.exe", "/select,"+clean)
			_ = cmd.Start()
			return
		}
		dir := filepath.Dir(clean)
		if _, err := os.Stat(dir); err == nil {
			_ = exec.Command("explorer.exe", dir).Start()
		}
	case "folder":
		if st, err := os.Stat(clean); err == nil {
			if !st.IsDir() {
				clean = filepath.Dir(clean)
			}
			_ = exec.Command("explorer.exe", clean).Start()
		}
	case "log":
		if _, err := os.Stat(clean); err == nil {
			_ = exec.Command("notepad.exe", clean).Start()
		}
	}
}

// IsAutoStartEnabled checks if Kameleo is configured to start with Windows.
func IsAutoStartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(AutoStartVal)
	return err == nil && strings.TrimSpace(val) != ""
}

// SetAutoStart enables or disables starting Kameleo System Tray on Windows login.
func SetAutoStart(enable bool, exePath string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer k.Close()

	if !enable {
		err := k.DeleteValue(AutoStartVal)
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	absExe, err := filepath.Abs(exePath)
	if err != nil {
		return err
	}
	return k.SetStringValue(AutoStartVal, fmt.Sprintf(`"%s" --tray`, absExe))
}

// IsWin11ClassicMenuEnabled checks if Windows 11 fast classic right-click menu is enabled.
func IsWin11ClassicMenuEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, Win11ClassicKey+`\InprocServer32`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue("")
	return err == nil
}

// SetWin11ClassicMenu toggles Windows 11 direct classic right-click menu and softly restarts Explorer.
func SetWin11ClassicMenu(enable bool, restartExplorer bool) error {
	if enable {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, Win11ClassicKey+`\InprocServer32`, registry.ALL_ACCESS)
		if err != nil {
			return err
		}
		err = k.SetStringValue("", "")
		_ = k.Close()
		if err != nil {
			return err
		}
	} else {
		_ = deleteKeyRecursive(registry.CURRENT_USER, Win11ClassicKey)
	}

	if restartExplorer {
		killCmd := exec.Command("taskkill.exe", "/f", "/im", "explorer.exe")
		killCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		_ = killCmd.Run()

		startCmd := exec.Command("cmd.exe", "/c", "start", "explorer.exe")
		startCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		_ = startCmd.Start()
	}
	return nil
}

// RunElevatedRegisterMenu triggers UAC elevation to run Kameleo.exe --register-menu if current process lacks HKLM access.
func RunElevatedRegisterMenu(exePath string) error {
	verbPtr, _ := syscall.UTF16PtrFromString("runas")
	exePtr, _ := syscall.UTF16PtrFromString(exePath)
	argPtr, _ := syscall.UTF16PtrFromString("--register-menu")
	dirPtr, _ := syscall.UTF16PtrFromString(filepath.Dir(exePath))
	return windows.ShellExecute(0, verbPtr, exePtr, argPtr, dirPtr, windows.SW_HIDE)
}
