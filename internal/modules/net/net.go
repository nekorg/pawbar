// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package net

import (
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nekorg/pawbar/internal/lookup/units"
	"github.com/nekorg/pawbar/pkg/module"
)

// probes only feed the route lookup, no packet is sent to them
var probes = [][]byte{
	{1, 1, 1, 1},
	{0x26, 0x06, 0x47, 0x00, 0x47, 0x00, 0, 0, 0, 0, 0, 0, 0, 0, 0x11, 0x11},
}

type counter struct {
	rx, tx uint64
	at     time.Time
}

type netModule struct {
	opts   *Options
	nl     *rtnl
	ticker *module.Ticker
	woke   atomic.Bool

	routed  int // auto's interface, 0 when there is no route
	last    map[int]counter
	primed  bool
	down    float64
	up      float64
	names   []string
	logged  string
	resolve bool
}

func (m *netModule) Init(ctx *module.Ctx[Options]) error {
	m.opts = ctx.Options()
	if err := checkOptions(m.opts); err != nil {
		return err
	}
	nl, err := openRtnl()
	if err != nil {
		return err
	}
	m.nl = nl
	ctx.OnTeardown(func() { _ = nl.Close() })

	events := make(chan struct{}, 1)
	w, err := watch(events)
	if err != nil {
		return err
	}
	ctx.OnTeardown(func() { _ = w.Close() })
	wake := func() {
		m.woke.Store(true)
		select {
		case events <- struct{}{}:
		default:
		}
	}
	module.On(ctx, module.ChanWake(events, wake), func(struct{}) {
		m.resolve = true
		m.sample(ctx)
	})

	m.ticker = module.NewTicker(m.opts.Tick.Go())
	module.On(ctx, m.ticker.Source(), func(time.Time) { m.sample(ctx) })
	m.resolve = true
	m.sample(ctx)
	return nil
}

func (m *netModule) OnState(ctx *module.Ctx[Options]) {
	prev := m.opts.Interface
	m.opts = ctx.Options()
	m.ticker.Set(m.opts.Tick.Go())
	if m.opts.Interface != prev {
		m.resolve = true
		m.last, m.primed = nil, false
	}
}

func checkOptions(o *Options) error {
	if o.Smoothing < 0 || o.Smoothing >= 1 {
		return fmt.Errorf("smoothing must be in [0, 1), got %v", o.Smoothing)
	}
	if o.Interface == "" {
		return errors.New("interface is empty: use auto, all, a name or a glob")
	}
	if _, err := path.Match(o.Interface, ""); err != nil {
		return fmt.Errorf("interface %q: %w", o.Interface, err)
	}
	return nil
}

func (m *netModule) links() ([]link, error) {
	switch m.opts.Interface {
	case "auto":
		if m.resolve {
			m.resolve = false
			m.routed = 0
			for _, dst := range probes {
				if idx, err := m.nl.routeIface(dst); err == nil {
					m.routed = idx
					break
				}
			}
		}
		if m.routed == 0 {
			return nil, nil
		}
		ls, err := m.nl.links(m.routed)
		if errors.Is(err, unix.ENODEV) {
			m.routed = 0
			return nil, nil
		}
		return ls, err
	case "all":
		ls, err := m.nl.links(0)
		return keep(ls, func(l link) bool { return !l.loop }), err
	default:
		ls, err := m.nl.links(0)
		return keep(ls, func(l link) bool {
			ok, _ := path.Match(m.opts.Interface, l.name)
			return ok
		}), err
	}
}

func keep(ls []link, f func(link) bool) []link {
	out := ls[:0]
	for _, l := range ls {
		if f(l) {
			out = append(out, l)
		}
	}
	return out
}

func (m *netModule) sample(ctx *module.Ctx[Options]) {
	if m.woke.Swap(false) {
		m.last, m.primed = nil, false
	}
	ls, err := m.links()
	if err != nil {
		if msg := err.Error(); msg != m.logged {
			m.logged = msg
			ctx.Log("net: %v", err)
		}
		return
	}
	m.logged = ""
	now := time.Now()
	next := make(map[int]counter, len(ls))
	var down, up float64
	m.names = m.names[:0]
	for _, l := range ls {
		if !l.up {
			continue
		}
		m.names = append(m.names, l.name)
		next[l.index] = counter{rx: l.rx, tx: l.tx, at: now}
		if p, ok := m.last[l.index]; ok {
			if dt := now.Sub(p.at).Seconds(); dt > 0 {
				down += perSec(p.rx, l.rx, dt)
				up += perSec(p.tx, l.tx, dt)
			}
		}
	}
	if s := m.opts.Smoothing; m.primed && s > 0 {
		down = s*m.down + (1-s)*down
		up = s*m.up + (1-s)*up
	}
	m.down, m.up = down, up
	m.primed = len(m.last) > 0
	m.last = next
	disconnected.Set(ctx, len(m.names) == 0)
}

// perSec divides by the time actually elapsed, not the tick; a counter
// that went backwards (driver reset, replug) reads as idle, not a spike
func perSec(prev, cur uint64, dt float64) float64 {
	if cur < prev {
		return 0
	}
	return float64(cur-prev) / dt
}

func (m *netModule) Render(w *module.Writer[data]) {
	w.Text(data{
		Down:      human(m.down, m.opts),
		Up:        human(m.up, m.opts),
		Total:     human(m.down+m.up, m.opts),
		DownBps:   m.down,
		UpBps:     m.up,
		TotalBps:  m.down + m.up,
		Interface: strings.Join(m.names, ","),
		Count:     len(m.names),
	})
}

// human scales bytes per second into the configured unit: one decimal
// below 10, none above, so the width stays put
func human(bps float64, o *Options) string {
	sys := units.IEC
	if o.UseSI {
		sys = units.SI
	}
	v := bps
	if o.Bits {
		v *= 8
	}
	u := o.Scale.Unit
	if o.Scale.Dynamic || u.Name == "" {
		u = units.Choose(uint64(v), sys)
	}
	name := u.Name
	if o.Bits {
		name = units.BitName(u)
	}
	x := v / u.Div
	prec := 0
	if x < 10 && u.Div > 1 {
		prec = 1
	}
	return strconv.FormatFloat(x, 'f', prec, 64) + name
}
