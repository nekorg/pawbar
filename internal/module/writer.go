// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"fmt"
	"image"
	"maps"
	"slices"
	"strings"

	"go.rockorager.dev/vaxis"
)

// Segment is one styled piece a module rendered. Segments are the module's
// complete output snapshot; the runtime lays them out, truncates them and
// maps mouse hits back through Region. What a segment actually draws is its
// Content.
type Segment struct {
	Style   vaxis.Style
	Region  string
	Shape   vaxis.MouseShape
	Content Content
	// Effects drawn over the segment, in order, see Use
	Effects []Applied
	// HoverGlow overrides the bar's hover glow on this segment, nil for default
	HoverGlow *EffectSpec
	// GlowWhole says HoverGlow is the module's own and spans all of it
	GlowWhole bool
	// PadLeftPx, PadRightPx are pixel padding edges on this segment (logical px)
	PadLeftPx  int
	PadRightPx int
	// bare padding keeps its cell width even with a proportional font.
	CellPadding bool
	// PadTop, PadBottom are the item's vertical padding and BoxTop,
	// BoxBottom the module's around it; they add up. images inset by them,
	// text on a multi-row bar moves by whole rows
	PadTop, PadBottom Length
	BoxTop, BoxBottom Length
	// Active marks segments carrying the "active" or "focused" state for active_rect tracking
	Active bool
	// Tooltip is the resolved hover tooltip payload for this segment, or nil.
	Tooltip *TooltipContent
	// TextSize is optional OSC 66 sizing for text in this segment.
	TextSize vaxis.TextSize
	// VAlign controls vertical placement in multi-row bars.
	VAlign VAlign
	// Font requests opt-in proportional or custom HarfBuzz shaping.
	Font *FontSpec
}

// Equal reports whether two segments would draw identically. The runtime
// uses it to skip re-publishing unchanged output.
func (s Segment) Equal(o Segment) bool {
	if s.Style != o.Style || s.Region != o.Region || s.Shape != o.Shape ||
		s.PadLeftPx != o.PadLeftPx || s.PadRightPx != o.PadRightPx || s.CellPadding != o.CellPadding || s.Active != o.Active ||
		s.PadTop != o.PadTop || s.PadBottom != o.PadBottom || s.GlowWhole != o.GlowWhole ||
		s.BoxTop != o.BoxTop || s.BoxBottom != o.BoxBottom ||
		s.TextSize != o.TextSize || s.VAlign != o.VAlign || !s.Font.Equal(o.Font) ||
		!sameEffects(s.Effects, o.Effects) || !sameEffectSpec(s.HoverGlow, o.HoverGlow) ||
		!s.Tooltip.Equal(o.Tooltip) {
		return false
	}
	if s.Content == nil || o.Content == nil {
		return s.Content == nil && o.Content == nil
	}
	return s.Content.Equal(o.Content)
}

// Content is what a segment draws. The set of kinds is closed: the layout
// engine has to measure, trim, shrink and hit-test every one of them, so a
// content that only knew how to draw itself could not take part in the
// layout at all.
type Content interface {
	isContent()
	// Equal reports whether other draws the same thing. Implementations
	// compare by value, never by pointer identity: snapshot de-duplication
	// runs on every render and must not depend on a producer handing back
	// the same allocation.
	Equal(other Content) bool
}

// Text is a run of terminal text.
type Text struct {
	S string
	// Shrink > 0 makes the run elastic: the layout shortens it (in
	// proportion to the weight, fairly against the other elastic runs on
	// the bar) before it truncates anything rigid. See format.Part.
	Shrink int
	// Elide is which end gives way when the layout shortens the run
	Elide Elide
}

func (Text) isContent() {}

func (t Text) Equal(other Content) bool {
	o, ok := other.(Text)
	return ok && t == o
}

// a join stays intact until layout knows the cell size.
type SepPiece struct {
	Text  string
	Style vaxis.Style
}

type Join struct {
	Gap                Length
	Sep                []SepPiece
	SepPad             Box
	PadStyle, GapStyle vaxis.Style
	GapHit             float64
}

func (j Join) Empty() bool { return j.Gap.IsZero() && len(j.Sep) == 0 }
func (Join) isContent()    {}
func (j Join) Equal(other Content) bool {
	o, ok := other.(Join)
	return ok && j.Gap == o.Gap && j.GapHit == o.GapHit && j.SepPad == o.SepPad &&
		j.PadStyle == o.PadStyle && j.GapStyle == o.GapStyle && slices.Equal(j.Sep, o.Sep)
}

