// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"maps"
	"os"
	"sync"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/services/hypr"
	"github.com/nekorg/pawbar/internal/services/i3"
	"github.com/rs/zerolog"
)

var hyprFullscreenEvents = []string{
	"fullscreen",
	"workspace",
	"workspacev2",
	"focusedmon",
	"focusedmonv2",
	"activespecial",
	"activespecialv2",
	"openwindow",
	"closewindow",
	"movewindow",
	"movewindowv2",
	"moveworkspace",
	"moveworkspacev2",
	"monitoradded",
	"monitoraddedv2",
	"monitorremoved",
	"monitorremovedv2",
	hypr.EventReconnect,
}

// fullscreenWatcher tracks per-output fullscreen state over WM IPC.
type fullscreenWatcher struct {
	once    sync.Once
	stopCh  chan struct{}
	done    chan struct{}
	cleanup func()
}

// startFullscreenWatcher starts a WM-backed watcher when Hyprland or Sway/i3
// is detected. Otherwise it returns (nil, false) for fallback mode.
func startFullscreenWatcher(log zerolog.Logger, onChange func(map[string]bool)) (*fullscreenWatcher, bool) {
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		w, err := startHyprFullscreenWatcher(log, onChange)
		if err != nil {
			log.Warn().Msgf("fullscreen: hyprland ipc unavailable (%v); using fallback mode", err)
			return nil, false
		}
		return w, true
	}
	if os.Getenv("SWAYSOCK") != "" || os.Getenv("I3SOCK") != "" {
		w, err := startI3FullscreenWatcher(log, onChange)
		if err != nil {
			log.Warn().Msgf("fullscreen: sway/i3 ipc unavailable (%v); using fallback mode", err)
			return nil, false
		}
		return w, true
	}
	return nil, false
}

func (w *fullscreenWatcher) stop() {
	if w == nil {
		return
	}
	w.once.Do(func() {
		if w.cleanup != nil {
			w.cleanup()
		}
		close(w.stopCh)
		<-w.done
	})
}

func startHyprFullscreenWatcher(log zerolog.Logger, onChange func(map[string]bool)) (*fullscreenWatcher, error) {
	svc, release, err := hypr.Acquire()
	if err != nil {
		return nil, err
	}
	evCh := make(chan hypr.HyprEvent, 32)
	for _, ev := range hyprFullscreenEvents {
		svc.RegisterChannel(ev, evCh)
	}

	w := &fullscreenWatcher{
		stopCh: make(chan struct{}),
		done:   make(chan struct{}),
		cleanup: func() {
			svc.UnregisterChannel(evCh)
		},
	}

	logging.Go("supervisor.fullscreen.hypr", func() {
		defer close(w.done)
		defer release()

		var last map[string]bool
		refresh := func() {
			mons, err := hypr.GetMonitors()
			if err != nil {
				log.Debug().Msgf("fullscreen: hypr monitors: %v", err)
				return
			}
			clients, err := hypr.GetClients()
			if err != nil {
				log.Debug().Msgf("fullscreen: hypr clients: %v", err)
				return
			}
			next := hyprFullscreenOutputs(mons, clients)
			if last != nil && maps.Equal(last, next) {
				return
			}
			last = next
			onChange(maps.Clone(next))
		}

		refresh()
		for {
			select {
			case <-w.stopCh:
				return
			case <-evCh:
				for {
					select {
					case <-evCh:
					default:
						goto drained
					}
				}
			drained:
				refresh()
			}
		}
	})

	return w, nil
}

func startI3FullscreenWatcher(log zerolog.Logger, onChange func(map[string]bool)) (*fullscreenWatcher, error) {
	svc, release, err := i3.Acquire()
	if err != nil {
		return nil, err
	}
	evCh := make(chan interface{}, 32)
	svc.RegisterChannel("workspaces", evCh)
	svc.RegisterChannel("activeWindow", evCh)

	w := &fullscreenWatcher{
		stopCh: make(chan struct{}),
		done:   make(chan struct{}),
		cleanup: func() {
			svc.UnregisterChannel(evCh)
		},
	}

	logging.Go("supervisor.fullscreen.i3", func() {
		defer close(w.done)
		defer release()

		var last map[string]bool
		refresh := func() {
			next, err := i3.GetFullscreenOutputs()
			if err != nil {
				log.Debug().Msgf("fullscreen: sway/i3 tree: %v", err)
				return
			}
			if last != nil && maps.Equal(last, next) {
				return
			}
			last = next
			onChange(maps.Clone(next))
		}

		refresh()
		for {
			select {
			case <-w.stopCh:
				return
			case <-evCh:
				for {
					select {
					case <-evCh:
					default:
						goto drained
					}
				}
			drained:
				refresh()
			}
		}
	})

	return w, nil
}

// hyprFullscreenOutputs reports which monitors show a true fullscreen window
// (bit 2 set; maximize mode 1 is excluded) on their active or special workspace.
func hyprFullscreenOutputs(mons []hypr.Monitor, clients []hypr.Client) map[string]bool {
	fsWS := make(map[int]bool)
	for _, c := range clients {
		if c.Mapped && !c.Hidden && c.Fullscreen&2 != 0 {
			fsWS[c.Workspace.Id] = true
		}
	}
	res := make(map[string]bool, len(mons))
	for _, m := range mons {
		if m.Disabled || m.Name == "" {
			continue
		}
		fs := m.ActiveWorkspace.Id != 0 && fsWS[m.ActiveWorkspace.Id]
		if !fs && m.SpecialWorkspace.Name != "" && m.SpecialWorkspace.Id != 0 {
			fs = fsWS[m.SpecialWorkspace.Id]
		}
		res[m.Name] = fs
	}
	return res
}
