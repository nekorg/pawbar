// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cpu

import (
	"time"

	"github.com/nekorg/pawbar/internal/module"
	"github.com/shirou/gopsutil/v3/cpu"
)

type cpuModule struct {
	opts   *Options
	ticker *module.Ticker

	usage          int
	warn, critical hold
}

func (m *cpuModule) Init(ctx *module.Ctx[Options]) error {
	m.opts = ctx.Options()
	m.ticker = module.NewTicker(m.opts.Tick.Go())
	m.sample(ctx)
	module.On(ctx, m.ticker.Source(), func(time.Time) { m.sample(ctx) })
	return nil
}

func (m *cpuModule) OnState(ctx *module.Ctx[Options]) {
	m.opts = ctx.Options()
	m.ticker.Set(m.opts.Tick.Go())
}

func (m *cpuModule) sample(ctx *module.Ctx[Options]) {
	percent, err := cpu.Percent(0, false)
	if err != nil || len(percent) == 0 {
		return
	}
	m.usage = int(percent[0])

	m.applyStates(ctx, time.Now())
}

func (m *cpuModule) applyStates(ctx module.Context, now time.Time) {
	crit := m.critical.set(m.usage >= m.opts.CriticalAt.Go(), now, m.opts.For.Go())
	warn.Set(ctx, m.warn.set(m.usage >= m.opts.WarnAt.Go(), now, m.opts.For.Go()) && !crit)
	critical.Set(ctx, crit)
}

// hold is when something started being true, zero while it isn't.
type hold time.Time

// set says whether on has been true for at least d.
func (h *hold) set(on bool, now time.Time, d time.Duration) bool {
	if !on {
		*h = hold{}
		return false
	}
	if time.Time(*h).IsZero() {
		*h = hold(now)
	}
	return now.Sub(time.Time(*h)) >= d
}

func (m *cpuModule) Render(w *module.Writer[data]) {
	w.Text(data{Percent: m.usage})
}
