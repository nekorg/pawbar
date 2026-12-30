// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package wire is the message protocol between a menu's owner on the bar
// and the panel drawing it. Both run in the pawbar process and talk over
// channels; only data crosses, callbacks stay with the owner.
package wire

import "github.com/nekorg/pawbar/internal/menus/menu"

type MsgType int

const (
	// parent -> child
	MsgUpdate MsgType = iota // replace the item list (and optionally geometry)
	MsgClose                 // exit now
	MsgOpen                  // become Kind, size to Cols x Rows, reveal at Geo
	MsgPlace                 // move to Geo; sent when what this panel hangs off moved or resized
	MsgFocus                 // take the keyboard after a Passive open

	// child -> parent
	MsgClicked       // item activated (click or Enter)
	MsgHovered       // pointer or key selection moved onto item
	MsgSubmenuReq    // open the submenu of item; Row is the item's row in cells
	MsgSubmenuCancel // close the submenu of item
	MsgFocusLost     // panel lost keyboard focus (sent only after first focus)
	MsgFocusGained   // panel gained keyboard focus
	MsgResized       // panel resized itself; Geo carries the new position/size
	MsgReady         // host is warm (mapped off-screen) and awaiting MsgOpen
	MsgClosed        // menu is done and the host has parked itself warm again
	MsgPointerIn     // pointer came onto the panel
	MsgPointerOut    // pointer left the panel, any drag from it included

	// parent -> catcher. the catcher answers clicks with MsgClicked and
	// strip pointer transitions with MsgStripHover / MsgStripLeave.
	MsgShow        // cover the output on top layer
	MsgHide        // park off-screen on top layer; an idle menu host takes it too
	MsgShowOverlay // cover the output on overlay layer (over fullscreen)
	MsgHideOverlay // park off-screen on overlay layer
	MsgStrip       // 2px invisible hover strip at top edge on overlay layer
	MsgStripHover  // catcher -> parent: pointer entered the strip
	MsgStripLeave  // catcher -> parent: pointer left the strip

	// a menu drawn by another program, see menus.TTYOpener
	MsgReveal  // parent -> child: the first frame is drawn, show it
	MsgResize  // parent -> child: become Cols x Rows
	MsgTTY     // child -> parent: the terminal is ready, or changed
	MsgStalled // child -> parent: kitty stopped answering
)

type Toggle = menu.Toggle

const (
	ToggleNone  = menu.ToggleNone
	ToggleCheck = menu.ToggleCheck
	ToggleRadio = menu.ToggleRadio
)

// Item is the renderable projection of a menu item. Toggle, Glyph and
// the icon are alternative gutter contents, in that priority order.
type Item struct {
	ID           int32
	Label        string
	Disabled     bool
	Separator    bool
	Toggle       Toggle
	Checked      bool
	HasSubmenu   bool
	Glyph        string // text glyph shown in the gutter
	IconName     string
	IconFallback string
	IconPath     string // resolved icon file path (parent does the xdg lookup)
	IconData     []byte // raw png, wins over IconPath
}

// Geometry gives a panel everything it needs to place itself after a live
// resize. All lengths are compositor-logical units except the
// pixels-per-cell pair, which is physical.
//
// The placement fields record what the panel was positioned *against*, not
// just where it ended up: a panel that only knows its own position can
// clamp itself back on-screen but cannot re-place itself, so it drifts as
// soon as its size changes.
type Geometry struct {
	MonW, MonH     int     // monitor size
	PanelX, PanelY int     // panel position as placed
	PPCX, PPCY     float64 // physical pixels per cell
	Scale          float64 // physical px / logical unit
	// MarginX and MarginY are how far to stay off the monitor's edges, in
	// logical px. only the direction the bar runs in has one
	MarginX, MarginY int
	// Inset's px sides are kitty window padding around the cells, part of
	// the panel's footprint
	Inset Pad

	AnchorX, AnchorY int // root: the opening click, before clamping
	ParentX, ParentY int // submenu: where its parent panel sits
	ParentW          int // submenu: parent width in cells; 0 means this is a root
	Row              int // submenu: the parent row it hangs from

	// bar anchor direction for root re-clamping on resize
	OpenUp   bool
	OpenLeft bool
	// Vertical is a bar on the left or right, Align goes along y there
	Vertical bool
	// Align is which part of the panel sits on the anchor, along the bar
	Align menu.AlignEdge
	// Gap offsets the panel away from the bar edge in logical px.
	Gap int
}

