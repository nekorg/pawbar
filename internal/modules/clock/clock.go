// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package clock

import (
	"time"

	"github.com/nekorg/pawbar/internal/menus/calendar"
	"github.com/nekorg/pawbar/pkg/module"
)

type clockModule struct {
	ctx    *module.Ctx[Options]
	now    time.Time
	ticker *module.Ticker
}

func (m *clockModule) Init(ctx *module.Ctx[Options]) error {
	m.ctx = ctx
	m.now = time.Now()
	m.ticker = module.NewAlignedTicker(m.effectiveTick(ctx))
	module.On(ctx, m.ticker.Source(), func(t time.Time) { m.now = t })
	return nil
}

func (m *clockModule) calendar(a module.VerbArgs) error {
	return m.ctx.Menus().Open(a.Anchor(), calendar.Spec())
}

// OnState retunes the ticker: a state flip can swap the format, and with
// auto_tick the tick interval follows the displayed granularity.
func (m *clockModule) OnState(ctx *module.Ctx[Options]) {
	m.now = time.Now()
	m.ticker.Set(m.effectiveTick(ctx))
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
	w.Text(data{Time: m.now})
}
