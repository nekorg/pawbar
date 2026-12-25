// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package sni

import (
	"sync/atomic"

	"github.com/nekorg/pawbar/internal/services"
	"github.com/nekorg/pawbar/pkg/module"
)

// service is the shared refcounted sni service.
var service = services.New("sni", func() (*Service, error) {
	s := &Service{}
	if err := s.Start(); err != nil {
		return nil, err
	}
	current.Store(s)
	return s, nil
})

var current atomic.Pointer[Service]

// PointerNear says the pointer reached a bar, so dead items can go before
// anyone clicks one. It does nothing when there is no tray.
func PointerNear() {
	if s := current.Load(); s != nil {
		s.Check()
	}
}

// Use returns the shared sni service for a module, released when the
// module stops.
func Use(ctx module.Context) (*Service, error) { return service.Use(ctx) }

// Acquire returns the shared sni service for a holder that is not a
// module. Call release when done.
func Acquire() (*Service, func(), error) { return service.Acquire() }

// Events is a typed source of item events from an acquired service. Each
// subscription issues its own listener and detaches it on stop, so a
// hot-reloaded module doesn't leave a dead channel behind for the service
// to go on broadcasting into.
func (s *Service) Events() module.Source[Event] {
	return module.NewSource(func(emit func(Event)) (module.Conn, error) {
		l := s.IssueListener()
		done := make(chan struct{})
		go func() {
			for {
				select {
				case e, ok := <-l:
					if !ok {
						return
					}
					emit(e)
				case <-done:
					return
				}
			}
		}()
		stop := func() {
			s.RemoveListener(l)
			close(done)
		}
		wake := func() {
			// Items may have come or gone while asleep, and nothing told
			// us. Re-enumerate, then make the consumer re-read the list.
			s.Resync()
			emit(Event{Kind: ItemChanged})
		}
		return module.ConnFuncs{StopFn: stop, WakeFn: wake}, nil
	})
}
