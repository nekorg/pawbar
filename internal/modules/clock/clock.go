// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package clock

import (
	"slices"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

type clockModule struct {
	ctx    *module.Ctx[Options]
	now    time.Time
	ticker *module.Ticker

	// the tooltip follows its own format, whatever the bar does
	tip       time.Time
	tipTicker *module.Ticker
}

// tipIdle is the tooltip's tick while nobody can see it
const tipIdle = 24 * time.Hour

func (m *clockModule) Init(ctx *module.Ctx[Options]) error {
	m.ctx = ctx
	m.now = time.Now()
	m.tip = m.now
	m.ticker = module.NewAlignedTicker(m.effectiveTick(ctx))
	module.On(ctx, m.ticker.Source(), func(t time.Time) { m.now, m.tip = t, t })
	m.tipTicker = module.NewAlignedTicker(m.tipTick(ctx))
	module.On(ctx, m.tipTicker.Source(), func(t time.Time) { m.tip = t })
	return nil
}

func (m *clockModule) calendar(a module.VerbArgs) error {
	return m.ctx.Menus().Open(a.Anchor(), calendarSpec())
}

// OnState retunes the ticker: a state flip can swap the format, and with
// auto_tick the tick interval follows the displayed granularity.
func (m *clockModule) OnState(ctx *module.Ctx[Options]) {
	m.now = time.Now()
	m.tip = m.now
	m.ticker.Set(m.effectiveTick(ctx))
	m.tipTicker.Set(m.tipTick(ctx))
}

func (m *clockModule) tipTick(ctx *module.Ctx[Options]) time.Duration {
	return tipInterval(ctx.ActiveBlock().Tooltip, slices.Contains(ctx.States(), "hover"))
}

func tipInterval(tip *module.TooltipSpec, hovered bool) time.Duration {
	if !hovered || tip == nil || tip.Clear || tip.Format == nil {
		return tipIdle
	}
	if g := tip.Format.TimeGranularity(); g > 0 {
		return g
	}
	return time.Minute
}

func (m *clockModule) effectiveTick(ctx *module.Ctx[Options]) time.Duration {
	opts := ctx.Options()
	if !opts.AutoTick {
		if d := opts.Tick.Go(); d > 0 {
			return d
		}
		return time.Second
	}
	if f := ctx.ActiveBlock().Format; f != nil {
		if g := f.TimeGranularity(); g > 0 {
			return g
		}
	}
	return time.Second
}

func (m *clockModule) Render(w *module.Writer[data]) {
	w.Text(data{Time: m.now}, module.TooltipData(data{Time: m.tip}))
}
