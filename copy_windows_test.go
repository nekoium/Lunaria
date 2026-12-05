//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
	"unsafe"
)

func bindClipboardDesktop(t *testing.T, desktop uintptr) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	thread, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
	previous, _, _ := user32.NewProc("GetThreadDesktop").Call(thread)
	if ok, _, err := user32.NewProc("SetThreadDesktop").Call(desktop); ok == 0 {
		t.Fatal(apiError("use private test desktop", err))
	}
	t.Cleanup(func() { user32.NewProc("SetThreadDesktop").Call(previous) })
}

func clipboardTestOwner(t *testing.T) uintptr {
	t.Helper()
	owner, _, err := createWindowEx.Call(wsExLayered, uintptr(unsafe.Pointer(u16("STATIC"))), 0, wsPopup, 120, 80, 1000, 800, 0, 0, 0, 0)
	if owner == 0 {
		t.Fatal(apiError("create test clipboard owner", err))
	}
	t.Cleanup(func() { destroyWindow.Call(owner) })
	return owner
}

func drainCopies(t *testing.T, a *application) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for a.copies != nil && (a.copies.active != nil || a.copies.pending != nil) {
		// Clipboard ownership notifications must still reach the UI during the wait.
		var message msg
		for {
			ok, _, _ := user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0, 1)
			if ok == 0 {
				break
			}
			user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&message)))
		}
		a.copyTick()
		if time.Now().After(deadline) {
			t.Fatal("copy worker did not finish")
		}
		time.Sleep(time.Millisecond)
	}
}

type pausedCopySource struct {
	io.ReadSeekCloser
	started chan struct{}
	release chan struct{}
	closed  chan struct{}
	once    sync.Once
}

func (source *pausedCopySource) Read(data []byte) (int, error) {
	source.once.Do(func() {
		close(source.started)
		<-source.release
	})
	return source.ReadSeekCloser.Read(data)
}

