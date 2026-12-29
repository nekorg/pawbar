// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd
package menu

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/modules/mpris/player"
	"go.rockorager.dev/vaxis"
)

const (
	easing = 120 * time.Millisecond
	// resting is how long a held pointer stays put before the player follows
	resting = 150 * time.Millisecond
)

// speeds is how fast a drag goes that many rows off the bar.
var speeds = []struct {
	rows, speed float64
	name        string
}{
	{2, 1, ""},
	{5, 0.5, " ½"},
	{9, 0.25, " ¼"},
	{math.Inf(1), 0.1, " ⅒"},
}

func speedAt(rows float64) (float64, string) {
	for _, s := range speeds {
		if math.Abs(rows) <= s.rows {
			return s.speed, s.name
		}
	}
	return 1, ""
}

// ease goes between 0 and 1 and takes its time.
type ease struct {
	from, to float64
	since    time.Time
}

func (e *ease) aim(to float64, now time.Time) {
	if to != e.to {
		e.from, _ = e.at(now)
		e.to, e.since = to, now
	}
}

func (e *ease) at(now time.Time) (v float64, moving bool) {
	t := float64(now.Sub(e.since)) / float64(easing)
	if t >= 1 {
		return e.to, false
	}
	return e.to + (e.from-e.to)*math.Pow(1-max(t, 0), 3), true
}

// drag is the tick being held. Lengths are fractions of the bar.
type drag struct {
	id    string
	track dbus.ObjectPath
	x     float64 // the pointer
	off   float64 // from there to the tick, grows while slowed down
	rows  float64 // how far off the bar the pointer is
	still float64 // x when the rest timer last started
	armed bool
	sent  time.Duration // -1 before the first
}

func (d *drag) at() float64 { return min(max(d.x+d.off, 0), 1) }

func (d *drag) pos(length time.Duration) time.Duration {
	return time.Duration(d.at() * float64(length))
}

func (d *drag) move(x, rows float64) {
	d.rows = rows
	speed, _ := speedAt(rows)
	d.off -= (x - d.x) * (1 - speed)
	d.x = x
}

type seekBar struct {
	ptr        float64 // the pointer as a fraction of the bar, -1 when elsewhere
	drag       *drag
	rest       *time.Timer
	over, held ease
	moving     bool
	inks       map[string]*ink
}

func newSeekBar() seekBar {
	b := seekBar{ptr: -1, rest: time.NewTimer(time.Hour), inks: map[string]*ink{}}
	b.rest.Stop()
	return b
}

func (b *seekBar) close() {
	b.rest.Stop()
	for _, i := range b.inks {
		i.img.Destroy()
	}
}

func (b *seekBar) drop() {
	b.drag = nil
	b.rest.Stop()
}

// check lets go when what was being dragged is gone.
func (b *seekBar) check(p player.Player) {
	if d := b.drag; d != nil && (p.ID != d.id || p.Track != d.track || !canSeek(p)) {
		b.drop()
	}
}

func canSeek(p player.Player) bool { return p.CanSeek && p.Length > 0 && p.Track.IsValid() }

// along is where the pointer is on t, as a fraction of its width, and how many
// rows off its middle.
func (u *ui) along(ev vaxis.Mouse, t *target) (x, rows float64) {
	pad := u.s.Theme().Pad
	x0, y0 := float64(max(pad.Left, 0)+t.x0), float64(max(pad.Top, 0)+t.row)+0.5
	col, row := float64(ev.Col)+0.5, float64(ev.Row)+0.5
	if cw, ch := cell(u.s.Vx()); cw > 0 && ch > 0 {
		col, row = (float64(ev.XPixel)+0.5)/float64(cw), (float64(ev.YPixel)+0.5)/float64(ch)
	}
	return (col - x0) / float64(t.x1-t.x0), row - y0
}

func (u *ui) grab() {
	p, ok := u.player()
	if !ok {
		return
	}
	u.bar.drag = &drag{id: p.ID, track: p.Track, x: u.bar.ptr, still: u.bar.ptr, armed: true, sent: -1}
	u.bar.rest.Reset(resting)
}

