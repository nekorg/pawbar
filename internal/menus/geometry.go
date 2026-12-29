// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"image"
	"math"

	"github.com/codelif/outputs"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/menus/wire"
)

// kittyExtra is the logical pixel kitty adds to the size of every panel
const kittyExtra = 1

// barGeometry is what menus are placed against: the bar's edge, margins
// and size, and its cell metrics.
type barGeometry struct {
	ppcX, ppcY              float64
	edge                    string
	marginTop, marginBottom int
	marginLeft, marginRight int
	thicknessPx             int
	barXPixel, barYPixel    int
}

// SetCellMetrics records the bar's physical pixels-per-cell, taken from
// its vaxis size report. Menus pin the same kitty font size, so their
// cell metrics match the bar's on the same output.
func (m *Menus) SetCellMetrics(cols, rows, xPixel, yPixel int) {
	if cols <= 0 || rows <= 0 || xPixel <= 0 || yPixel <= 0 {
		return
	}
	m.geoMu.Lock()
	m.geo.ppcX = float64(xPixel) / float64(cols)
	m.geo.ppcY = float64(yPixel) / float64(rows)
	m.geo.barXPixel = xPixel
	m.geo.barYPixel = yPixel
	m.geoMu.Unlock()
}

// SetBarGeometry records the bar's layer-shell edge, outer margins, and logical
// pixel thickness (0 when cell-sized) so popup menus anchor flush against the bar.
func (m *Menus) SetBarGeometry(edge string, marginTop, marginBottom, marginLeft, marginRight, thicknessPx int) {
	m.geoMu.Lock()
	m.geo.edge = edge
	m.geo.marginTop = marginTop
	m.geo.marginBottom = marginBottom
	m.geo.marginLeft = marginLeft
	m.geo.marginRight = marginRight
	m.geo.thicknessPx = thicknessPx
	m.geoMu.Unlock()
}

func (m *Menus) barGeom() (edge string, mT, mB, mL, mR, thickPx, bx, by int) {
	m.geoMu.Lock()
	defer m.geoMu.Unlock()
	g := m.geo
	edge = g.edge
	if edge == "" {
		edge = "top"
	}
	return edge, g.marginTop, g.marginBottom, g.marginLeft, g.marginRight, g.thicknessPx, g.barXPixel, g.barYPixel
}

// cellMetrics returns physical pixels per cell, falling back to an
// estimate for the pinned 12pt font when the bar has not reported yet.
func (m *Menus) cellMetrics() (float64, float64) {
	m.geoMu.Lock()
	x, y := m.geo.ppcX, m.geo.ppcY
	m.geoMu.Unlock()
	if x > 0 && y > 0 {
		return x, y
	}
	f := m.mon.Scale()
	logging.Log.Warn().Msg("menus: no cell metrics reported; estimating from font size")
	return 8 * f, 17 * f
}

// marginPx is how far menus or tooltips stay off the monitor's edges at the
// two ends of the bar, in logical px.
func (m *Menus) marginPx(tooltip bool, edge string, ppcX, ppcY, f float64) (x, y int) {
	m.themeMu.RLock()
	l := m.marginMenu
	if tooltip {
		l = m.marginTip
	}
	m.themeMu.RUnlock()
	x, y = l.Value, l.Value
	if !l.Px {
		x, y = cellsToLogical(l.Value, ppcX, f), cellsToLogical(l.Value, ppcY, f)
	}
	if edge == "left" || edge == "right" {
		return 0, y
	}
	return x, 0
}

// cellsToLogical converts a size in cells to compositor-logical units.
// This is the panel's real footprint.
func cellsToLogical(cells int, ppc, f float64) int {
	return int(math.Ceil(float64(cells) * ppc / f))
}

// alignPx is the point on a bar of w x h the menu lines up with. Only the
// coordinate along the bar matters to clampRoot.
func alignPx(at menu.Anchor, w, h int) (int, int) {
	var box image.Rectangle
	switch at.Align.To {
	case menu.ToModule:
		box = at.Module
	case menu.ToBar:
		box = image.Rect(0, 0, w, h)
	}
	if box.Empty() {
		return at.XPixel, at.YPixel
	}
	switch at.Align.Edge {
	case menu.AlignCenter:
		return (box.Min.X + box.Max.X) / 2, (box.Min.Y + box.Max.Y) / 2
	case menu.AlignEnd:
		return box.Max.X, box.Max.Y
	}
	return box.Min.X, box.Min.Y
}

// clampRoot converts a click anchor to a clamped logical position for a
// menu of wCells x hCells, and packages the geometry the child needs for
// re-placing itself after live resizes.
func (m *Menus) clampRoot(at menu.Anchor, wCells, hCells int) (int, int, wire.Geometry) {
	mon, ok := m.mon.Info()
	return m.placeRoot(mon, ok, m.mon.Scale(), at, wCells, hCells)
}

