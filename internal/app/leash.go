// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package app

import (
	"os"
	"strconv"
	"syscall"
	"time"
)

// how long a bar sway just started waits for the one it let go of
const handover = 10 * time.Second

// takeLeash claims the connection that sway hands its swaybar_command. It
// fits one client and pawbar is several, so nobody talks over it: sway
// closing it is the only way a bar learns that it was replaced. nil when
// there is none.
func takeLeash() <-chan struct{} {
	v, ok := os.LookupEnv("WAYLAND_SOCKET")
	if !ok {
		return nil
	}
	// or every client we start tries to use it
	_ = os.Unsetenv("WAYLAND_SOCKET")
	fd, err := strconv.Atoi(v)
	if err != nil || fd < 0 {
		return nil
	}
	// a blocking fd would hold a thread
	if err := syscall.SetNonblock(fd, true); err != nil {
		return nil
	}
	syscall.CloseOnExec(fd)
	f := os.NewFile(uintptr(fd), "sway")
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		defer func() { _ = f.Close() }()
		buf := make([]byte, 512)
		for {
			if _, err := f.Read(buf); err != nil {
				return
			}
		}
	}()
	return gone
}

// awaitLock is acquireLock, but on a leash it gives the last bar time to go.
func awaitLock(leash <-chan struct{}) (*os.File, int, error) {
	late := time.Now().Add(handover)
	for {
		f, pid, err := acquireLock()
		if err == nil || leash == nil || time.Now().After(late) {
			return f, pid, err
		}
		select {
		case <-leash:
			return nil, pid, err
		case <-time.After(50 * time.Millisecond):
		}
	}
}
