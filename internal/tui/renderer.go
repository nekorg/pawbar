// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package tui lays a bar's module snapshots out into a vaxis window:
// left/middle/right anchoring, truncation by priority, ellipsis, and a
// per-column hit table that maps mouse positions back to slots.
package tui

import (
	"hash/maphash"
	"image"
	"image/color"
	"slices"
	"sync"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/textrun"
	"github.com/nekorg/pawbar/pkg/module"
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
	img  image.Image
	key  string
	span int
}

// cell is one laid-out grapheme plus its hit metadata. img is set only on
// the head column of an icon segment.
type cell struct {
	c        vaxis.Cell
	hit      Hit
	hasMod   bool
	isSpacer bool
	img      *imgCell
	// txt is set on every column of a rasterised complex-script run.
	txt *textCell
	// fx are the segment's effects, on every column it covers
	fx []module.Applied
	// glow overrides the bar's hover glow on this cell, nil for default
	glow *module.EffectSpec
	// pixel-padding insets/values from textrun, for shader alignment
	insetL, insetR int
	padL, padR     int
	// ancestor group IDs enclosing this cell, outer to inner (shared immutable slice)
	groups []int
	// active marks cells from segments with "active" or "focused" state
	active bool
	// tooltip is the hover tooltip payload attached to this segment, or nil
	tooltip *module.TooltipContent
}

// iconInset leaves a pixel of breathing room around a drawn tray icon.
const iconInset = 1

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
	key  string
	w, h int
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
type Layout struct {
	// term is the terminal we lay out for. Grapheme widths have to be
	// measured the way it will render them; uucode's numbers are only right
	// if the terminal happens to segment the same way. nil in tests, which
	// fall back to uucode.
	term *vaxis.Vaxis
	// shaper rasterises the scripts a cell grid cannot hold. nil in tests,
	// and in any bar that never meets one.
	shaper *textrun.Shaper

	width int
	// [side][slot][level] -> segments, levels widest first.
	snapshots  [3][][][]module.Segment
	spacers    [3][]bool // [side][slot] -> spacer module?
	priorities [3][]int  // [side][slot] -> degrade order, lowest first
	// levels[side][slot] is the detail level the last fit chose.
	levels [3][]int
	// slotCache[side][slot][level] is that slot's laid-out runs. Laying a
	// segment out means segmenting graphemes and asking the terminal for
	// every width; between two frames a clock changes one digit and the
	// other nine modules do not move at all.
	slotCache     [3][][]cachedRuns
	state         []cell
	truncOrder    []string
	useEllipsis   bool
	ellipsisCells []cell
	ellipsisWidth int
	gapCells      []cell
	shrinkMin     int

	groups     []*config.Group
	groupByID  map[int]*config.Group
	groupGap   map[int][]cell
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

	icons map[imgKey]*vaxis.KittyImage
	seen  map[imgKey]bool

	// The rgb the terminal reports for indexed and default colours, which a
	// rasterised run needs and a cell does not.
	colorMu      sync.Mutex
	colorCache   map[vaxis.Color]color.NRGBA
	colorPending map[vaxis.Color]bool
}

// New builds a layout for one surface. vx measures grapheme widths and owns
// every graphic this layout draws; sh rasterises complex scripts for it and
// may be nil.
func New(vx *vaxis.Vaxis, sh *textrun.Shaper, w int, settings config.BarSettings, gapStyle vaxis.Style) *Layout {
	lay := &Layout{
		term:         vx,
		shaper:       sh,
		icons:        map[imgKey]*vaxis.KittyImage{},
		seen:         map[imgKey]bool{},
		colorCache:   map[vaxis.Color]color.NRGBA{},
		colorPending: map[vaxis.Color]bool{},
	}
	lay.Configure(w, settings, gapStyle)
	return lay
}

type anchor int

const (
	left anchor = iota
	middle
	right
)

type block struct {
	cells []cell
	side  anchor
}

