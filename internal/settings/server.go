package settings

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows/registry"

	"kameleo/internal/config"
	"kameleo/internal/formats"
	"kameleo/internal/logger"
	"kameleo/internal/winreg"
)

//go:embed ui/app.html
var appHTML []byte

var (
	srvMu           sync.Mutex
	activeBaseURL   string
	activeToken     string
	batchWindowOpen bool
	dialogMu        sync.Mutex
	activeDialogs   atomic.Int32

	modUser32                = syscall.NewLazyDLL("user32.dll")
	procGetForegroundWindow  = modUser32.NewProc("GetForegroundWindow")
	modComdlg32              = syscall.NewLazyDLL("comdlg32.dll")
	procGetOpenFileNameW     = modComdlg32.NewProc("GetOpenFileNameW")
	procCommDlgExtendedError = modComdlg32.NewProc("CommDlgExtendedError")
	modOle32                 = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx       = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize       = modOle32.NewProc("CoUninitialize")
)

const (
	ofnNoChangeDir      = 0x00000008
	ofnAllowMultiSelect = 0x00000200
	ofnPathMustExist    = 0x00000800
	ofnFileMustExist    = 0x00001000
	ofnExplorer         = 0x00080000

	coinitApartmentThreaded = 0x2
)

type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

type stateResponse struct {
	Edition   string           `json:"edition"`
	IsPro     bool             `json:"is_pro"`
	AutoStart bool             `json:"autostart"`
	Config    config.AppConfig `json:"config"`
}

type saveRequest struct {
	AutoStart bool             `json:"autostart"`
	Config    config.AppConfig `json:"config"`
}

// Open launches the Unified Dark Tech SPA focused on the General Settings tab.
func Open(exePath string, onAutoStartChanged func(bool), onShutdown func(), blockUntilClosed bool) error {
	return openLocalUI(exePath, "/?tab=settings", false, 1180, 780, onAutoStartChanged, onShutdown, blockUntilClosed)
}

// OpenBatch launches the Unified Dark Tech SPA focused on the Batch Convert tab.
func OpenBatch(exePath string, onShutdown func(), blockUntilClosed bool) error {
	srvMu.Lock()
	alreadyBatchOpen := activeBaseURL != "" && batchWindowOpen
	srvMu.Unlock()
	if alreadyBatchOpen {
		return nil
	}
	return openLocalUI(exePath, "/batch?tab=batch", true, 1180, 780, nil, onShutdown, blockUntilClosed)
}

func buildURL(base, routeWithQuery, token string) string {
	sep := "?"
	if strings.Contains(routeWithQuery, "?") {
		sep = "&"
	}
	return fmt.Sprintf("%s%s%stoken=%s", base, routeWithQuery, sep, token)
}

