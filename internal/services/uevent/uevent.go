// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package uevent tells when the kernel changes a device.
package uevent

import (
	"errors"
	"os"

	"github.com/anatol/uevent.go"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/module"
)

// Source emits for every uevent of a subsystem, such as "backlight", and
// after a resume.
func Source(subsystem string) module.Source[struct{}] {
	return module.NewSource(func(emit func(struct{})) (module.Conn, error) {
		f, err := open()
		if err != nil {
			return nil, err
		}
		go func() {
			defer logging.Recover("uevent." + subsystem)
			dec := uevent.NewDecoder(f)
			for {
				ev, err := dec.Decode()
				if err != nil {
					if !errors.Is(err, os.ErrClosed) {
						logging.Log.Warn().Msgf("%s: uevent: %v; live updates stopped", subsystem, err)
					}
					return
				}
				if ev.Subsystem == subsystem {
					emit(struct{}{})
				}
			}
		}()
		return module.ConnFuncs{
			StopFn: func() { _ = f.Close() },
			WakeFn: func() { emit(struct{}{}) },
		}, nil
	})
}
