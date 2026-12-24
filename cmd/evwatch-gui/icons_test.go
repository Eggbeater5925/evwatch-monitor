package main

import (
	"image/color"
	"testing"
)

func TestAllLucideIconsParseAndIconElement(t *testing.T) {
	for k := range iconBodies {
		s := svgFor(k)
		if s == nil {
			t.Fatalf("svgFor(%s) returned nil", k)
		}
		// 防止图标坐标超出固定 24x24 viewBox 导致画出来是空白
		img := s.Image(48, 48, color.NRGBA{255, 255, 255, 255})
		nz := 0
		for i := 3; i < len(img.Pix); i += 4 {
			if img.Pix[i] > 0 {
				nz++
			}
		}
		if nz == 0 {
			t.Fatalf("icon %s renders empty (out of 24x24 viewBox?)", k)
		}
	}
}
