//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestPasteClipboard(t *testing.T) {
	// Use a private window station so tests never read or replace the user's clipboard.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	previous, _, _ := user32.NewProc("GetProcessWindowStation").Call()
	station, _, err := user32.NewProc("CreateWindowStationW").Call(0, 0, 0xf037f, 0)
	if station == 0 {
		t.Fatal(apiError("create test window station", err))
	}
	defer user32.NewProc("CloseWindowStation").Call(station)
	if ok, _, err := user32.NewProc("SetProcessWindowStation").Call(station); ok == 0 {
		t.Fatal(apiError("use test window station", err))
	}
	defer user32.NewProc("SetProcessWindowStation").Call(previous)
	thread, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
	previousDesktop, _, _ := user32.NewProc("GetThreadDesktop").Call(thread)
	desktop, _, err := user32.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(u16("LunariaPasteTest"))), 0, 0, 0, 0x1ff, 0)
	if desktop == 0 {
		t.Fatal(apiError("create test desktop", err))
	}
	defer user32.NewProc("CloseDesktop").Call(desktop)
	if ok, _, err := user32.NewProc("SetThreadDesktop").Call(desktop); ok == 0 {
		t.Fatal(apiError("use test desktop", err))
	}
	defer user32.NewProc("SetThreadDesktop").Call(previousDesktop)
	owner, _, err := createWindowEx.Call(wsExLayered, uintptr(unsafe.Pointer(u16("STATIC"))), 0, wsPopup, 120, 80, 1000, 800, 0, 0, 0, 0)
	if owner == 0 {
		t.Fatal(apiError("create clipboard owner", err))
	}
	defer destroyWindow.Call(owner)
	if ok, _, err := user32.NewProc("OpenClipboard").Call(owner); ok == 0 {
		t.Skipf("private window-station clipboard is unavailable: %v", err)
	}
	user32.NewProc("CloseClipboard").Call()
	imageTestGraphics(t)
	a := &application{board: owner}
	screen := point{X: -45, Y: 23}
	if ok, _, err := user32.NewProc("ClientToScreen").Call(owner, uintptr(unsafe.Pointer(&screen))); ok == 0 {
		t.Fatal(apiError("client to screen", err))
	}
	if got := a.boardPosition(screen); got == nil || *got != (vector{-45, 23}) {
		t.Fatalf("screen-to-board position = %v, want {-45 23}", got)
	}
	if got := (&application{}).boardPosition(screen); got != nil {
		t.Fatalf("invalid board should use fallback, got %v", got)
	}
	set := func(owner, format uintptr, data []byte) {
		t.Helper()
		if ok, _, err := user32.NewProc("OpenClipboard").Call(owner); ok == 0 {
			t.Fatal(apiError("open fixture clipboard", err))
		}
		defer user32.NewProc("CloseClipboard").Call()
		if ok, _, err := user32.NewProc("EmptyClipboard").Call(); ok == 0 {
			t.Fatal(apiError("empty fixture clipboard", err))
		}
		handle, _, err := kernel32.NewProc("GlobalAlloc").Call(2, uintptr(len(data)))
		if handle == 0 {
			t.Fatal(err)
		}
		memory, _, err := kernel32.NewProc("GlobalLock").Call(handle)
		if memory == 0 {
			kernel32.NewProc("GlobalFree").Call(handle)
			t.Fatal(err)
		}
		kernel32.NewProc("RtlMoveMemory").Call(memory, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
		kernel32.NewProc("GlobalUnlock").Call(handle)
		if ok, _, err := user32.NewProc("SetClipboardData").Call(format, handle); ok == 0 {
			kernel32.NewProc("GlobalFree").Call(handle)
			t.Fatal(apiError("set fixture clipboard", err))
		}
	}
	pngFormat, _, _ := user32.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(u16("PNG"))))
	im := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	im.SetNRGBA(0, 0, color.NRGBA{R: 240, G: 30, B: 10, A: 128})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, im); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "画像.png")
	if err := os.WriteFile(path, encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	var files []uint16
	for i := 0; i < 7; i++ {
		files = append(files, syscall.StringToUTF16(path)...)
	}
	files = append(files, 0)
	drop := make([]byte, 20+len(files)*2)
	binary.LittleEndian.PutUint32(drop, 20)
	binary.LittleEndian.PutUint32(drop[16:], 1)
	for i, v := range files {
		binary.LittleEndian.PutUint16(drop[20+i*2:], v)
	}
	// A bottom-up 24-bit DIB exercises Windows' CF_BITMAP synthesis.
	dib := make([]byte, 40+12*2)
	binary.LittleEndian.PutUint32(dib, 40)
	binary.LittleEndian.PutUint32(dib[4:], 4)
	binary.LittleEndian.PutUint32(dib[8:], 2)
	binary.LittleEndian.PutUint16(dib[12:], 1)
	binary.LittleEndian.PutUint16(dib[14:], 24)
	copy(dib[52:], []byte{10, 30, 240})
	for _, position := range []*vector{nil, {137, -29}} {
		for _, tc := range []struct {
			name   string
			format uintptr
			data   []byte
			count  int
			pixel  uint32
		}{
			{"PNG with alpha", pngFormat, encoded.Bytes(), 1, 0x80f01e0a},
			{"Unicode files", cfHDrop, drop, 7, 0x80f01e0a},
			{"DIB screenshot", 8, dib, 1, 0xfff01e0a},
			{"unsupported text", 13, []byte{'x', 0, 0, 0}, 0, 0},
			{"invalid PNG", pngFormat, []byte("invalid"), 0, 0},
		} {
			name := tc.name + "/fallback"
			if position != nil {
				name = tc.name + "/cursor"
			}
			t.Run(name, func(t *testing.T) {
				bindClipboardDesktop(t, desktop)
				owner := clipboardTestOwner(t)
				set(owner, tc.format, tc.data)
				a := &application{board: owner, editor: owner, width: 1000, height: 800, editing: true, selected: -1, storage: t.TempDir()}
				err := a.pasteClipboard(position)
				defer func() {
					for _, im := range a.images {
						call("GdipDisposeImage", im.Bitmap)
					}
				}()
				if (err != nil) != (tc.name == "invalid PNG") {
					t.Fatalf("paste error: %v", err)
				}
				if len(a.images) != tc.count {
					t.Fatalf("got %d images, want %d", len(a.images), tc.count)
				}
				if tc.count == 0 {
					return
				}
				for paste := 0; paste < 2; paste++ {
					if paste > 0 {
						if err := a.pasteClipboard(position); err != nil {
							t.Fatal(err)
						}
					}
					for i, item := range a.images[paste*tc.count:] {
						want := vector{500 + float64((paste*tc.count+i)%5)*24, 400 + float64((paste*tc.count+i)%5)*24}
						if position != nil {
							want = vector{position.x + float64(i)*24, position.y + float64(i)*24}
						}
						if item.X != want.x || item.Y != want.y || item.W != 4 || item.H != 2 {
							t.Fatalf("paste %d image %d: center=(%v,%v) size=%vx%v, want center=%v size=4x2", paste, i, item.X, item.Y, item.W, item.H, want)
						}
					}
				}
				if a.selected != len(a.images)-1 || !a.editing {
					t.Fatal("pasted image was not selected in edit mode")
				}
				restored := &application{storage: a.storage}
				if err := restored.loadBoard(); err != nil {
					t.Fatal(err)
				}
				defer func() {
					for _, im := range restored.images {
						call("GdipDisposeImage", im.Bitmap)
					}
				}()
				if len(restored.images) != len(a.images) {
					t.Fatal("pasted images did not survive restart")
				}
				for i, item := range restored.images {
					if tc.name == "PNG with alpha" {
						stored, err := os.ReadFile(filepath.Join(a.storage, "images", item.File))
						if err != nil || !bytes.Equal(stored, encoded.Bytes()) {
							t.Fatalf("clipboard PNG bytes changed: %v", err)
						}
					}
					want := a.images[i]
					if item.X != want.X || item.Y != want.Y || item.W != want.W || item.H != want.H {
						t.Fatal("pasted image position or dimensions changed after restart")
					}
				}
				// Replacing the clipboard must not invalidate the imported bitmap.
				set(owner, 13, []byte{'x', 0, 0, 0})
				var width, height uint32
				call("GdipGetImageWidth", a.images[0].Bitmap, uintptr(unsafe.Pointer(&width)))
				call("GdipGetImageHeight", a.images[0].Bitmap, uintptr(unsafe.Pointer(&height)))
				if width != 4 || height != 2 {
					t.Fatalf("native image dimensions = %dx%d, want 4x2", width, height)
				}
				var pixel uint32
				status := call("GdipBitmapGetPixel", a.images[0].Bitmap, 0, 0, uintptr(unsafe.Pointer(&pixel)))
				if status != 0 {
					t.Fatalf("read pasted pixel: %d", status)
				}
				for shift := 0; shift < 32; shift += 8 {
					if delta := int(byte(pixel>>shift)) - int(byte(tc.pixel>>shift)); delta < -2 || delta > 2 {
						t.Fatalf("pixel = %#08x, want approximately %#08x", pixel, tc.pixel)
					}
				}
				call("GdipBitmapGetPixel", restored.images[0].Bitmap, 0, 0, uintptr(unsafe.Pointer(&pixel)))
				for shift := 0; shift < 32; shift += 8 {
					if delta := int(byte(pixel>>shift)) - int(byte(tc.pixel>>shift)); delta < -2 || delta > 2 {
						t.Fatalf("restored pixel = %#08x, want approximately %#08x", pixel, tc.pixel)
					}
				}
				var lower uint32
				call("GdipBitmapGetPixel", restored.images[0].Bitmap, 0, 1, uintptr(unsafe.Pointer(&lower)))
				wantLower := uint32(0)
				if tc.name == "DIB screenshot" {
					wantLower = 0xff000000
				}
				if lower != wantLower {
					t.Fatalf("restored second row = %#08x, want %#08x (orientation/alpha)", lower, wantLower)
				}
			})
		}
	}
	for _, tc := range []struct {
		name   string
		format uintptr
		data   []byte
		count  int
	}{
		{"queued PNG", pngFormat, encoded.Bytes(), 1},
		{"queued files", cfHDrop, drop, 7},
		{"queued DIB", 8, dib, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bindClipboardDesktop(t, desktop)
			owner := clipboardTestOwner(t)
			set(owner, tc.format, tc.data)
			a := &application{board: owner, editor: owner, width: 1000, height: 800, editing: true, selected: -1, storage: t.TempDir(), imports: &imageImports{}}
			defer func() {
				a.stopImports()
				for _, item := range a.images {
					call("GdipDisposeImage", item.Bitmap)
				}
			}()
			position := vector{137, -29}
			if err := a.pasteClipboard(&position); err != nil {
				t.Fatal(err)
			}
			if len(a.images) != 0 {
				t.Fatal("paste decoded synchronously")
			}
			// Clipboard ownership can change as soon as paste returns.
			set(owner, 13, []byte{'x', 0, 0, 0})
			a.editing = false
			drainImports(t, a)
			if len(a.images) != tc.count || a.editing {
				t.Fatalf("queued paste count=%d editing=%v", len(a.images), a.editing)
			}
			for i, item := range a.images {
				if item.X != position.x+float64(i)*24 || item.Y != position.y+float64(i)*24 {
					t.Fatalf("queued paste lost position: image %d at %v,%v", i, item.X, item.Y)
				}
				if tc.name != "queued DIB" {
					got, err := os.ReadFile(filepath.Join(a.storage, "images", item.File))
					if err != nil || !bytes.Equal(got, encoded.Bytes()) {
						t.Fatalf("clipboard data changed after return: %v", err)
					}
				}
			}
		})
	}
	t.Run("copy and cut shortcuts", func(t *testing.T) {
		bindClipboardDesktop(t, desktop)
		owner := clipboardTestOwner(t)
		previousApp := app
		defer func() { app = previousApp }()
		var previousKeys [256]byte
		user32.NewProc("GetKeyboardState").Call(uintptr(unsafe.Pointer(&previousKeys[0])))
		defer user32.NewProc("SetKeyboardState").Call(uintptr(unsafe.Pointer(&previousKeys[0])))
		key := func(hwnd, code uintptr, ctrl bool) {
			t.Helper()
			var keys [256]byte
			if ctrl {
				keys[0x11] = 0x80
			}
			if ok, _, err := user32.NewProc("SetKeyboardState").Call(uintptr(unsafe.Pointer(&keys[0]))); ok == 0 {
				t.Fatal(err)
			}
			windowProc(hwnd, wmKeyDown, code, 0)
		}
		get := func(format uintptr) []byte {
			t.Helper()
			if ok, _, err := user32.NewProc("OpenClipboard").Call(owner); ok == 0 {
				t.Fatal(err)
			}
			defer user32.NewProc("CloseClipboard").Call()
			handle, _, err := user32.NewProc("GetClipboardData").Call(format)
			if handle == 0 {
				t.Fatal(err)
			}
			size, _, _ := kernel32.NewProc("GlobalSize").Call(handle)
			memory, _, err := kernel32.NewProc("GlobalLock").Call(handle)
			if memory == 0 {
				t.Fatal(err)
			}
			defer kernel32.NewProc("GlobalUnlock").Call(handle)
			data := make([]byte, int(size))
			kernel32.NewProc("RtlMoveMemory").Call(uintptr(unsafe.Pointer(&data[0])), memory, size)
			return data
		}
		a := &application{board: owner, editor: owner, width: 1000, height: 800, editing: true, selected: 0, storage: t.TempDir()}
		app = a
		item, err := a.importImage(path)
		if err != nil {
			t.Fatal(err)
		}
		item.X, item.Y, item.W, item.H, item.Angle = 321, 212, 400, 200, 37
		a.images = []*boardImage{item}
		defer func() {
			for _, item := range a.images {
				call("GdipDisposeImage", item.Bitmap)
			}
		}()
		if err := a.saveBoard(); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(filepath.Join(a.storage, "board.json"))
		if err != nil {
			t.Fatal(err)
		}
		sentinel := []byte{'x', 0, 0, 0}
		set(owner, 13, sentinel)
		for _, code := range []uintptr{'C', 'X'} {
			key(owner, code, false)
			key(owner+1, code, true)
			a.editing = false
			key(owner, code, true)
			a.editing = true
			a.selected = -1
			key(owner, code, true)
			a.selected = len(a.images)
			key(owner, code, true)
			a.selected = 0
			if len(a.images) != 1 || !bytes.Equal(get(13), sentinel) {
				t.Fatal("copy/cut without an editable selected image changed the board or clipboard")
			}
		}
		key(owner, 'C', true)
		drainCopies(t, a)
		if available, _, _ := user32.NewProc("IsClipboardFormatAvailable").Call(cfHDrop); available != 0 {
			t.Fatal("copy published CF_HDROP instead of image formats only")
		}
		if len(a.images) != 1 || a.selected != 0 || a.images[0] != item || item.W != 400 || item.Angle != 37 {
			t.Fatal("copy changed the selected image")
		}
		after, err := os.ReadFile(filepath.Join(a.storage, "board.json"))
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("copy changed saved board: %v", err)
		}
		copiedPNG := get(pngFormat)
		copied, err := png.Decode(bytes.NewReader(copiedPNG))
		if err != nil || copied.Bounds() != im.Bounds() || color.NRGBAModel.Convert(copied.At(0, 0)) != im.NRGBAAt(0, 0) {
			t.Fatalf("copy lost original dimensions, pixels, or alpha: %v", err)
		}
		dib := get(cfDIBV5)
		if len(dib) < 124+4*2*4 || binary.LittleEndian.Uint32(dib[4:]) != 4 || int32(binary.LittleEndian.Uint32(dib[8:])) != -2 || !bytes.Equal(dib[124:128], []byte{10, 30, 240, 128}) {
			t.Fatal("Windows bitmap fallback lost dimensions, orientation, or straight alpha")
		}
		locked, release, closed := make(chan error), make(chan struct{}), make(chan struct{})
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			thread, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
			previousDesktop, _, _ := user32.NewProc("GetThreadDesktop").Call(thread)
			if ok, _, err := user32.NewProc("SetThreadDesktop").Call(desktop); ok == 0 {
				locked <- apiError("use private clipboard desktop", err)
				return
			}
			defer user32.NewProc("SetThreadDesktop").Call(previousDesktop)
			other, _, err := createWindowEx.Call(0, uintptr(unsafe.Pointer(u16("STATIC"))), 0, wsPopup, 0, 0, 10, 10, 0, 0, 0, 0)
			if other == 0 {
				locked <- apiError("create clipboard lock owner", err)
				return
			}
			defer destroyWindow.Call(other)
			if ok, _, err := user32.NewProc("OpenClipboard").Call(other); ok == 0 {
				locked <- apiError("lock test clipboard", err)
				return
			}
			locked <- nil
			<-release
			user32.NewProc("CloseClipboard").Call()
			close(closed)
		}()
		if err := <-locked; err != nil {
			t.Fatal(err)
		}
		copyErr := a.copySelected(true)
		drainCopies(t, a)
		close(release)
		<-closed
		if copyErr != nil || len(a.images) != 1 || a.selected != 0 || !bytes.Equal(get(pngFormat), copiedPNG) {
			t.Fatalf("cut with a busy clipboard: err=%v images=%d selected=%d", copyErr, len(a.images), a.selected)
		}
		// Cutting while dragging must release capture and persist the removal.
		a.drag = "move"
		key(owner, 'X', true)
		drainCopies(t, a)
		if available, _, _ := user32.NewProc("IsClipboardFormatAvailable").Call(cfHDrop); available != 0 {
			t.Fatal("cut published CF_HDROP instead of image formats only")
		}
		if len(a.images) != 0 || a.selected != -1 || a.drag != "" || !a.editing {
			t.Fatal("cut did not remove the selected image and finish its drag")
		}
		if _, err := os.Stat(filepath.Join(a.storage, "images", item.File)); !os.IsNotExist(err) {
			t.Fatalf("cut left the stored image behind: %v", err)
		}
		restored := &application{storage: a.storage}
		if err := restored.loadBoard(); err != nil || len(restored.images) != 0 {
			t.Fatalf("cut removal did not survive restart: %v", err)
		}
		if !bytes.Equal(get(pngFormat), copiedPNG) {
			t.Fatal("cut image depended on the removed source file")
		}
		if err := a.pasteClipboard(&vector{400, 300}); err != nil || len(a.images) != 1 {
			t.Fatalf("cannot paste the cut image: %v", err)
		}
		// A failed source read must preserve both the image and the existing clipboard.
		if err := os.Remove(filepath.Join(a.storage, "images", a.images[0].File)); err != nil {
			t.Fatal(err)
		}
		set(owner, 13, sentinel)
		if err := a.copySelected(true); err == nil || len(a.images) != 1 || a.selected != 0 || !bytes.Equal(get(13), sentinel) {
			t.Fatal("failed cut changed the board or clipboard")
		}
	})
	t.Run("copy full resolution and in-memory images", func(t *testing.T) {
		bindClipboardDesktop(t, desktop)
		owner := clipboardTestOwner(t)
		large := image.NewNRGBA(image.Rect(0, 0, 1600, 900))
		large.SetNRGBA(1599, 899, color.NRGBA{R: 40, G: 160, B: 240, A: 128})
		var data bytes.Buffer
		if err := png.Encode(&data, large); err != nil {
			t.Fatal(err)
		}
		for _, storage := range []string{t.TempDir(), ""} {
			a := &application{board: owner, editor: owner, editing: true, selected: 0, storage: storage}
			item, err := a.importReader(bytes.NewReader(data.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			defer call("GdipDisposeImage", item.Bitmap)
			a.images = []*boardImage{item}
			var width, height uint32
			call("GdipGetImageWidth", item.Bitmap, uintptr(unsafe.Pointer(&width)))
			call("GdipGetImageHeight", item.Bitmap, uintptr(unsafe.Pointer(&height)))
			if width >= 1600 || height >= 900 {
				t.Fatal("fixture did not exercise downsampling")
			}
			if err := a.copySelected(false); err != nil {
				t.Fatal(err)
			}
			drainCopies(t, a)
			if ok, _, err := user32.NewProc("OpenClipboard").Call(owner); ok == 0 {
				t.Fatal(err)
			}
			handle, _, _ := user32.NewProc("GetClipboardData").Call(pngFormat)
			size, _, _ := kernel32.NewProc("GlobalSize").Call(handle)
			memory, _, _ := kernel32.NewProc("GlobalLock").Call(handle)
			if memory == 0 {
				user32.NewProc("CloseClipboard").Call()
				t.Fatal("cannot read copied PNG")
			}
			copied := make([]byte, int(size))
			kernel32.NewProc("RtlMoveMemory").Call(uintptr(unsafe.Pointer(&copied[0])), memory, size)
			kernel32.NewProc("GlobalUnlock").Call(handle)
			bitmap, _, _ := user32.NewProc("GetClipboardData").Call(cfBitmap)
			user32.NewProc("CloseClipboard").Call()
			if bitmap == 0 {
				t.Fatal("copy is unavailable to standard Windows bitmap consumers")
			}
			im, err := png.Decode(bytes.NewReader(copied))
			if err != nil {
				t.Fatal(err)
			}
			want := image.Rect(0, 0, int(width), int(height))
			if storage != "" {
				want = large.Bounds()
				if color.NRGBAModel.Convert(im.At(1599, 899)) != large.NRGBAAt(1599, 899) {
					t.Fatal("copy lost full-resolution pixels or alpha")
				}
			}
			if im.Bounds() != want {
				t.Fatalf("copied bounds = %v, want %v", im.Bounds(), want)
			}
		}
	})
	for _, position := range []*vector{nil, {137, -29}} {
		a := &application{board: owner, width: 1000, height: 800, editing: true}
		item, err := loadImage(path)
		if err != nil {
			t.Fatal(err)
		}
		item.W, item.H = 4000, 2000
		a.addImage(item, position)
		if item.W != 550 || item.H != 275 {
			t.Fatalf("automatic sizing = %vx%v, want 550x275", item.W, item.H)
		}
		call("GdipDisposeImage", item.Bitmap)
	}
}
