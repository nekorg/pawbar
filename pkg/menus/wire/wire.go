// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package wire is the CBOR protocol spoken between the bar process and a
// menu panel over the katnip shmstream. Only data crosses the boundary;
// callbacks stay in the bar process.
package wire

type MsgType int

const (
	// parent -> child
	MsgUpdate MsgType = iota // replace the item list (and optionally geometry)
	MsgClose                 // exit now
	MsgOpen                  // become Kind, size to Cols x Rows, reveal at Geo
	MsgPlace                 // move to Geo; sent when what this panel hangs off moved or resized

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

	// parent -> catcher. the catcher answers clicks with MsgClicked and
	// strip pointer transitions with MsgStripHover / MsgStripLeave.
	MsgShow        // cover the output on top layer
	MsgHide        // park off-screen on top layer
	MsgShowOverlay // cover the output on overlay layer (over fullscreen)
	MsgHideOverlay // park off-screen on overlay layer
	MsgStrip       // 2px invisible hover strip at top edge on overlay layer
	MsgStripHover  // catcher -> parent: pointer entered the strip
	MsgStripLeave  // catcher -> parent: pointer left the strip
)

type Toggle int8

const (
	ToggleNone Toggle = iota
	ToggleCheck
	ToggleRadio
)

// Item is the renderable projection of a menu item. Toggle, Glyph and
// the icon are alternative gutter contents, in that priority order.
type Item struct {
	ID         int32
	Label      string
	Disabled   bool
	Separator  bool
	Toggle     Toggle
	Checked    bool
	HasSubmenu bool
	Glyph      string // text glyph shown in the gutter
	IconName   string // for symbolic-detection in the renderer
	IconPath   string // resolved icon file path (parent does the xdg lookup)
	IconData   []byte // raw png, wins over IconPath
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
	Pad            int     // extra logical units per edge (panel chrome)

	AnchorX, AnchorY int // root: the opening click, before clamping
	ParentX, ParentY int // submenu: where its parent panel sits
	ParentW          int // submenu: parent width in cells; 0 means this is a root
	Row              int // submenu: the parent row it hangs from

	// bar anchor direction for root re-clamping on resize
	OpenUp   bool `cbor:",omitempty"`
	OpenLeft bool `cbor:",omitempty"`
	// Centered centers the panel horizontally on AnchorX (used by tooltips).
	Centered bool `cbor:",omitempty"`
	// Gap offsets the panel away from the bar edge in logical px.
	Gap int `cbor:",omitempty"`
}

// MenuEffectVal is one serialized shader parameter value sent to a menu host.
type MenuEffectVal struct {
	Nums  []float64 `cbor:",omitempty"`
	Color string    `cbor:",omitempty"`
	Theme string    `cbor:",omitempty"`
}

// MenuEffect is one shader effect enabled on popup menus.
type MenuEffect struct {
	Name   string                   `cbor:",omitempty"`
	Off    bool                     `cbor:",omitempty"`
	Params map[string]MenuEffectVal `cbor:",omitempty"`
}

// MenuTheme carries menu colors, opacity, cell padding, and shaders from bar.menus.
type MenuTheme struct {
	HasOpacity  bool         `cbor:",omitempty"`
	Opacity     float64      `cbor:",omitempty"`
	HasBg       bool         `cbor:",omitempty"`
	Bg          uint32       `cbor:",omitempty"`
	HasFg       bool         `cbor:",omitempty"`
	Fg          uint32       `cbor:",omitempty"`
	HasHoverBg  bool         `cbor:",omitempty"`
	HoverBg     uint32       `cbor:",omitempty"`
	HasHoverFg  bool         `cbor:",omitempty"`
	HoverFg     uint32       `cbor:",omitempty"`
	HasPressBg  bool         `cbor:",omitempty"`
	PressBg     uint32       `cbor:",omitempty"`
	HasPressFg  bool         `cbor:",omitempty"`
	PressFg     uint32       `cbor:",omitempty"`
	HasDisabled bool         `cbor:",omitempty"`
	DisabledFg  uint32       `cbor:",omitempty"`
	HasSep      bool         `cbor:",omitempty"`
	SeparatorFg uint32       `cbor:",omitempty"`
	PadX        int          `cbor:",omitempty"`
	PadY        int          `cbor:",omitempty"`
	Effects     []MenuEffect `cbor:",omitempty"`
}

// IsSub reports whether g places a submenu against a parent panel rather
// than a root menu against a click.
func (g Geometry) IsSub() bool { return g.ParentW > 0 }

// TooltipSpan is one styled run on a tooltip line. Fg/Bg encode vaxis.Color directly.
type TooltipSpan struct {
	Text      string `cbor:",omitempty"`
	Fg        uint32 `cbor:",omitempty"`
	Bg        uint32 `cbor:",omitempty"`
	Attr      uint8  `cbor:",omitempty"`
	Underline bool   `cbor:",omitempty"`
}

// TooltipData carries styled tooltip lines and layout parameters over the wire.
type TooltipData struct {
	Lines    [][]TooltipSpan `cbor:",omitempty"`
	MaxWidth int             `cbor:",omitempty"`
	PadX     int             `cbor:",omitempty"`
	PadY     int             `cbor:",omitempty"`
}

type Msg struct {
	Type       MsgType
	Kind       string       `cbor:",omitempty"` // menu renderer to run (MsgOpen)
	Passive    bool         `cbor:",omitempty"` // reveal with focus-policy=not-allowed (tooltips)
	Items      []Item       `cbor:",omitempty"`
	Tooltip    *TooltipData `cbor:",omitempty"`
	ItemID     int32        `cbor:",omitempty"`
	Row        int          `cbor:",omitempty"`
	Cols, Rows int          `cbor:",omitempty"` // panel size in cells (MsgOpen, MsgResized)
	Geo        *Geometry    `cbor:",omitempty"`
	Theme      *MenuTheme   `cbor:",omitempty"`
	Edge       string       `cbor:",omitempty"` // bar edge for MsgStrip ("top" or "bottom")
	Origin     float64      `cbor:",omitempty"` // normalized 0..1 x along top strip (MsgStripHover)
}
