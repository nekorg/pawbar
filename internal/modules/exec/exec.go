// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package exec

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

const (
	backoffMin = time.Second
	backoffMax = 30 * time.Second
)

type execModule struct {
	ctx  *module.Ctx[Options]
	root context.Context

	events chan event
	kick   chan struct{}

	ticker  *module.Ticker
	tickSub *module.Subscription

	gen     int
	running bool
	cancel  context.CancelFunc
	backoff time.Duration
	retry   *time.Timer

	data module.P
}

func (m *execModule) Init(ctx *module.Ctx[Options]) error {
	m.ctx = ctx
	root, cancel := context.WithCancel(context.Background())
	m.root = root
	m.events = make(chan event, 16)
	m.kick = make(chan struct{}, 1)
	ctx.OnTeardown(func() {
		cancel()
		if m.retry != nil {
			m.retry.Stop()
		}
	})
	m.data = module.P{"output": "", "tooltip": ""}
	empty.Set(ctx, true)

	module.On(ctx, module.Chan(m.events), m.handle)
	module.On(ctx, module.ChanWake(m.kick, m.poke), func(struct{}) { m.start() })
	m.syncTicker()
	m.start()
	return nil
}

func (m *execModule) OnState(ctx *module.Ctx[Options]) { m.syncTicker() }

// syncTicker keeps a ticker only while an interval command wants one
func (m *execModule) syncTicker() {
	o := m.ctx.Options()
	d := o.Tick.Go()
	if o.Continuous || d <= 0 {
		if m.tickSub != nil {
			m.tickSub.Close()
			m.tickSub, m.ticker = nil, nil
		}
		return
	}
	if m.ticker != nil {
		m.ticker.Set(d)
		return
	}
	m.ticker = module.NewTicker(d)
	m.tickSub = module.On(m.ctx, m.ticker.Source(), func(time.Time) { m.start() })
}

// poke runs off the module goroutine (resume), so it only signals
func (m *execModule) poke() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

func (m *execModule) refresh(module.VerbArgs) error {
	if m.running && m.ctx.Options().Continuous {
		m.cancel()
		m.running = false
	}
	m.start()
	return nil
}

// start runs the command unless a run is already going
func (m *execModule) start() {
	if m.running || m.root.Err() != nil {
		return
	}
	o := m.ctx.Options()
	m.gen++
	gen := m.gen
	ctx, cancel := context.WithCancel(m.root)
	if !o.Continuous && o.Timeout > 0 {
		ctx, cancel = context.WithTimeout(m.root, o.Timeout.Go())
	}
	m.running, m.cancel = true, cancel
	argv, stream := []string(o.Command), o.Continuous
	emit := func(ev event) {
		ev.gen = gen
		select {
		case m.events <- ev:
		case <-m.root.Done():
		}
	}
	logf := m.ctx.Log
	m.ctx.Go(func() {
		defer cancel()
		run(ctx, argv, stream, emit, logf)
	})
}

func (m *execModule) handle(ev event) {
	if ev.gen != m.gen {
		return
	}
	ctx := m.ctx
	o := ctx.Options()
	if ev.hasLine {
		m.setOutput(ev.line, o.JSON)
		if o.Continuous {
			failed.Set(ctx, false)
		}
	}
	if !ev.done {
		return
	}
	m.running, m.cancel = false, nil
	if ev.err != nil {
		ctx.Log("%v", ev.err)
	} else if ev.code != 0 {
		ctx.Log("exited %d", ev.code)
	}
	failed.Set(ctx, ev.code != 0 || ev.err != nil)
	if !o.Continuous {
		return
	}
	if ev.lived >= backoffMax {
		m.backoff = 0
	}
	m.backoff = min(max(2*m.backoff, backoffMin), backoffMax)
	if m.retry != nil {
		m.retry.Stop()
	}
	m.retry = time.AfterFunc(m.backoff, m.poke)
}

// waybar's keys default so a format can name them whether or not a line
// carries them
var jsonDefaults = module.P{"text": "", "alt": "", "tooltip": "", "class": "", "percentage": 0}

func (m *execModule) setOutput(line string, isJSON bool) {
	if !isJSON {
		m.data = module.P{"output": line, "tooltip": ""}
		empty.Set(m.ctx, line == "")
		return
	}
	d, err := parseJSON(line)
	if err != nil {
		m.ctx.Log("%v", err)
		failed.Set(m.ctx, true)
		return
	}
	m.data = d
	empty.Set(m.ctx, d["output"] == "")
}

// parseJSON turns a line into placeholders, {output} being its text
func parseJSON(line string) (module.P, error) {
	var fields map[string]any
	if line != "" {
		if err := json.Unmarshal([]byte(line), &fields); err != nil {
			return nil, fmt.Errorf("not a json object: %.120s", line)
		}
	}
	d := make(module.P, len(fields)+len(jsonDefaults)+1)
	maps.Copy(d, jsonDefaults)
	maps.Copy(d, fields)
	text, ok := d["text"].(string)
	if !ok && d["text"] != nil {
		text = fmt.Sprint(d["text"])
	}
	d["output"] = text
	return d, nil
}

func (m *execModule) Render(w *module.Writer[module.P]) { w.Text(m.data) }
