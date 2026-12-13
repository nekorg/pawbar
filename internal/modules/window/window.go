// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package window

import (
	"fmt"
	"os"

	"github.com/nekorg/pawbar/internal/services/hypr"
	"github.com/nekorg/pawbar/internal/services/i3"
	"github.com/nekorg/pawbar/pkg/module"
)

type Window struct {
	Title string
	Class string
}

type backend interface {
	Window() Window
	Events() <-chan struct{}
	Close()
}

// Monitor selection values for the `monitor` option.
const (
	monitorSelf    = "self"
	monitorFocused = "focused"
)

type windowModule struct {
	b   backend
	win Window
}

func (m *windowModule) Init(ctx *module.Ctx[Options]) error {
	// the backend is wired to one monitor for its lifetime; a bar that
	// moved to another output is a new bar anyway
	self := ctx.Monitor().Name
	if ctx.Options().Monitor == monitorFocused {
		self = ""
	}
	if err := m.selectBackend(ctx, self); err != nil {
		return err
	}
	m.win = m.b.Window()

	module.On(ctx, m.source(), func(w Window) { m.win = w })
	return nil
}

func (m *windowModule) source() module.Source[Window] {
	return module.NewSource(func(emit func(Window)) (module.Conn, error) {
		sig := m.b.Events()
		done := make(chan struct{})
		go func() {
			for {
				select {
				case <-sig:
					emit(m.b.Window())
				case <-done:
					return
				}
			}
		}()
		return module.ConnFuncs{
			StopFn: func() { close(done) },
			WakeFn: func() { emit(m.b.Window()) },
		}, nil
	})
}

// selectBackend picks the compositor backend. self is the output the
// module follows, "" for whichever monitor has focus.
func (m *windowModule) selectBackend(ctx module.Context, self string) error {
	switch {
	case os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "":
		svc, err := hypr.Use(ctx)
		if err != nil {
			return fmt.Errorf("hypr service: %w", err)
		}
		m.b = newHyprBackend(svc, self)

	case os.Getenv("I3SOCK") != "" || os.Getenv("SWAYSOCK") != "":
		svc, err := i3.Use(ctx)
		if err != nil {
			return fmt.Errorf("i3 service: %w", err)
		}
		m.b = newI3Backend(svc, self)

	default:
		return fmt.Errorf("no window backend for current environment")
	}
	return nil
}

func (m *windowModule) Stop(*module.Ctx[Options]) {
	if m.b != nil {
		m.b.Close()
	}
}

func (m *windowModule) Render(w *module.Writer[data]) {
	d := data{Title: m.win.Title, Class: m.win.Class}
	if m.win.Class != "" {
		w.Text(d, module.States(classChip.Name))
	}
	if m.win.Title != "" && m.win.Class != "" {
		w.Raw(" ")
		w.Text(d)
	}
}
