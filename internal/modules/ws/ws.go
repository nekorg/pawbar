// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package ws

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/module/fx"
	"github.com/nekorg/pawbar/internal/services/hypr"
	"github.com/nekorg/pawbar/internal/services/i3"
)

type Workspace struct {
	ID   int
	Name string
	// Monitor is the output the workspace lives on, "" when the
	// compositor does not say.
	Monitor   string
	MonitorID int
	// Active is the workspace with input focus: one per session. Visible
	// is a workspace on screen somewhere, which is one per monitor.
	Active  bool
	Visible bool
	Urgent  bool
	Special bool
	Windows int
	// Persistent is set by the compositor's own rule or by `persistent:`;
	// Virtual is a persistent one that does not exist yet
	Persistent bool
	Virtual    bool
}

type backend interface {
	List() []Workspace
	Events() <-chan struct{}
	// Region encodes a workspace's identity into the click region the
	// module renders it with.
	Region(w Workspace) string
	Goto(w Workspace)
	// GotoHere brings w to monitor and switches to it there.
	GotoHere(w Workspace, monitor string)
	// Placement maps workspace names to the monitor the compositor's
	// rules put them on, for persistent ones that don't exist yet.
	Placement() map[string]string
	Close()
}

// Monitor selection values for the `monitor` option.
const (
	monitorSelf = "self"
	monitorAll  = "all"
)

type wsModule struct {
	ctx   *module.Ctx[Options]
	b     backend
	bname string

	list []Workspace
	opts Options
	// self is the output this bar runs on
	self      string
	warnOnce  sync.Once
	showWarn  map[string]bool
	spring    *fx.SpringEffect
	activeKey string
	// shown is what the last Render drew, for verbs to find by region
	shown []Workspace
}

func (m *wsModule) Init(ctx *module.Ctx[Options]) error {
	m.ctx = ctx
	m.spring = fx.Spring(ctx)
	if err := m.selectBackend(ctx); err != nil {
		return err
	}
	m.self = ctx.Monitor().Name
	m.list = m.b.List()
	m.refreshOpts(ctx)
	m.activeKey = m.activeWorkspace(m.list)

	module.On(ctx, m.source(), func(list []Workspace) {
		m.list = list
		if k := m.activeWorkspace(list); k != m.activeKey {
			m.activeKey = k
			if k != "" {
				m.spring.SetPos(0)
				m.spring.SetVel(0)
			}
		}
	})
	return nil
}

// byRegion finds a workspace drawn last frame
func (m *wsModule) byRegion(region string) (Workspace, bool) {
	for _, w := range m.shown {
		if m.b.Region(w) == region {
			return w, true
		}
	}
	return Workspace{}, false
}

func (m *wsModule) gotoWS(a module.VerbArgs) error {
	w, ok := m.byRegion(a.Region)
	if !ok {
		return nil
	}
	m.do(func() { m.b.Goto(w) })
	return nil
}

func (m *wsModule) gotoHere(a module.VerbArgs) error {
	w, ok := m.byRegion(a.Region)
	if !ok {
		return nil
	}
	here := m.self
	m.do(func() {
		if here == "" {
			m.b.Goto(w)
			return
		}
		m.b.GotoHere(w, here)
	})
	return nil
}

// do runs a compositor call off the module's goroutine
func (m *wsModule) do(fn func()) {
	if m.ctx == nil {
		fn()
		return
	}
	m.ctx.Go(fn)
}

func (m *wsModule) next(a module.VerbArgs) error { return m.step(a, 1) }
func (m *wsModule) prev(a module.VerbArgs) error { return m.step(a, -1) }

// step moves along the workspaces this bar draws, from the focused one,
// or the one on screen here when focus is elsewhere
func (m *wsModule) step(a module.VerbArgs, dir int) error {
	wrap := false
	for _, arg := range a.Args {
		if arg != "wrap" {
			return fmt.Errorf("unknown argument %q, the only one is wrap", arg)
		}
		wrap = true
	}
	list := m.view()
	if len(list) == 0 {
		return nil
	}
	cur := slices.IndexFunc(list, func(w Workspace) bool { return w.Active })
	if cur < 0 {
		cur = slices.IndexFunc(list, func(w Workspace) bool { return w.Visible && (m.self == "" || w.Monitor == m.self) })
	}
	i := cur + dir
	if cur < 0 && dir < 0 {
		i = len(list) - 1
	}
	switch {
	case i >= 0 && i < len(list):
	case !wrap:
		return nil
	case i < 0:
		i = len(list) - 1
	default:
		i = 0
	}
	if i == cur {
		return nil
	}
	w := list[i]
	m.do(func() { m.b.Goto(w) })
	return nil
}

