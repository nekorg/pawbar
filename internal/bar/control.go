// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

//go:build dev

package bar

import (
	"fmt"
	"math"
	"time"

	"github.com/nekorg/pawbar/internal/draw/layout"
	"github.com/nekorg/pawbar/internal/preview"
	"go.rockorager.dev/vaxis"
)

// barControl is the preview harness's side of the loop.
type barControl struct {
	srv         *preview.ControlServer
	readyRep    chan preview.ControlResp
	waitRep     chan preview.ControlResp
	wait        deadline
	updatesSeen int
}

func (c *barControl) calls() <-chan preview.ControlCall { return c.srv.Calls() }
func (c *barControl) waited() <-chan time.Time          { return c.wait.c }
func (c *barControl) updated()                          { c.updatesSeen++ }
func (c *barControl) close()                            { c.srv.Close() }

func (l *barLoop) startControl() error {
	if path := l.b.app.Fixture; path != "" {
		f, err := preview.LoadFixture(path)
		if err != nil {
			return err
		}
		l.engine.SetModuleFactory(preview.ModuleFactory(f))
	}
	var err error
	l.ctl.srv, err = preview.ListenControl(l.b.app.Control)
	return err
}

func (l *barLoop) controlWaited() {
	l.ctl.wait.t, l.ctl.wait.c = nil, nil
	l.render()
	if l.ctl.waitRep != nil {
		l.ctl.waitRep <- l.sizeResp()
		l.ctl.waitRep = nil
	}
}

func (l *barLoop) sizeResp() preview.ControlResp {
	sz := l.vx.Size()
	s := l.cfg.Settings
	barH := sz.YPixel
	if s.Layout.Height.Px && s.Layout.Height.Value > 0 {
		phys := int(math.Round(float64(s.Layout.Height.Value) * l.b.mon.Scale()))
		if phys > barH {
			barH = phys
		}
	}
	return preview.ControlResp{
		OK:           true,
		Width:        sz.XPixel,
		Height:       barH,
		Cols:         sz.Cols,
		Rows:         sz.Rows,
		Edge:         s.Layout.Edge,
		MarginTop:    l.margin[0],
		MarginBottom: l.margin[2],
	}
}

func (l *barLoop) ready() bool {
	sz := l.vx.Size()
	return sz.XPixel > 0 && sz.YPixel > 0 && l.ctl.updatesSeen > 0
}

func (l *barLoop) maybeReplyReady() {
	if l.ctl.readyRep != nil && l.ready() {
		l.ctl.readyRep <- l.sizeResp()
		l.ctl.readyRep = nil
	}
}

// synthHitPos finds where a synthesized pointer should land on modName, or on
// the group configured under that name.
func (l *barLoop) synthHitPos(modName, region string) (col, xPx, yPx int, ok bool) {
	sz := l.vx.Size()
	cw := 1
	if sz.Cols > 0 {
		cw = max(sz.XPixel/sz.Cols, 1)
	}
	side, idx, found := l.engine.FindSlot(modName)
	if !found {
		for _, g := range l.cfg.Groups {
			if g.Name != "" && g.Name == modName {
				if gx0, gx1, gok := l.lay.GroupSpanPx(g.ID, cw); gok {
					midX := (gx0 + gx1) / 2
					return midX / cw, midX, max(sz.YPixel/2, 1), true
				}
			}
		}
		return 0, 0, 0, false
	}
	x0, x1, ok := l.lay.SpanPx(layout.Hit{Side: int(side), Index: idx, Region: region}, cw)
	if !ok && region == "" {
		for x := 0; x < l.w*cw; x++ {
			if h, found, _ := l.lay.HitAtPixel(x, 0, cw); found && h.Side == int(side) && h.Index == idx {
				x0, x1, ok = x, x+1, true
				break
			}
		}
	}
	if !ok {
		return 0, 0, 0, false
	}
	mid := (x0 + x1) / 2
	return mid / cw, mid, max(sz.YPixel/2, 1), true
}

// control answers one preview harness call and reports whether the bar
// should exit.
func (l *barLoop) control(call preview.ControlCall) bool {
	pointer := func(types ...vaxis.EventType) {
		col, xPx, yPx, ok := l.synthHitPos(call.Req.Module, call.Req.Region)
		if !ok {
			call.Reply <- preview.ControlResp{Error: fmt.Sprintf("module %q not found", call.Req.Module)}
			return
		}
		for _, t := range types {
			ev := vaxis.Mouse{EventType: t, Col: col, Row: 0, XPixel: xPx, YPixel: yPx}
			if t != vaxis.EventMotion {
				ev.Button = vaxis.MouseLeftButton
			}
			l.screen(ev)
		}
		l.render()
		call.Reply <- l.sizeResp()
	}
	switch call.Req.Op {
	case "ready":
		if l.ready() {
			call.Reply <- l.sizeResp()
		} else {
			l.ctl.readyRep = call.Reply
		}
	case "info":
		call.Reply <- l.sizeResp()
	case "hover":
		pointer(vaxis.EventMotion)
	case "press":
		pointer(vaxis.EventMotion, vaxis.EventPress)
	case "click":
		pointer(vaxis.EventMotion, vaxis.EventPress, vaxis.EventRelease)
	case "leave":
		l.screen(vaxis.Mouse{EventType: vaxis.EventLeave})
		l.render()
		call.Reply <- l.sizeResp()
	case "wait":
		d := time.Duration(max(call.Req.Ms, 1)) * time.Millisecond
		l.ctl.wait.arm(time.Now().Add(d), true)
		l.ctl.waitRep = call.Reply
	case "quit":
		call.Reply <- preview.ControlResp{OK: true}
		return true
	default:
		call.Reply <- preview.ControlResp{Error: "unknown op " + call.Req.Op}
	}
	return false
}
