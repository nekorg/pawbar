// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd
// Package player is the media player menu: one player with its cover, seek bar
// and controls, and the others in a list below.
package player

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/services/mpris"
	"github.com/nekorg/pawbar/pkg/menus"
	"github.com/nekorg/pawbar/pkg/menus/menu"
	"github.com/nekorg/pawbar/pkg/menus/wire"
	"go.rockorager.dev/vaxis"
)

const (
	width  = 50
	margin = 2

	artRow  = 1
	artRows = 4
	seekRow = 6
	btnRow  = 7
	listRow = 9 // the separator is above it

	step    = 5 * time.Second
	volStep = 0.05
	// settling is how long a value just asked for is believed over what the
	// player says
	settling = 700 * time.Millisecond
)

func init() {
	menus.Register("player", func(s *menus.Session) int { return app(s, false) })
	menus.Register("player-web", func(s *menus.Session) int { return app(s, true) })
}

// Spec is the player menu for the players there are now. It resizes itself as
// they come and go. webCovers lets it download covers.
func Spec(st mpris.State, webCovers bool) menu.Spec {
	name := "player"
	if webCovers {
		name = "player-web"
	}
	w, h := size(st)
	return menu.Spec{Name: name, Width: w, Height: h}
}

func size(st mpris.State) (int, int) {
	switch n := len(st.Players); n {
	case 0:
		return 24, 3
	case 1:
		return width, listRow
	default:
		return width, listRow + n - 1
	}
}

// target is something to click.
type target struct {
	id          string
	row, x0, x1 int // cells inside the padding, x1 exclusive
	rows        int // 0 is one
	act         func()
}

func (t target) has(col, row int) bool {
	return row >= t.row && row < t.row+max(t.rows, 1) && col >= t.x0 && col < t.x1
}

// asked is a value on its way to the player.
type asked[T any] struct {
	id string
	v  T
	at time.Time
}

func (a *asked[T]) set(id string, v T) { *a = asked[T]{id, v, time.Now()} }

func (a *asked[T]) or(id string, v T) T {
	if a.id == id && time.Since(a.at) < settling {
		return a.v
	}
	return v
}

type ui struct {
	s   *menus.Session
	svc *mpris.Service
	st  mpris.State
	sel string // the player on show, a mpris.Player.ID

	targets []target
	cur     string // target under the pointer or picked with the keys
	since   time.Time
	pressed string

	vol asked[float64]
	pos asked[time.Duration]

	covers covers

	bye bool // nothing left to do here
}

// player is the one on show: what was picked, or else what's on the bar.
func (u *ui) player() (mpris.Player, bool) {
	if p, ok := u.st.Get(u.sel); ok {
		return p, true
	}
	u.sel = u.st.Shown
	return u.st.Get(u.sel)
}

func app(s *menus.Session, webCovers bool) int {
	svc, release, err := mpris.Acquire()
	if err != nil {
		logging.Log.Error().Msgf("player menu: %v", err)
		return 1
	}
	defer release()
	changes := svc.IssueListener()
	defer svc.RemoveListener(changes)
	defer svc.Live()()

	u := &ui{s: s, svc: svc, st: svc.State(), covers: newCovers(webCovers)}
	defer u.covers.close()

	frames := time.NewTicker(16 * time.Millisecond)
	frames.Stop()
	defer frames.Stop()
	moving := false
	clock := time.NewTimer(time.Hour)
	defer clock.Stop()
	draw := func() {
		if m := u.draw(); m != moving {
			if moving = m; m {
				frames.Reset(16 * time.Millisecond)
			} else {
				frames.Stop()
			}
		}
		// nothing to count while it isn't playing
		clock.Stop()
		if p, ok := u.player(); ok && p.Status == mpris.Playing {
			clock.Reset(time.Second - p.Position(time.Now())%time.Second)
		}
	}
	fit := func() {
		pad := s.Theme().Pad
		w, h := size(u.st)
		w, h = w+pad.X(), h+pad.Y()
		if cols, rows := s.Window().Size(); cols != w || rows != h {
			s.Resize(w, h)
		}
	}
	draw()
	fit()

	for {
		select {
		case <-frames.C:
			draw()
		case <-clock.C:
			draw()
		case u.st = <-changes:
			draw()
			fit()
		case l := <-u.covers.ready:
			u.covers.take(s.Vx(), l)
			draw()
		case ev, ok := <-s.Events():
			if !ok {
				return 0
			}
			switch ev := ev.(type) {
			case vaxis.Key:
				if ev.EventType == vaxis.EventPress || ev.EventType == vaxis.EventRepeat {
					u.key(ev.Keycode)
				}
			case vaxis.Mouse:
				u.mouse(ev)
			}
			if u.bye {
				return 0
			}
			draw()
		}
	}
}

