// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package volume

import (
	"math"
	"strings"

	"github.com/nekorg/pawbar/pkg/menus/menu"
	"github.com/nekorg/pawbar/pkg/module/fx"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/menus/sink"
	"github.com/nekorg/pawbar/internal/services/pulse"
	"github.com/nekorg/pawbar/internal/utils"
	"github.com/nekorg/pawbar/pkg/module"
)

type volumeModule struct {
	ctx *module.Ctx[Options]
	svc *pulse.PulseService

	opts      *Options
	st        pulse.State
	meter     *fx.MeterEffect
	lastLevel float64
	// connected is whether the last state was from a live server
	connected bool
}

func (m *volumeModule) Init(ctx *module.Ctx[Options]) error {
	m.ctx = ctx
	m.opts = ctx.Options()
	m.meter = fx.Meter(ctx)
	m.lastLevel = -1
	svc, err := pulse.Use(ctx)
	if err != nil {
		return err
	}
	m.svc = svc

	module.On(ctx, svc.Sinks(), func(st pulse.State) { m.apply(ctx, st) })
	return nil
}

// every verb only queues work; the service owns the socket, so none of
// these can block the bar on a server that stopped answering.

func (m *volumeModule) toggleMute(module.VerbArgs) error {
	s, _ := m.st.DefaultSink()
	return m.svc.SetMute(!s.Muted)
}

func (m *volumeModule) volumeUp(a module.VerbArgs) error {
	return m.svc.AdjustVolume(m.step() * a.StepCount())
}

func (m *volumeModule) volumeDown(a module.VerbArgs) error {
	return m.svc.AdjustVolume(-m.step() * a.StepCount())
}

func (m *volumeModule) sinkMenu(a module.VerbArgs) error {
	// options are only readable here, on the module goroutine.
	only := m.opts.AvailableOnly
	at := a.Anchor()
	m.ctx.Go(func() { liveSinkMenu(m.ctx, at, m.svc, only) })
	return nil
}

func (m *volumeModule) apply(ctx *module.Ctx[Options], st pulse.State) {
	m.st = st
	s, _ := st.DefaultSink()
	muted.Set(ctx, s.Muted)
	disconnected.Set(ctx, !st.Connected)
	level := 0.0
	if st.Connected && !s.Muted {
		level = min(max(s.Volume/100, 0), 1)
	}
	if level != m.lastLevel {
		// the first level after start or a reconnect is no change
		if m.lastLevel >= 0 && m.connected && st.Connected {
			m.meter.Trigger()
		}
		m.lastLevel = level
		m.meter.SetLevel(level)
	}
	m.connected = st.Connected
}

// OnState refreshes the cached options: state flips may re-resolve them.
func (m *volumeModule) OnState(ctx *module.Ctx[Options]) {
	m.opts = ctx.Options()
}

func (m *volumeModule) step() float64 { return float64(m.opts.Step.Go()) }

// liveSinkMenu keeps the menu in step with the server for as long as it
// is open: volumes move, devices come and go, a monitor gets plugged in.
// It runs off the module goroutine, so it takes the service directly
// rather than reading module state.
func liveSinkMenu(ctx *module.Ctx[Options], at menu.Anchor, svc *pulse.PulseService, only bool) {
	set := svc.SetDefaultSink
	items := sink.Items(svc.State(), only, set)

	h, err := ctx.Menus().OpenListH(at, &menu.List{Items: items})
	if err != nil {
		logging.Log.Error().Msgf("volume: opening sink menu: %v", err)
		return
	}
	if h == nil {
		return // the click toggled an open menu closed
	}

	l := svc.IssueListener()
	defer svc.RemoveListener(l)

	shown := itemSig(items)
	for {
		select {
		case <-h.Done():
			return
		case st := <-l:
			next := sink.Items(st, only, set)
			// most snapshots change nothing the menu shows; resending
			// them would respawn ids and resize the panel for nothing.
			if sig := itemSig(next); sig != shown {
				shown = sig
				h.Update(next)
			}
		}
	}
}

func itemSig(items []menu.Item) string {
	var b strings.Builder
	for _, it := range items {
		b.WriteString(it.Label)
		if it.Checked {
			b.WriteByte(1)
		}
		b.WriteByte(0)
	}
	return b.String()
}

func (m *volumeModule) Render(w *module.Writer[data]) {
	s, _ := m.st.DefaultSink()
	vol := int(math.Round(s.Volume))
	w.Text(data{Icon: m.icon(vol), Vol: vol, Sink: s.Label}, module.Use(m.meter))
}

func (m *volumeModule) icon(vol int) string {
	icons := m.opts.Icons
	if len(icons) == 0 {
		return ""
	}
	return icons[utils.Clamp(vol*len(icons)/100, 0, len(icons)-1)]
}
