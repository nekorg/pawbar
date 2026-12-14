// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"errors"
	"sync"
	"time"

	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/pkg/menus/menu"
	"github.com/nekorg/pawbar/pkg/menus/wire"
	"go.rockorager.dev/vaxis"
)

func init() {
	Register("pawtooltip", tooltipApp)
}

// tooltipMgr serializes passive tooltip open/update/close against the shared warm
// panel pool so rapid hover transitions never race acquire or MsgClose.
type tooltipMgr struct {
	m       *Menus
	mu      sync.Mutex
	cur     *tooltipPanel
	wantSeq uint64
	reqCh   chan struct{}
	once    sync.Once

	pendingShow  bool
	pendingAt    menu.Anchor
	pendingData  wire.TooltipData
	pendingTheme wire.MenuTheme
}

func (m *tooltipMgr) start() {
	m.once.Do(func() {
		m.reqCh = make(chan struct{}, 1)
		go m.loop()
	})
}

func (m *tooltipMgr) nudge() {
	select {
	case m.reqCh <- struct{}{}:
	default:
	}
}

// ShowTooltip opens or warm-glides the floating tooltip panel at at.
func (m *Menus) ShowTooltip(at menu.Anchor, data wire.TooltipData, theme wire.MenuTheme) {
	if m.HasOpenMenu() {
		return
	}
	t := &m.tt
	t.start()
	t.mu.Lock()
	t.wantSeq++
	t.pendingShow = true
	t.pendingAt = at
	t.pendingData = data
	t.pendingTheme = theme
	t.mu.Unlock()
	t.nudge()
}

// CloseTooltip parks any visible floating tooltip back into the warm panel pool.
func (m *Menus) CloseTooltip() {
	t := &m.tt
	t.start()
	t.mu.Lock()
	t.wantSeq++
	t.pendingShow = false
	t.mu.Unlock()
	t.nudge()
}

// TooltipOpen reports whether a floating tooltip panel is currently live.
func (m *Menus) TooltipOpen() bool {
	m.tt.mu.Lock()
	defer m.tt.mu.Unlock()
	return m.tt.cur != nil && !m.tt.cur.isClosed()
}

func (m *tooltipMgr) loop() {
	for range m.reqCh {
		for {
			m.mu.Lock()
			seq := m.wantSeq
			show := m.pendingShow
			at := m.pendingAt
			data := m.pendingData
			theme := m.pendingTheme
			cur := m.cur
			m.mu.Unlock()

			if !show || m.m.HasOpenMenu() {
				if cur != nil {
					cur.shutdown()
					<-cur.done
					m.mu.Lock()
					if m.cur == cur {
						m.cur = nil
					}
					m.mu.Unlock()
				}
			} else {
				w, h := tooltipDims(data)
				_, _, geo := m.m.clampTooltip(at, w, h)
				if cur != nil && !cur.isClosed() {
					// warm-glide reuse: update content, theme, and anchor in place
					if err := cur.send(wire.Msg{
						Type:    wire.MsgUpdate,
						Tooltip: &data,
						Theme:   &theme,
						Geo:     &geo,
					}); err == nil {
						goto checkAgain
					}
					cur.shutdown()
					<-cur.done
					m.mu.Lock()
					if m.cur == cur {
						m.cur = nil
					}
					m.mu.Unlock()
				}
				p, err := m.m.acquire("pawtooltip")
				if err != nil {
					logging.Log.Warn().Msgf("menus: tooltip acquire: %v", err)
					goto checkAgain
				}
				// check if caller already cancelled while acquire waited
				m.mu.Lock()
				stale := m.wantSeq != seq || !m.pendingShow || m.m.HasOpenMenu()
				m.mu.Unlock()
				if stale {
					p.Release(true)
					goto checkAgain
				}
				tp := newTooltipPanel(m, p)
				if err := tp.send(wire.Msg{
					Type:    wire.MsgOpen,
					Kind:    "pawtooltip",
					Passive: true,
					Geo:     &geo,
					Theme:   &theme,
					Cols:    w,
					Rows:    h,
				}); err != nil {
					logging.Log.Warn().Msgf("menus: tooltip open: %v", err)
					tp.abort()
					goto checkAgain
				}
				_ = tp.send(wire.Msg{
					Type:    wire.MsgUpdate,
					Tooltip: &data,
				})
				go tp.read()
				m.mu.Lock()
				m.cur = tp
				m.mu.Unlock()
			}

		checkAgain:
			m.mu.Lock()
			again := m.wantSeq != seq
			m.mu.Unlock()
			if !again {
				break
			}
		}
	}
}

