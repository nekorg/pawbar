// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/codelif/outputs"
	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/menus/wire"
)

// PoolSettings size the pool of pre-warmed menu panels.
type PoolSettings struct {
	// Target is how many spares one monitor wants: one for the menu, one
	// for the submenu that opens behind it.
	Target int
	// Max caps the whole desktop, since a spare costs a kitty window whether
	// anyone opens a menu or not. Negative is automatic, zero turns pooling
	// off and every menu cold starts.
	Max int
}

// settleDelay coalesces plan changes. At the default budget crossing a
// screen edge moves a spare, and a pointer dragged along the edge would
// otherwise move one per event. Nothing here is latency critical: a menu
// that misses the pool opens a panel on its own path.
const settleDelay = 150 * time.Millisecond

// readyTimeout bounds waiting for a fresh spare to warm up (panel, vaxis
// handshake, off-screen map). Generous; the wait returns on MsgReady.
const readyTimeout = 5 * time.Second

// spare is a menu host that is warm and waiting for MsgOpen, either because
// it just announced MsgReady or because it closed a menu and parked itself.
type spare struct {
	mon outputs.Monitor
	// gen is the shader generation it loaded; an older one is not reused
	gen uint64

	in  chan wire.Msg // to the host
	out chan wire.Msg // from the host

	stop     chan struct{}
	stopOnce sync.Once
	// done closes once the host has let go of its panel for good
	done chan struct{}
	// panel is closed under a host that will not stop; nil in tests
	panel *katnip.Panel
}

func newSpare(mon outputs.Monitor, gen uint64) *spare {
	return &spare{
		mon:  mon,
		gen:  gen,
		in:   make(chan wire.Msg, 16),
		out:  make(chan wire.Msg, 64),
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
}

func (sp *spare) alive() bool {
	select {
	case <-sp.done:
		return false
	default:
		return true
	}
}

// stopped reports whether pawbar asked the host to stop.
func (sp *spare) stopped() bool {
	select {
	case <-sp.stop:
		return true
	default:
		return false
	}
}

// repark is for idle spares only, a menu would vanish. the host reads it
// before any later MsgOpen.
func (sp *spare) repark() {
	select {
	case sp.in <- wire.Msg{Type: wire.MsgHide}:
	default:
	}
}

// kill stops the host and returns once it is gone. A host that ignores the
// stop loses its panel under it, which ends anything still drawing.
func (sp *spare) kill() {
	sp.stopOnce.Do(func() { close(sp.stop) })
	select {
	case <-sp.done:
		return
	case <-time.After(closeWait):
	}
	logging.Log.Warn().Msg("menus: panel host ignored stop, closing its panel")
	if sp.panel != nil {
		_ = sp.panel.Close()
	}
	select {
	case <-sp.done:
	case <-time.After(killWait):
		logging.Log.Error().Msg("menus: panel host survived losing its panel")
	}
}

// awaitReady blocks until the host sends MsgReady. The host says nothing
// more until MsgOpen, so whoever leases it next reads from exactly there.
func (sp *spare) awaitReady() bool {
	late := time.NewTimer(readyTimeout)
	defer late.Stop()
	for {
		select {
		case m := <-sp.out:
			if m.Type == wire.MsgReady {
				return true
			}
		case <-sp.done:
			return false
		case <-late.C:
			return false
		}
	}
}

// Pool owns every menu panel on the desktop: it keeps warm spares, lends them
// to bars and takes them back. A panel is pinned to its output for life, so
// the spares are spread over the monitors by intent, which only something
// that sees every bar can do.
type Pool struct {
	mu      sync.Mutex
	idle    map[string][]*spare
	warming map[string]int
	leased  map[*spare]struct{}
	closed  bool

	pool PoolSettings
	// bars is every output with a bar on it, in compositor order; recent
	// is the same outputs ranked by intent, most recent first.
	bars   []string
	recent []string
	want   map[string]int
	settle *time.Timer

	fxDir string
	gen   uint64

	backoff *Backoff

	// seams for tests, which have neither a compositor nor a kitty
	start    func(mon outputs.Monitor, fxDir string, gen uint64) (*spare, error)
	monitors func() ([]outputs.Monitor, error)
}

// NewPool keeps spares in host.
func NewPool(host *katnip.Host, pool PoolSettings) *Pool {
	b := &Pool{
		idle:     make(map[string][]*spare),
		warming:  make(map[string]int),
		leased:   make(map[*spare]struct{}),
		want:     make(map[string]int),
		pool:     pool,
		monitors: outputs.GetMonitors,
	}
	b.start = func(mon outputs.Monitor, fxDir string, gen uint64) (*spare, error) {
		return startSpare(host, mon, fxDir, gen)
	}
	return b
}

// SetBackoff holds background warming back on outputs whose panels keep
// failing. a menu being opened still tries.
func (b *Pool) SetBackoff(bo *Backoff) {
	b.mu.Lock()
	b.backoff = bo
	b.mu.Unlock()
}

// SetShaders points new spares at a shader pipeline. Idle ones loaded the old
// one and go; leased ones go when they come back.
func (b *Pool) SetShaders(dir string) {
	b.mu.Lock()
	if b.closed || dir == b.fxDir {
		b.mu.Unlock()
		return
	}
	b.fxDir = dir
	b.gen++
	// a spare whose panel died idle (kitty went, say) holds a slot for nothing
	for output, queue := range b.idle {
		b.idle[output] = slices.DeleteFunc(queue, func(sp *spare) bool { return !sp.alive() })
	}
	var stale []*spare
	for output, queue := range b.idle {
		stale = append(stale, queue...)
		delete(b.idle, output)
	}
	b.mu.Unlock()
	for _, sp := range stale {
		go sp.kill()
	}
	b.kick()
}

// SetOutputs names the monitors that have a bar. Spares anywhere else are
// closed: nobody can click the bar that would open them.
func (b *Pool) SetOutputs(names []string) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.bars = slices.Clone(names)

	var stale []*spare
	for output, queue := range b.idle {
		if slices.Contains(b.bars, output) {
			continue
		}
		stale = append(stale, queue...)
		delete(b.idle, output)
	}
	b.recent = slices.DeleteFunc(b.recent, func(o string) bool {
		return !slices.Contains(b.bars, o)
	})
	b.mu.Unlock()

	for _, sp := range stale {
		go sp.kill()
	}
	b.kick()
}