// Image is a picture drawn as a Kitty graphic spanning Cells columns.
type Image struct {
	Img image.Image
	// Key identifies the image for caching across frames and stands in for
	// it when comparing: it must be fully determined by the image's
	// content.
	Key   string
	Cells int
	// Fit, when not empty, is the part of Img sized to the icon box, the
	// square Box columns wide; the rest of Img spills around it, clipped to
	// the Cells columns and the row. empty fits all of Img to Cells.
	Fit image.Rectangle
	Box int
}

func (Image) isContent() {}

func (i Image) Equal(other Content) bool {
	o, ok := other.(Image)
	// Comparing Img would compare interface values, which panics outright
	// on an uncomparable dynamic type. Key is content-derived by contract,
	// so it is the honest identity here.
	return ok && i.Key == o.Key && i.Cells == o.Cells && i.Fit == o.Fit && i.Box == o.Box
}

// Txt is a plain, rigid text segment with no styling of its own.
func Txt(s string) Segment { return Segment{Content: Text{S: s}} }

// Str is the text this segment draws, empty for any other content. For
// inspecting rendered output: logs, dumps and tests.
func (s Segment) Str() string {
	if t, ok := s.Content.(Text); ok {
		return t.S
	}
	return ""
}

// Resolved is the outcome of resolving the style cascade for a set of
// active states: what a segment is drawn with.
type Resolved struct {
	Style        vaxis.Style
	Shape        vaxis.MouseShape
	Padding      Box
	Formatter    Formatter
	ApplyEffects func([]Applied, P) []Applied
	Glow         *EffectSpec
	Tooltip      *TooltipSpec
	Vars         map[string]string
	// Maps is what expressions read as `maps`, nil when the format never
	// looks
	Maps     map[string]map[string]any
	TextSize vaxis.TextSize
	VAlign   VAlign
	Font     *FontSpec
}

// StyleResolver resolves the module's style cascade with extra per-segment
// states stacked on top. region is the segment's Region, "" when untagged;
// hover and pressed only reach a tagged segment while the pointer is on it.
// data is the segment's, nil for raw text and icons; `when:` states read
// it. Provided by the runtime.
type StyleResolver func(extraStates []string, region string, data P) Resolved

// Writer collects a module's render output. One Writer is handed to each
// Render call; it is not safe for use outside that call.
type WriterCore struct {
	resolve StyleResolver
	ops     []op
	err     error
	gap     []Segment
	frame   *frame
}

// frame is an item module's own box around all its items.
type frame struct {
	r  Resolved
	fx []Applied
}

// op is one recorded emission, and one item: the entry's `gap` goes
// between items. It is held at every detail level its formatter
// offers. Raw and Icon have a single level and repeat unchanged; a Text op
// with a format ladder has one entry per rung. A level past the end reuses
// the last, so modules with different ladder depths compose.
type op struct {
	levels [][]Segment
}

// NewWriter builds a Writer around a style resolver. Runtime use.
func NewWriterCore(resolve StyleResolver) *WriterCore {
	return &WriterCore{resolve: resolve}
}

type segOpts struct {
	states  []string
	region  string
	cursor  *Cursor
	effects []Applied
	fit     image.Rectangle
	box     int
	icon    *Image
	tip     P
}

// SegOpt adjusts one emitted segment.
type SegOpt func(*segOpts)

// States stacks extra states onto this segment's style resolution. This is how a
// workspaces module styles the active workspace differently from the rest.
func States(names ...string) SegOpt {
	return func(o *segOpts) { o.states = append(o.states, names...) }
}

// Region tags the segment for mouse routing: clicks on it carry the id in
// Mouse.Region / VerbArgs.Region.
func Region(id string) SegOpt {
	return func(o *segOpts) { o.region = id }
}

// IconFit sizes the fit part of an Icon's image to the square icon box box
// columns wide, letting the rest spill around it. See Image.Fit.
func IconFit(fit image.Rectangle, box int) SegOpt {
	return func(o *segOpts) { o.fit, o.box = fit, box }
}

// WithIcon draws an image right before a Text, as part of the same item. See
// [WriterCore.Icon] for key and cells.
func WithIcon(img image.Image, key string, cells int) SegOpt {
	return func(o *segOpts) {
		if img != nil && cells > 0 {
			o.icon = &Image{Img: img, Key: key, Cells: cells}
		}
	}
}

