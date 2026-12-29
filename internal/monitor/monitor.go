// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package monitor answers "which output is this bar on?".
//
// The answer is declared, never inferred: pawbar pins every panel to an
// output with kitty's output-name and hands the bar a [Tracker] for the
// same name.
package monitor

import (
	"slices"
	"sync"
	"time"

	"github.com/codelif/outputs"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/module"
)

// cacheTTL bounds how stale the monitor list can be. Geometry only changes
// on hotplug or a mode switch, and Invalidate covers the changes a bar
// observes itself.
const cacheTTL = 3 * time.Second

// the list is the same for every bar, so one query serves them all
var cache struct {
	mu     sync.Mutex
	list   []outputs.Monitor
	ok     bool
	when   time.Time
	warned bool
}

// Invalidate drops the cached monitor list. A bar calls this when its panel
// is resized, which is how a scale or mode change announces itself.
func Invalidate() {
	cache.mu.Lock()
	cache.when = time.Time{}
	cache.mu.Unlock()
}

// List returns the connected monitors, cached for a few seconds. A failed
// query returns the last good list.
func List() ([]outputs.Monitor, bool) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.ok && time.Since(cache.when) < cacheTTL {
		return cache.list, true
	}
	list, err := outputs.GetMonitors()
	if err != nil || len(list) == 0 {
		if !cache.warned {
			cache.warned = true
			logging.Log.Warn().Msgf("monitor: query failed (%v); geometry unknown", err)
		}
		return cache.list, cache.ok
	}
	cache.list, cache.ok, cache.when = list, true, time.Now()
	return list, true
}

// Tracker follows one bar's monitor.
type Tracker struct {
	name   string
	mu     sync.Mutex
	warned bool
}

// New tracks the output called name; "" is the unpinned fallback bar.
func New(name string) *Tracker { return &Tracker{name: name} }

// Name is the output the bar was pinned to, "" when it was not.
func (t *Tracker) Name() string {
	if t == nil {
		return ""
	}
	return t.name
}

// Info returns the bar's monitor. Without a pinned output, or when the
// pinned one is gone, it falls back to the primary monitor, the best guess
// there is.
func (t *Tracker) Info() (outputs.Monitor, bool) {
	list, ok := List()
	if !ok || len(list) == 0 {
		return outputs.Monitor{}, false
	}
	name := t.Name()
	if name != "" {
		if i := slices.IndexFunc(list, func(m outputs.Monitor) bool { return m.Name == name }); i >= 0 {
			return list[i], true
		}
		t.mu.Lock()
		if !t.warned {
			t.warned = true
			logging.Log.Warn().Msgf("monitor: %s is not connected; falling back to the primary monitor", name)
		}
		t.mu.Unlock()
	}
	return Primary(list), true
}

// Scale returns the bar's monitor scale, or 2 when the monitor is unknown,
// the historical assumption.
func (t *Tracker) Scale() float64 {
	if m, ok := t.Info(); ok && m.Scale > 0 {
		return m.Scale
	}
	return 2.0
}

// Logical converts physical pixel coordinates to logical ones.
func (t *Tracker) Logical(x, y int) (int, int) {
	f := t.Scale()
	return int(float64(x) / f), int(float64(y) / f)
}

// Module is the bar's monitor as modules see it.
func (t *Tracker) Module() module.Monitor {
	m, ok := t.Info()
	if !ok {
		return module.Monitor{Name: t.Name(), Scale: 2}
	}
	return module.Monitor{
		Name:        t.Name(),
		Description: m.Description,
		X:           m.X,
		Y:           m.Y,
		Width:       m.ScaledWidth,
		Height:      m.ScaledHeight,
		PixelWidth:  m.Width,
		PixelHeight: m.Height,
		Scale:       m.Scale,
		Primary:     m.IsPrimary,
	}
}

// Primary picks the primary monitor out of list, or its first.
func Primary(list []outputs.Monitor) outputs.Monitor {
	for _, m := range list {
		if m.IsPrimary {
			return m
		}
	}
	return list[0]
}