// scrub feeds a drag and reports whether that was the end of it.
func (u *ui) scrub(ev vaxis.Mouse) bool {
	d, t := u.bar.drag, u.find("seek")
	p, ok := u.player()
	if t == nil || !ok {
		u.bar.drop()
		return true
	}
	let := ev.EventType == vaxis.EventRelease && ev.Button == vaxis.MouseLeftButton
	// moving with nothing held: the release went somewhere else
	lost := ev.EventType == vaxis.EventMotion && ev.Button == vaxis.MouseNoButton
	if !let && !lost && (ev.EventType != vaxis.EventMotion || ev.Button != vaxis.MouseLeftButton) {
		return false
	}
	if !lost {
		d.move(u.along(ev, t))
	}
	if let || lost {
		if to := d.pos(p.Length); to != d.sent {
			u.seek(p, to)
		}
		u.bar.drop()
		return true
	}
	// a hand is never quite still, half a cell's worth doesn't count
	if !d.armed || math.Abs(d.x-d.still)*float64(t.x1-t.x0) > 0.5 {
		d.still, d.armed = d.x, true
		u.bar.rest.Reset(resting)
	}
	return false
}

// rested sends the player to where a drag has come to rest.
func (u *ui) rested() {
	d := u.bar.drag
	p, ok := u.player()
	if d == nil || !ok || p.ID != d.id || p.Track != d.track {
		return
	}
	d.armed = false
	if to := d.pos(p.Length); to != d.sent {
		d.sent = to
		u.seek(p, to)
	}
}

func (u *ui) drawSeek(win vaxis.Window, look styles, p player.Player) {
	w, _ := win.Size()
	now := time.Now()
	pos := u.pos.or(p.ID, p.Position(now))
	d := u.bar.drag
	stampStyle := look.dim
	if d != nil {
		pos, stampStyle = d.pos(p.Length), look.base
	}
	left, right := stamp(pos), ""
	if p.Length > 0 {
		right = stamp(p.Length)
	}
	// as wide as the longest it will get, or the bar jumps at 10:00
	lw := max(len(left), len(right))
	win.New(margin, seekRow, lw, 1).PrintTruncate(0, vaxis.Segment{Text: left, Style: stampStyle})
	win.New(w-margin-len(right), seekRow, len(right), 1).PrintTruncate(0, vaxis.Segment{Text: right, Style: look.dim})

	x0, x1 := margin+lw+1, w-margin-lw-1
	n := x1 - x0
	if n <= 0 {
		return
	}
	done := 0.0
	if p.Length > 0 {
		done = min(max(float64(pos)/float64(p.Length), 0), 1)
	}
	hover := false
	if canSeek(p) {
		// where on it is what counts, see grab and scrub
		u.targets = append(u.targets, target{id: "seek", row: seekRow, x0: x0, x1: x1, act: func() {}})
		hover = u.cur == "seek"
	}
	u.bar.over.aim(b2f(hover || d != nil), now)
	u.bar.held.aim(b2f(d != nil), now)

	bar := win.New(x0, seekRow, n, 1)
	if cw, ch := cell(u.s.Vx()); cw > 0 && ch > 0 {
		u.drawBar(bar, look, done, cw, ch, now)
	} else {
		full := int(float64(n) * done)
		bar.Println(0,
			vaxis.Segment{Text: strings.Repeat("━", full), Style: look.on},
			vaxis.Segment{Text: strings.Repeat("─", n-full), Style: look.sep})
	}

	at, note := u.bar.ptr, ""
	if d != nil {
		at = d.at()
		_, note = speedAt(d.rows)
	} else if !hover || at < 0 {
		return
	}
	s := stamp(time.Duration(at * float64(p.Length)))
	// the speed hangs off the end, so the time stays put when it changes
	x := x0 + min(max(int(math.Round(at*float64(n)-float64(len(s))/2)), 0), max(n-len(s), 0))
	win.New(x, seekRow-1, max(w-x, 0), 1).Println(0,
		vaxis.Segment{Text: s, Style: look.base}, vaxis.Segment{Text: note, Style: look.dim})
}

// barShape is where everything on the bar goes, in px. Heights are centered.
type barShape struct {
	fill, ghost, track image.Point // from, to
	fillH, trackH      int
	tick               image.Rectangle
}