// MenuEffectVal is one serialized shader parameter value sent to a menu host.
type MenuEffectVal struct {
	Nums  []float64
	Color string
	Theme string
}

// MenuEffect is one shader effect enabled on popup menus.
type MenuEffect struct {
	Name   string
	Off    bool
	Params map[string]MenuEffectVal
}

// MenuTheme carries menu colors, opacity, padding, and shaders from bar.menus.
type MenuTheme struct {
	HasOpacity bool
	Opacity    float64
	// MenuStyle is an item in no state, which also fills the panel
	MenuStyle
	Hover       MenuStyle
	Pressed     MenuStyle
	Disabled    MenuStyle
	HasSep      bool
	SeparatorFg uint32
	Pad         Pad
	Effects     []MenuEffect
	MaxWidth    MaxWidth
	// Colors are the theme's named colors, without the @
	Colors map[string]uint32
}

// MaxWidth is how wide a list or a tooltip may get, in whichever one of
// these is set. None of them means half the monitor for a list.
type MaxWidth struct {
	Cells, Px, Percent int
}

// text attributes a MenuStyle can set
const (
	AttrBold uint8 = 1 << iota
	AttrItalic
	AttrUnderline
	AttrDim
)

// MenuStyle is one layer of item styling. AttrMask says which attributes
// the layer decides; Attr holds their values.
type MenuStyle struct {
	HasBg    bool
	Bg       uint32
	HasFg    bool
	Fg       uint32
	Attr     uint8
	AttrMask uint8
}

// IsSub reports whether g places a submenu against a parent panel rather
// than a root menu against a click.
func (g Geometry) IsSub() bool { return g.ParentW > 0 }

// TooltipSpan is one styled run on a tooltip line. Fg/Bg encode vaxis.Color directly.
type TooltipSpan struct {
	Text      string
	Fg        uint32
	Bg        uint32
	Attr      uint8
	Underline bool
}

// TooltipData carries styled tooltip lines and layout parameters over the wire.
type TooltipData struct {
	Lines    [][]TooltipSpan
	MaxWidth MaxWidth // always in cells by the time the panel gets it
	Pad      Pad
}

// Pad is a panel's padding. cell sides are blank cells in the grid, px
// sides (logical) are kitty's window padding around it; a side is one or
// the other.
type Pad struct {
	Top, Right, Bottom, Left         int
	PxTop, PxRight, PxBottom, PxLeft int
}

// X and Y are the cells padding takes across and down.
func (p Pad) X() int { return max(p.Left, 0) + max(p.Right, 0) }
func (p Pad) Y() int { return max(p.Top, 0) + max(p.Bottom, 0) }

// HasPx reports whether any side is in pixels.
func (p Pad) HasPx() bool { return p.PxTop > 0 || p.PxRight > 0 || p.PxBottom > 0 || p.PxLeft > 0 }

// TTY is a panel's terminal, for another program to draw in.
type TTY struct {
	Path           string
	Cols, Rows     int
	XPixel, YPixel int
	// Keyboard is whether key presses go to the panel.
	Keyboard bool
	Theme    MenuTheme
}

type Msg struct {
	Type       MsgType
	Kind       string // menu renderer to run (MsgOpen)
	Passive    bool   // reveal with focus-policy=not-allowed (tooltips, hovered menus)
	Keep       bool   // stay on screen for the next menu (MsgClose)
	Items      []Item
	Tooltip    *TooltipData
	TTY        *TTY
	ItemID     int32
	Row        int
	Cols, Rows int // panel size in cells (MsgOpen, MsgResized)
	Geo        *Geometry
	Theme      *MenuTheme
	Edge       string  // bar edge for MsgStrip ("top" or "bottom")
	Origin     float64 // normalized 0..1 x along top strip (MsgStripHover)
}
