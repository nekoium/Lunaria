//go:build windows

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"testing"
	"unsafe"
)

func TestImageSceneInvalidation(t *testing.T) {
	imageTestGraphics(t)
	a := &application{width: 64, height: 64, selected: -1}
	for _, pixel := range []color.NRGBA{{R: 240, G: 30, B: 10, A: 128}, {R: 20, G: 80, B: 240, A: 200}} {
		im := image.NewNRGBA(image.Rect(0, 0, 4, 2))
		for y := 0; y < 2; y++ {
			for x := 0; x < 4; x++ {
				im.SetNRGBA(x, y, pixel)
			}
		}
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, im); err != nil {
			t.Fatal(err)
		}
		item, err := readImage(bytes.NewReader(encoded.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		defer call("GdipDisposeImage", item.Bitmap)
		item.X, item.Y, item.W, item.H = 32, 32, 24, 12
		a.images = append(a.images, item)
	}
	paint := func(cached bool) []byte {
		t.Helper()
		pixels := make([]byte, a.width*a.height*4)
		var bitmap, graphics uintptr
		if status := call("GdipCreateBitmapFromScan0", uintptr(a.width), uintptr(a.height), uintptr(a.width*4), 0xe200b, uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&bitmap))); status != 0 {
			t.Fatal(status)
		}
		defer call("GdipDisposeImage", bitmap)
		defer runtime.KeepAlive(pixels)
		if status := call("GdipGetImageGraphicsContext", bitmap, uintptr(unsafe.Pointer(&graphics))); status != 0 {
			t.Fatal(status)
		}
		defer call("GdipDeleteGraphics", graphics)
		call("GdipSetSmoothingMode", graphics, 4)
		call("GdipSetInterpolationMode", graphics, 7)
		call("GdipSetPixelOffsetMode", graphics, 4)
		if cached {
			if err := a.drawImageScene(graphics); err != nil {
				t.Fatal(err)
			}
		} else {
			for _, item := range a.images {
				call("GdipResetWorldTransform", graphics)
				call("GdipTranslateWorldTransform", graphics, f32(item.X), f32(item.Y), 0)
				call("GdipRotateWorldTransform", graphics, f32(item.Angle), 0)
				if status := call("GdipDrawImageRectI", graphics, item.Bitmap, signed(int32(-item.W/2)), signed(int32(-item.H/2)), uintptr(int(item.W)), uintptr(int(item.H))); status != 0 {
					t.Fatal(status)
				}
			}
		}
		return pixels
	}
	verify := func(rebuild bool) {
		t.Helper()
		before := a.scene
		got, want := paint(true), paint(false)
		for i := range got {
			if delta := int(got[i]) - int(want[i]); delta < -1 || delta > 1 {
				t.Fatalf("cache pixel byte %d = %d, want approximately %d", i, got[i], want[i])
			}
		}
		if (a.scene != before) != rebuild {
			t.Fatalf("scene rebuilt=%v, want %v", a.scene != before, rebuild)
		}
	}
	verify(true)
	verify(false)
	a.selected, a.editing, a.floating = 1, true, true
	verify(false)
	for _, change := range []func(){
		func() { a.images[0].X += 3 },
		func() { a.images[0].Y -= 2 },
		func() { a.images[0].W += 4 },
		func() { a.images[0].H += 6 },
		func() { a.images[0].Angle = 37 },
		func() { a.images[0], a.images[1] = a.images[1], a.images[0] },
		func() { a.images = append(a.images, a.images[0]) },
		func() { a.images = a.images[:2] },
		func() { a.width = 80 },
		func() { a.height = 72 },
	} {
		change()
		verify(true)
		verify(false)
	}
	a.images = nil
	paint(true)
	if a.scene != nil {
		t.Fatal("empty board retained the composed image layer")
	}
}
