// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package pawbar is for writing pawbar plugins.
//
// A plugin is a program next to a plugin.yaml, which names its options,
// placeholders, states and verbs. The program hands functions to a [Bar] and
// calls [Bar.Run]:
//
//	bar := pawbar.New()
//	count := 0
//	bar.Verb("add", func(v pawbar.Verb) { count++ })
//	bar.Render(func() pawbar.Render {
//		return pawbar.Render{Data: pawbar.Data{"count": count}}
//	})
//	bar.Run()
//
// They run one at a time, and the module is rendered after each of them, so
// they can share variables without locks. Anything slow belongs in a goroutine
// that hands its result to [Bar.Do].
//
// What a plugin prints goes to pawbar's log.
package pawbar

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Bar is the connection to pawbar. A plugin creates one with [New], registers
// its functions, and then calls [Bar.Run].
type Bar struct {
	init            func(Options)
	optionsChanged  func(Options)
	monitorsChanged func([]Monitor)
	picked          func(id string)
	load            func(id string) []Row
	hover           func(Hover)
	mouse           func(Mouse)
	wake            func()
	stop            func()
	render          func() Render
	renderEach      func(Monitor) Render
	verbs           map[string]func(Verb)
	timers          []*timer

	options  Options
	monitors []Monitor
	// what pawbar has, by monitor
	sent     map[string][]byte
	err      string
	errSent  string
	triggers []Trigger

	queue queue
	outMu sync.Mutex
	out   io.Writer

	mu    sync.Mutex
	menus map[int]*Menu
	drawn map[int]*Canvas
}

// New returns a Bar without any functions.
func New() *Bar {
	return &Bar{
		verbs: map[string]func(Verb){}, sent: map[string][]byte{},
		queue: queue{more: make(chan struct{}, 1)},
		menus: map[int]*Menu{}, drawn: map[int]*Canvas{},
	}
}

// Init sets the function that is called once at the start, when the options
// and monitors are known.
func (b *Bar) Init(fn func(Options)) { b.init = fn }

// Verb sets the function that is called when a mouse binding runs the verb
// with this name, which has to be listed under `verbs` in `plugin.yaml`. The
// error chip is shown if a listed verb has no function.
func (b *Bar) Verb(name string, fn func(Verb)) { b.verbs[name] = fn }

// Every sets a function that is called in a fixed interval, for the first time
// after one interval. A call is skipped if the previous one hasn't run yet.
func (b *Bar) Every(d time.Duration, fn func()) {
	b.timers = append(b.timers, &timer{every: d, fn: fn})
}

// EveryOption reads the interval from the `duration` option with this name.
// The interval changes with the option if it is live.
func (b *Bar) EveryOption(name string, fn func()) {
	b.timers = append(b.timers, &timer{option: name, fn: fn})
}

// Render sets the function that is called after every other function. It
// returns what the module displays.
func (b *Bar) Render(fn func() Render) { b.render, b.renderEach = fn, nil }

// RenderEach sets the function that is called once for each monitor, for
// different values on each monitor. It is used in place of [Bar.Render].
func (b *Bar) RenderEach(fn func(Monitor) Render) { b.renderEach, b.render = fn, nil }

// Picked sets the function that is called with the `ID` of a menu row when the
// row is chosen.
func (b *Bar) Picked(fn func(id string)) { b.picked = fn }

// Load sets the function that is called with the `ID` of a menu row when its
// submenu is opened, if `Submenu` is `true`. It returns the rows of the
// submenu within 2 seconds.
func (b *Bar) Load(fn func(id string) []Row) { b.load = fn }

// Hover sets the function that is called when the pointer enters or leaves the
// module or an item. `hover` has to be listed under `events` in `plugin.yaml`.
func (b *Bar) Hover(fn func(Hover)) { b.hover = fn }

// Mouse sets the function that is called on every mouse event over the module.
// `mouse` has to be listed under `events` in `plugin.yaml`.
func (b *Bar) Mouse(fn func(Mouse)) { b.mouse = fn }

