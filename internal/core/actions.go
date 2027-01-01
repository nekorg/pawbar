// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package core

import (
	"errors"
	"slices"

	"github.com/nekorg/pawbar/internal/module"
	"github.com/rs/zerolog"
)

// spawn runs c to its end and only minds when it couldn't be started.
func spawn(c module.Command) error {
	cmd := c.Cmd()
	if err := cmd.Start(); err != nil {
		return err
	}
	// reap it, or every click leaves a zombie
	_ = cmd.Wait()
	// how a shell says the same
	switch cmd.ProcessState.ExitCode() {
	case 126:
		return errors.New("not executable")
	case 127:
		return errors.New("command not found")
	}
	return nil
}

// RunGroupActions executes group-level actions (run, notify, toggle-drawer).
func RunGroupActions(acts []module.Action, log zerolog.Logger, notify func(string), toggleDrawer func()) {
	for _, a := range acts {
		switch {
		case a.Verb == "toggle-drawer":
			if toggleDrawer != nil {
				toggleDrawer()
			}
		case len(a.Run) > 0:
			go func() {
				if err := spawn(a.Run); err != nil {
					log.Error().Msgf("group run %s: %v", a.Run, err)
				}
			}()
		case a.Notify != "":
			notify(a.Notify)
		}
	}
}

// runActions executes acts on the target runner. at is where the pointer is
// and how it got them to run; each verb gets it with its own Args.
func (e *Engine) runActions(r *runner, acts []module.Action, at module.VerbArgs) {
	if len(acts) == 0 {
		return
	}
	r.post(func() {
		for _, a := range acts {
			e.runAction(r, a, at)
		}
	})
}

// runActionsOff runs the implicit inverse of hover `set:` bindings when
// the pointer leaves: a hover-set state is a while-hovered state.
func (e *Engine) runActionsOff(r *runner) {
	acts := r.in().On["hover"]
	if len(acts) == 0 {
		return
	}
	r.post(func() {
		for _, a := range acts {
			if a.Set != "" {
				r.setState(a.Set, false)
			}
		}
	})
}

// runAction executes one action on the runner goroutine.
func (e *Engine) runAction(r *runner, a module.Action, at module.VerbArgs) {
	switch {
	case a.Verb != "":
		at.Args, at.Align = a.Args, a.Align
		e.runVerb(r, a, at)

	case len(a.Run) > 0:
		r.ctx.Go(func() {
			if err := spawn(a.Run); err != nil {
				e.log.Error().Str("module", r.in().Name).Msgf("run %s: %v", a.Run, err)
			}
		})

	case a.Notify != "":
		if e.env.Notify != nil {
			e.env.Notify(a.Notify)
		}

	case a.Set != "":
		on := !slices.Contains(r.active, a.Set)
		r.setState(a.Set, on)

	case len(a.Cycle) > 0:
		e.cycleStates(r, a.Cycle)
	}
}

func (e *Engine) runVerb(r *runner, a module.Action, args module.VerbArgs) {
	fn, ok := r.ctx.Verb(a.Verb)
	if !ok {
		e.log.Warn().Str("module", r.in().Name).Msgf("verb %q declared but not bound in Init", a.Verb)
		return
	}
	if err := fn(args); err != nil {
		e.log.Error().Str("module", r.in().Name).Msgf("%s: %v", a.Verb, err)
	}
}

// cycleStates advances through a state list: none active -> first,
// active[i] -> i+1, last -> all off.
func (e *Engine) cycleStates(r *runner, cycle []string) {
	cur := -1
	for i, s := range cycle {
		if slices.Contains(r.active, s) {
			cur = i
			break
		}
	}
	if cur >= 0 {
		r.setState(cycle[cur], false)
	}
	if next := cur + 1; next < len(cycle) {
		r.setState(cycle[next], true)
	}
}