// Configure applies bar settings and geometry. Called again on reload.
func (lay *Layout) Configure(w int, settings config.BarSettings, gapStyle vaxis.Style) {
	lay.width = w
	lay.truncOrder = settings.TruncatePriority
	lay.useEllipsis = settings.EnableEllipsis == nil || *settings.EnableEllipsis
	lay.ellipsisCells = lay.textToCells(settings.Ellipsis, vaxis.Style{}, Hit{}, false, false)
	lay.ellipsisWidth = totalWidth(lay.ellipsisCells)
	// Gap cells claim no module of their own: hasMod is false so they
	// never absorb a click, and isSpacer lets HitAt donate them to the
	// neighbour the pointer is leaning toward.
	lay.gapCells = lay.textToCells(settings.Gap, gapStyle, Hit{}, false, true)
	lay.shrinkMin = settings.ShrinkMin
	lay.rebuildGroupGaps()
	// kitty can report mouse events at the very edge, one past width.
	lay.state = make([]cell, lay.width+1)
	lay.occ = make([]bool, lay.width)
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
	lay.rebuildGroupGaps()
	lay.Invalidate()
}

func (lay *Layout) rebuildGroupGaps() {
	if len(lay.groups) == 0 {
		lay.groupGap = nil
		return
	}
	lay.groupGap = make(map[int][]cell, len(lay.groups))
	for _, g := range lay.groups {
		if g.HasGap && g.Gap != "" {
			lay.groupGap[g.ID] = lay.textToCells(g.Gap, g.GapStyle, Hit{Side: g.Side, Index: -1, Group: g.ID}, false, true)
		}
	}
}

