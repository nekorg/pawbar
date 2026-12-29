// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/module"
)

const (
	backoffMin = time.Second
	backoffMax = 30 * time.Second
	// a reload stops the old modules before it starts the new ones, the
	// process waits this long for its next user
	graceFor = time.Second
	// bars reload one after another; settle once they all did
	settleFor = 250 * time.Millisecond
	// every bar passes on the same wake
	wakeOnce = 2 * time.Second
	maxNotes = 64
	// triggers a bar that draws nothing holds on to
	maxFires = 64
)

// Pool owns every running plugin process. All bars share one, and entries
// that are the same on several bars share a process.
type Pool struct {
	// Log gets everything worth a line in the log, bad marking what went
	// wrong.
	Log func(plugin string, bad bool, format string, args ...any)
	// Trace, when set, sees every line: '>' to the plugin, '<' from it,
	// '|' its stderr, '!' a mistake.
	Trace func(dir byte, line string)

	mu     sync.Mutex
	shared map[string]*shared
	// stopping are processes told to exit that haven't yet
	stopping map[*proc]bool
	open     int
	closed   bool
}

func NewPool(log func(plugin string, bad bool, format string, args ...any)) *Pool {
	return &Pool{Log: log, shared: map[string]*shared{}, stopping: map[*proc]bool{}}
}

// shared is one config entry's process and everyone showing it.
// Guarded by Pool.mu.
type shared struct {
	pool    *Pool
	key     string
	man     *Manifest
	holders []*Holder

	proc    *proc
	gen     int
	backoff time.Duration
	retry   *time.Timer
	grace   *time.Timer
	settle  *time.Timer
	monWait *time.Timer

	// what it showed last: for every monitor, and for single ones over that
	all      *Render
	mon      map[string]*Render
	err      string
	sentOpts map[string]any
	sentMons []monitorMsg
	woke     time.Time
	noted    map[string]bool
	menus    map[int]*openMenu
	// watching is a goroutine pinging the plugin, owes since when a ping
	// has no answer
	watching bool
	owes     time.Time
}

// Holder is one bar's use of a plugin.
type Holder struct {
	pool *Pool
	s    *shared
	// want is the entry this holder shows, ahead of s.key during a reload
	want      string
	base, cur map[string]any
	mon       monitorMsg
	notify    chan struct{}
	gone      bool
	fires     []fire
	// how the bar opens menus, nil without a bar
	menus func() menu.Menus
	spawn func(func())
}

// View is what a holder should show.
type View struct {
	// Render is nil until the plugin has sent one.
	Render *Render
	// Err is what the error chip says, "" without one.
	Err string
	// fires are the triggers since the last View.
	fires []fire
}

func entryKey(m *Manifest, entry string) string { return m.Dir + "\x00" + entry }

// Attach joins the process for entry, starting it when this is the first.
func (p *Pool) Attach(m *Manifest, entry string, opts map[string]any, mon monitorMsg) *Holder {
	p.mu.Lock()
	defer p.mu.Unlock()
	h := &Holder{pool: p, want: entryKey(m, entry), base: opts, cur: opts, mon: mon, notify: make(chan struct{}, 1)}
	p.join(h, m)
	return h
}

func (p *Pool) join(h *Holder, m *Manifest) {
	s := p.shared[h.want]
	if s != nil && !s.fits(m, h.base) {
		// same words, other meaning: the manifest changed, or a theme color
		// under an option did. whoever is left on the old one moves too
		s.key = ""
		if len(s.holders) == 0 {
			delete(p.shared, h.want)
			s.stop()
		}
		s = nil
	}
	if s == nil {
		s = &shared{pool: p, key: h.want, man: m, mon: map[string]*Render{}, noted: map[string]bool{}, menus: map[int]*openMenu{}}
		p.shared[h.want] = s
	}
	if s.grace != nil {
		s.grace.Stop()
		s.grace = nil
	}
	h.s = s
	s.holders = append(s.holders, h)
	if s.proc == nil && s.retry == nil {
		s.start()
		return
	}
	s.syncOptions()
	s.monitorsChanged()
	h.poke()
}

// fits reports whether the running process can serve these options without
// a restart.
func (s *shared) fits(m *Manifest, base map[string]any) bool {
	if s.man.Rev != m.Rev {
		return false
	}
	if len(s.holders) == 0 {
		return s.sentOpts == nil || sameOptions(m.fixed(), s.sentOpts, base)
	}
	return sameOptions(m.fixed(), s.holders[0].base, base)
}

