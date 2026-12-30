// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package battery

import (
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/services/uevent"
)

// sysfsTick is how often the kernel is asked. it announces the charger, but
// not every percent.
const sysfsTick = 30 * time.Second

type batteryModule struct {
	ctx    *module.Ctx[Options]
	conn   *dbus.Conn
	device UPowerDevice
}

func (m *batteryModule) Init(ctx *module.Ctx[Options]) error {
	m.ctx = ctx

	backend := ctx.Options().Backend
	if backend == BackendSysfs {
		return m.startSysfs(ctx)
	}
	err := m.startUPower(ctx)
	if err == nil || backend == BackendUPower {
		return err
	}
	if serr := m.startSysfs(ctx); serr != nil {
		return fmt.Errorf("upower: %w; sysfs: %w", err, serr)
	}
	ctx.Log("no battery from upower (%v), reading sysfs", err)
	return nil
}

func (m *batteryModule) startSysfs(ctx *module.Ctx[Options]) error {
	dev, err := readSysfs()
	if err != nil {
		return err
	}
	m.device = dev
	m.applyStates(ctx)

	read := func() {
		dev, err := readSysfs()
		if err != nil {
			ctx.Log("%v", err)
			return
		}
		m.device = dev
		m.applyStates(ctx)
	}
	module.On(ctx, uevent.Source("power_supply"), func(struct{}) { read() })
	module.On(ctx, module.Tick(sysfsTick), func(time.Time) { read() })
	return nil
}

func (m *batteryModule) startUPower(ctx *module.Ctx[Options]) error {
	conn, ch, err := ConnectUPower()
	if err != nil {
		return err
	}
	m.conn = conn
	m.device, err = GetDisplayDevice(conn)
	if err != nil {
		ctx.Log("display device query: %v", err)
	}
	m.applyStates(ctx)

	// The battery moved while the machine was asleep and UPower's signal
	// for it was never delivered, so re-read the device on resume.
	wake := func() {
		if dev, err := GetDisplayDevice(m.conn); err == nil {
			m.device = dev
		}
		m.applyStates(ctx)
	}
	module.On(ctx, module.ChanWake(ch, wake), func(sig *dbus.Signal) {
		HandleSignal(sig, &m.device)
		m.applyStates(ctx)
	})
	return nil
}

func (m *batteryModule) Stop(*module.Ctx[Options]) {
	if m.conn != nil {
		_ = m.conn.Close()
	}
}

func (m *batteryModule) applyStates(ctx *module.Ctx[Options]) {
	pct := int(m.device.Percentage)
	opts := ctx.Options()
	charging.Set(ctx, m.device.State == StateCharging)
	charged.Set(ctx, m.device.State == StateFullyCharged)
	critical.Set(ctx, pct <= opts.CriticalAt.Go())
	warn.Set(ctx, pct <= opts.WarnAt.Go() && pct > opts.CriticalAt.Go())
}

func (m *batteryModule) Render(w *module.Writer[data]) {
	pct := int(m.device.Percentage)
	var eta int
	switch m.device.State {
	case StateFullyCharged:
	case StateCharging:
		eta = int(m.device.TimeToFull)
	default:
		eta = int(m.device.TimeToEmpty)
	}

	w.Text(data{Icon: pickIcon(m.ctx.Options().Icons, pct), Percent: pct, Hours: eta / 3600, Minutes: (eta / 60) % 60})
}

func pickIcon(icons []string, pct int) string {
	if len(icons) == 0 {
		return ""
	}
	return icons[max(0, min(pct*len(icons)/100, len(icons)-1))]
}
