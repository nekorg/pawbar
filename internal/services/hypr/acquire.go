// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package hypr

import (
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/services"
)

// service is the shared refcounted hyprland service.
var service = services.New("hypr", func() (*Service, error) {
	s := &Service{}
	if err := s.Start(); err != nil {
		return nil, err
	}
	return s, nil
})

// Use returns the shared hyprland service for a module, released when the
// module stops.
func Use(ctx module.Context) (*Service, error) { return service.Use(ctx) }

// Acquire returns the shared hyprland service for a holder that is not a
// module. Call release when done.
func Acquire() (*Service, func(), error) { return service.Acquire() }