type tooltipPanel struct {
	mgr     *tooltipMgr
	conn    *Conn
	encMu   sync.Mutex
	gone    bool
	timerMu sync.Mutex
	closing *time.Timer
	warm    bool
	done    chan struct{}
}

func newTooltipPanel(mgr *tooltipMgr, p *Conn) *tooltipPanel {
	return &tooltipPanel{
		mgr:  mgr,
		conn: p,
		done: make(chan struct{}),
	}
}

func (tp *tooltipPanel) isClosed() bool {
	select {
	case <-tp.done:
		return true
	default:
		return false
	}
}

func (tp *tooltipPanel) send(m wire.Msg) error {
	tp.encMu.Lock()
	defer tp.encMu.Unlock()
	if tp.gone {
		return errors.New("tooltip panel closed")
	}
	return tp.conn.Send(m)
}

func (tp *tooltipPanel) abort() {
	tp.encMu.Lock()
	tp.gone = true
	tp.encMu.Unlock()
	tp.conn.Release(false)
	close(tp.done)
}

func (tp *tooltipPanel) shutdown() {
	_ = tp.send(wire.Msg{Type: wire.MsgClose})
	tp.timerMu.Lock()
	if tp.closing == nil {
		tp.closing = time.AfterFunc(parkWait, func() { tp.conn.Release(false) })
	}
	tp.timerMu.Unlock()
}

func (tp *tooltipPanel) read() {
	defer func() {
		close(tp.done)
		tp.timerMu.Lock()
		if tp.closing != nil {
			tp.closing.Stop()
		}
		tp.timerMu.Unlock()
		tp.encMu.Lock()
		tp.gone = true
		tp.encMu.Unlock()
		tp.conn.Release(tp.warm)
		tp.mgr.mu.Lock()
		if tp.mgr.cur == tp {
			tp.mgr.cur = nil
		}
		tp.mgr.mu.Unlock()
	}()
	for {
		var m wire.Msg
		select {
		case m = <-tp.conn.out:
		case <-tp.conn.gone:
			return
		}
		if m.Type == wire.MsgClosed {
			tp.warm = true
			return
		}
	}
}

// wrapTooltipLines wraps styled tooltip lines to maxW display columns.
func wrapTooltipLines(lines [][]wire.TooltipSpan, maxW int) [][]wire.TooltipSpan {
	if len(lines) == 0 {
		return nil
	}
	if maxW <= 0 {
		return lines
	}
	var out [][]wire.TooltipSpan
	for _, line := range lines {
		if len(line) == 0 {
			out = append(out, nil)
			continue
		}
		var cur []wire.TooltipSpan
		col := 0
		flushLine := func() {
			out = append(out, cur)
			cur = nil
			col = 0
		}
		for _, sp := range line {
			chars := vaxis.Characters(sp.Text)
			var buf string
			flushSpan := func() {
				if buf != "" {
					cp := sp
					cp.Text = buf
					cur = append(cur, cp)
					buf = ""
				}
			}
			for _, ch := range chars {
				w := ch.Width
				if w <= 0 {
					w = 1
				}
				if col > 0 && col+w > maxW {
					flushSpan()
					flushLine()
				}
				buf += ch.Grapheme
				col += w
			}
			flushSpan()
		}
		out = append(out, cur)
	}
	return out
}

func tooltipLineWidth(line []wire.TooltipSpan) int {
	n := 0
	for _, sp := range line {
		for _, ch := range vaxis.Characters(sp.Text) {
			n += max(ch.Width, 1)
		}
	}
	return n
}

func tooltipDims(data wire.TooltipData) (int, int) {
	padX := max(data.PadX, 0)
	padY := max(data.PadY, 0)
	wrapped := wrapTooltipLines(data.Lines, data.MaxWidth)
	w := 1
	for _, line := range wrapped {
		w = max(w, tooltipLineWidth(line))
	}
	h := max(len(wrapped), 1)
	return w + 2*padX, h + 2*padY
}

