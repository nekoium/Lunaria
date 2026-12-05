//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	cfBitmap = 2
	cfHDrop  = 15
	cfDIBV5  = 17
)

type imageCopy struct {
	generation     uint64
	item           *boardImage
	cut            bool
	file           io.ReadSeekCloser
	pixels         []byte
	width, height  int
	owner, desktop uintptr
}

type imageCopies struct {
	generation      atomic.Uint64
	active, pending *imageCopy
	result          chan error
}

var errCopySuperseded = errors.New("copy superseded")

var setClipboardImage = writeClipboardImage

func (a *application) copySelected(cut bool) error {
	if !a.editing || a.hidden || a.selected < 0 || a.selected >= len(a.images) {
		return nil
	}
	if a.copies == nil {
		a.copies = &imageCopies{}
	}
	copies := a.copies
	generation := copies.generation.Add(1)
	if copies.pending != nil && copies.pending.file != nil {
		copies.pending.file.Close()
	}
	copies.pending = nil
	item := a.images[a.selected]
	request := &imageCopy{generation: generation, item: item, cut: cut, owner: a.host}
	if request.owner == 0 {
		request.owner = a.editor
	}
	thread, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
	request.desktop, _, _ = user32.NewProc("GetThreadDesktop").Call(thread)
	if a.storage != "" && item.File != "" {
		path := filepath.Join(a.storage, "images", item.File)
		// Retain the original without preventing Delete from unlinking it during copying.
		handle, err := syscall.CreateFile(u16(path), syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			return err
		}
		request.file = os.NewFile(uintptr(handle), path)
	} else {
		var width, height uint32
		widthStatus := call("GdipGetImageWidth", item.Bitmap, uintptr(unsafe.Pointer(&width)))
		heightStatus := call("GdipGetImageHeight", item.Bitmap, uintptr(unsafe.Pointer(&height)))
		if widthStatus != 0 || heightStatus != 0 || width == 0 || height == 0 || uint64(width)*uint64(height)*4 != uint64(len(item.Pixels)) {
			return fmt.Errorf("cannot read selected image pixels")
		}
		// Pixels are immutable; retaining the slice keeps them alive after bitmap disposal.
		request.pixels, request.width, request.height = item.Pixels, int(width), int(height)
	}
	copies.pending = request
	a.startCopy()
	return nil
}

func (a *application) startCopy() {
	copies := a.copies
	if copies.active != nil || copies.pending == nil {
		return
	}
	request := copies.pending
	copies.pending, copies.active = nil, request
	copies.result = make(chan error, 1)
	result := copies.result
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		thread, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
		previous, _, _ := user32.NewProc("GetThreadDesktop").Call(thread)
		var err error
		if ok, _, failure := user32.NewProc("SetThreadDesktop").Call(request.desktop); ok == 0 {
			err = apiError("use clipboard desktop", failure)
		} else {
			err = request.publish(&copies.generation)
			user32.NewProc("SetThreadDesktop").Call(previous)
		}
		if request.file != nil {
			request.file.Close()
		}
		result <- err
	}()
}

func (a *application) copyTick() {
	copies := a.copies
	if copies == nil || copies.active == nil {
		return
	}
	select {
	case err := <-copies.result:
		request := copies.active
		copies.active = nil
		if request.generation == copies.generation.Load() {
			if err != nil {
				logf("clipboard copy/cut failed: %v", err)
			} else if request.cut {
				for index, item := range a.images {
					if item == request.item {
						a.removeImage(index)
						break
					}
				}
			}
		}
		a.startCopy()
	default:
	}
}

func (a *application) stopCopies() {
	if a.copies == nil {
		return
	}
	a.copies.generation.Add(1)
	if pending := a.copies.pending; pending != nil && pending.file != nil {
		pending.file.Close()
	}
	a.copies.pending = nil
}

func (request *imageCopy) publish(generation *atomic.Uint64) error {
	current := func() bool { return request.generation == generation.Load() }
	if !current() {
		return errCopySuperseded
	}
	var im image.Image
	var encoded []byte
	if request.file != nil {
		var signature [8]byte
		if _, err := io.ReadFull(request.file, signature[:]); err != nil {
			return err
		}
		if _, err := request.file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		var err error
		if string(signature[:]) == "\x89PNG\r\n\x1a\n" {
			encoded, err = io.ReadAll(request.file)
			if err == nil {
				im, err = decodeImage(bytes.NewReader(encoded))
			}
		} else {
			im, err = decodeImage(request.file)
		}
		if err != nil {
			return err
		}
	} else {
		pixels := append([]byte(nil), request.pixels...)
		for i := 0; i < len(pixels); i += 4 {
			pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
		}
		im = &image.RGBA{Pix: pixels, Stride: request.width * 4, Rect: image.Rect(0, 0, request.width, request.height)}
	}
	if !current() {
		return errCopySuperseded
	}
	if encoded == nil {
		var buffer bytes.Buffer
		encoder := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := encoder.Encode(&buffer, im); err != nil {
			return err
		}
		encoded = buffer.Bytes()
	}
	if !current() {
		return errCopySuperseded
	}
	return setClipboardImage(request.owner, [][]byte{encoded, clipboardDIB(im)}, current)
}

