// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package ram

import (
	"math"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

type memStat struct {
	Total     uint64
	Available uint64
	Used      uint64
}

type ramModule struct {
	opts   *Options
	ticker *module.Ticker
	stat   memStat
}

func (m *ramModule) Init(ctx *module.Ctx[Options]) error {
	m.opts = ctx.Options()
	m.ticker = module.NewTicker(m.opts.Tick.Go())
	m.sample(ctx)
	module.On(ctx, m.ticker.Source(), func(time.Time) { m.sample(ctx) })
	return nil
}

func (m *ramModule) OnState(ctx *module.Ctx[Options]) {
	m.opts = ctx.Options()
	m.ticker.Set(m.opts.Tick.Go())
}

func (m *ramModule) sample(ctx *module.Ctx[Options]) {
	stat, err := readMemory()
	if err != nil {
		ctx.Log("reading memory: %v", err)
		return
	}
	m.stat = stat
	pct := usedPct(stat.Used, stat.Total)
	warn.Set(ctx, pct >= m.opts.WarnAt.Go() && pct < m.opts.CriticalAt.Go())
	critical.Set(ctx, pct >= m.opts.CriticalAt.Go())
}

func usedPct(used, total uint64) int {
	if total == 0 {
		return 0
	}
	return int(float64(used) * 100 / float64(total))
}

func (m *ramModule) Render(w *module.Writer[data]) {
	system := module.IEC
	if m.opts.UseSI {
		system = module.SI
	}
	unit := m.opts.Scale.Unit
	if m.opts.Scale.Dynamic || unit.Name == "" {
		unit = module.ChooseUnit(m.stat.Total, system)
	}
	pct := usedPct(m.stat.Used, m.stat.Total)
	w.Text(data{
		Used:        round2(unit.Of(m.stat.Used)),
		Free:        round2(unit.Of(m.stat.Available)),
		Total:       round2(unit.Of(m.stat.Total)),
		Percent:     pct,
		FreePercent: 100 - pct,
		Unit:        unit.Name,
	})
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