func (u *ui) find(id string) *target {
	for i := range u.targets {
		if u.targets[i].id == id {
			return &u.targets[i]
		}
	}
	return nil
}

func (u *ui) point(id string) {
	if id != u.cur {
		u.cur, u.since = id, time.Now()
	}
}

func (u *ui) key(k rune) {
	switch k {
	case vaxis.KeyEnter, vaxis.KeySpace:
		if t := u.find(u.cur); t != nil {
			t.act()
		} else if t := u.find("play"); t != nil {
			t.act()
		}
	case vaxis.KeyRight, vaxis.KeyTab, 'l':
		u.walk(1, false)
	case vaxis.KeyLeft, 'h':
		u.walk(-1, false)
	case vaxis.KeyDown, 'j':
		u.walk(1, true)
	case vaxis.KeyUp, 'k':
		u.walk(-1, true)
	}
}

// walk moves to the next target in a direction, or the next one on another
// row.
func (u *ui) walk(dir int, rows bool) {
	at := -1
	for i := range u.targets {
		if u.targets[i].id == u.cur {
			at = i
		}
	}
	if at < 0 {
		if u.find("play") != nil {
			u.point("play")
		} else if len(u.targets) > 0 {
			u.point(u.targets[0].id)
		}
		return
	}
	for i := at + dir; i >= 0 && i < len(u.targets); i += dir {
		if !rows || u.targets[i].row != u.targets[at].row {
			u.point(u.targets[i].id)
			return
		}
	}
}

func (u *ui) mouse(ev vaxis.Mouse) {
	pad := u.s.Theme().Pad
	col, row := ev.Col-max(pad.Left, 0), ev.Row-max(pad.Top, 0)
	over := ""
	if !ev.Outside && ev.EventType != vaxis.EventLeave {
		for _, t := range u.targets {
			if t.has(col, row) {
				over = t.id // the last one is on top
			}
		}
	}
	u.point(over)

	switch {
	case ev.EventType == vaxis.EventPress && ev.Button == vaxis.MouseWheelUp:
		u.wheel(over, 1)
	case ev.EventType == vaxis.EventPress && ev.Button == vaxis.MouseWheelDown:
		u.wheel(over, -1)
	case ev.EventType == vaxis.EventPress && ev.Button == vaxis.MouseLeftButton:
		u.pressed = over
	case ev.EventType == vaxis.EventRelease && ev.Button == vaxis.MouseLeftButton:
		was := u.pressed
		u.pressed = ""
		t := u.find(over)
		if t == nil || was != over {
			return
		}
		if over != "seek" {
			t.act()
			return
		}
		if p, ok := u.player(); ok {
			at := (float64(col-t.x0) + 0.5) / float64(t.x1-t.x0)
			u.seek(p, time.Duration(at*float64(p.Length)))
		}
	}
}

