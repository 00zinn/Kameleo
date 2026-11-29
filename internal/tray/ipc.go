package tray

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"

	"kameleo/internal/logger"
	"kameleo/internal/settings"
)

type batchIPCMessage struct {
	Path string `json:"path"`
}

func trayIPCPipeName() string {
	user := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return '_'
	}, os.Getenv("USERNAME"))
	if user == "" {
		user = "default"
	}
	return `\\.\pipe\KameleoTrayIPC_` + user
}

func startTrayIPCServer(exePath string) {
	ln, err := winio.ListenPipe(trayIPCPipeName(), &winio.PipeConfig{
		InputBufferSize:  65536,
		OutputBufferSize: 4096,
	})
	if err != nil {
		logger.Error("Không thể khởi tạo Tray IPC Pipe: %v", err)
		return
	}

	var (
		debounceMu    sync.Mutex
		debounceTimer *time.Timer
	)

	scheduleOpenBatchUI := func() {
		debounceMu.Lock()
		if debounceTimer != nil {
			debounceTimer.Stop()
		}
		debounceTimer = time.AfterFunc(400*time.Millisecond, func() {
			_ = settings.OpenBatch(exePath, func() {
				trimMemoryWorkingSet()
			}, false)
		})
		debounceMu.Unlock()
	}

	go func() {
		defer ln.Close()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(3 * time.Second))
				line, err := bufio.NewReader(c).ReadBytes('\n')
				if err != nil {
					return
				}
				var msg batchIPCMessage
				if json.Unmarshal(line, &msg) == nil {
					if strings.TrimSpace(msg.Path) != "" {
						settings.GetBatchSession().AddFiles([]string{msg.Path}, false)
					}
					scheduleOpenBatchUI()
					_, _ = c.Write([]byte("OK\n"))
				}
			}(conn)
		}
	}()
}

// SendBatchFileToTray forwards a selected file path from CLI (`--batch-ui "<file>"`) to the running
// Kameleo System Tray via Named Pipe IPC (automatically launching the Tray first if it wasn't running).
func SendBatchFileToTray(exePath, filePath string) error {
	absFile := strings.TrimSpace(filePath)
	if absFile != "" {
		if p, err := filepath.Abs(absFile); err == nil {
			absFile = p
		}
	}

	pipeName := trayIPCPipeName()
	if trySendBatchIPC(pipeName, absFile, 250*time.Millisecond) {
		return nil
	}

	// Auto-launch Kameleo System Tray if user had closed it, guarded by a Named Mutex so 20 simultaneous
	// Explorer invocations only spawn 1 Tray instance
	mPtr, _ := syscall.UTF16PtrFromString(`Local\KameleoSpawnTrayMutex`)
	hMutex, err := windows.CreateMutex(nil, false, mPtr)
	if err == nil && hMutex != 0 {
		_, _ = windows.WaitForSingleObject(hMutex, 3000)
		if !trySendBatchIPC(pipeName, absFile, 150*time.Millisecond) {
			cmd := exec.Command(exePath, "--tray")
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
			_ = cmd.Start()
		}
		_ = windows.ReleaseMutex(hMutex)
		_ = windows.CloseHandle(hMutex)
	}

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if trySendBatchIPC(pipeName, absFile, 250*time.Millisecond) {
			return nil
		}
		time.Sleep(60 * time.Millisecond)
	}
	return nil
}

func trySendBatchIPC(pipeName, filePath string, timeout time.Duration) bool {
	conn, err := winio.DialPipe(pipeName, &timeout)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

	payload, err := json.Marshal(batchIPCMessage{Path: filePath})
	if err != nil {
		return false
	}
	payload = append(payload, '\n')
	if _, err := conn.Write(payload); err != nil {
		return false
	}
	reply, err := bufio.NewReader(conn).ReadString('\n')
	return err == nil && strings.TrimSpace(reply) == "OK"
}
