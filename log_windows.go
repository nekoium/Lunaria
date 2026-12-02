//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Diagnostic log: tiny, bounded, and off until a storage folder is set.
const (
	logName     = "lunaria.log"
	logMaxBytes = 64 * 1024 // active file cap; one rolled copy keeps the total near 128 KB
)

type diagLog struct {
	mu   sync.Mutex
	path string
	max  int64
}

var diag = &diagLog{max: logMaxBytes}

func (l *diagLog) setDir(dir string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.path = ""
	if dir == "" || os.MkdirAll(dir, 0700) != nil {
		return
	}
	l.path = filepath.Join(dir, logName)
}

func (l *diagLog) printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.path == "" {
		return
	}
	if info, err := os.Stat(l.path); err == nil && info.Size() >= l.max {
		os.Remove(l.path + ".1")
		os.Rename(l.path, l.path+".1")
	}
	file, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer file.Close()
	fmt.Fprintf(file, "%s %s\n", time.Now().Format("2006-01-02 15:04:05.000"), fmt.Sprintf(format, args...))
}

func logf(format string, args ...any) { diag.printf(format, args...) }

func (a *application) state() string {
	return fmt.Sprintf("hidden=%v changing=%v floating=%v editing=%v closing=%v dialog=%v", a.hidden, a.changing, a.floating, a.editing, a.editClosing, a.dialog)
}

func windowDescription(hwnd uintptr) string {
	if hwnd == 0 {
		return "0"
	}
	zoomed, _, _ := user32.NewProc("IsZoomed").Call(hwnd)
	return fmt.Sprintf("%#x class=%q zoomed=%v", hwnd, windowClass(hwnd), zoomed != 0)
}