// TooltipData renders the tooltip with d instead of the text's placeholders.
func TooltipData(d any) SegOpt {
	return func(o *segOpts) { o.tip = placeholders(d) }
}

// WithCursor overrides the pointer shape over this segment.
func WithCursor(c Cursor) SegOpt {
	return func(o *segOpts) { o.cursor = &c }
}

// Text renders the module's active format with data and
// emits the result as one segment.
func (w *WriterCore) Text(data P, opts ...SegOpt) {
	o := applyOpts(opts)
	r := w.resolve(o.states, o.region, data)
	if r.Formatter == nil {
		w.fail(fmt.Errorf("no format configured"), o, r)
		return
	}
	tipData := data
	if o.tip != nil {
		tipData = o.tip
	}
	data, tipData = withMaps(data, r.Maps), withMaps(tipData, r.Maps)
	tip := w.renderTooltip(r, tipData)
	levels := make([][]Segment, 0, r.Formatter.Levels())
	for l := range r.Formatter.Levels() {
		parts, err := r.Formatter.RenderParts(l, data)
		if err != nil {
			w.fail(err, o, r)
			return
		}
		// One segment per part, so the layout can shrink the elastic ones
		// without disturbing the rigid text around them.
		var segs []Segment
		if o.icon != nil {
			segs = append(segs, w.imageSegment(*o.icon, o, r, data, tip))
		}
		for _, p := range parts {
			st := p.Style.Apply(r.Style, r.Vars)
			ts := r.TextSize
			if p.Style.HasTextSize {
				ts = p.Style.TextSize
			}
			if seg, ok := w.segmentStyled(p.Text, p.Shrink, p.Elide, st, ts, o, r, data, tip); ok {
				segs = append(segs, seg)
			}
		}
		segs = w.padSegments(segs, o, r, data, tip)
		levels = append(levels, segs)
	}
	w.ops = append(w.ops, op{levels: levels})
}

// Raw emits literal text as one rigid segment, still styled by the cascade.
func (w *WriterCore) Raw(s string, opts ...SegOpt) {
	o := applyOpts(opts)
	r := w.resolve(o.states, o.region, nil)
	tip := w.renderTooltip(r, nil)
	if seg, ok := w.segmentStyled(s, 0, ElideEnd, r.Style, r.TextSize, o, r, nil, tip); ok {
		w.ops = append(w.ops, op{levels: [][]Segment{w.padSegments([]Segment{seg}, o, r, nil, tip)}})
	}
}

// Icon emits an image segment: the runtime draws img as a Kitty graphic
// spanning cells columns, still routing clicks through Region. key
// identifies the image for cross-frame caching and comparison, so it must
// be fully determined by the image's content — re-decoding between frames
// is fine, but two different pictures must never share a key. No-ops when
// img is nil or cells <= 0.
func (w *WriterCore) Icon(img image.Image, key string, cells int, opts ...SegOpt) {
	if img == nil || cells <= 0 {
		return
	}
	o := applyOpts(opts)
	r := w.resolve(o.states, o.region, nil)
	tip := w.renderTooltip(r, nil)
	seg := w.imageSegment(Image{Img: img, Key: key, Cells: cells, Fit: o.fit, Box: o.box}, o, r, nil, tip)
	w.ops = append(w.ops, op{levels: [][]Segment{w.padSegments([]Segment{seg}, o, r, nil, tip)}})
}

func (w *WriterCore) imageSegment(img Image, o segOpts, r Resolved, data P, tip *TooltipContent) Segment {
	shape := r.Shape
	if o.cursor != nil {
		shape = o.cursor.Go()
	}
	fx := o.effects
	if r.ApplyEffects != nil {
		fx = r.ApplyEffects(fx, data)
	}
	return Segment{
		Style:     r.Style,
		Region:    o.region,
		Shape:     shape,
		Content:   img,
		Effects:   fx,
		HoverGlow: r.Glow,
		Active:    isActiveStates(o.states),
		Tooltip:   tip,
		VAlign:    r.VAlign,
	}
}

// Chip emits the error chip: something is broken, tip says what.
func (w *WriterCore) Chip(name, tip string) {
	seg := ChipSegment(name)
	if tip != "" {
		var lines [][]TooltipSpan
		for l := range strings.SplitSeq(tip, "\n") {
			lines = append(lines, []TooltipSpan{{Text: l}})
		}
		seg.Tooltip = &TooltipContent{
			Lines: lines, Delay: DefaultTooltipDelay,
			MaxWidth: DefaultTooltipMaxWidth, Padding: DefaultTooltipPadding,
		}
	}
	w.fixed(seg)
}

