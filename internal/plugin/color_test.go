// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

// paletteHost is a kitty that answers when it feels like it.
type paletteHost struct {
	fxHost
	mu  sync.Mutex
	rgb map[vaxis.Color]vaxis.Color
}

func (h *paletteHost) RGB(c vaxis.Color) (vaxis.Color, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	v, ok := h.rgb[c]
	return v, ok
}

func (h *paletteHost) set(c vaxis.Color, rgb uint32) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.rgb = map[vaxis.Color]vaxis.Color{c: vaxis.HexColor(rgb)}
}

func TestColorOptionsAreRGB(t *testing.T) {
	m, err := Load(write(t, `
name: demo
command: ./run.sh
protocol: 1
options: { tint: { type: color } }
`, listen))
	if err != nil {
		t.Fatal(err)
	}
	red := vaxis.IndexColor(9)
	opts := m.optionsFunc()()
	reflect.ValueOf(opts).Elem().Field(0).Set(reflect.ValueOf(module.Color(red)))

	host := &paletteHost{}
	i := &instance{man: m, pool: testPool(t)}
	time.AfterFunc(100*time.Millisecond, func() { host.set(red, 0xab0102) })
	if err := i.Init(module.NewCtxCore(host, opts)); err != nil {
		t.Fatal(err)
	}
	sent := func(n int, want string) func() bool {
		return func() bool {
			got := heard(m, "init")
			return len(got) == n && got[n-1]["options"].(map[string]any)["tint"] == want
		}
	}
	until(t, "the late answer", sent(1, "#ab0102"))
	if i.recolored() {
		t.Error("recolored without a change")
	}

	host.set(0, 0) // forgotten, being asked again
	if i.recolored() {
		t.Error("recolored without an answer")
	}
	host.set(red, 0x00ff00)
	if !i.recolored() {
		t.Fatal("missed the new palette")
	}
	i.reconfigure()
	until(t, "a restart with the new color", sent(2, "#00ff00"))
	if i.recolored() {
		t.Error("still recolored")
	}
}

func TestSilentKittyGetsStockColors(t *testing.T) {
	i := &instance{ctx: module.NewCtxCore(&paletteHost{}, nil)}
	start := time.Now()
	for range 2 {
		if got, want := i.rgb(vaxis.IndexColor(1)), vaxis.HexColor(0xcc0403); got != want {
			t.Errorf("got %v, want %v", got, want)
		}
	}
	if d := time.Since(start); d > 2*colorWait {
		t.Errorf("waited twice: %v", d)
	}
}
