package main

import (
	"bytes"
	"image/png"
	"testing"
)

// TestTrayIconIsTemplate guard: the menu bar icon must be a black-on-transparent
// template image. A full-bleed app icon (opaque background) makes macOS tint the
// whole rounded square and the tray item shows up as a plain white block.
func TestTrayIconIsTemplate(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(trayIconData))
	if err != nil {
		t.Fatalf("tray icon is not a PNG: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 32 || b.Dy() != 32 {
		t.Fatalf("tray icon is %dx%d, want 32x32 (16pt @2x)", b.Dx(), b.Dy())
	}
	visible, transparent := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.At(x, y)
			r, g, bl, a := c.RGBA()
			if a == 0 {
				transparent++
				continue
			}
			visible++
			// NRGBA is not premultiplied: at any alpha, RGB must be black.
			if r|g|bl != 0 {
				t.Fatalf("tray icon must be black on transparent (template), got rgb=%d,%d,%d a=%d at %d,%d", r, g, bl, a, x, y)
			}
		}
	}
	if transparent == 0 {
		t.Fatal("tray icon has no transparent pixels: an opaque app icon becomes a white block when tinted")
	}
	if visible == 0 {
		t.Fatal("tray icon is empty")
	}
}