func sameOptions(names []string, a, b map[string]any) bool {
	for _, n := range names {
		if !reflect.DeepEqual(a[n], b[n]) {
			return false
		}
	}
	return true
}

func (h *Holder) poke() {
	select {
	case h.notify <- struct{}{}:
	default:
	}
}

func (s *shared) poke() {
	for _, h := range s.holders {
		h.poke()
	}
}

func (s *shared) logf(bad bool, format string, args ...any) {
	if s.pool.Log != nil {
		s.pool.Log(s.man.Name, bad, format, args...)
	}
}

func (s *shared) trace(dir byte, line string) {
	if s.pool.Trace != nil {
		s.pool.Trace(dir, line)
	}
}

// note logs a mistake the first time it happens.
func (s *shared) note(msg string) {
	s.trace('!', msg)
	if s.noted[msg] || len(s.noted) >= maxNotes {
		return
	}
	s.noted[msg] = true
	s.logf(true, "%s", msg)
}

func (s *shared) start() {
	if s.pool.closed {
		return
	}
	s.retry = nil
	s.gen++
	gen := s.gen
	p := s.pool
	// every callback may come after this run was given up on
	locked := func(fn func()) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if s.gen == gen {
			fn()
		}
	}
	pr, err := startProc(s.man, procEvents{
		sent: func(b []byte) { s.trace('>', string(b)) },
		line: func(b []byte) {
			msg, warnings, err := s.man.parseLine(b)
			locked(func() { s.line(b, msg, warnings, err) })
		},
		stderr: func(l string) { s.trace('|', l); s.logf(false, "stderr: %.300s", l) },
		note:   func(f string, a ...any) { locked(func() { s.note(fmt.Sprintf(f, a...)) }) },
		exit: func(err error, lived time.Duration) {
			locked(func() { s.exited(err, lived) })
		},
	})
	if err != nil {
		s.exited(err, 0)
		return
	}
	s.proc = pr
	s.sentOpts, s.sentMons = s.options(), s.monitors()
	pr.send(initMsg{Type: "init", Protocol: Protocol, Options: s.sentOpts, Monitors: s.sentMons})
}

// exited shows the chip and tries again later. A plugin is meant to run
// until it is told to stop, so a clean exit counts too.
func (s *shared) exited(err error, lived time.Duration) {
	s.proc = nil
	what := "exited"
	if err != nil {
		what = strings.TrimPrefix(err.Error(), "fork/exec ")
	}
	if lived >= backoffMax {
		s.backoff = 0
	}
	s.backoff = min(max(2*s.backoff, backoffMin), backoffMax)
	s.err = "plugin stopped: " + what
	s.all, s.mon = nil, map[string]*Render{}
	s.dropMenus(nil)
	s.trace('!', fmt.Sprintf("%s, starting it again in %v", what, s.backoff))
	s.logf(true, "%s, starting it again in %v", what, s.backoff)
	gen := s.gen
	s.retry = time.AfterFunc(s.backoff, func() {
		s.pool.mu.Lock()
		defer s.pool.mu.Unlock()
		if s.gen == gen && s.retry != nil {
			s.start()
		}
	})
	s.poke()
}

func (s *shared) line(b []byte, msg message, warnings []string, err error) {
	if err == nil && msg.kind == "" {
		return
	}
	s.trace('<', string(b))
	if err != nil {
		s.note(fmt.Sprintf("%v: %.200s", err, b))
		return
	}
	for _, w := range warnings {
		s.note(w)
	}
	switch msg.kind {
	case "render":
		s.err = ""
		if msg.monitor != "" {
			s.mon[msg.monitor] = msg.render
		} else {
			s.all = msg.render
			clear(s.mon)
		}
	case "error":
		s.err = msg.text
		s.logf(true, "error: %.300s", msg.text)
	case "trigger":
		if msg.fire == nil {
			return
		}
		for _, h := range s.holders {
			if len(h.fires) < maxFires {
				h.fires = append(h.fires, *msg.fire)
			}
		}
	case "menu", "submenu", "menu_close", "menu_draw", "menu_ready", "menu_focus", "menu_pointer":
		s.menuLine(msg)
		return
	case "pong":
		s.owes = time.Time{}
		return
	default:
		return
	}
	s.poke()
}