// OptionsChanged sets the function that is called when a live option was
// changed in the config or by a state.
func (b *Bar) OptionsChanged(fn func(Options)) { b.optionsChanged = fn }

// MonitorsChanged sets the function that is called when a monitor was
// connected, disconnected or changed.
func (b *Bar) MonitorsChanged(fn func([]Monitor)) { b.monitorsChanged = fn }

// Wake sets the function that is called after a suspend.
func (b *Bar) Wake(fn func()) { b.wake = fn }

// Stop sets the function that is called before the plugin exits. After 2
// seconds, the process is killed.
func (b *Bar) Stop(fn func()) { b.stop = fn }

// Options returns the current options, including the defaults.
func (b *Bar) Options() Options { return b.options }

// Monitors returns the monitors with this plugin.
func (b *Bar) Monitors() []Monitor { return b.monitors }

// Trigger starts an effect that runs once, after the next render. The effect
// has to be listed under `effects` in `plugin.yaml`.
func (b *Bar) Trigger(t Trigger) { b.triggers = append(b.triggers, t) }

// Error shows the error chip with this text, until the next function call
// without an error.
func (b *Bar) Error(text string) {
	if text == "" {
		text = "the plugin reported an error"
	}
	b.err = text
}

// Do runs `fn` in turn with the other functions, waits for it, and renders the
// module. Goroutines have to use it to access the variables of the other
// functions. It can't be used in a function that was called by the SDK,
// because it would wait for that function to return.
func (b *Bar) Do(fn func()) {
	done := make(chan struct{})
	if b.queue.put(func() { fn(); close(done) }) {
		select {
		case <-done:
		case <-b.queue.closed():
		}
	}
}

// Run connects to pawbar and runs until the plugin is stopped. The error is
// set if the messages from pawbar can't be read.
func (b *Bar) Run() error {
	// prints of the plugin, and programs it starts, stay out of the messages
	in, err := syscall.Dup(0)
	if err != nil {
		return err
	}
	out, err := syscall.Dup(1)
	if err != nil {
		return err
	}
	syscall.CloseOnExec(in)
	syscall.CloseOnExec(out)
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer null.Close()
	if err := syscall.Dup3(int(null.Fd()), 0, 0); err != nil {
		return err
	}
	if err := syscall.Dup3(2, 1, 0); err != nil {
		return err
	}
	// comes along with the end of stdin, Stop needs the time
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	go func() {
		<-term
		b.queue.close()
	}()
	return b.serve(os.NewFile(uintptr(in), "pawbar"), os.NewFile(uintptr(out), "pawbar"))
}

func (b *Bar) serve(in io.Reader, out io.Writer) error {
	b.out = out
	lost := make(chan error, 1)
	go func() {
		lost <- b.read(in)
		b.queue.close()
	}()
	for {
		fn := b.queue.get()
		if fn == nil {
			break
		}
		fn()
		b.show()
	}
	for _, t := range b.timers {
		t.set(b, 0)
	}
	b.mu.Lock()
	for _, c := range b.drawn {
		c.cancel()
	}
	b.mu.Unlock()
	if b.stop != nil {
		b.stop()
	}
	select {
	case err := <-lost:
		return err
	default:
		return nil
	}
}

// read queues what pawbar says, and answers what can't wait for its turn.
func (b *Bar) read(in io.Reader) error {
	r := bufio.NewReader(in)
	for {
		line, err := r.ReadBytes('\n')
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := b.hear(line); err != nil {
			fmt.Fprintf(os.Stderr, "from pawbar: %v: %s", err, line)
		}
	}
}

