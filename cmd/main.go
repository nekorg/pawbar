// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/handshake"
	"github.com/nekorg/pawbar/internal/logging"
	_ "github.com/nekorg/pawbar/internal/modules/builtin"
	"github.com/nekorg/pawbar/internal/textrun"
	"github.com/nekorg/pawbar/pkg/menus/wire"
	"github.com/nekorg/pawbar/pkg/module"
	"go.rockorager.dev/vaxis"
)

// supervise runs the panel supervisor until a signal stops it.
func supervise(flagSel *config.OutputSel, exitWithoutMonitors, strict bool) int {
	lock, holder, err := acquireLock()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pawbar is already running")
		if holder > 0 {
			fmt.Fprintf(os.Stderr, " (pid %d)", holder)
		}
		fmt.Fprintf(os.Stderr, "\none pawbar puts a bar on every monitor; stop that one first\n(%v)\n", err)
		return 1
	}
	defer func() { _ = lock.Close() }()

	log := logging.Setup(os.Stderr, logLevel)

	// The supervisor needs the bar-global settings even when --output
	// pins the selection: how many kitty processes to run is in there too.
	f, issues := readConfig(configPath())
	for _, issue := range issues {
		log.Warn().Msgf("config: %s", issue.Error())
	}
	if issues.Fatal() {
		log.Warn().Msg("config: unreadable, putting a bar on every monitor")
	}
	sel := f.Bar.Outputs
	if flagSel != nil {
		sel = *flagSel
	}
	if sel.Empty() {
		log.Error().Msg("no monitors selected (bar.outputs: none), nothing to do")
		return 1
	}
	log.Info().Msgf("monitors: %s", sel)

	s := newSupervisor(log, sel, flagSel, f, issues)
	hs, err := handshake.Get()
	if err != nil {
		log.Warn().Msgf("%s: %v", handshake.Env, err)
	}
	s.shared = barShared{
		strict:  strict,
		fixture: hs.Fixture,
		control: hs.Control,
	}
	// The flag only ever turns waiting off, so it needs no "was it set"
	// bookkeeping: either side asking to leave is enough.
	s.exitWithoutMonitors = exitWithoutMonitors || f.Bar.ExitWithoutMonitors
	return s.run()
}

func barBgAlpha(bar config.BarSettings) (alpha float64, wantsBackdrop bool) {
	alpha = kittyOpacity()
	if bar.Opacity != nil {
		alpha = *bar.Opacity
	}
	if bar.Bg == "" {
		return alpha, false
	}
	sc, err := config.ParseSurfaceColor(bar.Bg)
	if err != nil {
		return alpha, false
	}
	if sc.Transparent {
		return 0.0, true
	}
	if sc.HasAlpha && sc.Alpha < 1.0 {
		return alpha * sc.Alpha, true
	}
	return alpha, false
}

// returns the kitty terminal grid font family; empty for proportional fonts so kitty keeps a monospace grid.
func kittyFontFamily(f module.FontSpec) string {
	if f.Proportional {
		return ""
	}
	return f.Family
}

func barThicknessPx(b config.BarSettings) int {
	if b.Layout.Height.Px && b.Layout.Height.Value > 0 {
		return b.Layout.Height.Value
	}
	return 0
}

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

// outputList is --output, repeated or comma-separated.
type outputList []string

// sel turns the flag into an output selection, nil when unset so the
// config decides.
func (o outputList) sel() *config.OutputSel {
	if len(o) == 0 {
		return nil
	}
	s := &config.OutputSel{}
	for _, name := range o {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		switch name {
		case "all":
			return &config.OutputSel{All: true}
		case "none":
			return &config.OutputSel{}
		default:
			s.Names = append(s.Names, name)
		}
	}
	return s
}

func configPath() string {
	if cfgFlag != "" {
		return cfgFlag
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "pawbar", "pawbar.yaml")
}

// checkConfig validates the config and reports every issue; exit status 1
// when any exist. Every per-output section is compiled too: a bar that only
// exists on the second monitor must still be checkable from the first.
func checkConfig() int {
	path := configPath()
	f, issues := readConfig(path)
	_, ci := config.Compile(f)
	issues = append(issues, ci...)
	for _, issue := range issues {
		fmt.Fprintf(os.Stderr, "%s:%s\n", path, issue.Error())
	}
	bad := len(issues) > 0
	for _, p := range pluginProblems {
		fmt.Fprintf(os.Stderr, "plugins: %s\n", p)
	}

	for _, name := range f.OutputNames() {
		_, oi := config.Compile(f.For(name))
		for _, issue := range oi {
			// Issues from the shared base document were reported above.
			if slices.ContainsFunc(ci, func(c config.Issue) bool { return c == issue }) {
				continue
			}
			bad = true
			fmt.Fprintf(os.Stderr, "%s:%s: %s\n", path, name, issue.Error())
		}
	}

	// a missing slangc is the machine, not the config: report, do not fail
	if f.Bar.Shaders.On {
		if _, err := shaderProblem(f.Bar.Kitty); err != nil {
			fmt.Fprintf(os.Stderr, "shaders: %v. shader effects are off\n", err)
		} else {
			fmt.Println("shaders: OK")
		}
	}

	if bad {
		return 1
	}
	fmt.Printf("%s: OK\n", path)
	return 0
}

// setTextCell hands the shaper the panel's cell in pixels. Everything it
// draws is measured off the cell, so this is what keeps a rasterised run the
// same size as the text beside it.
func setTextCell(sh *textrun.Shaper, size vaxis.Resize) {
	if size.Cols <= 0 || size.Rows <= 0 {
		return
	}
	sh.SetCellSize(size.XPixel/size.Cols, size.YPixel/size.Rows)
}

func mouseButtonName(ev vaxis.Mouse) string {
	switch ev.Button {
	case vaxis.MouseLeftButton:
		return "left"
	case vaxis.MouseRightButton:
		return "right"
	case vaxis.MouseMiddleButton:
		return "middle"
	case vaxis.MouseWheelUp:
		return "scroll-up"
	case vaxis.MouseWheelDown:
		return "scroll-down"
	case 66:
		return "scroll-left"
	case 67:
		return "scroll-right"
	default:
		return ""
	}
}

func updateMouseShape(vx *vaxis.Vaxis, render func(), target vaxis.MouseShape, old *vaxis.MouseShape) {
	if target == "" {
		target = vaxis.MouseShapeDefault
	}
	if *old == target {
		return
	}
	*old = target
	vx.SetMouseShape(target)
	// a full frame, not a bare vx.Render: vaxis deletes every graphic the
	// frame did not place again, so that would blank the icons
	render()
}

// newestMotion collapses a burst of pointer motion down to its latest event.
// With modes 1003 and 1016 both on, kitty reports every compositor pointer
// event, so a mouse polling at 1kHz wakes the bar a thousand times a second to
// say the pointer is still over the clock. Newest wins, so nothing about where
// the pointer actually is gets lost. The first event that is not motion is
// stashed for the next turn rather than dropped.
func newestMotion(ev vaxis.Mouse, q chan vaxis.Event, pending *vaxis.Event) vaxis.Mouse {
	for {
		select {
		case next := <-q:
			if m, ok := next.(vaxis.Mouse); ok && m.EventType == vaxis.EventMotion {
				ev = m
				continue
			}
			*pending = next
			return ev
		default:
			return ev
		}
	}
}