// shape lays out a bar w px long in cells ch px high. ptr is the pointer in px
// or -1, over and held go from 0 to 1.
func shape(w, ch int, done float64, ptr int, over, held float64) barShape {
	unit := float64(ch) / 20
	px := func(v float64) int { return max(int(math.Round(v*unit)), 1) }
	s := barShape{fillH: px(3 + 3*over + 2*held), trackH: px(2 + 4*over + 2*held)}
	x := int(math.Round(done * float64(w)))
	from, to := x, x
	if th := int(math.Round((14 + 4*held) * over * unit)); th > 0 {
		tw, gap := px(2+held), px(1.5)
		tx := min(max(x-tw/2, 0), w-tw)
		s.tick = image.Rect(tx, (ch-th)/2, tx+tw, (ch-th)/2+th)
		from, to = tx-gap, tx+tw+gap
	}
	mid := min(max(ptr, to), w)
	s.fill, s.ghost, s.track = image.Pt(0, from), image.Pt(to, mid), image.Pt(mid, w)
	return s
}

func (u *ui) drawBar(bar vaxis.Window, look styles, done float64, cw, ch int, now time.Time) {
	b := &u.bar
	over, m1 := b.over.at(now)
	held, m2 := b.held.at(now)
	b.moving = m1 || m2

	w := bar.Width * cw
	ptr := -1
	if b.ptr >= 0 && b.drag == nil {
		ptr = int(b.ptr * float64(w))
	}
	s := shape(w, ch, done, ptr, over, held)

	t := look.theme
	fg := u.s.Foreground()
	if t.HasFg {
		fg = rgba(t.Fg)
	}
	on := fg
	if t.Hover.HasFg {
		on = rgba(t.Hover.Fg)
	}
	bg := color.RGBA{A: 255}
	if t.HasBg {
		bg = rgba(t.Bg)
	} else if luma(fg) < 0.5 {
		bg = color.RGBA{R: 255, G: 255, B: 255, A: 255}
	}
	track, ghost := faded(fg, bg, 0.12), faded(fg, bg, 0.28)
	if over == 0 {
		if track = ghost; t.HasSep {
			track = opaque(rgba(t.SeparatorFg))
		}
	}
	put := func(name string, c color.NRGBA, x0, x1, y, h int) {
		if x1 <= x0 || h <= 0 {
			return
		}
		img := b.ink(u.s.Vx(), name, c, w, ch)
		bar.New(x0/cw, 0, -1, 1).Place(img, vaxis.Placement{
			Offset: image.Pt(x0%cw, y), Src: image.Rect(0, 0, x1-x0, h), Z: 1,
		})
	}
	put("fill", opaque(on), s.fill.X, s.fill.Y, (ch-s.fillH)/2, s.fillH)
	put("ghost", ghost, s.ghost.X, s.ghost.Y, (ch-s.trackH)/2, s.trackH)
	put("track", track, s.track.X, s.track.Y, (ch-s.trackH)/2, s.trackH)
	put("tick", opaque(fg), s.tick.Min.X, s.tick.Max.X, s.tick.Min.Y, s.tick.Dy())
}

// ink is one color the size of the whole bar. Every piece is a crop of one, so
// moving things about uploads nothing.
type ink struct {
	img  *vaxis.KittyImage
	c    color.NRGBA
	w, h int
}

func (b *seekBar) ink(vx *vaxis.Vaxis, name string, c color.NRGBA, w, h int) *vaxis.KittyImage {
	i := b.inks[name]
	if i != nil && i.c == c && i.w == w && i.h == h {
		return i.img
	}
	if i != nil {
		i.img.Destroy()
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	i = &ink{vx.NewKittyPixels(img), c, w, h}
	b.inks[name] = i
	return i.img
}

func rgba(c uint32) color.RGBA {
	return color.RGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 255}
}

func opaque(c color.RGBA) color.NRGBA { return color.NRGBA{R: c.R, G: c.G, B: c.B, A: 255} }

// faded is c with the alpha that makes it look mixed that much into bg. kitty
// blends in linear light, where a plain alpha comes out far too bright.
func faded(c, bg color.RGBA, a float64) color.NRGBA {
	linear := func(v float64) float64 { return math.Pow(v, 2.2) }
	fg, under := luma(c), luma(bg)
	if from, to := linear(under), linear(fg); from != to {
		a = (linear(under+(fg-under)*a) - from) / (to - from)
	}
	return color.NRGBA{R: c.R, G: c.G, B: c.B, A: uint8(math.Round(a * 255))}
}

func luma(c color.RGBA) float64 {
	return (0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)) / 255
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