// ChipSegment is what a broken module shows in its place.
func ChipSegment(name string) Segment {
	return Segment{
		Style:   vaxis.Style{Foreground: vaxis.IndexColor(9)},
		Region:  "error",
		Shape:   vaxis.MouseShapeHelp,
		Content: Text{S: "⚠" + name},
	}
}

func withMaps(data P, m map[string]map[string]any) P {
	if m == nil {
		return data
	}
	out := make(P, len(data)+1)
	maps.Copy(out, data)
	out["maps"] = m
	return out
}

func (w *WriterCore) renderTooltip(r Resolved, data P) *TooltipContent {
	if r.Tooltip == nil || r.Tooltip.Clear {
		return nil
	}
	tip, err := RenderTooltip(r.Tooltip, data, r.Vars)
	if err != nil && w.err == nil {
		w.err = err
	}
	return tip
}

func isActiveStates(states []string) bool {
	return slices.Contains(states, "active") || slices.Contains(states, "focused")
}

func (w *WriterCore) padSegments(segs []Segment, o segOpts, r Resolved, data P, tip *TooltipContent) []Segment {
	if len(segs) == 0 || r.Padding.IsZero() {
		return segs
	}
	pad := r.Padding
	segs = padWith(segs, pad, func(n int, _ Segment) (Segment, bool) {
		return w.segmentStyled(strings.Repeat(" ", n), 0, ElideEnd, r.Style, 0, o, r, data, tip)
	})
	if !pad.Top.IsZero() || !pad.Bottom.IsZero() {
		for i := range segs {
			segs[i].PadTop, segs[i].PadBottom = pad.Top, pad.Bottom
		}
	}
	return segs
}

// padWith puts pad's left and right around segs: whole cells as segments mk
// makes, next to the segment by, and px on the end segments. Text with
// newlines gets the cells on every row.
func padWith(segs []Segment, pad Box, mk func(n int, by Segment) (Segment, bool)) []Segment {
	if len(segs) == 0 {
		return segs
	}
	cellL := 0
	if !pad.Left.Px && pad.Left.Value > 0 {
		cellL = pad.Left.Value
	}
	cellR := 0
	if !pad.Right.Px && pad.Right.Value > 0 {
		cellR = pad.Right.Value
	}
	hasNL := false
	for _, s := range segs {
		if t, ok := s.Content.(Text); ok && strings.ContainsRune(t.S, '\n') {
			hasNL = true
			break
		}
	}
	// an empty row still gets its padding, beside nothing
	wrap := func(row []Segment) []Segment {
		var first, last Segment
		if len(row) > 0 {
			first, last = row[0], row[len(row)-1]
		}
		out := make([]Segment, 0, len(row)+2)
		if cellL > 0 {
			if p, ok := mk(cellL, first); ok {
				p.CellPadding = true
				out = append(out, p)
			}
		}
		out = append(out, row...)
		if cellR > 0 {
			if p, ok := mk(cellR, last); ok {
				p.CellPadding = true
				out = append(out, p)
			}
		}
		return out
	}
	if hasNL && (cellL > 0 || cellR > 0) {
		var rows [][]Segment
		cur := []Segment{}
		for _, s := range segs {
			t, ok := s.Content.(Text)
			if !ok || !strings.ContainsRune(t.S, '\n') {
				cur = append(cur, s)
				continue
			}
			parts := strings.Split(t.S, "\n")
			for pi, p := range parts {
				if pi > 0 {
					rows = append(rows, cur)
					cur = []Segment{}
				}
				if p != "" {
					sub := s
					sub.Content = Text{S: p, Shrink: t.Shrink, Elide: t.Elide}
					cur = append(cur, sub)
				}
			}
		}
		rows = append(rows, cur)
		nlSeg := Segment{Content: Text{S: "\n"}}
		var out []Segment
		for ri, row := range rows {
			if ri > 0 {
				out = append(out, nlSeg)
			}
			out = append(out, wrap(row)...)
		}
		segs = out
	} else {
		segs = wrap(segs)
	}
	if pad.Left.Px && pad.Left.Value > 0 {
		segs[0].PadLeftPx += pad.Left.Value
	}
	if pad.Right.Px && pad.Right.Value > 0 {
		segs[len(segs)-1].PadRightPx += pad.Right.Value
	}
	return segs
}

