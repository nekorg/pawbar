// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package backlight

import (
	"errors"
	"fmt"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/module"
)

// The kernel backlight class: internal panels.

// writer is one way to set the brightness.
type writer struct {
	name string
	fn   func(raw int) error
}

type sysfsBackend struct {
	dev sysfsDevice
	now int

	// writer is the write path that worked last time. The first write
	// discovers it; every one after that is a single call.
	writer   func(raw int) error
	onChange func()
}

func newSysfsBackend(d sysfsDevice) *sysfsBackend { return &sysfsBackend{dev: d} }

func (b *sysfsBackend) Name() string { return "sysfs" }

func (b *sysfsBackend) Raw() (now, max int) { return b.now, b.dev.Max }

func (b *sysfsBackend) Pct() int {
	if b.dev.Max == 0 {
		return 0
	}
	return (b.now*100 + b.dev.Max/2) / b.dev.Max
}

func (b *sysfsBackend) Start(ctx *module.Ctx[Options]) error {
	b.read(ctx)
	b.follow(ctx)
	return nil
}

func (b *sysfsBackend) Stop() {}

func (b *sysfsBackend) Set(pct int) error {
	raw := (pct*b.dev.Max + 50) / 100
	if raw < 0 {
		raw = 0
	}
	if raw > b.dev.Max {
		raw = b.dev.Max
	}

	if b.writer != nil {
		if err := b.writer(raw); err != nil {
			return err
		}
		b.now = raw
		return nil
	}

	var errs []error
	for _, w := range b.writers() {
		if err := w.fn(raw); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", w.name, err))
			continue
		}
		logging.Log.Debug().Msgf("backlight: writing brightness via %s", w.name)
		b.writer = w.fn
		b.now = raw
		return nil
	}
	return fmt.Errorf("no way to set brightness: %w", errors.Join(errs...))
}

func (b *sysfsBackend) read(ctx *module.Ctx[Options]) {
	now, err := b.brightness()
	if err != nil {
		ctx.Log("read brightness: %v", err)
		return
	}
	b.now = now
	if b.onChange != nil {
		b.onChange()
	}
}
