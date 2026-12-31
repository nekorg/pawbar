// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bar

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/services/bus"
)

type ResumeEvent struct{ Source string }

func watchResume(ctx context.Context) <-chan ResumeEvent {
	out := make(chan ResumeEvent, 1)

	go func() {
		defer close(out)

		conn, err := bus.System()
		if err != nil {
			logging.Log.Warn().Msgf("resume watch disabled: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()

		logindOpts := []dbus.MatchOption{
			dbus.WithMatchSender("org.freedesktop.login1"),
			dbus.WithMatchInterface("org.freedesktop.login1.Manager"),
			dbus.WithMatchMember("PrepareForSleep"),
		}
		upowerOpts := []dbus.MatchOption{
			dbus.WithMatchSender("org.freedesktop.UPower"),
			dbus.WithMatchInterface("org.freedesktop.UPower"),
			dbus.WithMatchMember("Resuming"),
		}

		if err := conn.AddMatchSignal(logindOpts...); err != nil {
			logging.Log.Warn().Msgf("resume watch: login1 match: %v", err)
		}
		if err := conn.AddMatchSignal(upowerOpts...); err != nil {
			logging.Log.Warn().Msgf("resume watch: upower match: %v", err)
		}
		defer func() {
			_ = conn.RemoveMatchSignal(logindOpts...)
			_ = conn.RemoveMatchSignal(upowerOpts...)
		}()

		sigC := make(chan *dbus.Signal, 8)
		conn.Signal(sigC)
		defer conn.RemoveSignal(sigC)

		var last time.Time
		const debounce = 250 * time.Millisecond

		for {
			select {
			case <-ctx.Done():
				return
			case sig := <-sigC:
				if sig == nil {
					return
				}

				now := time.Now()
				if !last.IsZero() && now.Sub(last) < debounce {
					continue
				}

				switch sig.Name {
				case "org.freedesktop.login1.Manager.PrepareForSleep":
					// Body: [bool asleep]
					if len(sig.Body) == 1 {
						if asleep, _ := sig.Body[0].(bool); asleep {
							continue // going to sleep
						}
						last = now
						select {
						case out <- ResumeEvent{Source: "login1"}:
						default:
						}
					}
				case "org.freedesktop.UPower.Resuming":
					last = now
					select {
					case out <- ResumeEvent{Source: "UPower"}:
					default:
					}
				}
			}
		}
	}()

	return out
}