// source adapts the backend's change signal into a workspace-list source.
func (m *wsModule) source() module.Source[[]Workspace] {
	return module.NewSource(func(emit func([]Workspace)) (module.Conn, error) {
		sig := m.b.Events()
		done := make(chan struct{})
		go func() {
			for {
				select {
				case <-sig:
					emit(m.b.List())
				case <-done:
					return
				}
			}
		}()
		var once sync.Once
		return module.ConnFuncs{
			StopFn: func() { once.Do(func() { close(done) }) },
			// Resync after suspend: workspaces may have changed while asleep.
			WakeFn: func() { emit(m.b.List()) },
		}, nil
	})
}

func (m *wsModule) selectBackend(ctx module.Context) error {
	switch {
	case os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "":
		svc, err := hypr.Use(ctx)
		if err != nil {
			return fmt.Errorf("hypr service: %w", err)
		}
		m.b, m.bname = newHyprBackend(svc), "hypr"

	case os.Getenv("I3SOCK") != "" || os.Getenv("SWAYSOCK") != "":
		svc, err := i3.Use(ctx)
		if err != nil {
			return fmt.Errorf("i3 service: %w", err)
		}
		m.b, m.bname = newI3Backend(svc), "i3"

	default:
		return fmt.Errorf("no workspace backend for current environment")
	}
	return nil
}

func (m *wsModule) refreshOpts(ctx *module.Ctx[Options]) {
	m.opts = *ctx.Options()
	if m.opts.Monitor == monitorSelf && m.self == "" {
		m.warnOnce.Do(func() {
			ctx.Log("this bar is not pinned to a monitor; showing every workspace")
		})
	}
}

func (m *wsModule) OnState(ctx *module.Ctx[Options]) {
	m.refreshOpts(ctx)
}

func (m *wsModule) Stop(*module.Ctx[Options]) {
	if m.b != nil {
		m.b.Close()
	}
}

// view is the workspaces this bar draws, in order: its monitor's, with
// the persistent ones that don't exist yet, sorted, then thinned by
// current_only and show.
func (m *wsModule) view() []Workspace {
	o := m.opts
	list := withPersistent(m.list, o.Persistent, m.b.Placement(), o.Monitor, m.self)
	list = onMonitor(list, o.Monitor, m.self)
	sortWorkspaces(list, o.Sort)
	out := list[:0:0]
	for _, w := range list {
		// current_only keeps what is on screen: the focused workspace,
		// and on any other monitor shown the one displayed there.
		if o.CurrentOnly && !w.Active && !w.Visible {
			continue
		}
		if o.Show.cond != nil {
			d, states := describe(w)
			ok, err := o.Show.cond.Eval(d.env(states))
			if err != nil {
				m.warnShow(err)
			}
			if !ok && err == nil {
				continue
			}
		}
		out = append(out, w)
	}
	return out
}

func (m *wsModule) warnShow(err error) {
	if m.showWarn == nil {
		m.showWarn = map[string]bool{}
	}
	if !m.showWarn[err.Error()] && len(m.showWarn) < 64 {
		m.showWarn[err.Error()] = true
		m.ctx.Log("show: %v", err)
	}
}

// onMonitor keeps the workspaces of one bar. mode is the `monitor`
// option: "all" shows every workspace, "self" only this bar's monitor,
// and anything else is taken as an output name. A bar that does not know
// its own output (not pinned, or a compositor that does not report one)
// shows everything rather than nothing.
func onMonitor(list []Workspace, mode, self string) []Workspace {
	want := mode
	switch mode {
	case monitorAll, "":
		return list
	case monitorSelf:
		if self == "" {
			return list
		}
		want = self
	}

	out := make([]Workspace, 0, len(list))
	for _, w := range list {
		// A compositor that does not report the monitor would filter
		// everything away; show those workspaces instead of hiding them.
		if w.Monitor == want || w.Monitor == "" {
			out = append(out, w)
		}
	}
	return out
}