// options are the entry's, with what a state changes on any monitor.
func (s *shared) options() map[string]any {
	if len(s.holders) == 0 {
		return map[string]any{}
	}
	out := maps.Clone(s.holders[0].base)
	for _, o := range s.man.Options {
		if !o.Live {
			continue
		}
		for _, h := range s.holders {
			if v := h.cur[o.Name]; !reflect.DeepEqual(v, h.base[o.Name]) {
				out[o.Name] = v
				break
			}
		}
	}
	return out
}

func (s *shared) syncOptions() {
	if s.proc == nil || len(s.holders) == 0 {
		return
	}
	o := s.options()
	if reflect.DeepEqual(o, s.sentOpts) {
		return
	}
	s.sentOpts = o
	s.proc.send(optionsMsg{Type: "options", Options: o})
}

func (s *shared) monitors() []monitorMsg {
	out := []monitorMsg{}
	for _, h := range s.holders {
		if !slices.ContainsFunc(out, func(m monitorMsg) bool { return m.Name == h.mon.Name }) {
			out = append(out, h.mon)
		}
	}
	return out
}

// monitorsChanged sends the list once it holds still for a moment.
func (s *shared) monitorsChanged() {
	if s.monWait != nil {
		return
	}
	s.monWait = time.AfterFunc(100*time.Millisecond, func() {
		s.pool.mu.Lock()
		defer s.pool.mu.Unlock()
		s.monWait = nil
		m := s.monitors()
		if s.proc == nil || len(m) == 0 || slices.Equal(m, s.sentMons) {
			return
		}
		s.sentMons = m
		s.proc.send(monitorsMsg{Type: "monitors", Monitors: m})
	})
}

func (s *shared) leave(h *Holder) {
	s.dropMenus(h)
	s.holders = slices.DeleteFunc(s.holders, func(x *Holder) bool { return x == h })
	if len(s.holders) > 0 {
		s.syncOptions()
		s.monitorsChanged()
		return
	}
	if s.pool.closed || s.key == "" {
		s.stop()
		return
	}
	s.grace = time.AfterFunc(graceFor, func() {
		s.pool.mu.Lock()
		defer s.pool.mu.Unlock()
		if s.grace != nil && len(s.holders) == 0 {
			s.stop()
		}
	})
}

// stop ends it for good.
func (s *shared) stop() {
	for _, t := range []*time.Timer{s.retry, s.grace, s.settle, s.monWait} {
		if t != nil {
			t.Stop()
		}
	}
	s.gen++ // nothing it still says matters
	s.dropMenus(nil)
	p := s.pool
	if p.shared[s.key] == s {
		delete(p.shared, s.key)
	}
	pr := s.proc
	s.proc = nil
	if pr == nil {
		return
	}
	p.stopping[pr] = true
	pr.stop()
	go func() {
		<-pr.done
		p.mu.Lock()
		delete(p.stopping, pr)
		p.mu.Unlock()
	}()
}

// Close stops every plugin and waits for them to go.
func (p *Pool) Close() {
	p.mu.Lock()
	p.closed = true
	for _, s := range slices.Collect(maps.Values(p.shared)) {
		s.stop()
	}
	left := slices.Collect(maps.Keys(p.stopping))
	p.mu.Unlock()
	for _, pr := range left {
		<-pr.done
	}
}

// Release gives up this holder's use of the process.
func (h *Holder) Release() {
	h.pool.mu.Lock()
	defer h.pool.mu.Unlock()
	if h.gone {
		return
	}
	h.gone = true
	h.s.leave(h)
}

// Changes says when View has something new.
func (h *Holder) Changes() <-chan struct{} { return h.notify }

// View is what to show now.
func (h *Holder) View() View {
	h.pool.mu.Lock()
	defer h.pool.mu.Unlock()
	r := h.s.mon[h.mon.Name]
	if r == nil {
		r = h.s.all
	}
	v := View{Render: r, Err: h.s.err, fires: h.fires}
	h.fires = nil
	return v
}

var errDown = errors.New("the plugin is not running")

// Verb tells the plugin a binding ran.
func (h *Holder) Verb(v module.VerbDef, a module.VerbArgs) error {
	p := h.pool
	p.mu.Lock()
	defer p.mu.Unlock()
	if h.s.proc == nil {
		return errDown
	}
	m := verbMsg{
		Type: "verb", Name: v.Name, Args: a.Args, Button: a.Button,
		Monitor: h.mon.Name, Item: a.Region, Hover: a.Hover, Steps: a.Steps,
	}
	if m.Args == nil {
		m.Args = []string{}
	}
	if v.Menu {
		m.Open = h.s.expectMenu(h, v, a)
	}
	h.s.proc.send(m)
	return nil
}

