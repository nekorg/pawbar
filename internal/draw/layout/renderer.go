// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package layout lays a bar's module snapshots out into a vaxis window:
// left/middle/right anchoring, truncation by priority, ellipsis, and a
// per-column hit table that maps mouse positions back to slots.
package layout

import (
	"cmp"
	"hash/maphash"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"sync"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/draw/icon"
	"github.com/nekorg/pawbar/internal/draw/text"
	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

// Hit identifies what lives under a bar column.
type Hit struct {
	Side   int // core.Side values: 0 left, 1 middle, 2 right
	Index  int
	Region string
	Shape  vaxis.MouseShape
	Group  int // innermost enclosing group ID, 0 if none
}

// imgCell marks the first reserved column of an icon segment: the runtime
// draws img as a Kitty graphic spanning span columns from this cell.
type imgCell struct {
	style vaxis.Style
	img   image.Image
	key   string
	span  int
	rows  int
	fit   image.Rectangle
	box   int
	// padT, padB inset the drawing from the top and bottom of its rows, in
	// physical px; va places it in what is left
	padT, padB int
	va         module.VAlign
}

// cell is one laid-out grapheme plus its hit metadata. img is set only on
// the head column of an icon segment.
type cell struct {
	// pixel rows keep one entry per placed span, in paint order.
	x, advance int
	c          vaxis.Cell
	hit        Hit
	hasMod     bool
	isSpacer   bool
	mcCont     bool
	// gap marks join cells (gap and separator), which @prev/@next look past
	gap bool
	// jpos is this cell's column within its join, jw the join's width and
	// jhit its gap_hit, for handing clicks to the neighbours
	jpos, jw int
	jhit     float64
	img      *imgCell
	// txt is set on every column of a rasterised complex-script run.
	txt *textCell
	// fx are the segment's effects, on every column it covers
	fx []module.Applied
	// glow overrides the bar's hover glow on this cell, nil for default
	glow *module.EffectSpec
	// glowWhole: glow is the module's own and spans all of it
	glowWhole bool
	// pixel-padding insets/values from the text run, for shader alignment
	insetL, insetR int
	padL, padR     int
	// ancestor group IDs enclosing this cell, outer to inner (shared immutable slice)
	groups []int
	// active marks cells from segments with "active" or "focused" state
	active bool
	// tooltip is the hover tooltip payload attached to this segment, or nil
	tooltip *module.TooltipContent
}

// theme lookup and drawing use the same padded height, rounded in physical pixels.
func IconBox(span, rows, cellW, cellH int, scale float64, pads ...module.Box) int {
	if cellW <= 0 || cellH <= 0 || scale <= 0 {
		return 0
	}
	height := rows * cellH
	for _, pad := range pads {
		for _, l := range []module.Length{pad.Top, pad.Bottom} {
			if l.Px {
				height -= int(math.Round(float64(l.Value) * scale))
			} else {
				height -= l.Value * cellH
			}
		}
	}
	px := min(span*cellW, cellH, height)
	if px <= 0 {
		return 0
	}
	return max(int(math.Round(float64(px)/scale)), 1)
}

// cachedRuns is a slot's laid-out runs at one detail level. ok separates
// "not built yet" from "built, and it draws nothing".
type cachedRuns struct {
	runs []run
	ok   bool
}

// imgKey identifies a cached graphic. Cell size is part of it: a dpi or font
// change re-scales the icon rather than reusing a bitmap sized for the old
// cell. Comparable, so indexing costs no formatting.
type imgKey struct {
	palette         icon.Palette
	strip           *image.NRGBA
	key             string
	w, h            int
	span, box, rows int
	fit             image.Rectangle
	y, ah           int
}

const iconCacheCap = 256
const placementBudget = 768 << 10

type iconEntry struct {
	pixels    int
	img       *vaxis.KittyImage
	lastFrame uint64
	// at is where a spilled icon sits in its slot; centered ones leave it
	// unset and are centered by their drawn size.
	at     image.Point
	placed bool
}

// cellPx is the terminal's cell size in pixels. Asking vaxis for it takes its
// lock, so Render asks once and hands it down.
type cellPx struct{ w, h int }

// blankChar is a space. vaxis.Characters would spin up a grapheme iterator
// to tell us the same thing, once per column per frame.
var blankChar = vaxis.Character{Grapheme: " ", Width: 1}

// Layout is one bar surface: its geometry, its slots' snapshots, the cells
// they last laid out to, and the terminal resources that drew them.
//
// None of this can be shared between surfaces. The obvious half is geometry
// and snapshots. The less obvious half is icons: a *vaxis.KittyImage belongs
// to the vaxis that made it, and pruneIcons destroys every graphic the last
// frame did not draw, so two surfaces sharing the cache would place each
// other's image ids and free each other's graphics.
// SetScale tells the layout how to read its monitor's scale.
func (lay *Layout) SetScale(fn func() float64) { lay.scale = fn }

type Layout struct {
	holds   []retained
	painted int

	natural    [3][]run
	positioned bool
	dirty      [3]bool
	ranges     [3][2]int
	sideWidths [3]int
	scratch    [3][]cell

	// term is the terminal we lay out for. Grapheme widths have to be
	// measured the way it will render them; uucode's numbers are only right
	// if the terminal happens to segment the same way. nil in tests, which
	// fall back to uucode.
	term *vaxis.Vaxis
	// scale is the bar's monitor scale, physical px per logical px. nil in
	// tests, which lay out at 1.
	scale func() float64
	// keep cell metrics available even when kitty draws all the text.
	shaper *text.Shaper
	raster config.RasterMode

	px    int // device pixels per column, zero for grid layout
	width int
	rows  int
	// [side][slot][level] -> segments, levels widest first.
	snapshots  [3][][][]module.Segment
	joins      [3][]*config.Join // [side][slot] -> join entry, nil for a module
	priorities [3][]int          // [side][slot] -> degrade order, lowest first
	// levels[side][slot] is the detail level the last fit chose.
	levels [3][]int
	// slotCache[side][slot][level] is that slot's laid-out runs. Laying a
	// segment out means segmenting graphemes and asking the terminal for
	// every width; between two frames a clock changes one digit and the
	// other nine modules do not move at all.
	slotCache     [3][][]cachedRuns
	state         [][]cell
	truncOrder    []string
	useEllipsis   bool
	ellipsisText  string
	ellipsisCells []cell
	ellipsisWidth int
	// sideJoin is bar.layout's spacing, what goes between a side's modules
	sideJoin  config.Join
	shrinkMin int

	groups    []*config.Group
	groupByID map[int]*config.Group
	// barBg is bar.bg when it is a color, what an fg of @prev falls back
	// to with nothing before it
	barBg      vaxis.Color
	slotGroups [3][][]int
	drawerOpen map[int]bool

	// icons holds encoded Kitty graphics keyed by content and cell size.
	// Encoding is async and Draw must place the same image every frame, so
	// images are created once and reused; seen tracks which survived the
	// current frame so vanished ones can be freed.
	// occ marks the columns a side has claimed. The fitting pass reads it
	// to place the sides after, and paint reads it to skip the columns
	// nothing drew into: the window was cleared, so blanks are already
	// there and writing them again is the most expensive nothing there is.
	occ []bool

	icons       map[imgKey]iconEntry
	pixelBytes  int
	iconFrame   uint64
	lastCellPx  cellPx
	evictUnseen bool

	// The rgb the terminal reports for indexed and default colours, which a
	// rasterised run needs and a cell does not.
	colorMu       sync.Mutex
	colorCache    map[vaxis.Color]color.NRGBA
	colorPending  map[vaxis.Color]bool
	colorRevision uint64
}

// New builds a layout for one surface. vx measures grapheme widths and owns
// every graphic this layout draws; sh rasterises complex scripts for it and
// may be nil.
func New(vx *vaxis.Vaxis, sh *text.Shaper, w int, settings config.BarSettings, join config.Join) *Layout {
	lay := &Layout{
		term:         vx,
		shaper:       sh,
		icons:        map[imgKey]iconEntry{},
		colorCache:   map[vaxis.Color]color.NRGBA{},
		colorPending: map[vaxis.Color]bool{},
	}
	lay.Configure(w, settings, join)
	return lay
}

type anchor int

const (
	left anchor = iota
	middle
	right
)

type block struct {
	rows [][]cell
	side anchor
}

func (lay *Layout) rowCount() int {
	if lay.rows <= 1 {
		return 1
	}
	return lay.rows
}

// returns the configured bar row count (>= 1).
func (lay *Layout) Rows() int {
	return lay.rowCount()
}

func (lay *Layout) allocState() {
	nrows := lay.rowCount()
	lay.state = make([][]cell, nrows)
	for r := range nrows {
		if lay.px > 0 {
			lay.state[r] = make([]cell, 0, lay.width)
		} else {
			lay.state[r] = make([]cell, lay.width+1)
		}
	}
	lay.occ = make([]bool, lay.extent())
}

// Configure applies bar settings and geometry. Called again on reload.
func (lay *Layout) Configure(w int, settings config.BarSettings, join config.Join) {
	lay.width = w
	lay.rows = max(settings.Layout.Rows, 1)
	lay.raster = cmp.Or(settings.Text.Rasterize, config.RasterLayout)
	lay.truncOrder = settings.Overflow.Priority
	lay.useEllipsis = settings.Overflow.Ellipsis.On
	lay.ellipsisText = settings.Overflow.Ellipsis.Val.Text
	lay.ellipsisCells = lay.textToCells(lay.ellipsisText, vaxis.Style{}, Hit{}, false, false)
	lay.ellipsisWidth = totalWidth(lay.ellipsisCells)
	lay.sideJoin = join
	lay.shrinkMin = settings.Overflow.ShrinkMin
	lay.barBg = 0
	if rgb, ok, _ := settings.ResolvedSurface(false, 1); ok {
		lay.barBg = vaxis.RGBColor(uint8(rgb>>16), uint8(rgb>>8), uint8(rgb))
	}
	// kitty can report mouse events at the very edge, one past width.
	lay.allocState()
	lay.Invalidate()
}

// SetGroups configures group containers and per-slot ancestor chains.
func (lay *Layout) SetGroups(groups []*config.Group, slotGroups [3][][]int) {
	lay.groups = groups
	lay.groupByID = make(map[int]*config.Group, len(groups))
	prevOpen := lay.drawerOpen
	lay.drawerOpen = make(map[int]bool)
	for _, g := range groups {
		lay.groupByID[g.ID] = g
		if g.Drawer != nil && prevOpen[g.ID] {
			lay.drawerOpen[g.ID] = true
		}
	}
	lay.slotGroups = slotGroups
	lay.Invalidate()
}

// SetDrawerOpen expands or collapses a drawer group, returning whether its state changed.
func (lay *Layout) SetDrawerOpen(groupID int, open bool) bool {
	if lay.drawerOpen == nil {
		lay.drawerOpen = make(map[int]bool)
	}
	if lay.drawerOpen[groupID] == open {
		return false
	}
	lay.Invalidate()
	if open {
		lay.drawerOpen[groupID] = true
	} else {
		delete(lay.drawerOpen, groupID)
	}
	return true
}

// DrawerOpen reports whether a drawer group is currently expanded.
func (lay *Layout) DrawerOpen(groupID int) bool {
	return lay.drawerOpen[groupID]
}

// GroupAt returns the innermost group ID covering col on row 0, or 0.
func (lay *Layout) GroupAt(col int) int {
	return lay.GroupAtRow(col, 0)
}

// returns the innermost group ID covering (col, row), or 0.
func (lay *Layout) GroupAtRow(col, row int) int {
	if lay.px > 0 {
		col = lay.pixelIndex(col*lay.px+lay.px/2, row)
	}
	if row < 0 || row >= len(lay.state) || col < 0 || col >= len(lay.state[row]) {
		return 0
	}
	gs := lay.state[row][col].groups
	if len(gs) == 0 {
		return 0
	}
	return gs[len(gs)-1]
}

// GroupCursor returns the effective cursor shape for groupID (walking ancestors), or default.
func (lay *Layout) GroupCursor(groupID int) vaxis.MouseShape {
	for id := groupID; id != 0; {
		g := lay.groupByID[id]
		if g == nil {
			break
		}
		if g.Cursor != "" && g.Cursor != vaxis.MouseShapeDefault {
			return g.Cursor
		}
		id = g.Parent
	}
	return vaxis.MouseShapeDefault
}

// GroupAncestors returns outer-to-inner group IDs ending at groupID.
func (lay *Layout) GroupAncestors(groupID int) []int {
	if groupID == 0 {
		return nil
	}
	var rev []int
	for id := groupID; id != 0; {
		g := lay.groupByID[id]
		if g == nil {
			break
		}
		rev = append(rev, id)
		id = g.Parent
	}
	slices.Reverse(rev)
	return rev
}

// SetSlotCounts sizes the snapshot store: one slot per module instance.
func (lay *Layout) SetSlotCounts(l, m, r int) {
	for side, n := range [3]int{l, m, r} {
		lay.natural[side] = nil
		lay.positioned = false
		lay.snapshots[side] = make([][][]module.Segment, n)
		lay.levels[side] = make([]int, n)
		lay.slotCache[side] = make([][]cachedRuns, n)
	}
}

// SetSlotPriorities records each slot's degrade order: when the bar runs
// out of room, the lowest priority steps down its format ladder first.
// Indexing matches SetSlotCounts.
func (lay *Layout) SetSlotPriorities(l, m, r []int) {
	lay.priorities[0] = l
	lay.priorities[1] = m
	lay.priorities[2] = r
}

// joins use the same slot indices as snapshots.
func (lay *Layout) SetJoinSlots(l, m, r []*config.Join) {
	lay.joins[0] = l
	lay.joins[1] = m
	lay.joins[2] = r
	// isSpacer is baked into every cached cell.
	lay.Invalidate()
}

// SetSnapshot stores a slot's latest render output: one segment run per
// detail level, widest first.
func (lay *Layout) SetSnapshot(side, idx int, slotLevels [][]module.Segment) {
	if side < 0 || side > 2 || idx < 0 || idx >= len(lay.snapshots[side]) {
		return
	}
	lay.dirty[side] = true
	lay.natural[side] = nil
	lay.snapshots[side][idx] = slotLevels
	lay.slotCache[side][idx] = nil
}

// slotLevel is the detail level a slot actually draws at: what fit chose,
// clamped to the ladder it has.
func (lay *Layout) slotLevel(side, idx int) int {
	if n := len(lay.snapshots[side][idx]); n > 0 {
		return min(lay.levels[side][idx], n-1)
	}
	return 0
}

// slotLevels is a slot's per-level run cache, grown to its ladder on first
// use. A slot whose snapshot changed has a nil one and starts over.
func (lay *Layout) slotLevels(side, idx int) []cachedRuns {
	n := max(len(lay.snapshots[side][idx]), 1)
	if len(lay.slotCache[side][idx]) != n {
		lay.slotCache[side][idx] = make([]cachedRuns, n)
	}
	return lay.slotCache[side][idx]
}

// Invalidate drops every slot's laid-out cells. Anything that changes how a
// segment rasterises rather than what it says has to call this: the cache is
// keyed on the snapshot, and none of that is in the snapshot.
func (lay *Layout) Invalidate() {
	lay.holds = nil
	lay.natural = [3][]run{}
	lay.positioned = false
	clear(lay.scratch[:])

	for side := range lay.slotCache {
		clear(lay.slotCache[side])
	}
}

// slotSegments returns the segments a slot draws at its currently chosen
// detail level.
func (lay *Layout) slotSegments(side, idx int) []module.Segment {
	slot := lay.snapshots[side][idx]
	if len(slot) == 0 {
		return nil
	}
	return slot[min(lay.levels[side][idx], len(slot)-1)]
}

// Resize adjusts to a new bar width.
func (lay *Layout) Resize(w int) {
	lay.width = w
	lay.allocState()
	lay.Invalidate()
}

// HitAt maps a bar column on row 0 to the slot beneath it.
func (lay *Layout) HitAt(col int, leftHalf bool) (Hit, bool) {
	return lay.HitAtRow(col, 0, leftHalf)
}

// maps (col, row) to the slot beneath it. leftHalf tells which half
// of the cell the pointer is on: a spacer cell donates its module-facing
// half to an adjacent non-spacer module, widening that module's hitbox.
func (lay *Layout) HitAtRow(col, row int, leftHalf bool) (Hit, bool) {
	c, ok := lay.pointedCell(col, row, leftHalf)
	return c.hit, ok && c.hasMod
}

// pointedCell is the cell the pointer counts as being on: a join hands its
// gap_hit share to the neighbours, half from each edge. hit testing and
// tooltips both go through here so they never disagree about which module
// is hovered.
func (lay *Layout) pointedCell(col, row int, leftHalf bool) (cell, bool) {
	if lay.px > 0 {
		return lay.pixelTarget(lay.sampleX(col, leftHalf), row)
	}
	if row < 0 || row >= len(lay.state) || col < 0 || col >= len(lay.state[row]) {
		return cell{}, false
	}
	rowCells := lay.state[row]
	c := rowCells[col]
	if !c.gap || c.jw <= 0 {
		return c, true
	}
	half := 2 * c.jpos
	if !leftHalf {
		half++
	}
	claim := int(math.Round(c.jhit * float64(c.jw)))
	switch {
	case half < claim:
		for i := col - c.jpos - 1; i >= 0; i-- {
			if n := rowCells[i]; n.hasMod && !n.gap {
				return n, true
			} else if !n.gap {
				break
			}
		}
	case half >= 2*c.jw-claim:
		for i := col - c.jpos + c.jw; i < len(rowCells); i++ {
			if n := rowCells[i]; n.hasMod && !n.gap {
				return n, true
			} else if !n.gap {
				break
			}
		}
	}
	return c, true
}

// Span is the columns [c0, c1) of the interactive unit behind hit, as of the
// last Render. If the module assigns named Regions to its items (like tray or
// ws), each distinct Region is one unit and un-regioned gaps return ok=false;
// otherwise the whole module is one unit. Spacer padding is never part of it.
func (lay *Layout) Span(hit Hit) (c0, c1 int, ok bool) {
	a, b, ok := lay.span(hit, false)
	if ok && lay.px > 0 {
		return a / lay.px, (b + lay.px - 1) / lay.px, true
	}
	return a, b, ok
}

// span is Span, or with whole all of the module whatever the region.
func (lay *Layout) span(hit Hit, whole bool) (c0, c1 int, ok bool) {
	hasRegions := lay.slotHasRegions(hit.Side, hit.Index) && !whole
	if hasRegions && hit.Region == "" {
		return 0, 0, false
	}
	c0 = -1
	for _, row := range lay.state {
		for i, c := range row {
			if !c.hasMod || c.isSpacer || c.hit.Side != hit.Side || c.hit.Index != hit.Index {
				continue
			}
			if hasRegions && c.hit.Region != hit.Region {
				continue
			}
			c0, c1 = extend(c0, c1, i, c)
		}
	}
	return c0, c1, c0 >= 0
}

func (lay *Layout) colInsets(c0, c1 int) (int, int) {
	if lay.px > 0 {
		return 0, 0
	}
	if len(lay.state) == 0 || c0 < 0 || c1 <= c0 || c1 > len(lay.state[0]) {
		return 0, 0
	}
	il, ir := lay.state[0][c0].insetL, lay.state[0][c1-1].insetR
	for r := 1; r < len(lay.state); r++ {
		if lay.state[r][c0].insetL < il {
			il = lay.state[r][c0].insetL
		}
		if lay.state[r][c1-1].insetR < ir {
			ir = lay.state[r][c1-1].insetR
		}
	}
	return il, ir
}

// SpanPx returns the pixel horizontal bounds [x0, x1) of the interactive unit behind hit.
func (lay *Layout) SpanPx(hit Hit, cw int) (x0, x1 int, ok bool) {
	return lay.spanPx(hit, false, cw)
}

// GlowSpanPx is where the hover glow goes for hit: the item under the
// pointer, or all of the module when the glow there is the module's own.
func (lay *Layout) GlowSpanPx(hit Hit, cw int) (x0, x1 int, ok bool) {
	_, whole := lay.hoverGlow(hit)
	return lay.spanPx(hit, whole, cw)
}

// BoxPx is the pixel box of the item behind hit, or off an item of its
// module. ch is the height of a row.
func (lay *Layout) BoxPx(hit Hit, cw, ch int) image.Rectangle {
	whole := false
	x0, x1, ok := lay.spanPx(hit, false, cw)
	if !ok {
		whole = true
		if x0, x1, ok = lay.spanPx(hit, true, cw); !ok {
			return image.Rectangle{}
		}
	}
	r0, r1 := -1, 0
	for r, row := range lay.state {
		if slices.ContainsFunc(row, func(c cell) bool {
			return c.hasMod && !c.isSpacer && c.hit.Side == hit.Side && c.hit.Index == hit.Index &&
				(whole || c.hit.Region == hit.Region)
		}) {
			if r0 < 0 {
				r0 = r
			}
			r1 = r + 1
		}
	}
	return image.Rect(x0, r0*ch, x1, r1*ch)
}

func (lay *Layout) spanPx(hit Hit, whole bool, cw int) (x0, x1 int, ok bool) {
	c0, c1, ok := lay.span(hit, whole)
	if !ok || cw <= 0 {
		return 0, 0, false
	}
	cw = lay.coordScale(cw)
	il, ir := lay.colInsets(c0, c1)
	x0 = c0*cw + il
	x1 = c1*cw - ir
	if x1 < x0 {
		x1 = x0
	}
	return x0, x1, true
}

// HoverGlow returns the resolved hover-glow override for the unit behind hit,
// or nil for the default hover glow.
func (lay *Layout) HoverGlow(hit Hit) *module.EffectSpec {
	spec, _ := lay.hoverGlow(hit)
	return spec
}

// hoverGlow is HoverGlow, and whether it is the module's own. off an item
// (padding, gaps) only the module's own glow applies.
func (lay *Layout) hoverGlow(hit Hit) (*module.EffectSpec, bool) {
	hasRegions := lay.slotHasRegions(hit.Side, hit.Index)
	for _, row := range lay.state {
		for _, c := range row {
			if !c.hasMod || c.isSpacer || c.hit.Side != hit.Side || c.hit.Index != hit.Index {
				continue
			}
			if hasRegions && hit.Region == "" && !c.glowWhole {
				continue
			}
			if hasRegions && hit.Region != "" && c.hit.Region != hit.Region {
				continue
			}
			return c.glow, c.glowWhole
		}
	}
	return nil, false
}

func (lay *Layout) slotHasRegions(side, idx int) bool {
	for _, row := range lay.state {
		for _, c := range row {
			if c.hasMod && !c.isSpacer && c.hit.Side == side && c.hit.Index == idx && c.hit.Region != "" {
				return true
			}
		}
	}
	return false
}

// EffectRun is a rectangle of cells one effect covers: neighbouring
// segments of one module that carry the same effect with the same values
// make one run.
type EffectRun struct {
	C0, C1 int // columns, C1 exclusive
	R0, R1 int // rows, R1 exclusive
	// pixel-padding insets inside [C0*cw, C1*cw) and raw physical pad_px
	InsetL, InsetR int
	PadL, PadR     int
	Hit            Hit
	Effect         module.Applied
	// Content is a hash of what the run covers, it changes when that does
	Content uint64
}

var contentSeed = maphash.MakeSeed()

// content hashes what a column shows
func (c *cell) content() uint64 {
	h := maphash.Comparable(contentSeed, c.c)
	if c.img != nil {
		h = h*31 + maphash.String(contentSeed, c.img.key) + uint64(c.img.span)
	}
	if c.txt != nil {
		h = h*31 + maphash.Comparable(contentSeed, *c.txt)
	}
	return h
}

// GroupSpan is the rendered horizontal span of one visible group container.
type GroupSpan struct {
	ID             int
	C0, C1         int
	InsetL, InsetR int
	PadL, PadR     int
	X0, X1         int
	Content        uint64
}

// GroupSpans returns rendered spans for all visible groups in outer-to-inner order.
func (lay *Layout) GroupSpans(cw int) []GroupSpan {
	if len(lay.groups) == 0 {
		return nil
	}
	type acc struct {
		c0, c1  int
		pl, pr  int
		content uint64
	}
	bounds := make(map[int]*acc, len(lay.groups))
	for _, row := range lay.state {
		for col, c := range row {
			if len(c.groups) == 0 {
				continue
			}
			ch := c.content()
			start, end := c.interval(col)
			for _, gid := range c.groups {
				a, ok := bounds[gid]
				if !ok {
					bounds[gid] = &acc{c0: start, c1: end, pl: c.padL, pr: c.padR, content: ch}
				} else {
					if start < a.c0 {
						a.c0, a.pl = start, c.padL
					}
					if end > a.c1 {
						a.c1, a.pr = end, c.padR
					}
					a.content = a.content*31 + ch
				}
			}
		}
	}
	out := make([]GroupSpan, 0, len(bounds))
	for _, g := range lay.groups {
		a, ok := bounds[g.ID]
		if !ok {
			continue
		}
		il, ir := lay.colInsets(a.c0, a.c1)
		pl, pr := a.pl, a.pr
		if lay.px == 0 && len(lay.state) > 0 {
			pl, pr = lay.state[0][a.c0].padL, lay.state[0][a.c1-1].padR
		}
		if lay.px > 0 {
			a.c0, a.c1, il, ir = lay.effectCols(a.c0, a.c1)
		}
		x0 := a.c0*cw + il
		x1 := a.c1*cw - ir
		if x1 < x0 {
			x1 = x0
		}
		out = append(out, GroupSpan{
			ID: g.ID, C0: a.c0, C1: a.c1,
			InsetL: il, InsetR: ir, PadL: pl, PadR: pr,
			X0: x0, X1: x1, Content: a.content,
		})
	}
	return out
}

// GroupSpanPx returns the rendered pixel horizontal bounds [x0, x1) of groupID.
func (lay *Layout) GroupSpanPx(groupID, cw int) (x0, x1 int, ok bool) {
	if groupID == 0 || cw <= 0 {
		return 0, 0, false
	}
	c0, c1 := -1, 0
	for _, row := range lay.state {
		for col, c := range row {
			if slices.Contains(c.groups, groupID) {
				c0, c1 = extend(c0, c1, col, c)
			}
		}
	}
	if c0 < 0 {
		return 0, 0, false
	}
	cw = lay.coordScale(cw)
	il, ir := lay.colInsets(c0, c1)
	x0 = c0*cw + il
	x1 = c1*cw - ir
	if x1 < x0 {
		x1 = x0
	}
	return x0, x1, true
}

// returns the segment tooltip at (col, row) along with horizontal bounds [x0, x1).
// leftHalf resolves spacers the same way HitAtRow does.
func (lay *Layout) TooltipAtRow(col, row int, leftHalf bool, cw int) (*module.TooltipContent, int, int, bool) {
	c, ok := lay.pointedCell(col, row, leftHalf)
	return lay.tooltipBounds(c, ok, col, cw)
}

func (lay *Layout) tooltipBounds(c cell, ok bool, col, cw int) (*module.TooltipContent, int, int, bool) {
	if !ok || cw <= 0 {
		return nil, 0, 0, false
	}
	if c.tooltip == nil || c.tooltip.Empty() || !c.hasMod || c.isSpacer {
		return nil, 0, 0, false
	}
	c0, c1 := -1, 0
	for _, r := range lay.state {
		for i, cell := range r {
			if cell.hasMod && !cell.isSpacer &&
				cell.hit.Side == c.hit.Side && cell.hit.Index == c.hit.Index && cell.hit.Region == c.hit.Region {
				c0, c1 = extend(c0, c1, i, cell)
			}
		}
	}
	if c0 < 0 {
		c0, c1 = col, col+1
	}
	cw = lay.coordScale(cw)
	il, ir := lay.colInsets(c0, c1)
	x0 := c0*cw + il
	x1 := c1*cw - ir
	if x1 < x0 {
		x1 = x0
	}
	return c.tooltip, x0, x1, true
}

// ActiveSpanPx returns the pixel bounds [x0, x1) of active-marked cells in one slot.
func (lay *Layout) ActiveSpanPx(side, idx, cw int) (x0, x1 int, ok bool) {
	if cw <= 0 {
		return 0, 0, false
	}
	c0, c1 := -1, 0
	for _, row := range lay.state {
		for col, c := range row {
			if c.active && c.hasMod && !c.isSpacer && c.hit.Side == side && c.hit.Index == idx {
				c0, c1 = extend(c0, c1, col, c)
			}
		}
	}
	if c0 < 0 {
		return 0, 0, false
	}
	cw = lay.coordScale(cw)
	il, ir := lay.colInsets(c0, c1)
	x0 = c0*cw + il
	x1 = c1*cw - ir
	if x1 < x0 {
		x1 = x0
	}
	return x0, x1, true
}

// GroupActiveSpanPx returns the pixel bounds [x0, x1) of active-marked cells inside groupID.
func (lay *Layout) GroupActiveSpanPx(groupID, cw int) (x0, x1 int, ok bool) {
	if groupID == 0 || cw <= 0 {
		return 0, 0, false
	}
	c0, c1 := -1, 0
	for _, row := range lay.state {
		for col, c := range row {
			if c.active && slices.Contains(c.groups, groupID) {
				c0, c1 = extend(c0, c1, col, c)
			}
		}
	}
	if c0 < 0 {
		return 0, 0, false
	}
	cw = lay.coordScale(cw)
	il, ir := lay.colInsets(c0, c1)
	x0 = c0*cw + il
	x1 = c1*cw - ir
	if x1 < x0 {
		x1 = x0
	}
	return x0, x1, true
}

// GroupHoverSpanPx returns the pixel bounds of the hovered child inside groupID.
func (lay *Layout) GroupHoverSpanPx(groupID int, hoverHit Hit, hovering bool, cw int) (x0, x1 int, ok bool) {
	if !hovering || groupID == 0 || cw <= 0 {
		return 0, 0, false
	}
	if !slices.Contains(lay.GroupAncestors(hoverHit.Group), groupID) {
		return 0, 0, false
	}
	return lay.SpanPx(hoverHit, cw)
}

// ModuleHoverSpanPx returns the pixel bounds of the hovered region inside one slot.
func (lay *Layout) ModuleHoverSpanPx(side, idx int, hoverHit Hit, hovering bool, cw int) (x0, x1 int, ok bool) {
	if !hovering || cw <= 0 || hoverHit.Side != side || hoverHit.Index != idx {
		return 0, 0, false
	}
	return lay.SpanPx(hoverHit, cw)
}

// EffectRuns are the effects as of the last Render, left to right; where
// effects overlap, in the order the segment listed them.
func (lay *Layout) EffectRuns() []EffectRun {
	var merged []EffectRun
	for rowIdx, row := range lay.state {
		var rowOut, open []EffectRun
		for col, c := range row {
			var next []EffectRun
			start, end := c.interval(col)
			for _, a := range c.fx {
				usesRects := a.Params().Decl() != nil && a.Params().Decl().UsesRects
				i := slices.IndexFunc(open, func(r EffectRun) bool {
					if r.Hit.Side != c.hit.Side || r.Hit.Index != c.hit.Index || !r.Effect.Same(a) {
						return false
					}
					return usesRects || a.Whole() || r.Hit.Region == c.hit.Region
				})
				if i >= 0 {
					r := open[i]
					if start < r.C0 {
						r.C0, r.InsetL, r.PadL = start, c.insetL, c.padL
					}
					if end >= r.C1 {
						r.C1, r.InsetR, r.PadR = end, c.insetR, c.padR
					}
					r.Content = r.Content*31 + c.content()
					if usesRects || a.Whole() {
						r.Hit.Region = ""
					}
					next = append(next, r)
					open = slices.Delete(open, i, i+1)
					continue
				}
				hit := c.hit
				if usesRects || a.Whole() {
					hit.Region = ""
				}
				next = append(next, EffectRun{
					C0: start, C1: end,
					R0: rowIdx, R1: rowIdx + 1,
					InsetL: c.insetL, InsetR: c.insetR,
					PadL: c.padL, PadR: c.padR,
					Hit: hit, Effect: a, Content: c.content(),
				})
			}
			rowOut = append(rowOut, open...)
			open = next
		}
		rowOut = append(rowOut, open...)

		for _, r := range rowOut {
			// merge vertically contiguous identical effect spans
			idx := slices.IndexFunc(merged, func(prev EffectRun) bool {
				return prev.R1 == r.R0 &&
					prev.C0 == r.C0 && prev.C1 == r.C1 &&
					prev.Hit.Side == r.Hit.Side && prev.Hit.Index == r.Hit.Index &&
					prev.Hit.Region == r.Hit.Region && prev.Effect.Same(r.Effect)
			})
			if idx >= 0 {
				merged[idx].R1 = r.R1
				merged[idx].Content = merged[idx].Content*31 + r.Content
				if r.InsetL < merged[idx].InsetL {
					merged[idx].InsetL = r.InsetL
				}
				if r.InsetR < merged[idx].InsetR {
					merged[idx].InsetR = r.InsetR
				}
				if r.PadL > merged[idx].PadL {
					merged[idx].PadL = r.PadL
				}
				if r.PadR > merged[idx].PadR {
					merged[idx].PadR = r.PadR
				}
				continue
			}
			merged = append(merged, r)
		}
	}
	slices.SortStableFunc(merged, func(a, b EffectRun) int {
		if a.C0 != b.C0 {
			return a.C0 - b.C0
		}
		return a.R0 - b.R0
	})
	if lay.px > 0 {
		for i := range merged {
			r := &merged[i]
			r.C0, r.C1, r.InsetL, r.InsetR = lay.effectCols(r.C0, r.C1)
		}
	}
	return merged
}

// Render lays all snapshots out and writes them to the window.
func (lay *Layout) Render(win vaxis.Window) {
	lay.layout()
	lay.painted = 0
	lay.paint(win)
	if lay.painted < len(lay.holds) {
		clear(lay.holds[lay.painted:])
		lay.holds = lay.holds[:lay.painted]
	}
}

// state is a grid in cell mode and a list of placed spans per row in pixel mode.
func (lay *Layout) layout() {
	lay.prepareGeometry()
	if lay.reposition() {
		return
	}
	lay.positioned = false
	extent := lay.extent()
	for r := range lay.state {
		if lay.px > 0 {
			clear(lay.state[r])
			lay.state[r] = lay.state[r][:0]
			continue
		}
		for i := range lay.state[r] {
			lay.state[r][i] = cell{c: vaxis.Cell{Character: blankChar}}
		}
	}

	blocks := lay.buildBlocks()
	if lay.px > 0 && lay.rowCount() == 1 {
		lay.positioned = true
		lay.ranges = [3][2]int{}
		for _, b := range blocks {
			if len(b.rows) == 0 {
				continue
			}
			lay.sideWidths[b.side] = occupiedWidth(b.rows[0])
			if lay.sideWidths[b.side] != runsWidth(lay.natural[b.side]) {
				lay.positioned = false
			}
			for _, l := range lay.levels[b.side] {
				if l != 0 {
					lay.positioned = false
				}
			}
		}
		lay.dirty = [3]bool{}
	}
	clear(lay.occ)
	occ := lay.occ

	mark := func(x, w int) {
		for i := 0; i < w && x+i < extent; i++ {
			occ[x+i] = true
		}
	}

	for _, block := range blocks {
		if lay.positioned {
			lay.ranges[block.side][0] = len(lay.state[0])
		}
		if len(block.rows) == 0 || len(block.rows[0]) == 0 {
			continue
		}

		fullW := occupiedWidth(block.rows[0])
		switch block.side {
		case left:
			free := 0
			for free < extent && !occ[free] {
				free++
			}
			visible := block.rows
			if fullW > free {
				visible = lay.trimBlockStart(block.rows, free, lay.useEllipsis)
			}
			lay.placeBlock(visible, 0, mark)

		case middle:
			if lay.px > 0 {
				lo, hi := extent/2, extent/2
				for lo > 0 && !occ[lo-1] {
					lo--
				}
				for hi < extent && !occ[hi] {
					hi++
				}
				space := min(extent-2*lo, 2*hi-extent)
				if space <= 0 {
					continue
				}
				rows := block.rows
				if fullW > space {
					rows = lay.trimBlockStart(rows, space, lay.useEllipsis)
				}
				lay.placeBlock(rows, (extent-occupiedWidth(rows[0]))/2, mark)
				continue
			}
			start := (extent - fullW) / 2
			if start < 0 {
				start = 0
			}
			end := start + fullW

			firstOcc, lastOcc := -1, -1
			for i := start; i < end && i < extent; i++ {
				if occ[i] {
					if firstOcc == -1 {
						firstOcc = i
					}
					lastOcc = i
				}
			}
			if firstOcc == -1 {
				lay.placeBlock(block.rows, start, mark)
				break
			}

			ellW := 0
			if lay.useEllipsis {
				ellW = lay.ellipsisWidth
			}
			switch {
			case firstOcc == start && lastOcc == end-1:
				// Nothing of its own span survives.

			case firstOcc == start:
				space := end - lastOcc - 1 - ellW
				if space <= 0 {
					break
				}
				visible := lay.trimBlockEnd(block.rows, space, false)
				if lay.useEllipsis {
					for r := range visible {
						visible[r] = lay.withEllipsisBefore(visible[r])
					}
				}
				if len(visible) > 0 && len(visible[0]) > 0 {
					lay.placeBlock(visible, end-totalWidth(visible[0]), mark)
				}

			case lastOcc == end-1 || firstOcc > start:
				space := firstOcc - start - ellW
				if space <= 0 {
					break
				}
				visible := lay.trimBlockStart(block.rows, space, false)
				if lay.useEllipsis {
					for r := range visible {
						visible[r] = lay.withEllipsisAfter(visible[r])
					}
				}
				lay.placeBlock(visible, start, mark)
			}

		case right:
			free := 0
			for i := extent - 1; i >= 0 && !occ[i]; i-- {
				free++
			}
			visible := block.rows
			if fullW > free {
				visible = lay.trimBlockEnd(block.rows, free, lay.useEllipsis)
			}
			if len(visible) == 0 || len(visible[0]) == 0 {
				break
			}
			lay.placeBlock(visible, extent-occupiedWidth(visible[0]), mark)
		}
		if lay.positioned {
			lay.ranges[block.side][1] = len(lay.state[0])
			start, end := lay.ranges[block.side][0], lay.ranges[block.side][1]
			if end <= start || len(block.rows[0]) != end-start || lay.state[0][end-1].x+lay.state[0][end-1].advance-lay.state[0][start].x != lay.sideWidths[block.side] {
				lay.positioned = false
			}
		}
	}
}

func (lay *Layout) trimBlockStart(rows [][]cell, w int, ellipsis bool) [][]cell {
	out := make([][]cell, len(rows))
	for r := range rows {
		out[r] = lay.trimStart(rows[r], w, ellipsis)
	}
	return out
}

func (lay *Layout) trimBlockEnd(rows [][]cell, w int, ellipsis bool) [][]cell {
	out := make([][]cell, len(rows))
	for r := range rows {
		out[r] = lay.trimEnd(rows[r], w, ellipsis)
	}
	return out
}

// placeBlock writes every row of a side block into the bar grid starting at column x.
func (lay *Layout) placeBlock(rows [][]cell, x int, mark func(int, int)) {
	for r, cells := range rows {
		if r >= len(lay.state) {
			break
		}
		cx := x
		for _, c := range cells {
			if lay.px > 0 {
				w := cellCols(c)
				if w < 0 {
					cx = max(x, cx+w)
					continue
				}
				if w > 0 && cx+w <= lay.extent() {
					c.x, c.advance = cx, w
					lay.state[r] = append(lay.state[r], c)
					if r == 0 {
						mark(cx, w)
					}
				}
				cx += w
				continue
			}
			next := lay.placeCell(r, cx, c)
			if r == 0 {
				mark(cx, next-cx)
			}
			cx = next
		}
	}
}

// paint draws the laid-out grid: the cells, then the graphics that sit over
// them. Nothing here decides anything; every position was settled by layout.
func (lay *Layout) paint(win vaxis.Window) {
	win.Clear()
	lay.iconFrame++

	var cp cellPx
	if size := win.Vx.Size(); size.Cols > 0 && size.Rows > 0 {
		cp = cellPx{w: size.XPixel / size.Cols, h: size.YPixel / size.Rows}
	}

	if lay.px > 0 {
		lay.paintPixels(win, cp)
		lay.pruneIcons(cp)
		return
	}
	nrows := min(lay.rowCount(), len(lay.state))
	runs := false
	for row := range nrows {
		n := min(lay.width, len(lay.state[row]))
		for col := range n {
			if !lay.occ[col] {
				continue
			}
			c := lay.state[row][col]
			if c.mcCont {
				continue
			}
			if c.c.Size != 0 {
				win.SetMulticell(col, row, c.c)
			} else {
				win.SetCell(col, row, c.c)
			}
			// An icon covers its reserved span, and only when the whole span
			// survived: a partially trimmed icon is dropped, not clipped.
			if c.img != nil && col+c.img.span <= lay.width {
				lay.drawIcon(win, col, row, c.img, cp)
			}
			runs = runs || c.txt != nil
		}
	}

	// A rasterised run is one image over all of its columns that are still
	// here, so gather each run's columns before drawing any of them.
	for row := 0; runs && row < nrows; row++ {
		n := min(lay.width, len(lay.state[row]))
		for col := 0; col < n; {
			c := lay.state[row][col]
			if c.txt == nil {
				col++
				continue
			}
			end := col + 1
			for end < n && lay.state[row][end].txt != nil && lay.state[row][end].txt.run == c.txt.run &&
				(lay.state[row][end].txt.idx < 0 || lay.state[row][end].txt.idx > lay.state[row][end-1].txt.idx) {
				end++
			}
			lay.drawTextRun(win, col, row, lay.state[row][col:end])
			col = end
		}
	}

	lay.pruneIcons(cp)
}

// drawIcon places an icon segment's Kitty graphic over span columns from
// (col, row), scaled to one row and centered pixel-precisely across ic.rows.
func (lay *Layout) drawIcon(win vaxis.Window, col, row int, ic *imgCell, cp cellPx) {
	lay.drawIconAt(win, col, row, ic, cp, 0, 0)
}

func (lay *Layout) drawIconAt(win vaxis.Window, col, row int, ic *imgCell, cp cellPx, offset int, z int32) {
	cellW, cellH := cp.w, cp.h
	// kitty can report zero cell height while rearranging panels.
	if cellW <= 0 || cellH <= 0 {
		return
	}
	rows := max(ic.rows, 1)
	areaY, areaH := ic.padT, rows*cellH-ic.padT-ic.padB
	if areaH <= 0 {
		return
	}
	boxH := min(cellH, areaH)
	switch ic.va {
	case module.VAlignBottom:
		areaY += areaH - boxH
	case module.VAlignTop, module.VAlignScale:
	default:
		areaY += (areaH - boxH) / 2
	}
	areaH = boxH

	cacheKey := imgKey{key: ic.key, w: cellW, h: cellH, span: ic.span, box: ic.box, rows: rows, fit: ic.fit, y: areaY, ah: areaH}
	img := ic.img
	artwork, ok := img.(*icon.Image)
	if ok && artwork.Symbolic() {
		cacheKey.palette = lay.iconPalette(ic.style, artwork.Semantic())
	}
	entry, cached := lay.icons[cacheKey]
	if !cached && ok {
		img = artwork.Paint(cacheKey.palette)
	}
	if !cached && !ic.fit.Empty() && ic.box > 0 {
		side := min(ic.box*cellW, areaH)
		centerY := float64(areaY) + float64(areaH)/2
		src, w, h, at := spill(img.Bounds(), ic.fit, ic.span*cellW, rows*cellH, side, centerY)
		kimg := win.Vx.NewKittyGraphic(cropped(img, src))
		kimg.ResizePixels(w, h)
		entry, cached = iconEntry{img: kimg, at: at, placed: true}, true
	}
	if !cached {
		kimg := win.Vx.NewKittyGraphic(img)
		kimg.ResizePixels(ic.span*cellW, areaH)
		entry = iconEntry{img: kimg}
	}
	entry.lastFrame = lay.iconFrame
	lay.icons[cacheKey] = entry
	kimg := entry.img

	// Center within the span: absolute offset splits into anchor cell plus
	// intra-cell remainder, since kitty's X/Y placement offsets must stay below one cell.
	spanW := ic.span * cellW
	pw, ph := kimg.PixelSize()
	ox := max(0, (spanW-pw)/2)
	yOff := max(0, areaY+(areaH-ph)/2)
	if entry.placed {
		ox, yOff = entry.at.X, entry.at.Y
	}
	lay.placeGraphic(win, cp, col*cellW+ox+offset, row*cellH+yOff, z, kimg)
}

// spill centers the logo in the padded area and clips badges at the slot edges.
func spill(b, fit image.Rectangle, slotW, slotH, side int, centerY float64) (src image.Rectangle, w, h int, at image.Point) {
	fit = fit.Intersect(b)
	if fit.Empty() || side <= 0 || slotW <= 0 {
		fit = b
	}
	k := min(float64(slotW)/float64(fit.Dx()), float64(side)/float64(fit.Dy()))
	ix := float64(slotW)/2 - (float64(fit.Min.X-b.Min.X)+float64(fit.Dx())/2)*k
	iy := centerY - (float64(fit.Min.Y-b.Min.Y)+float64(fit.Dy())/2)*k
	toSrc := func(v, o float64) int { return int(math.Round((v - o) / k)) }
	src = image.Rect(
		b.Min.X+toSrc(max(ix, 0), ix), b.Min.Y+toSrc(max(iy, 0), iy),
		b.Min.X+toSrc(min(ix+float64(b.Dx())*k, float64(slotW)), ix), b.Min.Y+toSrc(min(iy+float64(b.Dy())*k, float64(slotH)), iy),
	).Intersect(b)
	w = max(1, int(math.Round(float64(src.Dx())*k)))
	h = max(1, int(math.Round(float64(src.Dy())*k)))
	at = image.Pt(max(0, int(math.Round(ix+float64(src.Min.X-b.Min.X)*k))), max(0, int(math.Round(iy+float64(src.Min.Y-b.Min.Y)*k))))
	return src, w, h, at
}

// cropped copies r out of img, so the graphic starts at the origin.
func cropped(img image.Image, r image.Rectangle) image.Image {
	if r == img.Bounds() {
		return img
	}
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)
	return out
}