func (u *ui) wheel(over string, dir int) {
	p, ok := u.player()
	if !ok {
		return
	}
	switch over {
	case "seek":
		u.seek(p, u.pos.or(p.ID, p.Position(time.Now()))+time.Duration(dir)*step)
	case "volume":
		v := min(max(u.vol.or(p.ID, p.Volume)+float64(dir)*volStep, 0), 1)
		v = math.Round(v*100) / 100
		u.vol.set(p.ID, v)
		u.svc.SetVolume(p.ID, v)
	}
}

func (u *ui) seek(p mpris.Player, to time.Duration) {
	to = min(max(to, 0), p.Length)
	u.pos.set(p.ID, to)
	u.svc.Seek(p.ID, p.Track, to)
}

// styles are the looks a panel is drawn in, all out of theme.menus.
type styles struct {
	base, dim, off, on, sep vaxis.Style
	theme                   wire.MenuTheme
}

func newStyles(t wire.MenuTheme) styles {
	st := styles{theme: t, base: menus.ApplyStyle(vaxis.Style{}, t.MenuStyle)}
	st.off = menus.DisabledStyle(t, st.base)
	st.dim = st.base
	st.dim.Attribute |= vaxis.AttrDim
	st.on = st.base
	if t.Hover.HasFg {
		st.on.Foreground = vaxis.HexColor(t.Hover.Fg)
	}
	st.sep = st.dim
	if t.HasSep {
		st.sep = st.base
		st.sep.Foreground = vaxis.HexColor(t.SeparatorFg)
	}
	return st
}

// draw reports whether it wants another frame soon.
func (u *ui) draw() bool {
	theme := u.s.Theme()
	look := newStyles(theme)
	full := u.s.Window()
	full.Clear()
	full.Fill(vaxis.Cell{Character: vaxis.Character{Grapheme: " ", Width: 1}, Style: look.base})
	padX, padY := max(theme.Pad.Left, 0), max(theme.Pad.Top, 0)
	cols, rows := full.Size()
	win := full.New(padX, padY, max(cols-theme.Pad.X(), 0), max(rows-theme.Pad.Y(), 0))

	u.covers.sync(u.s.Vx(), u.st.Players)
	u.targets = u.targets[:0]
	if p, ok := u.player(); ok {
		u.drawPlayer(win, look, p)
		u.drawOthers(win, look, p.ID)
	} else {
		w, _ := win.Size()
		const none = "no media players"
		win.New(max((w-len(none))/2, 0), 1, -1, 1).PrintTruncate(0, vaxis.Segment{Text: none, Style: look.off})
	}

	var g *menus.Glow
	if t := u.find(u.cur); t != nil {
		if sz := u.s.Vx().Size(); sz.Cols > 0 && sz.Rows > 0 {
			cw, ch := sz.XPixel/sz.Cols, sz.YPixel/sz.Rows
			g = &menus.Glow{
				X0: (padX + t.x0) * cw, X1: (padX + t.x1) * cw, Y0: (padY + t.row) * ch, Y1: (padY + t.row + 1) * ch,
				Press: u.pressed == u.cur, Since: time.Since(u.since),
			}
		}
	}
	moving := u.s.DrawThemeEffects(g)
	u.s.Render()
	return moving
}

func (u *ui) drawPlayer(win vaxis.Window, look styles, p mpris.Player) {
	w, _ := win.Size()
	x := margin
	if n := u.covers.draw(u.s.Vx(), win, p.ID); n > 0 {
		x += n + margin
	}
	text := win.New(x, artRow, max(w-x-margin, 0), artRows)
	title := p.Title
	if title == "" {
		title = p.Identity
	}
	row := 0
	line := func(s string, st vaxis.Style) {
		if s != "" {
			text.PrintTruncate(row, vaxis.Segment{Text: s, Style: st})
			row++
		}
	}
	if st := look.base; p.CanRaise {
		w := min(u.s.Vx().RenderedWidth(title), max(win.Width-x-margin, 0))
		raise := func() { u.svc.Raise(p.ID); u.bye = true }
		u.targets = append(u.targets, target{id: "raise", row: artRow, x0: x, x1: x + w, act: raise})
		if x > margin {
			u.targets = append(u.targets, target{id: "raise", row: artRow, x0: margin, x1: x - margin, rows: artRows, act: raise})
		}
		line(title, u.lit(look, st, "raise"))
	} else {
		line(title, st)
	}
	line(strings.Join(p.Artists, ", "), look.dim)
	line(p.Album, look.off)
	if p.Title != "" {
		line(p.Identity, look.off)
	}

	u.drawSeek(win, look, p)
	u.drawButtons(win, look, p)
}

