// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bar

import (
	"slices"
	"strings"
	"time"

	"github.com/nekorg/pawbar/internal/menus/menu"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/draw/layout"
	"github.com/nekorg/pawbar/internal/menus"
	"github.com/nekorg/pawbar/internal/menus/wire"
	"github.com/nekorg/pawbar/internal/module"
)

type tooltipTarget struct {
	kind   int // 0 none, 1 slot, 2 group
	side   int
	index  int
	region string
	group  int
}

// tooltipCtrl tracks passive hover tooltip delay and warm-glide transitions on
// the bar's main goroutine.
type tooltipCtrl struct {
	m          *menus.Menus
	open       bool
	activeKey  tooltipTarget
	activeTip  *module.TooltipContent
	pendingKey tooltipTarget
	pendingTip *module.TooltipContent
	pendingAt  menu.Anchor
	pendingDue time.Time
	hasPending bool
	lastX      int
	lastRow    int
	hasPointer bool
}

func (c *tooltipCtrl) reset() {
	c.open = false
	c.activeKey = tooltipTarget{}
	c.activeTip = nil
	c.pendingKey = tooltipTarget{}
	c.pendingTip = nil
	c.hasPending = false
	c.hasPointer = false
	c.m.CloseTooltip()
}

func (c *tooltipCtrl) hide() {
	wasOpen := c.open || c.m.TooltipOpen()
	c.open = false
	c.activeKey = tooltipTarget{}
	c.activeTip = nil
	c.pendingKey = tooltipTarget{}
	c.pendingTip = nil
	c.hasPending = false
	c.hasPointer = false
	if wasOpen {
		c.m.CloseTooltip()
	}
}

func (c *tooltipCtrl) nextDeadline() (time.Time, bool) {
	if !c.hasPending {
		return time.Time{}, false
	}
	return c.pendingDue, true
}

func (c *tooltipCtrl) onHover(x, row, yPx, cw int, lay *layout.Layout, bar *config.Bar, now time.Time) {
	c.lastX, c.lastRow, c.hasPointer = x, row, true
	key, tip, x0, x1, ok := resolveTooltipAt(x, row, cw, lay, bar)
	if !ok || tip == nil || tip.Empty() {
		c.hide()
		return
	}
	at := menu.Anchor{XPixel: (x0 + x1) / 2, YPixel: yPx}
	if c.open {
		// warm-glide reuse: 0ms re-delay across targets and live updates in place
		if key == c.activeKey && tip.Equal(c.activeTip) && at == c.pendingAt {
			return
		}
		c.showNow(key, tip, at, bar)
		return
	}
	if tip.Delay <= 0 {
		c.showNow(key, tip, at, bar)
		return
	}
	if c.hasPending && key == c.pendingKey {
		c.pendingTip = tip
		c.pendingAt = at
		return
	}
	c.pendingKey = key
	c.pendingTip = tip
	c.pendingAt = at
	c.pendingDue = now.Add(tip.Delay)
	c.hasPending = true
}

func (c *tooltipCtrl) onRefresh(yPx, cw int, lay *layout.Layout, bar *config.Bar, now time.Time) {
	if !c.hasPointer {
		return
	}
	if !c.open && !c.hasPending {
		return
	}
	c.onHover(c.lastX, c.lastRow, yPx, cw, lay, bar, now)
}

func (c *tooltipCtrl) onTick(now time.Time, bar *config.Bar) {
	if !c.hasPending || now.Before(c.pendingDue) {
		return
	}
	key, tip, at := c.pendingKey, c.pendingTip, c.pendingAt
	c.hasPending = false
	c.pendingTip = nil
	if tip == nil || tip.Empty() {
		return
	}
	c.showNow(key, tip, at, bar)
}

func (c *tooltipCtrl) showNow(key tooltipTarget, tip *module.TooltipContent, at menu.Anchor, bar *config.Bar) {
	c.open = true
	c.activeKey = key
	c.activeTip = tip
	c.pendingAt = at
	c.hasPending = false
	c.pendingTip = nil
	c.m.ShowTooltip(at, toWireTooltip(tip), compileTooltipTheme(bar.Menus, tip))
}

