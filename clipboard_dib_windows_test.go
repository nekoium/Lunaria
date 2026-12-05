//go:build windows

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestClipboardDIBPixels(t *testing.T) {
	nrgba := image.NewNRGBA(image.Rect(-2, -1, 8, 6))
	rgba := image.NewRGBA(nrgba.Bounds())
	gray := image.NewGray(nrgba.Bounds())
	for y := -1; y < 6; y++ {
		for x := -2; x < 8; x++ {
			pixel := color.NRGBA{R: byte(x * 31), G: byte(y * 43), B: 137, A: []byte{0, 1, 128, 254, 255}[(x+2)%5]}
			nrgba.SetNRGBA(x, y, pixel)
			rgba.Set(x, y, pixel)
			gray.Set(x, y, pixel)
		}
	}
	bounds := image.Rect(1, 1, 7, 5)
	for _, source := range []image.Image{nrgba.SubImage(bounds), rgba.SubImage(bounds), gray.SubImage(bounds)} {
		want := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
		draw.Draw(want, want.Bounds(), source, bounds.Min, draw.Src)
		for i := 0; i < len(want.Pix); i += 4 {
			want.Pix[i], want.Pix[i+2] = want.Pix[i+2], want.Pix[i]
		}
		got := clipboardDIB(source)
		if !bytes.Equal(got[124:], want.Pix) {
			t.Fatalf("%T direct conversion differs from standard straight-alpha BGRA conversion", source)
		}
	}
}

func BenchmarkClipboardDIB(b *testing.B) {
	for _, source := range []image.Image{image.NewNRGBA(image.Rect(0, 0, 1920, 1080)), image.NewRGBA(image.Rect(0, 0, 1920, 1080))} {
		name := "NRGBA"
		if _, ok := source.(*image.RGBA); ok {
			name = "RGBA"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				clipboardDIB(source)
			}
		})
	}
}