func (m *Menus) placeRoot(mon outputs.Monitor, hasMon bool, f float64, at menu.Anchor, wCells, hCells int) (int, int, wire.Geometry) {
	ppcX, ppcY := m.cellMetrics()
	edge, mT, mB, mL, mR, thickPx, bx, by := m.barGeom()
	barW, barH := bx, by
	if hasMon {
		// the bar reports whole cells, which stop short of its end
		barW = int(float64(mon.ScaledWidth-mL-mR) * f)
		barH = int(float64(mon.ScaledHeight-mT-mB) * f)
	}
	px, py := alignPx(at, barW, barH)
	x, y := int(float64(px)/f), int(float64(py)/f)

	geo := wire.Geometry{PPCX: ppcX, PPCY: ppcY, Scale: f, Inset: m.currentTheme().Pad, Align: at.Align.Edge}
	geo.MarginX, geo.MarginY = m.marginPx(false, edge, ppcX, ppcY, f)
	if hasMon {
		geo.MonW, geo.MonH = mon.ScaledWidth, mon.ScaledHeight
	}
	barWLog := int(math.Ceil(float64(bx) / f))
	barHLog := int(math.Ceil(float64(by) / f))
	switch edge {
	case "bottom":
		if thickPx > barHLog {
			barHLog = thickPx
		}
		x += mL
		geo.OpenUp = true
		if hasMon {
			y = mon.ScaledHeight - barHLog - mB
		}
	case "left":
		if thickPx > barWLog {
			barWLog = thickPx
		}
		geo.Vertical = true
		x = mL + barWLog
		y += mT
	case "right":
		if thickPx > barWLog {
			barWLog = thickPx
		}
		geo.Vertical = true
		geo.OpenLeft = true
		if hasMon {
			x = mon.ScaledWidth - barWLog - mR
		}
		y += mT
	default:
		if thickPx > barHLog {
			barHLog = thickPx
		}
		x += mL
		y = mT + barHLog
	}
	geo.AnchorX, geo.AnchorY = x, y
	if hasMon {
		x, y = clampAt(x, y, wCells, hCells, geo)
	}
	geo.PanelX, geo.PanelY = x, y
	return x, y, geo
}

// fitCells is how many columns fit across geo's monitor, 0 for no idea.
func fitCells(geo wire.Geometry) int {
	if geo.MonW <= 0 || geo.PPCX <= 0 || geo.Scale <= 0 {
		return 0
	}
	free := geo.MonW - geo.Inset.PxLeft - geo.Inset.PxRight - 2*geo.MarginX - kittyExtra
	return max(int(float64(free)*geo.Scale/geo.PPCX), 1)
}

// screenCells is fitCells for this bar's monitor.
func (m *Menus) screenCells() int {
	return fitCells(m.screenGeo(false, m.currentTheme().Pad))
}

func (m *Menus) screenGeo(tooltip bool, inset wire.Pad) wire.Geometry {
	mon, ok := m.mon.Info()
	if !ok {
		return wire.Geometry{}
	}
	ppcX, ppcY := m.cellMetrics()
	geo := wire.Geometry{MonW: mon.ScaledWidth, PPCX: ppcX, Scale: m.mon.Scale(), Inset: inset}
	edge, _, _, _, _, _, _, _ := m.barGeom()
	geo.MarginX, geo.MarginY = m.marginPx(tooltip, edge, ppcX, ppcY, geo.Scale)
	return geo
}

func widthCells(geo wire.Geometry, w wire.MaxWidth, fit int) int {
	switch {
	case w.Px > 0:
		return max(int(float64(w.Px)*geo.Scale/geo.PPCX), 1)
	case w.Percent > 0:
		return max(fit*w.Percent/100, 1)
	}
	return w.Cells
}

// tooltipMost is the most cells of text a line of a tooltip gets on geo's
// monitor.
func tooltipMost(geo wire.Geometry, w wire.MaxWidth, pad wire.Pad) int {
	fit := fitCells(geo)
	if fit == 0 {
		return w.Cells
	}
	return max(min(widthCells(geo, w, fit), fit-pad.X()), 1)
}

// listMost is the most cells a list gets on geo's monitor, 0 for no limit.
func listMost(geo wire.Geometry, t wire.MenuTheme) int {
	fit := fitCells(geo)
	if fit == 0 {
		return t.MaxWidth.Cells
	}
	most := widthCells(geo, t.MaxWidth, fit)
	if most == 0 {
		most = fit / 2
	}
	// room for a letter and the ellipsis, whatever was asked for
	return min(max(most, gutterCells+rightPadCells+t.Pad.X()+2), fit)
}

// tooltipGap keeps a tooltip off the bar, menus sit against it
const tooltipGap = 4

