package logger

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var logMu sync.Mutex

// AppDataDir returns %LOCALAPPDATA%\Kameleo, creating it if needed.
func AppDataDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		if home, err := os.UserHomeDir(); err == nil {
			base = filepath.Join(home, "AppData", "Local")
		} else {
			base = os.TempDir()
		}
	}
	dir := filepath.Join(base, "Kameleo")
	_ = os.MkdirAll(dir, 0755)
	return dir
}

// LogPath returns the path to kameleo.log.
func LogPath() string {
	return filepath.Join(AppDataDir(), "kameleo.log")
}

func writeLine(level, msg string) {
	logMu.Lock()
	defer logMu.Unlock()

	p := LogPath()
	if st, err := os.Stat(p); err == nil && st.Size() > 2*1024*1024 {
		_ = os.Rename(p, p+".old")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	ts := time.Now().Format("2006-01-02 15:04:05")
	_, _ = fmt.Fprintf(f, "[%s] [%s] %s\r\n", ts, level, msg)
}

func Info(format string, args ...any) {
	writeLine("INFO", fmt.Sprintf(format, args...))
}

func Error(format string, args ...any) {
	writeLine("ERROR", fmt.Sprintf(format, args...))
}