// evicts unseen kitty graphics on cell resize, theme change, or above cap
func (lay *Layout) pruneIcons(cp cellPx) {
	resized := cp.w > 0 && cp.h > 0 && lay.lastCellPx != (cellPx{}) && cp != lay.lastCellPx
	if cp.w > 0 && cp.h > 0 {
		lay.lastCellPx = cp
	}
	if resized || lay.evictUnseen {
		lay.evictUnseen = false
		for key, entry := range lay.icons {
			if entry.lastFrame != lay.iconFrame {
				lay.discard(key, entry)
			}
		}
	}
	// visible placements may exceed the budget until the next frame.
	for lay.pixelBytes > placementBudget {
		age := lay.iconFrame
		var oldest imgKey
		for key, e := range lay.icons {
			if e.pixels > 0 && e.lastFrame < age {
				oldest, age = key, e.lastFrame
			}
		}
		if age == lay.iconFrame {
			break
		}
		lay.discard(oldest, lay.icons[oldest])
	}
	if len(lay.icons) <= iconCacheCap {
		return
	}
	if len(lay.icons) == iconCacheCap+1 {
		var oldest imgKey
		age := lay.iconFrame
		for key, e := range lay.icons {
			if e.lastFrame < age {
				oldest, age = key, e.lastFrame
			}
		}
		if age < lay.iconFrame {
			lay.discard(oldest, lay.icons[oldest])
		}
		return
	}
	type stale struct {
		key   imgKey
		frame uint64
	}
	var old []stale
	for key, entry := range lay.icons {
		if entry.lastFrame != lay.iconFrame {
			old = append(old, stale{key: key, frame: entry.lastFrame})
		}
	}
	slices.SortFunc(old, func(a, b stale) int {
		return cmp.Compare(a.frame, b.frame)
	})
	for _, s := range old {
		if len(lay.icons) <= iconCacheCap {
			break
		}
		lay.discard(s.key, lay.icons[s.key])
	}
}

func (lay *Layout) discard(key imgKey, e iconEntry) {
	lay.pixelBytes -= e.pixels
	e.img.Destroy()
	delete(lay.icons, key)
}
