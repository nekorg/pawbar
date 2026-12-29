// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package menu holds the types modules use to open menus through
// [github.com/nekorg/pawbar/internal/module.Ctx.Menus]. The implementation lives
// in package menus; this one imports nothing from pawbar so the module SDK
// can depend on it.
package menu

import "image"

// Anchor is where a menu should open: the invoking click's position in
// physical pixels, as delivered by SGR-pixels mouse events on the bar.
type Anchor struct {
	XPixel, YPixel int
	// Hover opens the menu without the keyboard and closes it once the
	// pointer leaves both it and the module, unless the module is clicked.
	Hover bool
	// Module is the box of the module, or of the item in it, that was
	// pointed at. Empty when unknown: the pointer stands in for it.
	Module image.Rectangle
	// Align is where along the bar the menu goes, zero for the user's
	// bar.menus.align.
	Align Align
}

// Toggle is the check mark an [Item] draws in its gutter.
type Toggle int8

const (
	ToggleNone Toggle = iota
	ToggleCheck
	ToggleRadio
)

// Item is one entry of a declarative list menu. Callbacks run in pawbar;
// only the renderable data reaches the panel.
type Item struct {
	Label     string
	Disabled  bool
	Separator bool // renders a rule; all other fields ignored

	Toggle  Toggle
	Checked bool

	// Gutter content (one per item, priority: Toggle, Glyph, icon).
	// Every list menu has a fixed-width left gutter; labels always
	// start right after it, so rows stay aligned.
	Glyph    string // text glyph (e.g. a nerd-font icon)
	IconName string // xdg icon, resolved at open time
	IconData []byte // raw png, wins over IconName

	// Submenu is a static submenu; LoadSubmenu builds one on demand
	// (checked only when Submenu is nil). HasSubmenu forces the
	// submenu arrow for LoadSubmenu items. OnSubmenuClose runs when the
	// submenu panel goes away, for sources that are told when a menu is
	// no longer on screen.
	Submenu        []Item
	HasSubmenu     bool
	LoadSubmenu    func() []Item
	OnSubmenuClose func()

	// OnClick runs when the item is activated; the menu closes after
	// unless KeepOpen is set (then it redraws, e.g. for toggles).
	OnClick  func()
	KeepOpen bool
	OnHover  func()
}

// List is a declarative menu.
type List struct {
	Items []Item
	// Key subdivides the opening module for toggle purposes.
	Key string
	// OnClose runs once when the menu has closed (any reason).
	OnClose func()
}

// Spec describes a custom (self-drawing) menu, registered with
// menus.Register.
type Spec struct {
	// Name of the menu app registered with menus.Register.
	Name string
	// Size in cells, inside theme.menus padding: Session.Theme says how
	// far in to draw.
	Width, Height int
	// Key subdivides the opening module for toggle purposes; leave
	// empty when the module has a single menu.
	Key string
	// NoAutoClose keeps the menu open when it loses focus.
	NoAutoClose bool
}

// ListHandle drives a live list menu.
type ListHandle interface {
	// Update replaces the root level's items and reloads any submenu still
	// open below them; each panel resizes (and re-clamps) itself to fit.
	Update(items []Item)
	// Close closes the menu and any submenus.
	Close()
	// Done closes when the menu has fully closed.
	Done() <-chan struct{}
}

// Menus opens menus on the bar a module lives on. Opening the menu that is
// already up toggles it closed; only one menu tree is up per bar.
type Menus interface {
	// Open opens a custom menu near at. It returns immediately.
	Open(at Anchor, s Spec) error
	// OpenList opens l near at. It returns immediately.
	OpenList(at Anchor, l *List) error
	// OpenListH opens l and returns a handle for live updates. It blocks
	// until the panel is up, so call it off the module goroutine (inside
	// ctx.Go). A nil handle with a nil error means the click toggled the
	// menu closed.
	OpenListH(at Anchor, l *List) (ListHandle, error)
}
