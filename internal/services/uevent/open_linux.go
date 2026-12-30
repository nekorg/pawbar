// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package uevent

import (
	"fmt"
	"os"

	"github.com/anatol/uevent.go"
	"golang.org/x/sys/unix"
)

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

// decoder returns a function that waits for an event and says its subsystem.
func decoder(f *os.File) func() (string, error) {
	dec := uevent.NewDecoder(f)
	return func() (string, error) {
		ev, err := dec.Decode()
		if err != nil {
			return "", err
		}
		return ev.Subsystem, nil
	}
}
