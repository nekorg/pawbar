// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bar

import (
	"slices"
	"strings"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/menus/wire"
)

func compileMenuTheme(m config.MenuTheme, vars map[string]string) wire.MenuTheme {
	t := wire.MenuTheme{
		Pad:      wirePad(m.Padding),
		Hover:    compileMenuStyle(m.States.Hover),
		Pressed:  compileMenuStyle(m.States.Pressed),
		Disabled: compileMenuStyle(m.States.Disabled),
	}
	t.MenuStyle = compileMenuStyle(m.MenuStyle)
	t.Colors = make(map[string]uint32, len(vars))
	for name, raw := range vars {
		if c, ok := menuColor(raw); ok {
			t.Colors[name] = c
		}
	}
	t.HasOpacity, t.Opacity = true, kittyOpacity()
	if m.Opacity != nil {
		t.Opacity = *m.Opacity
	}
	t.SeparatorFg, t.HasSep = menuColor(m.Separator.Fg)
	t.MaxWidth.Percent = m.MaxWidth.Percent
	if m.MaxWidth.Px {
		t.MaxWidth.Px = m.MaxWidth.Value
	} else {
		t.MaxWidth.Cells = m.MaxWidth.Value
	}
	if m.Effects != nil {
		for _, name := range m.Effects.Order {
			spec := m.Effects.Items[name]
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
			t.Effects = append(t.Effects, me)
		}
	}
	return t
}

func menuColor(raw string) (uint32, bool) {
	if raw == "" {
		return 0, false
	}
	if sc, err := config.ParseSurfaceColor(raw); err == nil && sc.HasRGB {
		return sc.RGB, true
	}
	return 0, false
}

func compileMenuStyle(s config.MenuStyle) wire.MenuStyle {
	var w wire.MenuStyle
	w.Bg, w.HasBg = menuColor(s.Bg)
	w.Fg, w.HasFg = menuColor(s.Fg)
	for _, a := range []struct {
		v   *bool
		bit uint8
	}{{s.Bold, wire.AttrBold}, {s.Italic, wire.AttrItalic}, {s.Underline, wire.AttrUnderline}, {s.Dim, wire.AttrDim}} {
		if a.v == nil {
			continue
		}
		w.AttrMask |= a.bit
		if *a.v {
			w.Attr |= a.bit
		}
	}
	return w
}
