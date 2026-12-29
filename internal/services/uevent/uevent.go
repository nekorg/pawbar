// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package uevent tells when the kernel changes a device.
package uevent

import (
	"errors"
	"fmt"
	"os"

	"github.com/anatol/uevent.go"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/module"
	"golang.org/x/sys/unix"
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

// open joins the kernel's uevent multicast group. parsing is
// github.com/anatol/uevent.go's Decoder; its Reader isn't used because it binds
// pid=getpid (EADDRINUSE on a second socket or after a reload) and blocks in
// read(2) where Close can't wake it. pid 0 lets the kernel pick a port, and
// the nonblocking fd puts reads on the netpoller so Close does unblock them.
func open() (*os.File, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, unix.NETLINK_KOBJECT_UEVENT)
	if err != nil {
		return nil, fmt.Errorf("uevent socket: %w", err)
	}
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK, Groups: 1}); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("uevent bind: %w", err)
	}
	return os.NewFile(uintptr(fd), "uevent"), nil
}