// SetGap sets what goes between items: every Text, Raw and Icon call is
// one, and an item that draws nothing gets no gap. Runtime use.
func (w *WriterCore) SetGap(segs []Segment) { w.gap = segs }

// SetFrame sets an item module's own box: r's padding goes once around
// everything drawn, and fx and r's glow cover every item and gap.
// Runtime use.
func (w *WriterCore) SetFrame(r Resolved, fx []Applied) {
	w.frame = &frame{r: r, fx: WholeModule(fx)}
}

// framed puts the frame around one level.
func (w *WriterCore) framed(segs []Segment) []Segment {
	f := w.frame
	if f == nil || len(segs) == 0 {
		return segs
	}
	segs = slices.Clone(segs)
	for i := range segs {
		if len(f.fx) > 0 {
			segs[i].Effects = append(slices.Clip(segs[i].Effects), f.fx...)
		}
		if f.r.Glow != nil && segs[i].HoverGlow == nil {
			segs[i].HoverGlow, segs[i].GlowWhole = f.r.Glow, true
		}
	}
	pad := f.r.Padding
	if pad.IsZero() {
		return segs
	}
	mk := func(n int, _ Segment) (Segment, bool) {
		s := Segment{
			Style: f.r.Style, Shape: f.r.Shape, Content: Text{S: strings.Repeat(" ", n)},
			VAlign: f.r.VAlign, Font: f.r.Font, Effects: f.fx,
		}
		if f.r.Glow != nil {
			s.HoverGlow, s.GlowWhole = f.r.Glow, true
		}
		return s, true
	}
	segs = padWith(segs, pad, mk)
	if !pad.Top.IsZero() || !pad.Bottom.IsZero() {
		for i := range segs {
			segs[i].BoxTop, segs[i].BoxBottom = pad.Top, pad.Bottom
		}
	}
	return segs
}

// Levels returns the module's output at each detail level, widest first.
// There is always at least one. Runtime use.
func (w *WriterCore) Levels() [][]Segment {
	n := 1
	for _, o := range w.ops {
		n = max(n, len(o.levels))
	}
	out := make([][]Segment, n)
	for l := range n {
		for _, o := range w.ops {
			// An op with a shallower ladder holds at its last level.
			segs := o.levels[min(l, len(o.levels)-1)]
			if len(segs) > 0 && len(out[l]) > 0 {
				out[l] = append(out[l], w.gap...)
			}
			out[l] = append(out[l], segs...)
		}
		out[l] = w.framed(out[l])
	}
	return out
}

// Segments returns the widest level. Runtime use.
func (w *WriterCore) Segments() []Segment { return w.Levels()[0] }

// Err returns the first formatting error hit during this render, if any.
func (w *WriterCore) Err() error { return w.err }

func applyOpts(opts []SegOpt) segOpts {
	var o segOpts
	for _, fn := range opts {
		fn(&o)
	}
	return o
}

// segmentStyled builds one text segment; empty text emits nothing.
func (w *WriterCore) segmentStyled(text string, shrink int, elide Elide, style vaxis.Style, ts vaxis.TextSize, o segOpts, r Resolved, data P, tip *TooltipContent) (Segment, bool) {
	if text == "" {
		return Segment{}, false
	}
	shape := r.Shape
	if o.cursor != nil {
		shape = o.cursor.Go()
	}
	fx := o.effects
	if r.ApplyEffects != nil {
		fx = r.ApplyEffects(fx, data)
	}
	return Segment{
		Style:     style,
		Region:    o.region,
		Shape:     shape,
		Content:   Text{S: text, Shrink: shrink, Elide: elide},
		Effects:   fx,
		HoverGlow: r.Glow,
		Active:    isActiveStates(o.states),
		Tooltip:   tip,
		TextSize:  ts,
		VAlign:    r.VAlign,
		Font:      r.Font,
	}, true
}

// fixed records a segment that is the same at every detail level.
func (w *WriterCore) fixed(seg Segment) {
	w.ops = append(w.ops, op{levels: [][]Segment{{seg}}})
}

func (w *WriterCore) emit(text string, shrink int, o segOpts, r Resolved) {
	if seg, ok := w.segmentStyled(text, shrink, ElideEnd, r.Style, r.TextSize, o, r, nil, nil); ok {
		w.fixed(seg)
	}
}

func (w *WriterCore) fail(err error, o segOpts, r Resolved) {
	if w.err == nil {
		w.err = err
	}
	w.emit("‹fmt›", 0, o, r)
}