// SetLayout keeps parked panels off every monitor after one came, went or
// moved.
func SetLayout(b *Pool, cs *Catchers) {
	mons, err := b.monitors()
	if err != nil {
		logging.Log.Debug().Msgf("menus: monitor query for parking failed: %v", err)
		return
	}
	if setLayout(mons) {
		b.Repark()
		cs.repark()
	}
}

// Repark has idle spares park again, after the monitors changed or a kitty
// config reload made them opaque.
func (b *Pool) Repark() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, queue := range b.idle {
		for _, sp := range queue {
			sp.repark()
		}
	}
}

// WarmFor records that the pointer is on output, which is the pool's cue to
// move the spares there.
func (b *Pool) WarmFor(output string) {
	b.touch(output)
	b.kick()
}

// touch fronts the output the user just showed intent for. Leaving one never
// demotes it: with the pointer mid-screen, the bar it just left is still the
// likeliest next click.
func (b *Pool) touch(output string) {
	if output == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	recent := make([]string, 0, len(b.recent)+1)
	recent = append(recent, output)
	for _, o := range b.recent {
		if o != output {
			recent = append(recent, o)
		}
	}
	b.recent = recent
}

var errPoolClosed = errors.New("menus: the panel pool is shutting down")

// Acquire lends out a warm panel on output. An empty pool, or a spare warmed
// before the monitor changed mode, costs opening a panel on this path.
func (b *Pool) Acquire(output string) (*Conn, error) {
	// Opening a menu is the strongest statement of intent there is.
	b.touch(output)
	mon, ok := b.monitor(output)

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, errPoolClosed
	}
	var sp *spare
	for {
		queue := b.idle[output]
		if len(queue) == 0 {
			break
		}
		candidate := queue[len(queue)-1]
		b.idle[output] = queue[:len(queue)-1]
		if !candidate.alive() {
			continue
		}
		// A spare latches its output's scale while warming up, so one warmed
		// before a mode change would open at the wrong metrics.
		if ok && !sameGeometry(candidate.mon, mon) {
			logging.Log.Debug().Msgf("menus: dropping %s spare warmed at the old mode", output)
			go candidate.kill()
			continue
		}
		sp = candidate
		break
	}
	b.mu.Unlock()

	if sp == nil {
		logging.Log.Debug().Msgf("menus: no warm spare for %s, opening one now", output)
		var err error
		if sp, err = b.warm(mon, "opening a menu"); err != nil {
			return nil, err
		}
	}

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		sp.kill()
		return nil, errPoolClosed
	}
	b.leased[sp] = struct{}{}
	b.mu.Unlock()

	b.kick()
	return &Conn{
		in:      sp.in,
		out:     sp.out,
		gone:    sp.done,
		release: func(warm bool) { b.release(sp, warm) },
	}, nil
}