func resolveTooltipAt(x, row, cw int, lay *layout.Layout, bar *config.Bar) (tooltipTarget, *module.TooltipContent, int, int, bool) {
	hit, _, group := lay.HitAtPixel(x, row, cw)
	if tip, x0, x1, ok := lay.TooltipAtPixel(x, row, cw); ok {
		return tooltipTarget{kind: 1, side: hit.Side, index: hit.Index, region: hit.Region}, tip, x0, x1, true
	}
	groups := lay.GroupAncestors(group)
	for i := len(groups) - 1; i >= 0; i-- {
		gid := groups[i]
		g := bar.GroupByID(gid)
		if g == nil || g.Tooltip == nil {
			continue
		}
		tip, err := module.RenderTooltip(g.Tooltip, nil, bar.Vars)
		if err != nil || tip == nil || tip.Empty() {
			continue
		}
		if x0, x1, ok := lay.GroupSpanPx(gid, cw); ok {
			return tooltipTarget{kind: 2, group: gid}, tip, x0, x1, true
		}
	}
	return tooltipTarget{}, nil, 0, 0, false
}

func toWireTooltip(tip *module.TooltipContent) wire.TooltipData {
	lines := make([][]wire.TooltipSpan, len(tip.Lines))
	for i, line := range tip.Lines {
		if len(line) == 0 {
			continue
		}
		wl := make([]wire.TooltipSpan, len(line))
		for j, sp := range line {
			wl[j] = wire.TooltipSpan{
				Text:      sp.Text,
				Fg:        sp.Fg,
				Bg:        sp.Bg,
				Attr:      sp.Attr,
				Underline: sp.Underline,
			}
		}
		lines[i] = wl
	}
	return wire.TooltipData{
		Lines:    lines,
		MaxWidth: wireWidth(tip.MaxWidth),
		Pad:      wirePad(tip.Padding),
	}
}

func serializeMenuEffects(fx *module.Effects) []wire.MenuEffect {
	if fx == nil || fx.Clear {
		return nil
	}
	out := make([]wire.MenuEffect, 0, len(fx.Order))
	for _, name := range fx.Order {
		spec := fx.Items[name]
		me := wire.MenuEffect{Name: name, Off: spec.Off}
		if len(spec.Params) > 0 {
			me.Params = make(map[string]wire.MenuEffectVal, len(spec.Params))
			for k, v := range spec.Params {
				ev := wire.MenuEffectVal{Nums: slices.Clone(v.Nums)}
				if strings.HasPrefix(v.Color, "@") {
					ev.Theme = v.Color
				} else if v.Color != "" {
					ev.Color = v.Color
				}
				me.Params[k] = ev
			}
		}
		out = append(out, me)
	}
	return out
}

func compileTooltipTheme(base config.MenuTheme, tip *module.TooltipContent) wire.MenuTheme {
	t := compileMenuTheme(base, nil)
	if tip == nil {
		return t
	}
	if tip.HasFg {
		t.HasFg, t.Fg = true, tip.Fg
	}
	if tip.HasBg {
		t.HasBg, t.Bg = true, tip.Bg
	}
	if tip.HasOpacity {
		t.HasOpacity, t.Opacity = true, tip.Opacity
	}
	if tip.Effects != nil {
		t.Effects = serializeMenuEffects(tip.Effects)
	}
	return t
}

// wirePad splits a padding box into the cell sides the panel draws and the
// px sides kitty pads.
func wireWidth(w module.Width) wire.MaxWidth {
	if w.Px {
		return wire.MaxWidth{Px: w.Value}
	}
	return wire.MaxWidth{Cells: w.Value, Percent: w.Percent}
}

func wirePad(b module.Box) wire.Pad {
	var p wire.Pad
	side := func(l module.Length, cells, px *int) {
		if l.Px {
			*px = max(l.Value, 0)
		} else {
			*cells = max(l.Value, 0)
		}
	}
	side(b.Top, &p.Top, &p.PxTop)
	side(b.Right, &p.Right, &p.PxRight)
	side(b.Bottom, &p.Bottom, &p.PxBottom)
	side(b.Left, &p.Left, &p.PxLeft)
	return p
}