// tooltipApp is the child-side passive floating tooltip renderer running inside
// the shared pawpanel warm host pool.
func tooltipApp(s *Session) int {
	var (
		data        wire.TooltipData
		wrapped     [][]wire.TooltipSpan
		hasData     bool
		frameTicker *time.Ticker
		frameTick   <-chan time.Time
		fxc         = effects.NewInstances(s.Effects())
	)
	stopTicker := func() {
		if frameTicker != nil {
			frameTicker.Stop()
			frameTicker, frameTick = nil, nil
		}
	}
	defer stopTicker()

	draw := func() {
		if !hasData {
			return
		}
		theme := s.Theme()
		win := s.Window()
		w, h := win.Size()
		var base vaxis.Style
		if theme.HasFg {
			base.Foreground = vaxis.HexColor(theme.Fg)
		}
		win.Clear()
		if theme.HasFg {
			blank := vaxis.Cell{Character: vaxis.Character{Grapheme: " ", Width: 1}, Style: base}
			for row := range h {
				for col := range w {
					win.SetCell(col, row, blank)
				}
			}
		}
		padX := max(data.PadX, 0)
		padY := max(data.PadY, 0)
		for i, line := range wrapped {
			row := padY + i
			if row >= h {
				break
			}
			col := padX
			for _, sp := range line {
				st := base
				if sp.Fg != 0 {
					st.Foreground = vaxis.Color(sp.Fg)
				}
				if sp.Bg != 0 {
					st.Background = vaxis.Color(sp.Bg)
				}
				st.Attribute = vaxis.AttributeMask(sp.Attr)
				if sp.Underline {
					st.UnderlineStyle = vaxis.UnderlineSingle
				}
				for _, ch := range vaxis.Characters(sp.Text) {
					cw := max(ch.Width, 1)
					if col+cw > w {
						break
					}
					win.SetCell(col, row, vaxis.Cell{Character: ch, Style: st})
					col += cw
				}
			}
		}
		if fxc.Set() != s.Effects() {
			fxc = effects.NewInstances(s.Effects())
		}
		moving := drawTooltipEffects(s, theme, fxc)
		if moving && frameTicker == nil {
			frameTicker = time.NewTicker(16 * time.Millisecond)
			frameTick = frameTicker.C
		} else if !moving && frameTicker != nil {
			stopTicker()
		}
		s.Render()
	}

	for {
		select {
		case <-frameTick:
			draw()

		case ev, ok := <-s.Events():
			if !ok {
				return 0
			}
			switch ev.(type) {
			case vaxis.Resize, vaxis.Redraw:
				draw()
			}

		case m, ok := <-s.Messages():
			if !ok {
				return 0
			}
			if m.Type != wire.MsgUpdate || m.Tooltip == nil {
				continue
			}
			data = *m.Tooltip
			wrapped = wrapTooltipLines(data.Lines, data.MaxWidth)
			hasData = true
			w, h := tooltipDims(data)
			cols, rows := s.Window().Size()
			switch {
			case cols != w || rows != h:
				s.Resize(w, h)
			default:
				s.Reposition(cols, rows)
			}
			draw()
		}
	}
}

func drawTooltipEffects(s *Session, theme wire.MenuTheme, fxc *effects.Instances) bool {
	if fxc.Set() == nil || len(theme.Effects) == 0 {
		s.SetBackdrop(false, 1.0)
		s.SetTick(false)
		return s.DrawEffects(nil)
	}
	sz := s.Vx().Size()
	if sz.XPixel <= 0 || sz.YPixel <= 0 {
		s.SetTick(false)
		return false
	}
	var entries []effects.Entry
	moving, anim := false, false
	hasBg := false
	for i := range theme.Effects {
		me := &theme.Effects[i]
		if me.Off || me.Name == "glow" {
			continue
		}
		inst, _, ok := fxc.Get("", me.Name)
		if !ok {
			continue
		}
		p := inst.Params
		applyMenuEffectParams(p, me.Params)
		st := p.Decl().EffectiveStage()
		if st == effects.StageBg || st == effects.StageBgPost {
			hasBg = true
		}
		moving = moving || p.Decl().Animated
		anim = anim || p.Decl().Animated
		entries = append(entries, effects.Entry{
			X0: 0, X1: sz.XPixel,
			Y0: 0, Y1: 0,
			ClipID: 1,
			Params: p,
		})
	}
	if fxc.Set().HasBg() && hasBg {
		s.SetBackdrop(true, 0.0)
	} else {
		s.SetBackdrop(false, 1.0)
	}
	s.SetTick(anim)
	if s.DrawEffects(entries) {
		moving = true
	}
	return moving
}