func clipboardDIB(im image.Image) []byte {
	// DIBV5 supplies straight alpha and explicit masks for Windows image consumers.
	bounds := im.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	dib := make([]byte, 124+width*height*4)
	binary.LittleEndian.PutUint32(dib, 124)
	binary.LittleEndian.PutUint32(dib[4:], uint32(width))
	binary.LittleEndian.PutUint32(dib[8:], uint32(-height))
	binary.LittleEndian.PutUint16(dib[12:], 1)
	binary.LittleEndian.PutUint16(dib[14:], 32)
	binary.LittleEndian.PutUint32(dib[16:], 3) // BI_BITFIELDS
	binary.LittleEndian.PutUint32(dib[20:], uint32(width*height*4))
	for i, mask := range []uint32{0xff0000, 0xff00, 0xff, 0xff000000, 0x73524742} { // sRGB
		binary.LittleEndian.PutUint32(dib[40+i*4:], mask)
	}
	// Convert concrete pixel slices directly, combining channel swapping and alpha conversion.
	switch source := im.(type) {
	case *image.NRGBA:
		for y := 0; y < height; y++ {
			row := source.Pix[source.PixOffset(bounds.Min.X, bounds.Min.Y+y):][:width*4]
			out := dib[124+y*width*4:][:width*4]
			for x := 0; x < len(row); x += 4 {
				out[x], out[x+1], out[x+2], out[x+3] = row[x+2], row[x+1], row[x], row[x+3]
			}
		}
	case *image.RGBA:
		for y := 0; y < height; y++ {
			row := source.Pix[source.PixOffset(bounds.Min.X, bounds.Min.Y+y):][:width*4]
			out := dib[124+y*width*4:][:width*4]
			for x := 0; x < len(row); x += 4 {
				r, g, b, alpha := row[x], row[x+1], row[x+2], row[x+3]
				if alpha != 0 && alpha != 255 {
					r = byte((uint32(r) * 0xffff / uint32(alpha)) >> 8)
					g = byte((uint32(g) * 0xffff / uint32(alpha)) >> 8)
					b = byte((uint32(b) * 0xffff / uint32(alpha)) >> 8)
				}
				out[x], out[x+1], out[x+2], out[x+3] = b, g, r, alpha
			}
		}
	default:
		rgba := &image.NRGBA{Pix: dib[124:], Stride: width * 4, Rect: image.Rect(0, 0, width, height)}
		draw.Draw(rgba, rgba.Bounds(), im, bounds.Min, draw.Src)
		for i := 124; i < len(dib); i += 4 {
			dib[i], dib[i+2] = dib[i+2], dib[i]
		}
	}
	return dib
}

func writeClipboardImage(owner uintptr, data [][]byte, current func() bool) error {
	pngFormat, _, err := user32.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(u16("PNG"))))
	if pngFormat == 0 {
		return apiError("register clipboard PNG", err)
	}
	formats := []uintptr{pngFormat, cfDIBV5}
	var handles [2]uintptr
	defer func() {
		for _, handle := range handles {
			if handle != 0 {
				kernel32.NewProc("GlobalFree").Call(handle)
			}
		}
	}()
	for i, data := range data {
		handle, _, err := kernel32.NewProc("GlobalAlloc").Call(2, uintptr(len(data)))
		if handle == 0 {
			return apiError("allocate clipboard image", err)
		}
		handles[i] = handle
		memory, _, err := kernel32.NewProc("GlobalLock").Call(handle)
		if memory == 0 {
			return apiError("lock clipboard image", err)
		}
		kernel32.NewProc("RtlMoveMemory").Call(memory, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
		kernel32.NewProc("GlobalUnlock").Call(handle)
	}
	if !current() {
		return errCopySuperseded
	}
	if ok, _, err := user32.NewProc("OpenClipboard").Call(owner); ok == 0 {
		return apiError("OpenClipboard", err)
	}
	defer user32.NewProc("CloseClipboard").Call()
	if !current() {
		return errCopySuperseded
	}
	if ok, _, err := user32.NewProc("EmptyClipboard").Call(); ok == 0 {
		return apiError("EmptyClipboard", err)
	}
	for i, format := range formats {
		if ok, _, err := user32.NewProc("SetClipboardData").Call(format, handles[i]); ok == 0 {
			return apiError("set clipboard image", err)
		}
		handles[i] = 0 // Windows owns successfully published handles.
	}
	return nil
}

