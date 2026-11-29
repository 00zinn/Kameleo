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

	"kameleo/internal/config"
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

// NotifyShellAssocChanged tells Windows Explorer to refresh context menus & file associations immediately.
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

// RegisterContextMenus wipes all stale Kameleo context-menu keys across all 103 known extensions first
// (preventing conflicts when upgrading Lite -> Pro or downgrading Pro -> Lite), then registers the active edition's menus.
func RegisterContextMenus(exePath string) error {
	absExe, err := filepath.Abs(exePath)
	if err != nil {
		return err
	}
	root := registry.CURRENT_USER
	iconVal := fmt.Sprintf(`"%s",0`, absExe)
	cfg := config.Load()

	// Sweep all known extensions across both HKCU and HKLM so switching Pro <-> Lite leaves zero stale menus
	for _, ext := range formats.AllKnownExtensions() {
		oldPath := fmt.Sprintf(`Software\Classes\SystemFileAssociations\%s\shell\Kameleo`, ext)
		_ = deleteKeyRecursive(root, oldPath)
		_ = deleteKeyRecursive(registry.LOCAL_MACHINE, oldPath)
	}

	menuTitle := "Kameleo — Chuyển đổi nhanh"
	if formats.IsPro() {
		menuTitle = "Kameleo — Chuyển đổi"
	}

	for _, spec := range formats.AllSpecs() {
		basePath := fmt.Sprintf(`Software\Classes\SystemFileAssociations\%s\shell\Kameleo`, spec.Ext)

		k, _, err := registry.CreateKey(root, basePath, registry.ALL_ACCESS)
		if err != nil {
			return fmt.Errorf("không thể tạo khóa Registry %s: %w", basePath, err)
		}
		_ = k.SetStringValue("MUIVerb", menuTitle)
		_ = k.SetStringValue("Icon", iconVal)
		_ = k.SetStringValue("SubCommands", "")
		_ = k.Close()

		// Tier 1a: Standard Primary targets
		for idx, target := range spec.Primary {
			subKeyPath := fmt.Sprintf(`%s\shell\%02d_%s`, basePath, idx+1, target.To)
			if err := writeMenuVerb(root, subKeyPath, absExe, target); err != nil {
				return err
			}
		}

		// Tier 1b: User Custom Presets (placed at the bottom of Primary menu, right above "Xem thêm...")
		customPresets := cfg.PresetsForCategory(string(spec.Category))
		for pIdx, cp := range customPresets {
			subKeyPath := fmt.Sprintf(`%s\shell\50_preset_%02d`, basePath, pIdx+1)
			if err := writePresetVerb(root, subKeyPath, absExe, cp, pIdx == 0); err != nil {
				return err
			}
		}

		// Tier 2: Nested "Xem thêm..." submenu
		if len(spec.More) > 0 {
			morePath := basePath + `\shell\99_more`
			mk, _, err := registry.CreateKey(root, morePath, registry.ALL_ACCESS)
			if err != nil {
				return err
			}
			_ = mk.SetStringValue("MUIVerb", "Xem thêm...")
			_ = mk.SetStringValue("SubCommands", "")
			_ = mk.SetDWordValue("CommandFlags", 0x20) // ECF_SEPARATORBEFORE
			_ = mk.Close()

			for j, moreTarget := range spec.More {
				subKeyPath := fmt.Sprintf(`%s\shell\%02d_%s`, morePath, j+1, moreTarget.To)
				if err := writeMenuVerb(root, subKeyPath, absExe, moreTarget); err != nil {
					return err
				}
			}
		}
	}

	// Register Mixed-Format Batch UI on HKCU\Software\Classes\*\shell\KameleoBatch
	batchKeyPath := `Software\Classes\*\shell\KameleoBatch`
	_ = deleteKeyRecursive(root, batchKeyPath)
	_ = deleteKeyRecursive(registry.LOCAL_MACHINE, batchKeyPath)
	if bk, _, err := registry.CreateKey(root, batchKeyPath, registry.ALL_ACCESS); err == nil {
		_ = bk.SetStringValue("MUIVerb", "Chuyển đổi hàng loạt với Kameleo...")
		_ = bk.SetStringValue("Icon", iconVal)
		_ = bk.SetStringValue("MultiSelectModel", "Player")
		_ = bk.Close()
		if bcmd, _, err := registry.CreateKey(root, batchKeyPath+`\command`, registry.ALL_ACCESS); err == nil {
			_ = bcmd.SetStringValue("", fmt.Sprintf(`"%s" --batch-ui "%%1"`, absExe))
			_ = bcmd.Close()
		}
	}

	NotifyShellAssocChanged()
	return nil
}

