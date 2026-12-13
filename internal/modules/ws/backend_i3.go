// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package ws

import (
	"sort"
	"sync"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/services/i3"
)

type i3Backend struct {
	svc  *i3.Service
	ev   chan interface{}
	done chan struct{}
	sig  chan struct{}

	mu sync.RWMutex
	ws []Workspace
}

func newI3Backend(s *i3.Service) backend {
	b := &i3Backend{
		svc:  s,
		ev:   make(chan interface{}, 32),
		done: make(chan struct{}),
		sig:  make(chan struct{}, 1),
	}

	b.refresh()

	b.svc.RegisterChannel("workspaces", b.ev)
	// window events change the counts
	b.svc.RegisterChannel("activeWindow", b.ev)

	go b.loop()
	return b
}

func (b *i3Backend) Close() {
	b.svc.UnregisterChannel(b.ev)
	close(b.done)
}

func (b *i3Backend) loop() {
	defer logging.Recover("ws.i3.loop")
	for {
		select {
		case <-b.done:
			return
		case e := <-b.ev:
			switch evt := e.(type) {
			case i3.I3Event:
				logging.Log.Debug().Msgf("ws: i3: event type: %v", evt)
			case i3.I3WEvent:
				if evt.Change == "focus" || evt.Change == "title" {
					continue
				}
			default:
				logging.Log.Debug().Msgf("ws: i3: unknown event type: %v", e)
				continue
			}
			b.refresh()
			b.signal()
		}
	}
}

// refresh rebuilds the workspace list. GET_WORKSPACES already answers
// every question the bar has: which monitor a workspace is on, whether it
// is on screen there, and which one has focus.
func (b *i3Backend) refresh() {
	workspaces, err := i3.GetWorkspaces()
	if err != nil {
		logging.Log.Warn().Msgf("ws: i3: workspaces query: %v; keeping cached list", err)
		return
	}

	windows, err := i3.WorkspaceWindows()
	if err != nil {
		logging.Log.Warn().Msgf("ws: i3: tree query: %v; window counts are off", err)
	}

	list := make([]Workspace, 0, len(workspaces))
	for _, w := range workspaces {
		list = append(list, Workspace{
			Windows: windows[w.Name],
			ID:      w.Id,
			Name:    w.Name,
			Monitor: w.Output,
			Active:  w.Focused,
			Visible: w.Visible,
			Urgent:  w.Urgent,
		})
	}
	sortI3(list)

	b.mu.Lock()
	b.ws = list
	b.mu.Unlock()
}

// sortI3 orders workspaces the way i3bar does: numbered ones ascending,
// then named ones alphabetically. Named workspaces all report num -1, so
// they cannot be told apart by number.
func sortI3(list []Workspace) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		switch {
		case a.ID < 0 && b.ID < 0:
			return a.Name < b.Name
		case a.ID < 0:
			return false
		case b.ID < 0:
			return true
		case a.ID != b.ID:
			return a.ID < b.ID
		default:
			return a.Name < b.Name
		}
	})
}

func (b *i3Backend) signal() {
	select {
	case b.sig <- struct{}{}:
	default:
	}
}

func (b *i3Backend) List() []Workspace {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return append([]Workspace(nil), b.ws...)
}

func (b *i3Backend) Events() <-chan struct{} { return b.sig }

// Region identifies a workspace in a click. i3/sway workspace names are
// unique, and they are what the workspace command takes.
func (b *i3Backend) Region(w Workspace) string { return w.Name }

// i3 keeps workspace placement in its config, which it does not hand out
func (b *i3Backend) Placement() map[string]string { return nil }

func (b *i3Backend) Goto(w Workspace) {
	if w.Monitor != "" && !b.outputFocused(w.Monitor) {
		if err := i3.FocusOutput(w.Monitor); err != nil {
			logging.Log.Warn().Msgf("ws: i3: focus output %q: %v", w.Monitor, err)
		}
	}
	i3.GoToWorkspace(w.Name)
}

func (b *i3Backend) GotoHere(w Workspace, output string) {
	if err := i3.MoveWorkspaceHere(w.Name, output); err != nil {
		logging.Log.Error().Msgf("ws: i3: goto here %q: %v", w.Name, err)
	}
}

func (b *i3Backend) outputFocused(name string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, w := range b.ws {
		if w.Active {
			return w.Monitor == name
		}
	}
	return false
}