func (a *application) paste() {
	position := a.pastePosition()
	if err := a.pasteClipboard(position); err != nil {
		a.dialog = true
		notifyError(fmt.Sprintf("Cannot paste image:\n%v", err))
		a.dialog = false
	}
}

func (a *application) pastePosition() *vector {
	var p point
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
		return nil
	}
	return a.boardPosition(p)
}

func (a *application) boardPosition(p point) *vector {
	if ok, _, _ := user32.NewProc("ScreenToClient").Call(a.board, uintptr(unsafe.Pointer(&p))); ok == 0 {
		return nil
	}
	return &vector{float64(p.X), float64(p.Y)}
}

func (a *application) pasteClipboard(position *vector) error {
	ok, _, err := user32.NewProc("OpenClipboard").Call(a.editor)
	if ok == 0 {
		return apiError("OpenClipboard", err)
	}
	defer user32.NewProc("CloseClipboard").Call()
	get := user32.NewProc("GetClipboardData")
	if drop, _, _ := get.Call(cfHDrop); drop != 0 {
		count, _, _ := dragQueryFile.Call(drop, 0xffffffff, 0, 0)
		for i := uintptr(0); i < count; i++ {
			var path [32768]uint16
			dragQueryFile.Call(drop, i, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
			var target *vector
			if position != nil {
				offset := float64(i) * 24
				target = &vector{position.x + offset, position.y + offset}
			}
			a.addFileAt(syscall.UTF16ToString(path[:]), target)
		}
		// Clipboard handles belong to Windows; do not call DragFinish here.
		return nil
	}
	pngFormat, _, _ := user32.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(u16("PNG"))))
	if pngFormat != 0 {
		if handle, _, _ := get.Call(pngFormat); handle != 0 {
			size, _, _ := kernel32.NewProc("GlobalSize").Call(handle)
			memory, _, err := kernel32.NewProc("GlobalLock").Call(handle)
			if memory == 0 {
				return apiError("lock clipboard PNG", err)
			}
			data := make([]byte, int(size))
			if len(data) > 0 {
				kernel32.NewProc("RtlMoveMemory").Call(uintptr(unsafe.Pointer(&data[0])), memory, size)
			}
			kernel32.NewProc("GlobalUnlock").Call(handle)
			if a.imports != nil {
				a.queueImport(imageImport{data: data, position: position})
				a.redraw()
				return nil
			}
			item, err := a.importReader(bytes.NewReader(data))
			if err != nil {
				return err
			}
			a.addImage(item, position)
			return nil
		}
	}
	// Windows synthesizes CF_BITMAP for DIB clipboard images, including screenshots.
	bitmap, _, _ := get.Call(cfBitmap)
	if bitmap == 0 {
		return nil
	}
	var info struct {
		Type, Width, Height, Stride int32
		Planes, BitsPixel           uint16
		Bits                        uintptr
	}
	if ok, _, err := gdi32.NewProc("GetObjectW").Call(bitmap, unsafe.Sizeof(info), uintptr(unsafe.Pointer(&info))); ok == 0 {
		return apiError("read clipboard bitmap", err)
	}
	if info.Width <= 0 || info.Height <= 0 || int64(info.Width)*int64(info.Height) > 40_000_000 {
		return fmt.Errorf("image exceeds the prototype's 40 megapixel limit")
	}
	// Request top-down 32-bit BGRX: rows are width*4 bytes with no padding.
	pixels := make([]byte, int(info.Width)*int(info.Height)*4)
	header := bitmapInfo{Size: 40, Width: info.Width, Height: -info.Height, Planes: 1, BitCount: 32}
	dc, _, _ := getDC.Call(0)
	defer releaseDC.Call(0, dc)
	rows, _, err := gdi32.NewProc("GetDIBits").Call(dc, bitmap, 0, uintptr(info.Height), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&header)), 0)
	if rows != uintptr(info.Height) {
		return apiError("read clipboard pixels", err)
	}
	for i := 0; i < len(pixels); i += 4 {
		pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
		// CF_BITMAP has no alpha channel; its reserved byte is not transparency.
		pixels[i+3] = 255
	}
	im := &image.NRGBA{Pix: pixels, Stride: int(info.Width) * 4, Rect: image.Rect(0, 0, int(info.Width), int(info.Height))}
	if a.imports != nil {
		a.queueImport(imageImport{bitmap: im, position: position})
		a.redraw()
		return nil
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, im); err != nil {
		return err
	}
	item, err := a.importReader(bytes.NewReader(encoded.Bytes()))
	if err != nil {
		return err
	}
	a.addImage(item, position)
	return nil
}
