// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"fmt"
	"slices"
	"time"

	"github.com/nekorg/pawbar/internal/effects"
)

// Effect is a module's handle on a shader effect: values it keeps between
// renders, drawn over the segments Use marks.
//
//	glow := ctx.Effect("pulse")         // in Init
//	glow.Set("speed", 2)                // in any hook
//	w.Text(p, module.Use(glow))         // in Render
//
// When shader effects are off, or the effect failed its check, the handle
// does nothing. Asking for an effect nobody wrote, or for a parameter it
// does not declare, puts the module in its error state.
//
// Out of process modules make the same calls as data (see EffectMsg and
// EffectTable); id is the plugin's own positive integer name for the handle:
//
//	ctx.Effect("pulse")       {"effect": {"id": 1, "use": "pulse"}}
//	fx.Set("speed", 2)        {"effect": {"id": 1, "set": {"speed": [2]}}}
//	fx.SetColor("tint", c)    {"effect": {"id": 1, "color": {"tint": "#ff8800"}}}
//	fx.Bulk("levels", b)      {"effect": {"id": 1, "bulk": {"levels": "<base64>"}}}
//	fx.Trigger()              {"effect": {"id": 1, "trigger": true}}
//	fx.SetState("level", 1)   {"effect": {"id": 1, "state": {"level": [1]}}}
//	drop handle               {"effect": {"id": 1, "drop": true}}
//	module.Use(fx)            {"text": "...", "effects": [1]}
//
// Fields in one EffectMsg apply in order: drop, use, set, color, bulk, state,
// trigger. A segment takes the handle's values as of the message that carries
// it.
type Effect struct {
	ctx  *CtxCore
	name string
	p    effects.Params
	// the last Trigger; when the handle was made, for effects that are not
	// triggered
	start  time.Time
	warned map[string]bool
}

// effectHost is the part of the runtime effects need. Hosts without it, test
// hosts for one, get handles that do nothing.
type effectHost interface {
	EffectSet() *effects.Set
	Fail(msg string)
}

// Effect returns a handle on the named effect. Call it once, in Init.
func (c *CtxCore) Effect(name string) *Effect {
	fx := &Effect{ctx: c, name: name}
	c.effects = append(c.effects, fx)
	h, ok := c.host.(effectHost)
	if !ok {
		return fx
	}
	set := h.EffectSet()
	if p, ok := set.New(name); ok {
		fx.p = p
		if p.Decl().Trigger == 0 {
			fx.start = time.Now()
		}
		return fx
	}
	if !set.Missing(name) {
		h.Fail(fmt.Sprintf("no effect %q", name))
	}
	return fx
}

// RebindEffects attaches unbound handles created before shaders became ready.
// runner goroutine only.
func (c *CtxCore) RebindEffects() {
	h, ok := c.host.(effectHost)
	if !ok {
		return
	}
	set := h.EffectSet()
	if set == nil {
		return
	}
	for _, fx := range c.effects {
		if fx.p.Decl() != nil {
			continue
		}
		if p, ok := set.New(fx.name); ok {
			fx.p = p
			if p.Decl().Trigger == 0 {
				fx.start = time.Now()
			}
			continue
		}
		if !set.Missing(fx.name) {
			h.Fail(fmt.Sprintf("no effect %q", fx.name))
		}
	}
}

func (fx *Effect) fail(err error) {
	if err == nil {
		return
	}
	if h, ok := fx.ctx.host.(effectHost); ok {
		h.Fail(fmt.Sprintf("effect %s: %v", fx.name, err))
	}
}

// Set changes a number parameter, one value per component; bools take 0
// or 1. Values past the effect's Range are clamped.
func (fx *Effect) Set(param string, v ...float64) {
	if fx.p.Decl() != nil {
		fx.fail(fx.p.Set(param, v...))
	}
}

// SetColor changes a float3 or float4 colour parameter. It stops following
// the theme, if it did. Only rgb colours have a value to give the shader:
// indexed and default ones leave the parameter alone.
func (fx *Effect) SetColor(param string, c Color) {
	if fx.p.Decl() == nil {
		return
	}
	rgb := c.Go().Params()
	if len(rgb) != 3 {
		if !fx.warned[param] {
			if fx.warned == nil {
				fx.warned = map[string]bool{}
			}
			fx.warned[param] = true
			fx.ctx.Log("effect %s: %s needs an rgb colour, not an indexed or default one", fx.name, param)
		}
		return
	}
	fx.fail(fx.p.SetColor(param, float64(rgb[0])/255, float64(rgb[1])/255, float64(rgb[2])/255, 1))
}

// Bulk changes a Bulk parameter. Bytes past its Max are cut off, and when
// the bar runs out of room for them, effects see an empty Bulk for a frame.
func (fx *Effect) Bulk(param string, data []byte) {
	if fx.p.Decl() != nil {
		fx.fail(fx.p.SetBulk(param, data))
	}
}

// SetState sets a field of the effect's State: a [Set] field takes the
// value once, a [Target] field eases toward it. The handle keeps its state
// in the shader for as long as the module lives, every segment it marks
// shares it.
func (fx *Effect) SetState(field string, v ...float64) {
	if fx.p.Decl() != nil {
		if err := fx.p.SetState(field, v...); err != nil {
			fx.fail(err)
			return
		}
		fx.ctx.Refresh()
	}
}

// Trigger starts the effect's run over: a Trigger effect shows for its
// declared time from now, and every effect's c.since resets to now (non-trigger
// effects also reset c.since whenever their slot's HOVER or PRESS bits change).
func (fx *Effect) Trigger() {
	if fx.p.Decl() != nil {
		fx.start = time.Now()
		fx.ctx.Refresh()
	}
}

// EffectHandle is an effect handle: *Effect, or a generated binding from
// package fx.
type EffectHandle interface {
	Handle() *Effect
}

// Handle returns fx itself.
func (fx *Effect) Handle() *Effect { return fx }

// Use draws the effect over the segment, with its values as they are now.
// Several segments in a row with the same effect draw as one stretch.
func Use(h EffectHandle) SegOpt {
	var fx *Effect
	if h != nil {
		fx = h.Handle()
	}
	return func(o *segOpts) {
		if fx != nil && fx.p.Decl() != nil {
			o.effects = append(o.effects, Applied{p: fx.p.Snapshot(), start: fx.start})
		}
	}
}

// Applied is an effect as a segment carries it, its values from when the
// module rendered. Runtime use.
type Applied struct {
	p     effects.Params
	start time.Time
}

// ApplyParams builds an Applied from resolved effect params. Runtime use.
func ApplyParams(p effects.Params, start time.Time) Applied {
	return Applied{p: p, start: start}
}

// Params are the effect's values.
func (a Applied) Params() effects.Params { return a.p }

// Start is the last trigger, zero for a Trigger effect never triggered.
func (a Applied) Start() time.Time { return a.start }

// Same reports whether a and b draw the same: one effect, one start, the
// same values.
func (a Applied) Same(b Applied) bool { return a.start.Equal(b.start) && a.p.Equal(b.p) }

func sameEffects(a, b []Applied) bool { return slices.EqualFunc(a, b, Applied.Same) }