func (b *Bar) hear(line []byte) error {
	var kind struct{ Type string }
	if err := json.Unmarshal(line, &kind); err != nil {
		return err
	}
	switch kind.Type {
	case "init":
		return on(b, line, func(m initMsg) {
			b.options, b.monitors = m.Options, m.Monitors
			if b.init != nil {
				b.init(b.options)
			}
			b.setTimers()
		})
	case "options":
		return on(b, line, func(m optionsChangedMsg) {
			b.options = m.Options
			if b.optionsChanged != nil {
				b.optionsChanged(b.options)
			}
			b.setTimers()
		})
	case "verb":
		return on(b, line, func(v Verb) {
			v.bar = b
			if fn := b.verbs[v.Name]; fn != nil {
				fn(v)
			} else {
				b.Error(fmt.Sprintf("the program has no function for the verb %q", v.Name))
			}
		})
	case "hover":
		return on(b, line, func(h Hover) { call(b.hover, h) })
	case "mouse":
		return on(b, line, func(m Mouse) { call(b.mouse, m) })
	case "monitors":
		return on(b, line, func(m monitorsChangedMsg) {
			b.monitors = m.Monitors
			call(b.monitorsChanged, b.monitors)
		})
	case "wake":
		b.queue.put(func() {
			if b.wake != nil {
				b.wake()
			}
		})
	case "menu_click":
		return on(b, line, func(m menuClickMsg) { call(b.picked, m.ID) })
	case "menu_load":
		return on(b, line, func(m menuLoadMsg) {
			rows := []Row{}
			if b.load != nil {
				rows = append(rows, b.load(m.ID)...)
			}
			b.send("submenu", submenuMsg{Open: m.Open, ID: m.ID, Items: rows})
		})
	case "menu_tty":
		var m menuTTYMsg
		if err := json.Unmarshal(line, &m); err != nil {
			return err
		}
		b.mu.Lock()
		c := b.drawn[m.Open]
		b.mu.Unlock()
		if c != nil {
			return c.lent(m)
		}
	case "menu_closed":
		var m menuClosedMsg
		if err := json.Unmarshal(line, &m); err != nil {
			return err
		}
		b.mu.Lock()
		if c := b.drawn[m.Open]; c != nil {
			c.cancel()
		}
		if l := b.menus[m.Open]; l != nil {
			l.closed.Store(true)
		}
		delete(b.drawn, m.Open)
		delete(b.menus, m.Open)
		b.mu.Unlock()
	case "ping":
		b.send("pong", struct{}{})
	}
	return nil
}

func on[M any](b *Bar, line []byte, fn func(M)) error {
	var m M
	if err := json.Unmarshal(line, &m); err != nil {
		return err
	}
	b.queue.put(func() { fn(m) })
	return nil
}

func call[M any](fn func(M), m M) {
	if fn != nil {
		fn(m)
	}
}

// show renders, and says so if that made a difference.
func (b *Bar) show() {
	if b.err != "" {
		if b.err != b.errSent {
			b.send("error", errorMsg{Text: b.err})
			b.errSent = b.err
			clear(b.sent)
		}
		b.err, b.triggers = "", nil
		return
	}
	switch {
	case b.renderEach != nil:
		for _, m := range b.monitors {
			r := b.renderEach(m)
			r.Monitor = m.Name
			b.sendRender(r)
		}
	case b.render != nil:
		b.sendRender(b.render())
	}
	b.errSent = ""
	for _, t := range b.triggers {
		b.send("trigger", t)
	}
	b.triggers = nil
}

func (b *Bar) sendRender(r Render) {
	r.Data = times(r.Data)
	r.Items = slices.Clone(r.Items)
	for i := range r.Items {
		r.Items[i].Data = times(r.Items[i].Data)
	}
	line := message("render", r)
	if !bytes.Equal(line, b.sent[r.Monitor]) {
		b.sent[r.Monitor] = line
		b.write(line)
	}
}

// times makes unix seconds of the times in d.
func times(d Data) Data {
	var out Data
	for k, v := range d {
		if t, ok := v.(time.Time); ok {
			if out == nil {
				out = make(Data, len(d))
				for k, v := range d {
					out[k] = v
				}
			}
			out[k] = float64(t.UnixNano()) / 1e9
		}
	}
	if out == nil {
		return d
	}
	return out
}

