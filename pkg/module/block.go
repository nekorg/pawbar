// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import "go.rockorager.dev/vaxis"

// Block is the style/format surface every module shares and the only part
// of a module's configuration that named states can override. All fields
// are optional; nil means "inherit from the layer below".
//
// Merging is explicit (Over); there is deliberately no reflection here.
type Block struct {
	Fg            *Color       `yaml:"fg"`
	Bg            *Color       `yaml:"bg"`
	Bold          *bool        `yaml:"bold"`
	Dim           *bool        `yaml:"dim"`
	Italic        *bool        `yaml:"italic"`
	Underline     *bool        `yaml:"underline"`
	Blink         *bool        `yaml:"blink"`
	Reverse       *bool        `yaml:"reverse"`
	Strikethrough *bool        `yaml:"strikethrough"`
	Cursor        *Cursor      `yaml:"cursor"`
	Padding       *Box         `yaml:"padding"`
	Format        *Format      `yaml:"format"`
	Effects       *Effects     `yaml:"effects"`
	Tooltip       *TooltipSpec `yaml:"tooltip"`
	TextSize      *TextSize    `yaml:"text_size"`
	VAlign        *VAlign      `yaml:"valign"`
	Font          *FontSpec    `yaml:"font"`
	Maps          *Maps        `yaml:"maps"`
}

// ForItems is what of a module's block reaches each of its items: all but
// padding and effects, which belong to the module's own box.
func (b Block) ForItems() Block {
	b.Padding, b.Effects = nil, nil
	return b
}

// Over returns b layered on top of base: every field b sets wins, every
// field b leaves nil inherits from base.
func (b Block) Over(base Block) Block {
	out := base
	if b.Fg != nil {
		out.Fg = b.Fg
	}
	if b.Bg != nil {
		out.Bg = b.Bg
	}
	if b.Bold != nil {
		out.Bold = b.Bold
	}
	if b.Dim != nil {
		out.Dim = b.Dim
	}
	if b.Italic != nil {
		out.Italic = b.Italic
	}
	if b.Underline != nil {
		out.Underline = b.Underline
	}
	if b.Blink != nil {
		out.Blink = b.Blink
	}
	if b.Reverse != nil {
		out.Reverse = b.Reverse
	}
	if b.Strikethrough != nil {
		out.Strikethrough = b.Strikethrough
	}
	if b.Cursor != nil {
		out.Cursor = b.Cursor
	}
	if b.Padding != nil {
		out.Padding = b.Padding
	}
	if b.Format != nil {
		out.Format = b.Format
	}
	if b.Effects != nil {
		out.Effects = b.Effects.Over(base.Effects)
	}
	if b.Tooltip != nil {
		if b.Tooltip.Clear {
			out.Tooltip = nil
		} else {
			out.Tooltip = b.Tooltip
		}
	}
	if b.TextSize != nil {
		out.TextSize = b.TextSize
	}
	if b.VAlign != nil {
		out.VAlign = b.VAlign
	}
	if b.Font != nil {
		out.Font = b.Font
	}
	if b.Maps != nil {
		out.Maps = b.Maps.Over(base.Maps)
	}
	return out
}

// IsZero reports whether no field is set.
func (b Block) IsZero() bool {
	return b == Block{}
}

// Style converts the resolved block to a vaxis style.
func (b Block) Style() vaxis.Style {
	var s vaxis.Style
	if b.Fg != nil {
		s.Foreground = b.Fg.Go()
	}
	if b.Bg != nil {
		s.Background = b.Bg.Go()
	}
	on := func(p *bool) bool { return p != nil && *p }
	if on(b.Bold) {
		s.Attribute |= vaxis.AttrBold
	}
	if on(b.Dim) {
		s.Attribute |= vaxis.AttrDim
	}
	if on(b.Italic) {
		s.Attribute |= vaxis.AttrItalic
	}
	if on(b.Blink) {
		s.Attribute |= vaxis.AttrBlink
	}
	if on(b.Reverse) {
		s.Attribute |= vaxis.AttrReverse
	}
	if on(b.Strikethrough) {
		s.Attribute |= vaxis.AttrStrikethrough
	}
	if on(b.Underline) {
		s.UnderlineStyle = vaxis.UnderlineSingle
	}
	return s
}

// Shape returns the resolved mouse shape (default when unset).
func (b Block) Shape() vaxis.MouseShape {
	if b.Cursor == nil {
		return vaxis.MouseShapeDefault
	}
	return b.Cursor.Go()
}

// Pad returns the resolved horizontal padding (zero when unset).
func (b Block) Pad() Box {
	if b.Padding == nil {
		return Box{}
	}
	return *b.Padding
}

// Formatter returns the block's format, or nil when it has none.
func (b Block) Formatter() Formatter {
	if b.Format != nil {
		return b.Format
	}
	return nil
}