func TestAsyncCopy(t *testing.T) {
	imageTestGraphics(t)
	owner := clipboardTestOwner(t)
	var output [][]byte
	uiThread, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
	previous := setClipboardImage
	setClipboardImage = func(window uintptr, data [][]byte, current func() bool) error {
		thread, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
		if thread == uiThread {
			return errors.New("clipboard publishing ran on the UI thread")
		}
		if !current() {
			return errCopySuperseded
		}
		if len(data) != 2 {
			return errors.New("copy/cut must publish only PNG and DIBV5, without CF_HDROP")
		}
		output = data
		return nil
	}
	defer func() { setClipboardImage = previous }()
	newBoard := func(t *testing.T) *application {
		t.Helper()
		uiThread, _, _ = kernel32.NewProc("GetCurrentThreadId").Call()
		output = nil
		a := &application{board: owner, editor: owner, host: owner, storage: filepath.Join(t.TempDir(), "画像"), editing: true, selected: 0}
		for _, pixel := range []color.NRGBA{{R: 240, G: 30, B: 10, A: 128}, {R: 20, G: 240, B: 10, A: 255}} {
			im := image.NewNRGBA(image.Rect(0, 0, 4, 2))
			im.SetNRGBA(0, 0, pixel)
			var encoded bytes.Buffer
			if err := png.Encode(&encoded, im); err != nil {
				t.Fatal(err)
			}
			item, err := a.importReader(bytes.NewReader(encoded.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			a.images = append(a.images, item)
		}
		t.Cleanup(func() {
			a.stopCopies()
			drainCopies(t, a)
			for _, item := range a.images {
				call("GdipDisposeImage", item.Bitmap)
			}
		})
		return a
	}
	pauseCopy := func(t *testing.T, a *application, cut bool) *pausedCopySource {
		t.Helper()
		// Hold scheduling just long enough to wrap the real retained source handle.
		a.copies = &imageCopies{active: &imageCopy{}}
		if err := a.copySelected(cut); err != nil {
			t.Fatal(err)
		}
		source := &pausedCopySource{ReadSeekCloser: a.copies.pending.file, started: make(chan struct{}), release: make(chan struct{}), closed: make(chan struct{})}
		a.copies.pending.file = source
		a.copies.active = nil
		a.startCopy()
		t.Cleanup(func() {
			select {
			case <-source.release:
			default:
				close(source.release)
			}
		})
		select {
		case <-source.started:
		case <-time.After(3 * time.Second):
			t.Fatal("copy did not start reading on its worker")
		}
		return source
	}
	t.Run("hide and delete respond while cut is decoding", func(t *testing.T) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		a := newBoard(t)
		removed, other := a.images[0], a.images[1]
		source := pauseCopy(t, a, true)
		start := time.Now()
		a.setHidden(true)
		if !a.hidden || a.editing || time.Since(start) > 250*time.Millisecond {
			t.Fatal("hiding waited for image decoding")
		}
		a.selected = 0
		a.removeSelected()
		if _, err := os.Stat(filepath.Join(a.storage, "images", removed.File)); !os.IsNotExist(err) {
			t.Fatalf("retained source prevented deletion: %v", err)
		}
		close(source.release)
		drainCopies(t, a)
		if len(output) != 2 || len(a.images) != 1 || a.images[0] != other || !a.hidden || a.editing {
			t.Fatal("copy lost its retained source, removed a different image, or revealed the board")
		}
		im, err := png.Decode(bytes.NewReader(output[0]))
		if err != nil || color.NRGBAModel.Convert(im.At(0, 0)) != (color.NRGBA{R: 240, G: 30, B: 10, A: 128}) {
			t.Fatalf("copy after deletion lost pixels or alpha: %v", err)
		}
		if len(output[1]) != 124+4*2*4 || binary.LittleEndian.Uint32(output[1][4:]) != 4 || !bytes.Equal(output[1][124:128], []byte{10, 30, 240, 128}) {
			t.Fatal("background DIBV5 conversion lost image data")
		}
		select {
		case <-source.closed:
		default:
			t.Fatal("copy source was not released")
		}
	})
	t.Run("rapid requests retain only the latest cut target", func(t *testing.T) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		a := newBoard(t)
		first, latest := a.images[0], a.images[1]
		source := pauseCopy(t, a, true)
		var superseded io.ReadSeekCloser
		for i := 0; i < 100; i++ {
			a.selected = i % 2
			if err := a.copySelected(true); err != nil {
				t.Fatal(err)
			}
			if superseded != nil {
				if _, err := superseded.Seek(0, io.SeekStart); err == nil {
					t.Fatal("superseded pending source was not closed")
				}
			}
			superseded = a.copies.pending.file
		}
		if a.copies.generation.Load() != 101 || a.copies.pending.item != latest || a.copies.active.item != first {
			t.Fatal("rapid requests did not coalesce behind one active worker")
		}
		a.selected = 0
		close(source.release)
		drainCopies(t, a)
		if len(output) != 2 || len(a.images) != 1 || a.images[0] != first || a.selected != 0 {
			t.Fatal("stale cut removed an image or completion targeted the new selection")
		}
		im, err := png.Decode(bytes.NewReader(output[0]))
		if err != nil || color.NRGBAModel.Convert(im.At(0, 0)) != (color.NRGBA{R: 20, G: 240, B: 10, A: 255}) {
			t.Fatalf("latest copy did not win: %v", err)
		}
	})
	t.Run("keyboard cut completes safely after hiding", func(t *testing.T) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		a := newBoard(t)
		previousApp := app
		app = a
		defer func() { app = previousApp }()
		var previousKeys [256]byte
		user32.NewProc("GetKeyboardState").Call(uintptr(unsafe.Pointer(&previousKeys[0])))
		defer user32.NewProc("SetKeyboardState").Call(uintptr(unsafe.Pointer(&previousKeys[0])))
		var keys [256]byte
		keys[0x11] = 0x80
		user32.NewProc("SetKeyboardState").Call(uintptr(unsafe.Pointer(&keys[0])))
		first, latest := a.images[0], a.images[1]
		source := pauseCopy(t, a, false)
		a.selected = 1
		start := time.Now()
		windowProc(owner, wmKeyDown, 'C', 0)
		windowProc(owner, wmKeyDown, 'X', 0)
		a.setHidden(true)
		if time.Since(start) > 250*time.Millisecond || a.copies.generation.Load() != 3 || !a.hidden {
			t.Fatal("copy/cut shortcuts or hide waited for the worker")
		}
		close(source.release)
		drainCopies(t, a)
		if len(a.images) != 1 || a.images[0] != first || !a.hidden || a.editing || a.selected != -1 {
			t.Fatal("cut completion after hiding changed visibility or removed the wrong image")
		}
		if _, err := os.Stat(filepath.Join(a.storage, "images", latest.File)); !os.IsNotExist(err) {
			t.Fatalf("completed cut retained its stored source: %v", err)
		}
		restored := &application{storage: a.storage}
		if err := restored.loadBoard(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			for _, item := range restored.images {
				call("GdipDisposeImage", item.Bitmap)
			}
		}()
		if len(restored.images) != 1 || restored.images[0].File != first.File || len(output) != 2 {
			t.Fatal("background cut was not published and persisted")
		}
	})
	t.Run("full resolution and in-memory image data", func(t *testing.T) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		large := image.NewNRGBA(image.Rect(0, 0, 1600, 900))
		large.SetNRGBA(1599, 899, color.NRGBA{R: 40, G: 160, B: 240, A: 128})
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, large); err != nil {
			t.Fatal(err)
		}
		for _, storage := range []string{t.TempDir(), ""} {
			a := &application{board: owner, host: owner, editor: owner, storage: storage, editing: true, selected: 0}
			uiThread, _, _ = kernel32.NewProc("GetCurrentThreadId").Call()
			item, err := a.importReader(bytes.NewReader(encoded.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			defer call("GdipDisposeImage", item.Bitmap)
			a.images = []*boardImage{item}
			want := image.Rect(0, 0, int(item.W), int(item.H))
			if want.Dx() >= 1600 || want.Dy() >= 900 {
				t.Fatal("fixture was not downsampled")
			}
			pixels := append([]byte(nil), item.Pixels...)
			item.W, item.H, item.Angle = 200, 100, 37
			if err := a.copySelected(false); err != nil {
				t.Fatal(err)
			}
			drainCopies(t, a)
			if !bytes.Equal(item.Pixels, pixels) || item.W != 200 || item.Angle != 37 {
				t.Fatal("background copy mutated canvas pixels or geometry")
			}
			im, err := png.Decode(bytes.NewReader(output[0]))
			if err != nil {
				t.Fatal(err)
			}
			if storage != "" {
				want = large.Bounds()
				if color.NRGBAModel.Convert(im.At(1599, 899)) != large.NRGBAAt(1599, 899) {
					t.Fatal("background copy lost full-resolution pixels or alpha")
				}
			}
			if im.Bounds() != want {
				t.Fatalf("copied bounds = %v, want %v", im.Bounds(), want)
			}
		}
	})
	t.Run("PNG pass through preserves bytes and copy and cut exclude file drops", func(t *testing.T) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		a := newBoard(t)
		original := image.NewNRGBA(image.Rect(0, 0, 1920, 1080))
		for i := 0; i < len(original.Pix); i += 4 {
			original.Pix[i], original.Pix[i+1], original.Pix[i+2], original.Pix[i+3] = byte(i/4), byte(i/1920), 73, 128
		}
		var buffer bytes.Buffer
		encoder := png.Encoder{CompressionLevel: png.NoCompression}
		if err := encoder.Encode(&buffer, original); err != nil {
			t.Fatal(err)
		}
		// Managed originals have no extension, so PNG detection must use its signature.
		item, err := a.importReader(bytes.NewReader(buffer.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		a.images = append(a.images, item)
		a.selected = len(a.images) - 1
		start := time.Now()
		if err := a.copySelected(false); err != nil {
			t.Fatal(err)
		}
		queued := time.Since(start)
		drainCopies(t, a)
		elapsed := time.Since(start)
		if queued > 100*time.Millisecond || elapsed > time.Second {
			t.Fatalf("1920x1080 PNG copy regression: queued=%v ready=%v", queued, elapsed)
		}
		t.Logf("1920x1080 PNG copy queued in %v, prepared in %v (in-memory clipboard sink)", queued, elapsed)
		if len(output) != 2 || !bytes.Equal(output[0], buffer.Bytes()) {
			t.Fatal("PNG was re-encoded or copy included a CF_HDROP file payload")
		}
		if err := a.copySelected(true); err != nil {
			t.Fatal(err)
		}
		drainCopies(t, a)
		if len(output) != 2 || !bytes.Equal(output[0], buffer.Bytes()) || len(a.images) != 2 {
			t.Fatal("cut included a CF_HDROP file payload or changed PNG bytes")
		}
	})
	t.Run("non PNG sources provide only PNG and DIB image formats", func(t *testing.T) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		a := newBoard(t)
		im := image.NewPaletted(image.Rect(0, 0, 4, 2), color.Palette{color.NRGBA{R: 40, G: 160, B: 240, A: 255}})
		var encoded bytes.Buffer
		if err := gif.Encode(&encoded, im, nil); err != nil {
			t.Fatal(err)
		}
		item, err := a.importReader(bytes.NewReader(encoded.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		a.images = append(a.images, item)
		a.selected = len(a.images) - 1
		if err := a.copySelected(false); err != nil {
			t.Fatal(err)
		}
		drainCopies(t, a)
		if len(output) != 2 || bytes.Equal(output[0], encoded.Bytes()) {
			t.Fatal("non-PNG copy included CF_HDROP or passed through the wrong bytes")
		}
		copied, err := png.Decode(bytes.NewReader(output[0]))
		if err != nil || color.NRGBAModel.Convert(copied.At(0, 0)) != (color.NRGBA{R: 40, G: 160, B: 240, A: 255}) {
			t.Fatalf("non-PNG copy changed decoded pixels: %v", err)
		}
	})
	t.Run("copy retains image formats after source deletion", func(t *testing.T) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		a := newBoard(t)
		source := pauseCopy(t, a, false)
		a.removeSelected()
		close(source.release)
		drainCopies(t, a)
		if len(output) != 2 {
			t.Fatal("copy included an unavailable source path")
		}
	})
	t.Run("shutdown cancels pending copy without cutting", func(t *testing.T) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		a := newBoard(t)
		source := pauseCopy(t, a, true)
		a.selected = 1
		if err := a.copySelected(true); err != nil {
			t.Fatal(err)
		}
		pending := a.copies.pending.file
		a.stopCopies()
		if a.copies.pending != nil {
			t.Fatal("shutdown retained a pending copy")
		}
		if _, err := pending.Seek(0, io.SeekStart); err == nil {
			t.Fatal("shutdown did not release the pending source")
		}
		close(source.release)
		drainCopies(t, a)
		if output != nil || len(a.images) != 2 {
			t.Fatal("canceled worker published or cut an image")
		}
	})
	t.Run("clipboard failure preserves a cut image", func(t *testing.T) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		a := newBoard(t)
		realPublisher := setClipboardImage
		setClipboardImage = func(uintptr, [][]byte, func() bool) error { return errors.New("clipboard is busy") }
		defer func() { setClipboardImage = realPublisher }()
		if err := a.copySelected(true); err != nil {
			t.Fatal(err)
		}
		drainCopies(t, a)
		if len(a.images) != 2 || a.selected != 0 {
			t.Fatal("clipboard failure removed the cut image")
		}
	})
}

func (source *pausedCopySource) Close() error {
	close(source.closed)
	return source.ReadSeekCloser.Close()
}