func message(kind string, v any) []byte {
	body, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("pawbar: %s: %v", kind, err))
	}
	line := append([]byte(`{"type":"`+kind+`"`), ',')
	if string(body) == "{}" {
		line = line[:len(line)-1]
	}
	return append(append(line, body[1:]...), '\n')
}

func (b *Bar) send(kind string, v any) { b.write(message(kind, v)) }

func (b *Bar) write(line []byte) {
	b.outMu.Lock()
	defer b.outMu.Unlock()
	b.out.Write(line) // a pawbar that is gone also closes stdin
}

type timer struct {
	every  time.Duration
	option string
	fn     func()

	now     time.Duration
	quit    chan struct{}
	waiting atomic.Bool
}

func (b *Bar) setTimers() {
	for _, t := range b.timers {
		d := t.every
		if t.option != "" {
			d = b.options.Duration(t.option)
		}
		t.set(b, d)
	}
}

func (t *timer) set(b *Bar, d time.Duration) {
	if d == t.now {
		return
	}
	if t.quit != nil {
		close(t.quit)
		t.quit = nil
	}
	if t.now = d; d <= 0 {
		return
	}
	quit := make(chan struct{})
	t.quit = quit
	go func() {
		tick := time.NewTicker(d)
		defer tick.Stop()
		for {
			select {
			case <-quit:
				return
			case <-tick.C:
				// a slow plugin skips a beat, it doesn't fall behind
				if !t.waiting.Swap(true) {
					b.queue.put(func() { t.waiting.Store(false); t.fn() })
				}
			}
		}
	}()
}

// queue is what waits for its turn. It never blocks who puts something in.
type queue struct {
	mu   sync.Mutex
	fns  []func()
	done chan struct{}
	over bool
	more chan struct{}
}

func (q *queue) put(fn func()) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.over {
		return false
	}
	q.fns = append(q.fns, fn)
	q.poke()
	return true
}

func (q *queue) poke() {
	select {
	case q.more <- struct{}{}:
	default:
	}
}

// closed is closed once nothing runs anymore.
func (q *queue) closed() <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.done == nil {
		q.done = make(chan struct{})
		if q.over {
			close(q.done)
		}
	}
	return q.done
}

func (q *queue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.over {
		return
	}
	q.over = true
	q.fns = nil
	if q.done != nil {
		close(q.done)
	}
	q.poke()
}

// get waits for the next one, nil at the end.
func (q *queue) get() func() {
	for {
		q.mu.Lock()
		if q.over {
			q.mu.Unlock()
			return nil
		}
		if len(q.fns) > 0 {
			fn := q.fns[0]
			q.fns = q.fns[1:]
			q.mu.Unlock()
			return fn
		}
		q.mu.Unlock()
		<-q.more
	}
}

// Options contains the current options by name, including the defaults. The
// methods return the zero value for an option that isn't in plugin.yaml.
type Options map[string]any

// Duration returns the value of a `duration` option.
func (o Options) Duration(name string) time.Duration {
	return time.Duration(o.Float(name) * float64(time.Second))
}

// Float returns the value of a `number`, `int` or `percent` option, or a
// `duration` as a number of seconds.
func (o Options) Float(name string) float64 { v, _ := o[name].(float64); return v }

// Int returns the value of an `int` or `percent` option.
func (o Options) Int(name string) int { return int(o.Float(name)) }

// Bool returns the value of a `bool` option.
func (o Options) Bool(name string) bool { v, _ := o[name].(bool); return v }

// String returns the value of a `string` or `choice` option, or a `color` in
// the form `#rrggbb`.
func (o Options) String(name string) string { v, _ := o[name].(string); return v }

// Strings returns the value of a `list` option.
func (o Options) Strings(name string) []string {
	list, _ := o[name].([]any)
	out := make([]string, 0, len(list))
	for _, v := range list {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