// withPersistent marks the live workspaces `persistent:` names and adds
// the ones that don't exist yet, on the monitor the compositor's rules
// give them, else on the output the list is for.
func withPersistent(list []Workspace, p Persistent, placed map[string]string, mode, self string) []Workspace {
	if len(p.All) == 0 && len(p.PerOutput) == 0 {
		return list
	}
	out := slices.Clone(list)
	live := func(name string) int {
		return slices.IndexFunc(out, func(w Workspace) bool {
			return !w.Virtual && (w.Name == name || (!w.Special && strconv.Itoa(w.ID) == name))
		})
	}
	add := func(name, output string) {
		if i := live(name); i >= 0 {
			out[i].Persistent = true
			return
		}
		if mon, ok := placed[name]; ok {
			output = mon
		}
		if slices.ContainsFunc(out, func(w Workspace) bool { return w.Virtual && w.Name == name && w.Monitor == output }) {
			return
		}
		num, _ := splitName(name)
		out = append(out, Workspace{ID: max(num, 0), Name: name, Monitor: output, Persistent: true, Virtual: true})
	}
	// a bar showing every monitor puts each list on its own output; the
	// every-bar list then goes on this bar's
	outputs := []string{self}
	if mode != monitorSelf && mode != monitorAll && mode != "" {
		outputs = []string{mode}
	}
	if mode == monitorAll || mode == "" {
		for name := range p.PerOutput {
			for _, ws := range p.PerOutput[name] {
				add(ws, name)
			}
		}
		for _, ws := range p.All {
			add(ws, self)
		}
		return out
	}
	for _, o := range outputs {
		for _, ws := range p.on(o) {
			add(ws, o)
		}
	}
	return out
}

// splitName takes a leading number off a name: 1:web is 1 and web, 3 is 3
// and 3, web is -1 and web.
func splitName(name string) (int, string) {
	i := 0
	for i < len(name) && name[i] >= '0' && name[i] <= '9' {
		i++
	}
	if i == 0 {
		return -1, name
	}
	n, err := strconv.Atoi(name[:i])
	if err != nil {
		return -1, name
	}
	if i == len(name) {
		return n, name
	}
	label := strings.TrimLeft(name[i:], ": ")
	if label == "" {
		label = name
	}
	return n, label
}

// sortWorkspaces orders in place. compositor keeps the backend's order,
// with persistent ones that don't exist yet placed by number among them.
func sortWorkspaces(list []Workspace, mode string) {
	switch mode {
	case sortNumber:
		slices.SortStableFunc(list, func(a, b Workspace) int {
			na, _ := splitName(displayName(a))
			nb, _ := splitName(displayName(b))
			switch {
			case na < 0 && nb < 0:
				return strings.Compare(displayName(a), displayName(b))
			case na < 0:
				return 1
			case nb < 0:
				return -1
			}
			return na - nb
		})
	case sortName:
		slices.SortStableFunc(list, func(a, b Workspace) int {
			return strings.Compare(displayName(a), displayName(b))
		})
	default:
		var virt []Workspace
		real := list[:0:0]
		for _, w := range list {
			if w.Virtual {
				virt = append(virt, w)
			} else {
				real = append(real, w)
			}
		}
		for _, v := range virt {
			at := len(real)
			if v.ID > 0 {
				if i := slices.IndexFunc(real, func(w Workspace) bool { return !w.Special && w.ID > v.ID }); i >= 0 {
					at = i
				}
			}
			real = slices.Insert(real, at, v)
		}
		copy(list, real)
	}
}

// displayName is the name without special:
func displayName(w Workspace) string {
	if w.Special {
		return strings.TrimPrefix(w.Name, "special:")
	}
	return w.Name
}

// describe is a workspace's placeholders and states
func describe(w Workspace) (data, map[string]bool) {
	name := displayName(w)
	num, label := splitName(name)
	d := data{ID: w.ID, Name: name, Num: num, Label: label, Monitor: w.Monitor, Windows: w.Windows}
	states := map[string]bool{
		urgent.Name:     w.Urgent,
		active.Name:     w.Active,
		visible.Name:    w.Visible && !w.Active,
		special.Name:    w.Special,
		empty.Name:      w.Windows == 0,
		occupied.Name:   w.Windows > 0,
		persistent.Name: w.Persistent,
	}
	return d, states
}

func (m *wsModule) activeWorkspace(list []Workspace) string {
	for _, ws := range onMonitor(list, m.opts.Monitor, m.self) {
		if ws.Active {
			return m.b.Region(ws)
		}
	}
	return ""
}

func (m *wsModule) Render(w *module.Writer[data]) {
	m.shown = m.view()
	for _, ws := range m.shown {
		d, on := describe(ws)
		var states []string
		for _, s := range wsStates {
			if on[s.Name] {
				states = append(states, s.Name)
			}
		}
		opts := []module.SegOpt{module.States(states...), module.Region(m.b.Region(ws))}
		if ws.Active {
			opts = append(opts, module.Use(m.spring))
		}
		w.Text(d, opts...)
	}
}