// release takes a lent panel back. warm says the panel answered MsgClose by
// parking itself off-screen, so it is a spare again and goes straight back to
// the pool: a menu opened and closed then costs nothing. Without it there is
// no telling what state the panel is in, and it is closed.
func (b *Pool) release(sp *spare, warm bool) {
	b.mu.Lock()
	if _, ok := b.leased[sp]; !ok {
		b.mu.Unlock()
		return
	}
	delete(b.leased, sp)
	output := sp.mon.Name
	recycle := warm && !b.closed && sp.gen == b.gen && sp.alive() && b.live(output) < b.want[output]
	if recycle {
		b.idle[output] = append(b.idle[output], sp)
	}
	b.mu.Unlock()

	if !recycle {
		sp.kill()
	}
	b.kick()
}

// Close closes every panel the pool owns, lent ones too.
func (b *Pool) Close() {
	b.mu.Lock()
	b.closed = true
	if b.settle != nil {
		b.settle.Stop()
	}
	var all []*spare
	for _, queue := range b.idle {
		all = append(all, queue...)
	}
	for sp := range b.leased {
		all = append(all, sp)
	}
	b.idle = make(map[string][]*spare)
	b.leased = make(map[*spare]struct{})
	b.mu.Unlock()

	var wg sync.WaitGroup
	for _, sp := range all {
		wg.Go(sp.kill)
	}
	wg.Wait()
}

// kick asks for a rebalance once the plan has stopped moving.
func (b *Pool) kick() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	if b.settle == nil {
		b.settle = time.AfterFunc(settleDelay, b.rebalance)
		return
	}
	b.settle.Reset(settleDelay)
}

// rebalance brings the pool in line with the current plan: reclaim what an
// output no longer deserves, warm what it lacks, in the background so it
// never blocks an open.
//
// Draining and filling off one snapshot can briefly overshoot the budget by
// panels still shutting down. That beats leaving the monitor under the
// pointer with nothing.
func (b *Pool) rebalance() {
	b.mu.Lock()
	if b.closed || b.start == nil {
		b.mu.Unlock()
		return
	}
	order := b.priority()
	b.want = plan(order, b.pool.Target, b.pool.Max)

	var stale []*spare
	for output, queue := range b.idle {
		surplus := min(b.live(output)-b.want[output], len(queue))
		if surplus <= 0 {
			continue
		}
		// Oldest first: a spare warmed more recently is the more likely to
		// still match its output's mode.
		stale = append(stale, queue[:surplus]...)
		b.idle[output] = slices.Clone(queue[surplus:])
	}

	need := make(map[string]int, len(order))
	for _, output := range order {
		if !b.backoff.allow(output) {
			continue
		}
		if n := b.want[output] - b.live(output); n > 0 {
			need[output] = n
			b.warming[output] += n
		}
	}
	b.mu.Unlock()

	for _, sp := range stale {
		go sp.kill()
	}
	for output, n := range need {
		mon, _ := b.monitor(output)
		for range n {
			go b.warmOne(output, mon)
		}
	}
}

// warmOne opens a single spare and files it, unless the plan moved on while
// it was starting; it can only ever open on its own output.
func (b *Pool) warmOne(output string, mon outputs.Monitor) {
	sp, err := b.warm(mon, "warming a spare")

	b.mu.Lock()
	b.warming[output]--
	keep := err == nil && !b.closed && sp.gen == b.gen && b.live(output) < b.want[output]
	if keep {
		b.idle[output] = append(b.idle[output], sp)
		// the monitors may have moved while it warmed
		sp.repark()
	}
	b.mu.Unlock()

	if err == nil && !keep {
		sp.kill()
	}
}