func writeMenuVerb(root registry.Key, subKeyPath, absExe string, target formats.TargetOption) error {
	sk, _, err := registry.CreateKey(root, subKeyPath, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	_ = sk.SetStringValue("MUIVerb", target.Label)
	if target.SeparatorBefore {
		_ = sk.SetDWordValue("CommandFlags", 0x20)
	}
	_ = sk.Close()

	cmdKey, _, err := registry.CreateKey(root, subKeyPath+`\command`, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	cmdStr := fmt.Sprintf(`"%s" --input "%%1" --to %s`, absExe, target.To)
	_ = cmdKey.SetStringValue("", cmdStr)
	_ = cmdKey.Close()
	return nil
}

func writePresetVerb(root registry.Key, subKeyPath, absExe string, cp config.CustomPreset, addSeparator bool) error {
	sk, _, err := registry.CreateKey(root, subKeyPath, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	_ = sk.SetStringValue("MUIVerb", cp.Name)
	if addSeparator {
		_ = sk.SetDWordValue("CommandFlags", 0x20)
	}
	_ = sk.Close()

	cmdKey, _, err := registry.CreateKey(root, subKeyPath+`\command`, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	safeName := strings.ReplaceAll(cp.Name, `"`, `'`)
	cmdStr := fmt.Sprintf(`"%s" --input "%%1" --preset "%s"`, absExe, safeName)
	_ = cmdKey.SetStringValue("", cmdStr)
	_ = cmdKey.Close()
	return nil
}

// UnregisterContextMenus removes 100% of Kameleo context menu keys across both HKCU and HKLM
// for every known Lite & Pro extension, plus kameleo:// protocol, AppUserModelId, and Autostart.
func UnregisterContextMenus() error {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, ext := range formats.AllKnownExtensions() {
			basePath := fmt.Sprintf(`Software\Classes\SystemFileAssociations\%s\shell\Kameleo`, ext)
			_ = deleteKeyRecursive(root, basePath)
		}
		_ = deleteKeyRecursive(root, `Software\Classes\*\shell\KameleoBatch`)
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
// and AppUserModelId (for branded Windows 10/11 Toast notifications).
func EnsureUserIntegration(exePath, iconPngPath string) {
	absExe, err := filepath.Abs(exePath)
	if err != nil {
		return
	}

	if pk, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\kameleo`, registry.ALL_ACCESS); err == nil {
		_ = pk.SetStringValue("", "URL:Kameleo Action Protocol")
		_ = pk.SetStringValue("URL Protocol", "")
		_ = pk.Close()
	}
	if ck, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\kameleo\shell\open\command`, registry.ALL_ACCESS); err == nil {
		_ = ck.SetStringValue("", fmt.Sprintf(`"%s" --protocol "%%1"`, absExe))
		_ = ck.Close()
	}

	if ak, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId\`+AppID, registry.ALL_ACCESS); err == nil {
		_ = ak.SetStringValue("DisplayName", "Kameleo")
		if iconPngPath != "" {
			_ = ak.SetStringValue("IconUri", iconPngPath)
		}
		_ = ak.SetStringValue("IconBackgroundColor", "FF10B981")
		_ = ak.Close()
	}
}

// BuildSelectURI creates a kameleo:// URI that opens Explorer and highlights filePath (or opens folder if directory).
func BuildSelectURI(filePath string) string {
	if st, err := os.Stat(filePath); err == nil && st.IsDir() {
		return BuildFolderURI(filePath)
	}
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
		if st, err := os.Stat(clean); err == nil {
			if st.IsDir() {
				_ = exec.Command("explorer.exe", clean).Start()
				return
			}
			_ = exec.Command("explorer.exe", "/select,"+clean).Start()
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

// RunElevatedRegisterMenu triggers UAC elevation as a fallback if needed.
func RunElevatedRegisterMenu(exePath string) error {
	verbPtr, _ := syscall.UTF16PtrFromString("runas")
	exePtr, _ := syscall.UTF16PtrFromString(exePath)
	argPtr, _ := syscall.UTF16PtrFromString("--register-menu")
	dirPtr, _ := syscall.UTF16PtrFromString(filepath.Dir(exePath))
	return windows.ShellExecute(0, verbPtr, exePtr, argPtr, dirPtr, windows.SW_HIDE)
}
