//go:build windows

package main

import (
	"bytes"
	"image"
	"image/png"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

func TestEditEntryReusesImageScene(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	thread, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
	previousDesktop, _, _ := user32.NewProc("GetThreadDesktop").Call(thread)
	desktop, _, err := user32.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(u16("LunariaEntryTiming"))), 0, 0, 0, 0x1ff, 0)
	if desktop == 0 {
		t.Fatal(err)
	}
	defer user32.NewProc("CloseDesktop").Call(desktop)
	if ok, _, err := user32.NewProc("SetThreadDesktop").Call(desktop); ok == 0 {
		t.Fatal(err)
	}
	defer user32.NewProc("SetThreadDesktop").Call(previousDesktop)
	imageTestGraphics(t)
	a := &application{width: 2560, height: 1600, selected: -1, floating: true, smoke: true}
	previous := app
	app = a
	defer func() { app = previous }()
	makeWindow := func() uintptr {
		hwnd, _, err := createWindowEx.Call(wsExLayered|wsExToolWindow, uintptr(unsafe.Pointer(u16("STATIC"))), 0, wsPopup, 0, 0, 2560, 1600, 0, 0, 0, 0)
		if hwnd == 0 {
			t.Fatal(err)
		}
		return hwnd
	}
	a.host = makeWindow()
	a.display = makeWindow()
	a.editor = makeWindow()
	a.board = a.editor
	defer func() {
		user32.NewProc("KillTimer").Call(a.host, 3)
		destroyWindow.Call(a.editor)
		destroyWindow.Call(a.display)
		destroyWindow.Call(a.host)
		for _, item := range a.images {
			call("GdipDisposeImage", item.Bitmap)
		}
	}()
	var encoded bytes.Buffer
	im := image.NewNRGBA(image.Rect(0, 0, 1000, 600))
	for i := 0; i < len(im.Pix); i += 4 {
		im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = 137, 90, 240, 255
	}
	if err := png.Encode(&encoded, im); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		item, err := readImage(bytes.NewReader(encoded.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		item.X, item.Y, item.W, item.H, item.Angle = 500+float64(i%4)*400, 350+float64(i/4)*200, 600, 360, float64(i*5)
		a.images = append(a.images, item)
	}
	start := time.Now()
	if err := a.showEditor(); err != nil {
		t.Fatal(err)
	}
	t.Logf("passive showEditor=%v", time.Since(start))
	scene := a.scene
	if scene == nil {
		t.Fatal("passive board did not retain its composed image layer")
	}
	start = time.Now()
	a.setEdit(true)
	entry := time.Since(start)
	t.Logf("setEdit(true) without focus=%v", entry)
	if !a.editing || a.scene != scene || entry >= 250*time.Millisecond {
		t.Fatal("edit entry rebuilt the unchanged image layer or blocked presentation")
	}
	start = time.Now()
	for range 10 {
		a.redraw()
	}
	t.Logf("10 fade redraws=%v", time.Since(start))
	if a.scene != scene {
		t.Fatal("fade redraw rebuilt the image layer")
	}
	start = time.Now()
	a.setEdit(false)
	t.Logf("setEdit(false)=%v", time.Since(start))
	if a.scene != scene {
		t.Fatal("edit exit rebuilt the image layer")
	}
}
