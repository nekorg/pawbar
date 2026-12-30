// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package wifi

import (
	"errors"
	"fmt"
	"path"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

type wifiModule struct {
	opts *Options

	src *source
	// shown has no id without an adapter
	shown    adapter
	strength int

	ticker *module.Ticker
}

func (m *wifiModule) Init(ctx *module.Ctx[Options]) error {
	m.opts = ctx.Options()
	if m.opts.Interface == "" {
		return errors.New("interface is empty: use auto, a name or a glob")
	}
	if _, err := path.Match(m.opts.Interface, ""); err != nil {
		return fmt.Errorf("interface %q: %w", m.opts.Interface, err)
	}

	src, err := open()
	if err != nil {
		return err
	}
	m.src = src

	if err := m.refreshConnection(); err != nil {
		return err
	}
	m.refreshStrength(ctx)

	// The link may have come up, gone down or moved network while asleep.
	wake := func() {
		if err := m.refreshConnection(); err != nil {
			ctx.Log("resync after resume: %v", err)
		}
		m.refreshStrength(ctx)
	}
	module.On(ctx, module.ChanWake(src.events, wake), func(ev event) {
		if relevant(ev) {
			_ = m.refreshConnection()
			m.refreshStrength(ctx)
		}
	})

	m.ticker = module.NewTicker(m.opts.Tick.Go())
	module.On(ctx, m.ticker.Source(), func(time.Time) { m.refreshStrength(ctx) })
	return nil
}

func (m *wifiModule) OnState(ctx *module.Ctx[Options]) {
	prev := m.opts.Interface
	m.opts = ctx.Options()
	m.ticker.Set(m.opts.Tick.Go())
	if m.opts.Interface != prev {
		if err := m.refreshConnection(); err != nil {
			ctx.Log("%v", err)
		}
		m.refreshStrength(ctx)
	}
}

func (m *wifiModule) Stop(ctx *module.Ctx[Options]) {
	if m.src != nil {
		m.src.close()
	}
}

type adapter struct {
	id    string
	iface string
	ssid  string // "" while disconnected
	// signal reads the strength in percent
	signal func() (int, error)
}

// pick chooses the adapter to show: the one shown before while it is
// connected, else the first connected one, else the first.
func pick(list []adapter, want, shown string) adapter {
	var first, connected adapter
	for _, a := range list {
		if ok, _ := path.Match(want, a.iface); !ok && want != "auto" {
			continue
		}
		if a.ssid != "" && a.id == shown {
			return a
		}
		if first.id == "" {
			first = a
		}
		if a.ssid != "" && connected.id == "" {
			connected = a
		}
	}
	if connected.id != "" {
		return connected
	}
	return first
}

func (m *wifiModule) refreshConnection() error {
	list, err := m.src.adapters()
	if err != nil {
		return err
	}
	m.shown = pick(list, m.opts.Interface, m.shown.id)
	return nil
}

func (m *wifiModule) refreshStrength(ctx *module.Ctx[Options]) {
	connected := m.shown.ssid != ""
	disconnected.Set(ctx, !connected)
	if !connected {
		m.strength = 0
		return
	}
	if s, err := m.shown.signal(); err == nil {
		m.strength = s
	}
}

func (m *wifiModule) Render(w *module.Writer[data]) {
	icon := ""
	if len(m.opts.Icons) > 0 {
		idx := max(0, min(m.strength*len(m.opts.Icons)/100, len(m.opts.Icons)-1))
		icon = m.opts.Icons[idx]
	}
	w.Text(data{Icon: icon, SSID: m.shown.ssid, Interface: m.shown.iface, Percent: m.strength})
}