func openLocalUI(exePath, routePath string, isBatch bool, width, height int, onAutoStartChanged func(bool), onShutdown func(), blockUntilClosed bool) error {
	srvMu.Lock()
	if activeBaseURL != "" {
		targetURL := buildURL(activeBaseURL, routePath, activeToken)
		if isBatch {
			batchWindowOpen = true
		}
		srvMu.Unlock()
		launchBrowserAppWindow(targetURL, width, height)
		return nil
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		srvMu.Unlock()
		return err
	}

	tokBytes := make([]byte, 16)
	_, _ = rand.Read(tokBytes)
	token := hex.EncodeToString(tokBytes)

	addr := ln.Addr().(*net.TCPAddr)
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", addr.Port)
	activeBaseURL = baseURL
	activeToken = token
	batchWindowOpen = isBatch
	srvMu.Unlock()

	var (
		hbMu          sync.Mutex
		lastHeartbeat = time.Now()
		connectedOnce = false
		closePending  = false
		doneCh        = make(chan struct{})
		shutdownOnce  sync.Once
	)

	touchActivity := func() {
		hbMu.Lock()
		lastHeartbeat = time.Now()
		connectedOnce = true
		closePending = false
		hbMu.Unlock()
	}

	checkAuth := func(w http.ResponseWriter, r *http.Request) bool {
		t := r.Header.Get("X-Kameleo-Token")
		if t == "" {
			t = r.URL.Query().Get("token")
		}
		if t != token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return false
		}
		touchActivity()
		return true
	}

	serveSPA := func(w http.ResponseWriter, r *http.Request, markBatch bool) {
		if !checkAuth(w, r) {
			return
		}
		if markBatch {
			srvMu.Lock()
			batchWindowOpen = true
			srvMu.Unlock()
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(appHTML)
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		serveSPA(w, r, r.URL.Query().Get("tab") == "batch")
	})

	mux.HandleFunc("/batch", func(w http.ResponseWriter, r *http.Request) {
		serveSPA(w, r, true)
	})

	// --- Settings & Presets APIs ---
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		resp := stateResponse{
			Edition:   formats.ActiveEdition(),
			IsPro:     formats.IsPro(),
			AutoStart: winreg.IsAutoStartEnabled(),
			Config:    config.Load(),
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(resp)
	})

	mux.HandleFunc("/api/save", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !checkAuth(w, r) {
			return
		}
		var req saveRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := config.Save(req.Config); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = winreg.SetAutoStart(req.AutoStart, exePath)
		if onAutoStartChanged != nil {
			onAutoStartChanged(req.AutoStart)
		}
		if err := winreg.RegisterContextMenus(exePath); err != nil {
			logger.Error("Cập nhật Registry Preset lỗi: %v", err)
		}

		resp := stateResponse{
			Edition:   formats.ActiveEdition(),
			IsPro:     formats.IsPro(),
			AutoStart: winreg.IsAutoStartEnabled(),
			Config:    config.Load(),
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(resp)
	})

	mux.HandleFunc("/api/pick-folder", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !checkAuth(w, r) {
			return
		}
		activeDialogs.Add(1)
		folder := pickWindowsFolderDialog()
		activeDialogs.Add(-1)
		touchActivity()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]string{"folder": folder})
	})

	// --- Batch Convert APIs & SSE ---
	bs := GetBatchSession()

	mux.HandleFunc("/api/batch/state", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(bs.Snapshot())
	})

	mux.HandleFunc("/api/batch/events", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")

		sub := bs.Subscribe()
		defer bs.Unsubscribe(sub)

		for {
			select {
			case <-r.Context().Done():
				return
			case <-doneCh:
				return
			case snap := <-sub:
				touchActivity()
				data, err := json.Marshal(snap)
				if err == nil {
					_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
					flusher.Flush()
				}
			}
		}
	})

	mux.HandleFunc("/api/batch/update-item", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !checkAuth(w, r) {
			return
		}
		var body struct {
			ID     string `json:"id"`
			Target string `json:"target"`
		}
		if json.NewDecoder(r.Body).Decode(&body) == nil {
			bs.UpdateItemTarget(body.ID, body.Target)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/api/batch/apply-group", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !checkAuth(w, r) {
			return
		}
		var body struct {
			GroupKey string `json:"group_key"`
			Target   string `json:"target"`
		}
		if json.NewDecoder(r.Body).Decode(&body) == nil {
			bs.ApplyGroupTarget(body.GroupKey, body.Target)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/api/batch/remove-item", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !checkAuth(w, r) {
			return
		}
		var body struct {
			ID string `json:"id"`
		}
		if json.NewDecoder(r.Body).Decode(&body) == nil {
			bs.RemoveItem(body.ID)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/api/batch/clear", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !checkAuth(w, r) {
			return
		}
		bs.ClearNonRunning()
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/api/batch/pick-files", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !checkAuth(w, r) {
			return
		}
		activeDialogs.Add(1)
		picked := pickWindowsMultiFilesDialog()
		activeDialogs.Add(-1)
		touchActivity()
		if len(picked) > 0 {
			bs.AddFiles(picked, false)
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]int{"added": len(picked)})
	})

	mux.HandleFunc("/api/batch/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !checkAuth(w, r) {
			return
		}
		rawName := filepath.Base(strings.TrimSpace(r.URL.Query().Get("name")))
		if rawName == "" || rawName == "." || rawName == string(filepath.Separator) {
			http.Error(w, "invalid file name", http.StatusBadRequest)
			return
		}
		stageDir, err := os.MkdirTemp("", "kameleo_drop_*")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		bs.RegisterStagingDir(stageDir)
		dstPath := filepath.Join(stageDir, rawName)
		outFile, err := os.Create(dstPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, copyErr := io.Copy(outFile, r.Body)
		_ = outFile.Close()
		if copyErr != nil {
			_ = os.Remove(dstPath)
			http.Error(w, copyErr.Error(), http.StatusInternalServerError)
			return
		}
		bs.AddFiles([]string{dstPath}, true)
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/api/batch/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !checkAuth(w, r) {
			return
		}
		bs.StartRun()
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/api/batch/open-result", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !checkAuth(w, r) {
			return
		}
		var body struct {
			ItemID string `json:"item_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		snap := bs.Snapshot()
		if body.ItemID != "" {
			for _, it := range snap.Items {
				if it.ID == body.ItemID && it.OutputPath != "" {
					winreg.HandleProtocolURI(winreg.BuildSelectURI(it.OutputPath))
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
		}
		if snap.Succeeded == 1 {
			for _, it := range snap.Items {
				if it.Status == "done" && it.OutputPath != "" {
					winreg.HandleProtocolURI(winreg.BuildSelectURI(it.OutputPath))
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
		}
		if snap.PrimaryOutDir != "" {
			winreg.HandleProtocolURI(winreg.BuildFolderURI(snap.PrimaryOutDir))
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/api/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	stopServer := func() {
		if bs.IsRunning() {
			return
		}
		shutdownOnce.Do(func() {
			srvMu.Lock()
			activeBaseURL = ""
			activeToken = ""
			batchWindowOpen = false
			srvMu.Unlock()

			bs.CleanupStaging()

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(ctx)
			close(doneCh)
			if onShutdown != nil {
				onShutdown()
			}
		})
	}

	mux.HandleFunc("/api/close", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		srvMu.Lock()
		batchWindowOpen = false
		srvMu.Unlock()

		hbMu.Lock()
		closePending = true
		hbMu.Unlock()
		w.WriteHeader(http.StatusNoContent)

		go func() {
			time.Sleep(2500 * time.Millisecond)
			hbMu.Lock()
			shouldStop := closePending
			hbMu.Unlock()
			if shouldStop && !bs.IsRunning() {
				stopServer()
			}
		}()
	})

	go func() {
		_ = srv.Serve(ln)
	}()

	go func() {
		startTime := time.Now()
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-doneCh:
				return
			case <-ticker.C:
				if bs.IsRunning() || activeDialogs.Load() > 0 {
					touchActivity()
					continue
				}
				hbMu.Lock()
				seen := lastHeartbeat
				ever := connectedOnce
				hbMu.Unlock()
				if ever && time.Since(seen) > 18*time.Second {
					stopServer()
					return
				}
				if !ever && time.Since(startTime) > 45*time.Second {
					stopServer()
					return
				}
			}
		}
	}()

	targetURL := buildURL(baseURL, routePath, token)
	launchBrowserAppWindow(targetURL, width, height)

	if blockUntilClosed {
		<-doneCh
	}
	return nil
}

func launchBrowserAppWindow(urlStr string, width, height int) {
	if edgePath := findMSEdge(); edgePath != "" {
		cmd := exec.Command(edgePath, "--app="+urlStr, fmt.Sprintf("--window-size=%d,%d", width, height))
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		if err := cmd.Start(); err == nil {
			return
		}
	}
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", urlStr)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	_ = cmd.Start()
}

func findMSEdge() string {
	candidates := []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\msedge.exe`, registry.QUERY_VALUE); err == nil {
		val, _, vErr := k.GetStringValue("")
		_ = k.Close()
		if vErr == nil && val != "" {
			if st, err := os.Stat(val); err == nil && !st.IsDir() {
				return val
			}
		}
	}
	if p, err := exec.LookPath("msedge.exe"); err == nil {
		return p
	}
	return ""
}