func (u *ui) drawSeek(win vaxis.Window, look styles, p mpris.Player) {
	w, _ := win.Size()
	pos := u.pos.or(p.ID, p.Position(time.Now()))
	left, right := stamp(pos), ""
	if p.Length > 0 {
		right = stamp(p.Length)
	}
	// as wide as the longest it will get, or the bar jumps at 10:00
	lw := max(len(left), len(right))
	win.New(margin, seekRow, lw, 1).PrintTruncate(0, vaxis.Segment{Text: left, Style: look.dim})
	win.New(w-margin-len(right), seekRow, len(right), 1).PrintTruncate(0, vaxis.Segment{Text: right, Style: look.dim})

	x0, x1 := margin+lw+1, w-margin-lw-1
	n := x1 - x0
	if n <= 0 {
		return
	}
	done := 0
	if p.Length > 0 {
		done = int(float64(n) * float64(pos) / float64(p.Length))
	}
	win.New(x0, seekRow, n, 1).Println(0,
		vaxis.Segment{Text: strings.Repeat("━", done), Style: look.on},
		vaxis.Segment{Text: strings.Repeat("─", n-done), Style: look.sep})
	if p.CanSeek && p.Length > 0 && p.Track.IsValid() {
		// clicks are told apart by column, see mouse
		u.targets = append(u.targets, target{id: "seek", row: seekRow, x0: x0, x1: x1, act: func() {}})
	}
}

// button is one of the controls. without act it's there but does nothing.
type button struct {
	id, text string
	cells    int
	on       bool
	act      func()
}

func (u *ui) buttons(p mpris.Player) []button {
	svc, id := u.svc, p.ID
	when := func(ok bool, fn func()) func() {
		if !ok {
			return nil
		}
		return fn
	}
	var bs []button
	if p.HasShuffle {
		b := button{id: "shuffle", text: "󰒞", act: func() { svc.SetShuffle(id, !p.Shuffle) }}
		if p.Shuffle {
			b.text, b.on = "󰒝", true
		}
		bs = append(bs, b)
	}
	play := "󰐊"
	if p.Status == mpris.Playing {
		play = "󰏤"
	}
	bs = append(bs,
		button{id: "prev", text: "󰒮", act: when(p.CanPrev, func() { svc.Previous(id) })},
		button{id: "play", text: play, act: when(p.CanToggle(), func() { svc.PlayPause(id) })},
		button{id: "next", text: "󰒭", act: when(p.CanNext, func() { svc.Next(id) })})
	if p.HasLoop {
		b := button{id: "loop", text: "󰑗", act: func() { svc.SetLoop(id, nextLoop(p.Loop)) }}
		switch p.Loop {
		case mpris.LoopPlaylist:
			b.text, b.on = "󰑖", true
		case mpris.LoopTrack:
			b.text, b.on = "󰑘", true
		}
		bs = append(bs, b)
	}
	if p.HasVolume {
		v := u.vol.or(id, p.Volume)
		bs = append(bs, button{id: "volume", text: fmt.Sprintf("󰕾 %3.0f", v*100), cells: 7, act: func() {}})
	}
	pin := button{id: "pin", text: "󰐄", act: func() { svc.SetPin(id, !p.Pinned) }}
	if p.Pinned {
		pin.text, pin.on = "󰐃", true
	}
	return append(bs, pin)
}