// SetDrawerOpen expands or collapses a drawer group, returning whether its state changed.
func (lay *Layout) SetDrawerOpen(groupID int, open bool) bool {
	if lay.drawerOpen == nil {
		lay.drawerOpen = make(map[int]bool)
	}
	if lay.drawerOpen[groupID] == open {
		return false
	}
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

// GroupAt returns the innermost group ID covering col (including group padding and inner gap), or 0.
func (lay *Layout) GroupAt(col int) int {
	if col < 0 || col >= len(lay.state) {
		return 0
	}
	gs := lay.state[col].groups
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

// SetSpacerSlots records which slots are spacer modules, so their edge
// cells can donate click area to adjacent modules. Indexing matches
// SetSlotCounts.
func (lay *Layout) SetSpacerSlots(l, m, r []bool) {
	lay.spacers[0] = l
	lay.spacers[1] = m
	lay.spacers[2] = r
	// isSpacer is baked into every cached cell.
	lay.Invalidate()
}

// SetSnapshot stores a slot's latest render output: one segment run per
// detail level, widest first.
func (lay *Layout) SetSnapshot(side, idx int, slotLevels [][]module.Segment) {
	if side < 0 || side > 2 || idx < 0 || idx >= len(lay.snapshots[side]) {
		return
	}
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

// Resize adjusts to a new bar width. The bar is one row, so its height
// never took part in the layout.
func (lay *Layout) Resize(w int) {
	lay.width = w
	lay.state = make([]cell, lay.width+1)
	lay.occ = make([]bool, lay.width)
	lay.Invalidate()
}

// HitAt maps a bar column to the slot beneath it. leftHalf tells which half
// of the cell the pointer is on: a spacer cell donates its module-facing
// half to an adjacent non-spacer module, widening that module's hitbox.
func (lay *Layout) HitAt(col int, leftHalf bool) (Hit, bool) {
	if col < 0 || col >= len(lay.state) {
		return Hit{}, false
	}
	c := lay.state[col]
	if c.isSpacer {
		nbr := col + 1
		if leftHalf {
			nbr = col - 1
		}
		if nbr >= 0 && nbr < len(lay.state) {
			n := lay.state[nbr]
			if n.hasMod && !n.isSpacer {
				return n.hit, true
			}
		}
	}
	return c.hit, c.hasMod
}

// Span is the columns [c0, c1) of the interactive unit behind hit, as of the
// last Render. If the module assigns named Regions to its items (like tray or
// ws), each distinct Region is one unit and un-regioned gaps return ok=false;
// otherwise the whole module is one unit. Spacer padding is never part of it.
func (lay *Layout) Span(hit Hit) (c0, c1 int, ok bool) {
	hasRegions := lay.slotHasRegions(hit.Side, hit.Index)
	if hasRegions && hit.Region == "" {
		return 0, 0, false
	}
	c0 = -1
	for i, c := range lay.state {
		if !c.hasMod || c.isSpacer || c.hit.Side != hit.Side || c.hit.Index != hit.Index {
			continue
		}
		if hasRegions && c.hit.Region != hit.Region {
			continue
		}
		if c0 < 0 {
			c0 = i
		}
		c1 = i + 1
	}
	return c0, c1, c0 >= 0
}

// SpanPx returns the pixel horizontal bounds [x0, x1) of the interactive unit behind hit.
func (lay *Layout) SpanPx(hit Hit, cw int) (x0, x1 int, ok bool) {
	c0, c1, ok := lay.Span(hit)
	if !ok || cw <= 0 {
		return 0, 0, false
	}
	x0 = c0*cw + lay.state[c0].insetL
	x1 = c1*cw - lay.state[c1-1].insetR
	if x1 < x0 {
		x1 = x0
	}
	return x0, x1, true
}

// HoverGlow returns the resolved hover-glow override for the unit behind hit,
// or nil for the default hover glow.
func (lay *Layout) HoverGlow(hit Hit) *module.EffectSpec {
	hasRegions := lay.slotHasRegions(hit.Side, hit.Index)
	if hasRegions && hit.Region == "" {
		return nil
	}
	for _, c := range lay.state {
		if !c.hasMod || c.isSpacer || c.hit.Side != hit.Side || c.hit.Index != hit.Index {
			continue
		}
		if hasRegions && c.hit.Region != hit.Region {
			continue
		}
		return c.glow
	}
	return nil
}

func (lay *Layout) slotHasRegions(side, idx int) bool {
	for _, c := range lay.state {
		if c.hasMod && !c.isSpacer && c.hit.Side == side && c.hit.Index == idx && c.hit.Region != "" {
			return true
		}
	}
	return false
}

// EffectRun is a stretch of columns one effect covers: neighbouring
// segments of one module that carry the same effect with the same values
// make one run.
type EffectRun struct {
	C0, C1 int // columns, C1 exclusive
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
		content uint64
	}
	bounds := make(map[int]*acc, len(lay.groups))
	for col, c := range lay.state {
		if len(c.groups) == 0 {
			continue
		}
		ch := c.content()
		for _, gid := range c.groups {
			a, ok := bounds[gid]
			if !ok {
				bounds[gid] = &acc{c0: col, c1: col + 1, content: ch}
			} else {
				a.c1 = col + 1
				a.content = a.content*31 + ch
			}
		}
	}
	out := make([]GroupSpan, 0, len(bounds))
	for _, g := range lay.groups {
		a, ok := bounds[g.ID]
		if !ok {
			continue
		}
		il, ir := lay.state[a.c0].insetL, lay.state[a.c1-1].insetR
		pl, pr := lay.state[a.c0].padL, lay.state[a.c1-1].padR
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
	for col, c := range lay.state {
		if slices.Contains(c.groups, groupID) {
			if c0 < 0 {
				c0 = col
			}
			c1 = col + 1
		}
	}
	if c0 < 0 {
		return 0, 0, false
	}
	x0 = c0*cw + lay.state[c0].insetL
	x1 = c1*cw - lay.state[c1-1].insetR
	if x1 < x0 {
		x1 = x0
	}
	return x0, x1, true
}

// TooltipAt returns the segment tooltip at col along with the hovered region/slot
// pixel bounds [x0, x1) for horizontal centering.
func (lay *Layout) TooltipAt(col, cw int) (*module.TooltipContent, int, int, bool) {
	if col < 0 || col >= len(lay.state) || cw <= 0 {
		return nil, 0, 0, false
	}
	c := lay.state[col]
	if c.tooltip == nil || c.tooltip.Empty() || !c.hasMod || c.isSpacer {
		return nil, 0, 0, false
	}
	c0, c1 := -1, 0
	for i, cell := range lay.state {
		if cell.hasMod && !cell.isSpacer &&
			cell.hit.Side == c.hit.Side && cell.hit.Index == c.hit.Index && cell.hit.Region == c.hit.Region {
			if c0 < 0 {
				c0 = i
			}
			c1 = i + 1
		}
	}
	if c0 < 0 {
		c0, c1 = col, col+1
	}
	x0 := c0*cw + lay.state[c0].insetL
	x1 := c1*cw - lay.state[c1-1].insetR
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
	for col, c := range lay.state {
		if c.active && c.hasMod && !c.isSpacer && c.hit.Side == side && c.hit.Index == idx {
			if c0 < 0 {
				c0 = col
			}
			c1 = col + 1
		}
	}
	if c0 < 0 {
		return 0, 0, false
	}
	x0 = c0*cw + lay.state[c0].insetL
	x1 = c1*cw - lay.state[c1-1].insetR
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
	for col, c := range lay.state {
		if c.active && slices.Contains(c.groups, groupID) {
			if c0 < 0 {
				c0 = col
			}
			c1 = col + 1
		}
	}
	if c0 < 0 {
		return 0, 0, false
	}
	x0 = c0*cw + lay.state[c0].insetL
	x1 = c1*cw - lay.state[c1-1].insetR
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
	var out, open []EffectRun
	for col, c := range lay.state {
		var next []EffectRun
		for _, a := range c.fx {
			usesRects := a.Params().Decl() != nil && a.Params().Decl().UsesRects
			i := slices.IndexFunc(open, func(r EffectRun) bool {
				if r.Hit.Side != c.hit.Side || r.Hit.Index != c.hit.Index || !r.Effect.Same(a) {
					return false
				}
				return usesRects || r.Hit.Region == c.hit.Region
			})
			if i >= 0 {
				r := open[i]
				r.C1 = col + 1
				r.InsetR = c.insetR
				r.PadR = c.padR
				r.Content = r.Content*31 + c.content()
				if usesRects {
					r.Hit.Region = ""
				}
				next = append(next, r)
				open = slices.Delete(open, i, i+1)
				continue
			}
			hit := c.hit
			if usesRects {
				hit.Region = ""
			}
			next = append(next, EffectRun{
				C0: col, C1: col + 1,
				InsetL: c.insetL, InsetR: c.insetR,
				PadL: c.padL, PadR: c.padR,
				Hit: hit, Effect: a, Content: c.content(),
			})
		}
		out = append(out, open...)
		open = next
	}
	out = append(out, open...)
	slices.SortStableFunc(out, func(a, b EffectRun) int { return a.C0 - b.C0 })
	return out
}

// Render lays all snapshots out and writes them to the window.
func (lay *Layout) Render(win vaxis.Window) {
	lay.layout()
	lay.paint(win)
}

// layout places every side into state, the bar row as it will be drawn: one
// entry per column, carrying the cell and the hit metadata behind it. It
// touches no window, so what the bar decided to show can be inspected, and
// tested, without a terminal to show it on.
func (lay *Layout) layout() {
	for i := range lay.state {
		lay.state[i] = cell{c: vaxis.Cell{Character: blankChar}}
	}

	blocks := lay.buildBlocks()
	clear(lay.occ)
	occ := lay.occ

	mark := func(x, w int) {
		for i := 0; i < w && x+i < lay.width; i++ {
			occ[x+i] = true
		}
	}

	for _, block := range blocks {
		if len(block.cells) == 0 {
			continue
		}

		fullW := totalWidth(block.cells)
		switch block.side {
		case left:
			free := 0
			for free < lay.width && !occ[free] {
				free++
			}
			visible := block.cells
			if fullW > free {
				visible = lay.trimStart(block.cells, free, lay.useEllipsis)
			}
			lay.place(visible, 0, mark)

		case middle:
			start := (lay.width - fullW) / 2
			if start < 0 {
				start = 0
			}
			end := start + fullW

			firstOcc, lastOcc := -1, -1
			for i := start; i < end && i < lay.width; i++ {
				if occ[i] {
					if firstOcc == -1 {
						firstOcc = i
					}
					lastOcc = i
				}
			}
			if firstOcc == -1 {
				lay.place(block.cells, start, mark)
				break
			}

			ellW := 0
			if lay.useEllipsis {
				ellW = lay.ellipsisWidth
			}
			switch {
			case firstOcc == start && lastOcc == end-1:
				// Nothing of its own span survives. It used to go hunting for
				// free columns anywhere in the bar, which put the middle block
				// somewhere that is not the middle and spent room the fitting
				// pass had already promised the side after it. A middle block
				// stays in the middle or it does not draw.

			case firstOcc == start:
				space := end - lastOcc - 1 - ellW
				if space <= 0 {
					break
				}
				visible := lay.trimEnd(block.cells, space, false)
				if lay.useEllipsis {
					visible = lay.withEllipsisBefore(visible)
				}
				lay.place(visible, end-totalWidth(visible), mark)

			case lastOcc == end-1 || firstOcc > start:
				space := firstOcc - start - ellW
				if space <= 0 {
					break
				}
				visible := lay.trimStart(block.cells, space, false)
				if lay.useEllipsis {
					visible = lay.withEllipsisAfter(visible)
				}
				lay.place(visible, start, mark)
			}

		case right:
			free := 0
			for i := lay.width - 1; i >= 0 && !occ[i]; i-- {
				free++
			}
			visible := block.cells
			if fullW > free {
				visible = lay.trimEnd(block.cells, free, lay.useEllipsis)
			}
			if len(visible) == 0 {
				break
			}
			lay.place(visible, lay.width-totalWidth(visible), mark)
		}
	}
}

// place writes a run of cells into the bar row from column x, reporting the
// columns it filled through mark so the sides placed after it know what is
// taken. Drawing happens later, off the row it leaves behind.
func (lay *Layout) place(cells []cell, x int, mark func(int, int)) {
	for _, c := range cells {
		next := lay.placeCell(x, c)
		mark(x, next-x)
		x = next
	}
}

// paint draws the laid-out row: the cells, then the graphics that sit over
// them. Nothing here decides anything; every position was settled by layout.
func (lay *Layout) paint(win vaxis.Window) {
	win.Clear()
	clear(lay.seen)

	var cp cellPx
	if size := win.Vx.Size(); size.Cols > 0 && size.Rows > 0 {
		cp = cellPx{w: size.XPixel / size.Cols, h: size.YPixel / size.Rows}
	}

	n := min(lay.width, len(lay.state))
	runs := false
	for col := range n {
		if !lay.occ[col] {
			continue
		}
		c := lay.state[col]
		win.SetCell(col, 0, c.c)
		// An icon covers its reserved span, and only when the whole span
		// survived: a partially trimmed icon is dropped, not clipped.
		if c.img != nil && col+c.img.span <= lay.width {
			lay.drawIcon(win, col, c.img, cp)
		}
		runs = runs || c.txt != nil
	}

	// A rasterised run is one image over all of its columns that are still
	// here, so gather each run's columns before drawing any of them. Most
	// bars never hold one, so this only sweeps when the pass above saw one.
	for col := 0; runs && col < n; {
		c := lay.state[col]
		if c.txt == nil {
			col++
			continue
		}
		end := col + 1
		for end < n && lay.state[end].txt != nil && lay.state[end].txt.run == c.txt.run &&
			(lay.state[end].txt.idx < 0 || lay.state[end].txt.idx > lay.state[end-1].txt.idx) {
			end++
		}
		lay.drawTextRun(win, col, lay.state[col:end])
		col = end
	}

	lay.pruneIcons()
}

// drawIcon places an icon segment's Kitty graphic over span columns from
// col, scaled to one row and centered pixel-precisely (mirrors the menu
// gutter-icon renderer). Images are cached by key + cell size across
// frames.
func (lay *Layout) drawIcon(win vaxis.Window, col int, ic *imgCell, cp cellPx) {
	cellW, cellH := cp.w, cp.h

	cacheKey := imgKey{key: ic.key, w: cellW, h: cellH}
	lay.seen[cacheKey] = true

	kimg, cached := lay.icons[cacheKey]
	if !cached {
		kimg = win.Vx.NewKittyGraphic(ic.img)
		lay.icons[cacheKey] = kimg
		if cellW > 0 && cellH > 0 {
			// vaxis resamples with a high-quality filter, so this yields a
			// crisp icon fitted to the gutter box.
			kimg.ResizePixels(ic.span*cellW-2*iconInset, cellH-2*iconInset)
		} else {
			kimg.Resize(ic.span, 1)
		}
	}

	if cellW <= 0 || cellH <= 0 {
		kimg.Draw(win.New(col, 0, ic.span, 1))
		return
	}

	// Center within the span: the absolute offset splits into an anchor
	// cell plus an intra-cell rest, since kitty's X placement key must
	// stay below one cell.
	spanW := ic.span * cellW
	pw, ph := kimg.PixelSize()
	ox := max(0, (spanW-pw)/2)
	yOff := max(0, (cellH-ph)/2)
	kimg.SetOffset(ox%cellW, yOff)
	kimg.Draw(win.New(col+ox/cellW, 0, ic.span-ox/cellW, 1))
}

// pruneIcons frees Kitty graphics whose segments were not drawn this frame
// (e.g. a tray item disappeared), so terminal image memory doesn't grow.
func (lay *Layout) pruneIcons() {
	for key, kimg := range lay.icons {
		if !lay.seen[key] {
			kimg.Destroy()
			delete(lay.icons, key)
		}
	}
}