func pickWindowsFolderDialog() string {
	if !dialogMu.TryLock() {
		return ""
	}
	defer dialogMu.Unlock()

	ps := `
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
$form = New-Object System.Windows.Forms.Form
$form.TopMost = $true
$form.ShowInTaskbar = $false
$form.FormBorderStyle = [System.Windows.Forms.FormBorderStyle]::None
$form.StartPosition = [System.Windows.Forms.FormStartPosition]::CenterScreen
$form.Size = New-Object System.Drawing.Size(1, 1)
$form.Opacity = 0
try {
    $form.Show()
    $form.Activate()
    $dlg = New-Object System.Windows.Forms.FolderBrowserDialog
    $dlg.Description = 'Chọn thư mục lưu tệp đầu ra của Kameleo'
    $dlg.ShowNewFolderButton = $true
    if ($dlg.ShowDialog($form) -eq [System.Windows.Forms.DialogResult]::OK) {
        [Console]::OutputEncoding = [System.Text.Encoding]::UTF8
        Write-Output $dlg.SelectedPath
    }
} finally {
    $form.Dispose()
}
`
	var stdout bytes.Buffer
	cmd := exec.Command("powershell.exe", "-NoProfile", "-Sta", "-ExecutionPolicy", "Bypass", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Stdout = &stdout
	_ = cmd.Run()
	return strings.TrimSpace(stdout.String())
}

func pickWindowsMultiFilesDialog() []string {
	if !dialogMu.TryLock() {
		return nil
	}
	defer dialogMu.Unlock()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	if hr == 0 || hr == 1 {
		defer procCoUninitialize.Call()
	}

	hwndOwner, _, _ := procGetForegroundWindow.Call()
	if hwndOwner == 0 {
		return pickWindowsMultiFilesPowerShell()
	}

	filterUTF16 := utf16.Encode([]rune("Tất cả tệp (*.*)\x00*.*\x00\x00"))
	titleUTF16, err := syscall.UTF16PtrFromString("Chọn các tệp cần chuyển đổi hàng loạt — Kameleo")
	if err != nil {
		return pickWindowsMultiFilesPowerShell()
	}

	fileBuf := make([]uint16, 65536)
	var ofn openFileNameW
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.hwndOwner = hwndOwner
	ofn.lpstrFilter = &filterUTF16[0]
	ofn.nFilterIndex = 1
	ofn.lpstrFile = &fileBuf[0]
	ofn.nMaxFile = uint32(len(fileBuf))
	ofn.lpstrTitle = titleUTF16
	ofn.flags = ofnExplorer | ofnAllowMultiSelect | ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir

	ret, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	runtime.KeepAlive(&ofn)
	runtime.KeepAlive(fileBuf)
	runtime.KeepAlive(filterUTF16)
	runtime.KeepAlive(titleUTF16)

	if ret == 0 {
		extErr, _, _ := procCommDlgExtendedError.Call()
		if extErr != 0 {
			return pickWindowsMultiFilesPowerShell()
		}
		return nil
	}
	return parseOpenFileNameBuffer(fileBuf)
}

func parseOpenFileNameBuffer(buf []uint16) []string {
	var parts []string
	start := 0
	for start < len(buf) && buf[start] != 0 {
		end := start
		for end < len(buf) && buf[end] != 0 {
			end++
		}
		parts = append(parts, string(utf16.Decode(buf[start:end])))
		start = end + 1
	}
	if len(parts) == 0 {
		return nil
	}
	if len(parts) == 1 {
		return []string{parts[0]}
	}
	dir := parts[0]
	out := make([]string, 0, len(parts)-1)
	for _, name := range parts[1:] {
		out = append(out, filepath.Join(dir, name))
	}
	return out
}

func pickWindowsMultiFilesPowerShell() []string {
	ps := `
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
$form = New-Object System.Windows.Forms.Form
$form.TopMost = $true
$form.ShowInTaskbar = $false
$form.FormBorderStyle = [System.Windows.Forms.FormBorderStyle]::None
$form.StartPosition = [System.Windows.Forms.FormStartPosition]::CenterScreen
$form.Size = New-Object System.Drawing.Size(1, 1)
$form.Opacity = 0
try {
    $form.Show()
    $form.Activate()
    $dlg = New-Object System.Windows.Forms.OpenFileDialog
    $dlg.Title = 'Chọn các tệp cần chuyển đổi hàng loạt — Kameleo'
    $dlg.Multiselect = $true
    $dlg.Filter = 'Tất cả tệp (*.*)|*.*'
    if ($dlg.ShowDialog($form) -eq [System.Windows.Forms.DialogResult]::OK) {
        [Console]::OutputEncoding = [System.Text.Encoding]::UTF8
        foreach ($f in $dlg.FileNames) {
            Write-Output $f
        }
    }
} finally {
    $form.Dispose()
}
`
	var stdout bytes.Buffer
	cmd := exec.Command("powershell.exe", "-NoProfile", "-Sta", "-ExecutionPolicy", "Bypass", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(stdout.String(), "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}
