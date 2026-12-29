// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package disk

import (
	"math"
	"time"

	"github.com/nekorg/pawbar/internal/module"
	"github.com/shirou/gopsutil/v3/disk"
)

type diskModule struct {
	opts   *Options
	ticker *module.Ticker

	used, free, total uint64
	percent           int
}

func (m *diskModule) Init(ctx *module.Ctx[Options]) error {
	m.opts = ctx.Options()
	m.ticker = module.NewTicker(m.opts.Tick.Go())
	m.sample(ctx)
	module.On(ctx, m.ticker.Source(), func(time.Time) { m.sample(ctx) })
	return nil
}

func (m *diskModule) OnState(ctx *module.Ctx[Options]) {
	m.opts = ctx.Options()
	m.ticker.Set(m.opts.Tick.Go())
}

func (m *diskModule) sample(ctx *module.Ctx[Options]) {
	du, err := disk.Usage(m.opts.Path)
	if err != nil {
		ctx.Log("usage %s: %v", m.opts.Path, err)
		return
	}
	m.used, m.free, m.total = du.Used, du.Free, du.Total
	// df's number, blocks reserved for root count neither as used nor free
	m.percent = int(du.UsedPercent)
	warn.Set(ctx, m.percent >= m.opts.WarnAt.Go() && m.percent < m.opts.CriticalAt.Go())
	critical.Set(ctx, m.percent >= m.opts.CriticalAt.Go())
}

func (m *diskModule) Render(w *module.Writer[data]) {
	system := module.IEC
	if m.opts.UseSI {
		system = module.SI
	}
	unit := m.opts.Scale.Unit
	if m.opts.Scale.Dynamic || unit.Name == "" {
		unit = module.ChooseUnit(m.total, system)
	}
	w.Text(data{
		Used:        round2(unit.Of(m.used)),
		Free:        round2(unit.Of(m.free)),
		Total:       round2(unit.Of(m.total)),
		Percent:     m.percent,
		FreePercent: 100 - m.percent,
		Unit:        unit.Name,
	})
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