// clampTooltip positions a floating tooltip centered on at (horizontally for
// top/bottom bars) with a small gap away from the bar edge, clamped onto the monitor.
func (m *Menus) clampTooltip(at menu.Anchor, wCells, hCells int, inset wire.Pad) (int, int, wire.Geometry) {
	f := m.mon.Scale()
	x, y := m.mon.Logical(at.XPixel, at.YPixel)
	ppcX, ppcY := m.cellMetrics()
	edge, mT, mB, mL, mR, thickPx, bx, by := m.barGeom()

	geo := wire.Geometry{PPCX: ppcX, PPCY: ppcY, Scale: f, Inset: inset}
	geo.MarginX, geo.MarginY = m.marginPx(true, edge, ppcX, ppcY, f)
	mon, hasMon := m.mon.Info()
	if hasMon {
		geo.MonW, geo.MonH = mon.ScaledWidth, mon.ScaledHeight
	}
	barWLog := int(math.Ceil(float64(bx) / f))
	barHLog := int(math.Ceil(float64(by) / f))
	switch edge {
	case "bottom":
		if thickPx > barHLog {
			barHLog = thickPx
		}
		x += mL
		geo.OpenUp = true
		geo.Align = menu.AlignCenter
		geo.Gap = tooltipGap
		if hasMon {
			y = mon.ScaledHeight - barHLog - mB
		}
	case "left":
		if thickPx > barWLog {
			barWLog = thickPx
		}
		x = mL + barWLog + tooltipGap
		y += mT
	case "right":
		if thickPx > barWLog {
			barWLog = thickPx
		}
		geo.OpenLeft = true
		geo.Gap = tooltipGap
		if hasMon {
			x = mon.ScaledWidth - barWLog - mR
		}
		y += mT
	default:
		if thickPx > barHLog {
			barHLog = thickPx
		}
		x += mL
		y = mT + barHLog
		geo.Align = menu.AlignCenter
		geo.Gap = tooltipGap
	}
	geo.AnchorX, geo.AnchorY = x, y
	if hasMon {
		x, y = clampAt(x, y, wCells, hCells, geo)
	}
	geo.PanelX, geo.PanelY = x, y
	return x, y, geo
}

// clampAt clamps a logical position for a wCells x hCells panel onto geo's
// monitor. Shared by the bar (placing a root) and the panel (re-placing
// itself once its content changed size), so the two cannot disagree.
func clampAt(x, y, wCells, hCells int, geo wire.Geometry) (int, int) {
	if geo.MonW <= 0 || geo.Scale <= 0 {
		return x, y
	}
	wLog := cellsToLogical(wCells, geo.PPCX, geo.Scale) + geo.Inset.PxLeft + geo.Inset.PxRight
	hLog := cellsToLogical(hCells, geo.PPCY, geo.Scale) + geo.Inset.PxTop + geo.Inset.PxBottom
	back := wLog
	if geo.Vertical {
		back = hLog
	}
	switch geo.Align {
	case menu.AlignCenter:
		back /= 2
	case menu.AlignEnd:
	default:
		back = 0
	}
	if geo.Vertical {
		y -= back
	} else {
		x -= back
	}
	if geo.OpenUp {
		y -= hLog + geo.Gap
	} else if !geo.OpenLeft && geo.Gap > 0 {
		y += geo.Gap
	}
	if geo.OpenLeft {
		x -= wLog + geo.Gap
	}
	return clamp(x, geo.MarginX, geo.MonW-wLog-geo.MarginX-kittyExtra), clamp(y, geo.MarginY, geo.MonH-hLog-geo.MarginY-kittyExtra)
}

// placeSubmenu positions a submenu of subW x subH cells next to its
// parent panel, its first row exactly level with the hovered row. It
// opens flush against the parent's right edge and flips to sit flush
// against the left one when there is no room.
//
// The returned geometry records the parent it was placed against, so the
// submenu can run this again itself when its own size changes.
func placeSubmenu(parent wire.Geometry, parentWCells, row, subWCells, subHCells int) (int, int, wire.Geometry) {
	f := parent.Scale
	// a submenu shares its parent's theme, so the same inset
	in := parent.Inset
	pW := cellsToLogical(parentWCells, parent.PPCX, f) + in.PxLeft + in.PxRight
	sW := cellsToLogical(subWCells, parent.PPCX, f) + in.PxLeft + in.PxRight
	sH := cellsToLogical(subHCells, parent.PPCY, f) + in.PxTop + in.PxBottom

	x := parent.PanelX + pW
	// Compute the row's position in physical pixels and round once, so
	// the only remaining error is the compositor's logical-pixel
	// granularity.
	y := int(math.Round((float64(parent.PanelY+in.PxTop)*f + float64(row)*parent.PPCY) / f))

	geo := parent
	geo.AnchorX, geo.AnchorY = 0, 0
	geo.ParentX, geo.ParentY = parent.PanelX, parent.PanelY
	geo.ParentW, geo.Row = parentWCells, row
	if parent.MonW > 0 {
		if x+sW+kittyExtra > parent.MonW-parent.MarginX {
			x = parent.PanelX - sW
			if x < parent.MarginX {
				x = max(parent.MarginX, parent.MonW-sW-parent.MarginX-kittyExtra)
			}
		}
		y = clamp(y, parent.MarginY, parent.MonH-sH-parent.MarginY-kittyExtra)
	}
	geo.PanelX, geo.PanelY = x, y
	return x, y, geo
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