// live counts the panels an output has: warm, warming, and lent out. A lent
// panel holds its output's budget rather than being replaced while it is
// open, because it comes back and because max caps the panels that exist,
// not just the idle ones.
//
// Caller holds b.mu.
func (b *Pool) live(output string) int {
	n := len(b.idle[output]) + b.warming[output]
	for sp := range b.leased {
		if sp.mon.Name == output {
			n++
		}
	}
	return n
}

// priority ranks the outputs the pool may warm on: most recent intent first,
// then the bars nobody has pointed at yet, primary first.
//
// Caller holds b.mu.
func (b *Pool) priority() []string {
	order := make([]string, 0, len(b.bars))
	for _, o := range b.recent {
		if slices.Contains(b.bars, o) {
			order = append(order, o)
		}
	}
	rest := make([]string, 0, len(b.bars))
	for _, o := range b.bars {
		if !slices.Contains(order, o) {
			rest = append(rest, o)
		}
	}
	if primary := b.primary(); primary != "" {
		if i := slices.Index(rest, primary); i > 0 {
			rest = slices.Insert(slices.Delete(rest, i, i+1), 0, primary)
		}
	}
	return append(order, rest...)
}

// warm starts a spare on mon, counting a failure against the output; what
// says what it was for, in the log
func (b *Pool) warm(mon outputs.Monitor, what string) (*spare, error) {
	b.mu.Lock()
	start, dir, gen, bo := b.start, b.fxDir, b.gen, b.backoff
	b.mu.Unlock()
	if start == nil {
		return nil, errors.New("menus: nowhere to put a panel")
	}
	sp, err := start(mon, dir, gen)
	if err != nil {
		bo.failed(mon.Name, fmt.Errorf("%s: %w", what, err))
		return nil, err
	}
	bo.started(mon.Name)
	born := time.Now()
	// a spare that dies idle (kitty went, say) is replaced. one lent out ends
	// with its menu, that is no failure
	go func() {
		<-sp.done
		b.mu.Lock()
		_, leased := b.leased[sp]
		b.mu.Unlock()
		bo.ended(mon.Name, time.Since(born), !leased && !sp.stopped())
		b.kick()
	}()
	return sp, nil
}

// monitor resolves an output name to its current geometry.
func (b *Pool) monitor(name string) (outputs.Monitor, bool) {
	if name == "" {
		return outputs.Monitor{}, false
	}
	monitors, err := b.monitors()
	if err != nil {
		logging.Log.Debug().Msgf("menus: monitor query failed (%v); opening unpinned", err)
		return outputs.Monitor{}, false
	}
	return findMonitor(monitors, name)
}

// primary is where the spares wait until a bar reports the pointer.
func (b *Pool) primary() string {
	monitors, err := b.monitors()
	if err != nil || len(monitors) == 0 {
		return ""
	}
	for _, m := range monitors {
		if m.IsPrimary {
			return m.Name
		}
	}
	return monitors[0].Name
}

// sameGeometry reports whether a spare warmed for a is still right for b.
func sameGeometry(a, b outputs.Monitor) bool {
	return a.ScaledWidth == b.ScaledWidth && a.ScaledHeight == b.ScaledHeight && a.Scale == b.Scale
}

func findMonitor(mons []outputs.Monitor, name string) (outputs.Monitor, bool) {
	for _, m := range mons {
		if m.Name == name {
			return m, true
		}
	}
	return outputs.Monitor{}, false
}

// plan splits the budget across order, the outputs ranked by intent.
//
// The first one takes its whole chain: a panel is pinned to its monitor when
// kitty creates it, there is one pointer, and only the bar under it can be
// clicked next, so half a chain there serves nobody. What is left hedges the
// other monitors a spare at a time, so every bar's first menu opens warm
// before any bar's second one does.
//
// A negative max is exactly that hedge for every monitor there is.
func plan(order []string, target, max int) map[string]int {
	want := make(map[string]int, len(order))
	if target <= 0 || max == 0 || len(order) == 0 {
		return want
	}
	if max < 0 {
		max = target + len(order) - 1
	}
	budget := min(max, target*len(order))

	n := min(target, budget)
	want[order[0]] = n
	budget -= n

	for level := 1; level <= target && budget > 0; level++ {
		for _, output := range order[1:] {
			if budget == 0 {
				break
			}
			want[output] = level
			budget--
		}
	}
	return want
}