// Hover says the pointer came to an item or left it.
func (h *Holder) Hover(item string, in bool) {
	h.send(hoverMsg{Type: "hover", Monitor: h.mon.Name, Item: item, In: in})
}

// Mouse passes on a mouse event, the position counting from the item's box.
func (h *Holder) Mouse(ev module.Mouse) {
	m := mouseMsg{
		Type: "mouse", Monitor: h.mon.Name, Item: ev.Region, Kind: ev.Kind, Button: ev.Button,
		X: ev.XPixel - ev.Module.Min.X, Y: ev.YPixel - ev.Module.Min.Y,
	}
	switch {
	case ev.Kind == "motion":
		m.Kind = "move"
	case strings.HasPrefix(ev.Button, "scroll-"):
		m.Kind = "wheel"
	}
	h.send(m)
}

func (h *Holder) send(v any) {
	h.pool.mu.Lock()
	defer h.pool.mu.Unlock()
	if h.s.proc != nil {
		h.s.proc.send(v)
	}
}

// SetMenus says how to open menus on the holder's bar, spawn running what
// blocks.
func (h *Holder) SetMenus(menus func() menu.Menus, spawn func(func())) {
	h.pool.mu.Lock()
	defer h.pool.mu.Unlock()
	h.menus, h.spawn = menus, spawn
}

// SetOptions says what the options are now, base being them without any
// state.
func (h *Holder) SetOptions(base, cur map[string]any) {
	h.pool.mu.Lock()
	defer h.pool.mu.Unlock()
	h.base, h.cur = base, cur
	h.s.syncOptions()
}

// SetMonitor says what the holder's monitor looks like now.
func (h *Holder) SetMonitor(m monitorMsg) {
	h.pool.mu.Lock()
	defer h.pool.mu.Unlock()
	if h.gone || h.mon == m {
		return
	}
	h.mon = m
	h.s.monitorsChanged()
}

// Wake passes on a resume from suspend.
func (h *Holder) Wake() {
	h.pool.mu.Lock()
	defer h.pool.mu.Unlock()
	if s := h.s; s.proc != nil && time.Since(s.woke) > wakeOnce {
		s.woke = time.Now()
		s.proc.send(wakeMsg{Type: "wake"})
	}
}

// Reconfigure moves the holder to a changed entry. The process stays when
// all its holders make the same move and nothing it can't change did.
func (h *Holder) Reconfigure(m *Manifest, entry string, base, cur map[string]any) {
	p := h.pool
	p.mu.Lock()
	defer p.mu.Unlock()
	old := h.s
	h.want = entryKey(m, entry)
	keep := old.man.Rev == m.Rev && sameOptions(m.fixed(), h.base, base)
	h.base, h.cur = base, cur
	if !keep {
		old.leave(h)
		p.join(h, m)
		return
	}
	if h.want == old.key {
		old.syncOptions()
		return
	}
	if old.settle == nil {
		old.settle = time.AfterFunc(settleFor, func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			old.settle = nil
			old.regroup()
		})
	}
}

// regroup gives the process to the holders of one entry and sends the
// others to their own.
func (s *shared) regroup() {
	if len(s.holders) == 0 {
		return
	}
	p := s.pool
	stays := func(h *Holder) bool { return h.want == s.key }
	if !slices.ContainsFunc(s.holders, stays) {
		to := s.holders[0].want
		if p.shared[to] == nil {
			if p.shared[s.key] == s {
				delete(p.shared, s.key)
			}
			s.key = to
			p.shared[to] = s
		}
	}
	for _, h := range slices.Clone(s.holders) {
		if !stays(h) {
			s.leave(h)
			p.join(h, s.man)
		}
	}
	s.syncOptions()
}

// AttachTest is Attach with a made up monitor, for running a plugin
// without a bar.
func (p *Pool) AttachTest(m *Manifest, opts any) *Holder {
	return p.Attach(m, "test", m.wireOptions(opts, module.StockRGB), monitorMsg{
		Name: "TEST-1", Width: 1920, Height: 1080, Scale: 1, CellWidth: 9, CellHeight: 20,
	})
}

// SetTestOptions is SetOptions for options as config decodes them.
func (h *Holder) SetTestOptions(m *Manifest, base, cur any) {
	h.SetOptions(m.wireOptions(base, module.StockRGB), m.wireOptions(cur, module.StockRGB))
}
