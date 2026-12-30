// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package core

import (
	"path/filepath"
	"runtime"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/rs/zerolog"
)

const (
	reloadDebounce = 250 * time.Millisecond
	relinkEvery    = 2 * time.Second
)

// WatchConfig watches the directory containing path (editors replace files
// by rename, so watching the file itself would go stale) and delivers a
// debounced signal whenever the config file may have changed. The watcher
// stops when done closes.
func WatchConfig(done <-chan struct{}, path string, log zerolog.Logger) (<-chan struct{}, error) {
	return WatchFiles(done, []string{path}, log)
}

// WatchFiles is WatchConfig over several files, one signal for a change to
// any of them. A symlinked file is followed to its target too, re-resolved
// after every change so a retargeted link is picked up.
func WatchFiles(done <-chan struct{}, paths []string, log zerolog.Logger) (<-chan struct{}, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	want := make(map[string]bool)
	dirs := make(map[string]bool)
	targets := make(map[string]string)
	track := func(p string) error {
		p = filepath.Clean(p)
		want[p] = true
		d := filepath.Dir(p)
		if dirs[d] {
			return nil
		}
		dirs[d] = true
		return w.Add(d)
	}
	follow := func() (moved bool) {
		for _, p := range paths {
			t, err := filepath.EvalSymlinks(p)
			if err != nil {
				continue
			}
			moved = moved || targets[p] != t
			targets[p] = t
			if !want[t] {
				if err := track(t); err != nil {
					log.Warn().Msgf("config watch: %s: %v", t, err)
				}
			}
		}
		return moved
	}
	for _, p := range paths {
		if err := track(p); err != nil {
			_ = w.Close()
			return nil, err
		}
	}
	follow()
	out := make(chan struct{}, 1)

	go func() {
		defer func() { _ = w.Close() }()
		var timer *time.Timer
		var timerC <-chan time.Time
		soon := func() {
			if timer == nil {
				timer = time.NewTimer(reloadDebounce)
				timerC = timer.C
			} else {
				timer.Reset(reloadDebounce)
			}
		}
		// kqueue says nothing about a link that points elsewhere now
		var relink <-chan time.Time
		if runtime.GOOS != "linux" {
			t := time.NewTicker(relinkEvery)
			defer t.Stop()
			relink = t.C
		}
		for {
			select {
			case <-done:
				return
			case ev, ok := <-w.Events:
				if !ok {
					return
				}
				if !want[filepath.Clean(ev.Name)] {
					continue
				}
				follow()
				soon()
			case <-relink:
				if follow() {
					soon()
				}
			case err, ok := <-w.Errors:
				if !ok {
					return
				}
				log.Warn().Msgf("config watch: %v", err)
			case <-timerC:
				timer, timerC = nil, nil
				select {
				case out <- struct{}{}:
				default:
				}
			}
		}
	}()
	return out, nil
}

// SlotRef addresses one module slot.
type SlotRef struct {
	Side  Side
	Index int
}

// Restarts delivers slots that requested a restart (a failed OnConfig).
// The main loop answers each with RestartSlot.
func (e *Engine) Restarts() <-chan SlotRef { return e.restarts }

func (e *Engine) requestRestart(r *runner) {
	select {
	case e.restarts <- r.slot():
	default:
	}
}

// RestartSlot stops one slot's runner and starts a fresh one with the same
// configuration. Main goroutine only.
func (e *Engine) RestartSlot(s SlotRef) {
	old := e.runnerAt(s.Side, s.Index)
	if old == nil {
		return
	}
	e.clearPointer(old)
	old.stop()
	nr := newRunner(e, s.Side, s.Index, old.in())
	e.mu.Lock()
	e.sides[s.Side][s.Index] = nr
	e.mu.Unlock()
	nr.start()
}

// Reload applies a newly compiled bar, matching each new entry to a
// running slot: entries with an id: to the runner with that id on any
// side, the rest by position among the entries without one on the same
// side. Then for a match:
//
//   - same name, same hash  → keep the runner; swap the compiled tables in
//     place (they may embed a changed theme)
//   - same name, new hash   → in-place reconfigure when the module
//     implements Reconfigurer, restart otherwise
//   - anything else         → stop the old slot, start the new one
//
// Main goroutine only.
func (e *Engine) Reload(bar *config.Bar) {
	e.PointerLeft()
	v := bar.Vars
	e.vars.Store(&v)
	if bar.Settings.Font.Proportional {
		f := bar.Settings.Font
		e.barFont.Store(&f)
	} else {
		e.barFont.Store(nil)
	}
	e.hovers.switching = bar.Settings.Menus.SwitchOnHover
	e.rows.Store(int32(max(bar.Settings.Layout.Rows, 1)))
	e.pixelLayout.Store(bar.Settings.Text.Rasterize.PixelLayout())
	newInsts := [3][]*config.Instance{bar.Left, bar.Middle, bar.Right}

	byID := map[string]*runner{}
	var plain [3][]*runner
	for s, side := range e.sides {
		for _, r := range side {
			if id := r.in().ID; id != "" {
				byID[id] = r
			} else {
				plain[s] = append(plain[s], r)
			}
		}
	}

	used := map[*runner]bool{}
	var next [3][]*runner
	var starts []*runner
	for s, insts := range newInsts {
		next[s] = make([]*runner, len(insts))
		k := 0
		for i, inst := range insts {
			var o *runner
			if inst.ID != "" {
				o = byID[inst.ID]
			} else {
				if k < len(plain[s]) {
					o = plain[s][k]
				}
				k++
			}
			switch {
			case o != nil && canKeep(o, inst):
				o.applyConfig(inst, false)
			case o != nil && canReconfigure(o, inst):
				o.applyConfig(inst, true)
			default:
				o = newRunner(e, Side(s), i, inst)
				starts = append(starts, o)
			}
			used[o] = true
			o.moveTo(Side(s), i)
			next[s][i] = o
		}
	}
	for _, side := range e.sides {
		for _, r := range side {
			if !used[r] {
				r.stop()
			}
		}
	}
	e.mu.Lock()
	e.sides = next
	e.mu.Unlock()

	for _, r := range starts {
		r.start()
	}
}

func canKeep(o *runner, inst *config.Instance) bool {
	cur := o.in()
	return cur.Name == inst.Name && cur.Hash == inst.Hash &&
		cur.Err == nil && inst.Err == nil && !o.broken.Load()
}

func canReconfigure(o *runner, inst *config.Instance) bool {
	cur := o.in()
	if cur.Name != inst.Name || cur.Err != nil || inst.Err != nil || o.broken.Load() {
		return false
	}
	// a changed manifest changes the options type, states and verbs
	if a, b := cur.Def.Plugin, inst.Def.Plugin; (a == nil) != (b == nil) || a != nil && (a.Rev != b.Rev || a.Dir != b.Dir) {
		return false
	}
	return o.hooks.Config != nil
}
