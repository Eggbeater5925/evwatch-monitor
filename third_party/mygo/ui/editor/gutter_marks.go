package editor

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// GutterIcon is the shape of a GutterMark.
type GutterIcon uint8

const (
	// GutterDot is a plain dot, as of a breakpoint.
	GutterDot GutterIcon = iota
	// GutterError is a disc with a cross, as of an error.
	GutterError
	// GutterWarning is a triangle with an exclamation mark.
	GutterWarning
	// GutterInfo is a disc with an i, as of information.
	GutterInfo
)

// iconMarks reports whether any mark is an icon rather than a dot.
func (ed *editor) iconMarks() bool {
	for _, m := range ed.o.gutterMarks {
		if m.Icon != GutterDot {
			return true
		}
	}
	return false
}

// lightTheme reports whether the window's theme is a light one.
func (ed *editor) lightTheme() bool { return ed.uiTheme != nil && !ed.uiTheme.Dark }

// paintGutterMark draws a mark in the gutter at x, in the row at y that is lh
// high: a dot, or an icon with its glyph in white (dark on a dark theme's
// pale warning).
func paintGutterMark(p *ui.Painter, m GutterMark, x, y, lh float32, light bool) {
	if m.Icon == GutterDot {
		d := lh * 0.45
		p.Fill(ui.Rect{X: x, Y: y + (lh-d)/2, W: d, H: d}, m.Color, d/2)
		return
	}
	d := lh * 0.66
	top := y + (lh-d)/2
	cx, cy := x+d/2, top+d/2
	dark := style.RGBA(0, 0, 0, 0.78)
	if light {
		// The warning's amber is deep on a light theme: a dark mark would vanish in it.
		dark = style.RGBA(255, 255, 255, 0.96)
	}
	white := style.RGBA(255, 255, 255, 0.96)
	stroke := max(d*0.12, 1.3)
	switch m.Icon {
	case GutterWarning:
		fillTriangle(p, ui.Point{X: cx, Y: top}, ui.Point{X: x + d, Y: top + d*0.92}, ui.Point{X: x, Y: top + d*0.92}, m.Color)
		p.Line(cx, top+d*0.32, cx, top+d*0.60, stroke, dark)
		p.Fill(ui.Rect{X: cx - stroke/2, Y: top + d*0.68, W: stroke, H: stroke}, dark, stroke/2)
	case GutterError:
		p.Fill(ui.Rect{X: x, Y: top, W: d, H: d}, m.Color, d/2)
		k := d * 0.21
		fillSegment(p, ui.Point{X: cx - k, Y: cy - k}, ui.Point{X: cx + k, Y: cy + k}, stroke, white)
		fillSegment(p, ui.Point{X: cx - k, Y: cy + k}, ui.Point{X: cx + k, Y: cy - k}, stroke, white)
	default:
		p.Fill(ui.Rect{X: x, Y: top, W: d, H: d}, m.Color, d/2)
		p.Fill(ui.Rect{X: cx - stroke/2, Y: top + d*0.20, W: stroke, H: stroke}, white, stroke/2)
		p.Line(cx, top+d*0.42, cx, top+d*0.78, stroke, white)
	}
}

// fillSegment fills a straight stroke of the given width from a to b as a
// polygon, so a slanted one is as solid as an upright one.
func fillSegment(p *ui.Painter, a, b ui.Point, width float32, col style.Color) {
	dx, dy := b.X-a.X, b.Y-a.Y
	length := float32(math.Hypot(float64(dx), float64(dy)))
	if length == 0 {
		return
	}
	nx, ny := -dy/length*width/2, dx/length*width/2
	var path ui.Path
	path.MoveTo(a.X+nx, a.Y+ny).LineTo(b.X+nx, b.Y+ny).LineTo(b.X-nx, b.Y-ny).LineTo(a.X-nx, a.Y-ny).Close()
	p.FillPath(&path, col)
}

// gutterMarkTip returns the tooltip of the mark under x, y, in the
// editor's coordinates, and the box of the mark's column on its row,
// which the tooltip's anchor covers.
func (ed *editor) gutterMarkTip(x, y float32) (string, ui.Rect) {
	if len(ed.o.gutterMarks) == 0 || x < 0 || x > ed.gutterW || y < 0 || y >= ed.viewH {
		return "", ui.Rect{}
	}
	_, cy := ed.toContent(x, y)
	line := ed.view.heights.lineAt(cy)
	g := ed.view.heights.geometry(line)
	if cy < g.rows || cy >= g.below {
		return "", ui.Rect{}
	}
	lh := ed.view.lineHeight
	w := min(ed.gutterW, 6+lh*0.66)
	if x > w {
		return "", ui.Rect{}
	}
	for _, m := range ed.o.gutterMarks {
		if m.Line == line && m.Tooltip != "" {
			return m.Tooltip, ui.Rect{Y: float32(g.rows - ed.scrollY), W: w, H: lh}
		}
	}
	return "", ui.Rect{}
}

// hoverGutterMark follows the pointer over the gutter's marks, for the
// anchor of their tooltips: it reports whether the mark under it
// changed, which places the anchor again.
func (ed *editor) hoverGutterMark() bool {
	tip, at := "", ui.Rect{}
	if ed.pointerIn {
		tip, at = ed.gutterMarkTip(ed.pointer.X, ed.pointer.Y)
	}
	if tip == ed.markTip && at == ed.markTipAt {
		return false
	}
	ed.markTip, ed.markTipAt = tip, at
	return true
}

// placeMarkTip places the anchor of the marks' tooltips over the mark
// under the pointer, whose Tooltip it shows as any element's
// (ui.Element.Tooltip): after the theme's delay, in its look, and to
// assistive technology. Away from marks it waits outside the editor.
func (ed *editor) placeMarkTip() {
	p := &ed.parts
	if !p.markAnchor.Valid() {
		return
	}
	ed.hoverGutterMark()
	if ed.markTip == "" {
		p.markAnchor.Place(-10, -10, 1, 1)
		return
	}
	p.markTipText.Set(ed.markTip)
	r := ed.markTipAt
	p.markAnchor.Place(r.X, r.Y, r.W, r.H)
}
