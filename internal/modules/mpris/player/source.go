// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package player

import (
	"strings"

	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/services"
)

// service is the shared refcounted mpris service.
var service = services.New("mpris", func() (*Service, error) {
	s := &Service{}
	if err := s.Start(); err != nil {
		return nil, err
	}
	return s, nil
})

// Use returns the shared mpris service for a module, released when the
// module stops.
func Use(ctx module.Context) (*Service, error) { return service.Use(ctx) }

// Acquire returns the shared mpris service for a holder that is not a
// module. Call release when done.
func Acquire() (*Service, func(), error) { return service.Acquire() }

// Track is the part of the shown player that a bar draws.
type Track struct {
	ID      string // empty with no players
	Status  Status
	Title   string
	Artists string // comma separated
}

// OnBar is a source of what the bar shows, now and whenever that changes.
// Volume, position and the like move far more often and stay out of it.
func (s *Service) OnBar() module.Source[Track] {
	return module.NewSource(func(emit func(Track)) (module.Conn, error) {
		l := s.IssueListener()
		done := make(chan struct{})
		go func() {
			last := s.State().track()
			emit(last)
			for {
				select {
				case st := <-l:
					if t := st.track(); t != last {
						last = t
						emit(t)
					}
				case <-done:
					return
				}
			}
		}()
		stop := func() {
			s.RemoveListener(l)
			close(done)
		}
		return module.ConnFuncs{StopFn: stop, WakeFn: s.Resync}, nil
	})
}

func (st State) track() Track {
	p, ok := st.Get(st.Shown)
	if !ok {
		return Track{}
	}
	return Track{ID: p.ID, Status: p.Status, Title: p.Title, Artists: strings.Join(p.Artists, ",")}
}
