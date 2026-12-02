//go:build windows

package main

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// A covered Ctrl+Alt+L must leave an already visible desktop board untouched instead of re-attaching it.
func TestCoveredEntryLeavesAttachedBoardAlone(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	class := u16("Lunaria.EntryCoverTest")
	wc := wndClass{Proc: syscall.NewCallback(windowProc), Instance: instance, ClassName: class}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if ok, _, err := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc))); ok == 0 {
		t.Fatal(err)
	}
	defer user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(class)), instance)
	previous, previousForeground := app, editorForegroundWindow
	defer func() { app, editorForegroundWindow = previous, previousForeground }()
	make := func(ex, style uintptr) uintptr {
		h, _, _ := createWindowEx.Call(ex, uintptr(unsafe.Pointer(class)), 0, style, 0, 0, 64, 64, 0, 0, instance, 0)
		if h == 0 {
			t.Fatal("create window")
		}
		return h
	}
	a := &application{width: 64, height: 64, selected: -1, smoke: true}
	app = a
	a.host = make(wsExToolWindow, wsPopup)
	desktop := make(wsExToolWindow|wsExNoActivate, wsPopup)
	a.display = make(wsExToolWindow|wsExNoActivate, wsPopup)
	cover := make(wsExToolWindow|wsExNoActivate, wsPopup|0x10000000|0x01000000)
	defer func() {
		for _, h := range []uintptr{cover, a.display, desktop, a.host} {
			destroyWindow.Call(h)
		}
	}()
	a.board, a.desktop = a.display, desktop
	setWindowLong.Call(a.display, gwlStyle, wsChild)
	setParent.Call(a.display, desktop)
	showWindow.Call(desktop, swShowNoActivate)
	showWindow.Call(a.display, swShowNoActivate)
	a.foregroundBeforeEdit = cover
	editorForegroundWindow = func() uintptr { return cover }
	if !a.maximizedOnPrimary(cover) || !a.entryCovered() {
		t.Fatal("maximized app on the primary monitor must block desktop entry")
	}
	a.setEdit(true)
	if a.editing || a.editor != 0 || a.changing || !a.editFadeStart.IsZero() || a.board != a.display {
		t.Fatal("covered entry changed editor state")
	}
	if visible, _, _ := user32.NewProc("IsWindowVisible").Call(a.display); visible == 0 {
		t.Fatal("covered entry hid the passive board")
	}
	if a.desktop != desktop {
		t.Fatal("covered entry re-attached the board")
	}
	// Non-maximized or floating state must not block entry; exit is never blocked.
	setWindowLong.Call(cover, gwlStyle, wsPopup|0x10000000)
	if a.entryCovered() {
		t.Fatal("non-maximized app blocked entry")
	}
	setWindowLong.Call(cover, gwlStyle, wsPopup|0x10000000|0x01000000)
	a.floating = true
	if a.entryCovered() {
		t.Fatal("floating placement must ignore maximized apps")
	}
	a.floating = false
	showWindow.Call(a.display, swHide)
	if a.entryCovered() {
		t.Fatal("hidden passive board must fall through to the recovery path")
	}
}