func nextLoop(l mpris.Loop) mpris.Loop {
	switch l {
	case mpris.LoopNone:
		return mpris.LoopPlaylist
	case mpris.LoopPlaylist:
		return mpris.LoopTrack
	}
	return mpris.LoopNone
}

func (u *ui) drawButtons(win vaxis.Window, look styles, p mpris.Player) {
	const cells = 5
	w, _ := win.Size()
	bs := u.buttons(p)
	used := 0
	for i := range bs {
		bs[i].cells = max(bs[i].cells, cells)
		used += bs[i].cells
	}
	free := max(w-2*margin-used, 0)
	x := margin
	for i, b := range bs {
		at := x + free*i/max(len(bs)-1, 1)
		x += b.cells
		st := look.base
		switch {
		case b.act == nil:
			st = look.off
		case b.on:
			st = look.on
		}
		if b.act != nil {
			u.targets = append(u.targets, target{id: b.id, row: btnRow, x0: at, x1: at + b.cells, act: b.act})
			st = u.lit(look, st, b.id)
		}
		// a glyph is one cell, the volume text five
		tw := 1
		if b.id == "volume" {
			tw = 5
		}
		left := (b.cells - tw) / 2
		win.New(at, btnRow, b.cells, 1).Println(0, vaxis.Segment{
			Text: strings.Repeat(" ", left) + b.text + strings.Repeat(" ", b.cells-tw-left), Style: st,
		})
	}
}

// lit is st as it looks under the pointer, if that is where it is.
func (u *ui) lit(look styles, st vaxis.Style, id string) vaxis.Style {
	if u.cur != id {
		return st
	}
	return menus.HoverStyle(look.theme, st, u.pressed == id)
}

// drawOthers lists every player but the one on show.
func (u *ui) drawOthers(win vaxis.Window, look styles, sel string) {
	if len(u.st.Players) < 2 {
		return
	}
	w, _ := win.Size()
	win.New(0, listRow-1, w, 1).Println(0, vaxis.Segment{Text: strings.Repeat("─", w), Style: look.sep})
	row := listRow
	for _, p := range u.st.Players {
		if p.ID == sel {
			continue
		}
		id, pinned := p.ID, p.Pinned
		pick, pin := "row "+id, "pin "+id
		const pinCells = 5
		u.targets = append(u.targets,
			target{id: pick, row: row, x0: 0, x1: w - pinCells, act: func() { u.sel = id }},
			target{id: pin, row: row, x0: w - pinCells, x1: w, act: func() { u.svc.SetPin(id, !pinned) }})

		st := u.lit(look, look.base, pick)
		line := win.New(0, row, w-pinCells, 1)
		line.Fill(vaxis.Cell{Character: vaxis.Character{Grapheme: " ", Width: 1}, Style: st})
		glyph := "󰓛"
		switch p.Status {
		case mpris.Playing:
			glyph = "󰐊"
		case mpris.Paused:
			glyph = "󰏤"
		}
		line.New(margin, 0, 1, 1).Println(0, vaxis.Segment{Text: glyph, Style: st})

		dim := st
		if u.cur != pick {
			dim = look.dim
		}
		title, who := p.Title, p.Identity
		if title == "" {
			title, who = who, ""
		}
		nw := min(u.s.Vx().RenderedWidth(who), 20)
		right := w - pinCells - nw
		line.New(right, 0, nw, 1).PrintTruncate(0, vaxis.Segment{Text: who, Style: dim})
		line.New(margin+2, 0, max(right-margin-3, 0), 1).PrintTruncate(0, vaxis.Segment{Text: title, Style: st})

		mark, pst := "󰐄", look.off
		if pinned {
			mark, pst = "󰐃", look.on
		}
		win.New(w-pinCells, row, pinCells, 1).Println(0, vaxis.Segment{Text: "  " + mark + "  ", Style: u.lit(look, pst, pin)})
		row++
	}
}

func stamp(d time.Duration) string {
	s := int(d / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
