package settings

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"

	"kameleo/internal/config"
	"kameleo/internal/formats"
	"kameleo/internal/logger"
	"kameleo/internal/winreg"
)

//go:embed ui/index.html
var indexHTML []byte

var (
	srvMu     sync.Mutex
	activeURL string
)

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

// Open launches the embedded Settings Web UI on 127.0.0.1:<random_port> inside a native-style
// msedge --app window (falling back to default browser) and automatically shuts down the server
// as soon as the window closes so zero idle RAM is wasted.
func Open(exePath string, onAutoStartChanged func(bool), onShutdown func(), blockUntilClosed bool) error {
	srvMu.Lock()
	if activeURL != "" {
		urlCopy := activeURL
		srvMu.Unlock()
		launchBrowserAppWindow(urlCopy)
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
	urlStr := fmt.Sprintf("http://127.0.0.1:%d/?token=%s", addr.Port, token)
	activeURL = urlStr
	srvMu.Unlock()

	var (
		hbMu          sync.Mutex
		lastHeartbeat = time.Now()
		connectedOnce = false
		closePending  = false
		doneCh        = make(chan struct{})
		shutdownOnce  sync.Once
	)

	checkAuth := func(w http.ResponseWriter, r *http.Request) bool {
		t := r.Header.Get("X-Kameleo-Token")
		if t == "" {
			t = r.URL.Query().Get("token")
		}
		if t != token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return false
		}
		hbMu.Lock()
		lastHeartbeat = time.Now()
		connectedOnce = true
		closePending = false
		hbMu.Unlock()
		return true
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("token") != token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		hbMu.Lock()
		lastHeartbeat = time.Now()
		connectedOnce = true
		closePending = false
		hbMu.Unlock()

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(indexHTML)
	})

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
		// Immediately sync custom presets into Windows Explorer Right-Click Context Menu!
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
		folder := pickWindowsFolderDialog()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]string{"folder": folder})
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
		shutdownOnce.Do(func() {
			srvMu.Lock()
			activeURL = ""
			srvMu.Unlock()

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
		hbMu.Lock()
		closePending = true
		hbMu.Unlock()
		w.WriteHeader(http.StatusNoContent)

		// Wait briefly in case user simply pressed F5 to reload; if still closed, shut down server & free RAM
		go func() {
			time.Sleep(2500 * time.Millisecond)
			hbMu.Lock()
			shouldStop := closePending
			hbMu.Unlock()
			if shouldStop {
				stopServer()
			}
		}()
	})

	go func() {
		_ = srv.Serve(ln)
	}()

	// Idle watchdog so server never stays resident if browser crashes or fails to send beacon
	go func() {
		startTime := time.Now()
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-doneCh:
				return
			case <-ticker.C:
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

	launchBrowserAppWindow(urlStr)

	if blockUntilClosed {
		<-doneCh
	}
	return nil
}

func launchBrowserAppWindow(urlStr string) {
	if edgePath := findMSEdge(); edgePath != "" {
		cmd := exec.Command(edgePath, "--app="+urlStr, "--window-size=880,740")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		if err := cmd.Start(); err == nil {
			return
		}
	}
	// Fallback to system default browser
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
	ps := `
Add-Type -AssemblyName System.Windows.Forms
$dlg = New-Object System.Windows.Forms.FolderBrowserDialog
$dlg.Description = 'Chọn thư mục lưu tệp đầu ra của Kameleo'
$dlg.ShowNewFolderButton = $true
if ($dlg.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) {
    [Console]::OutputEncoding = [System.Text.Encoding]::UTF8
    Write-Output $dlg.SelectedPath
}
`
	var stdout bytes.Buffer
	cmd := exec.Command("powershell.exe", "-NoProfile", "-Sta", "-ExecutionPolicy", "Bypass", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Stdout = &stdout
	_ = cmd.Run()
	return strings.TrimSpace(stdout.String())
}
