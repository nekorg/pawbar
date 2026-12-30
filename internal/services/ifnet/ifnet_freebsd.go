// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package ifnet asks FreeBSD's kernel about network interfaces.
package ifnet

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

type Link struct {
	Index  int
	Name   string
	Flags  int
	Rx, Tx uint64
}

// ifmibdata is struct ifmibdata up to the byte counters.
type ifmibdata struct {
	name    [unix.IFNAMSIZ]byte
	promisc int32
	flags   int32
	_       [7]int32 // send queue and filler
	data    struct {
		_      [2]uint32 // types and lengths
		_      [2]uint32 // mtu, metric
		_      [6]uint64 // baudrate, packets, errors, collisions
		rx, tx uint64
	}
}

// Read fails with ENODEV when there is no such interface.
func Read(idx int) (Link, error) {
	const general = 1 // IFDATA_GENERAL
	b, err := unix.SysctlRaw("net.link.generic.ifdata", idx, general)
	if errors.Is(err, unix.ENOENT) {
		err = unix.ENODEV
	}
	if err != nil {
		return Link{}, fmt.Errorf("interface %d: %w", idx, err)
	}
	var d ifmibdata
	if len(b) < int(unsafe.Sizeof(d)) {
		return Link{}, fmt.Errorf("interface %d: short answer, %d bytes", idx, len(b))
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&d)), unsafe.Sizeof(d)), b)
	name, _, _ := strings.Cut(string(d.name[:]), "\x00")
	return Link{
		Index: idx,
		Name:  name,
		Flags: int(d.flags),
		Rx:    d.data.rx,
		Tx:    d.data.tx,
	}, nil
}

// Watch reads the routing socket and pokes changed for every message,
// coalesced. Closing the returned file ends it.
func Watch(changed chan<- struct{}) (*os.File, error) {
	fd, err := unix.Socket(unix.AF_ROUTE, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("routing socket: %w", err)
	}
	f := os.NewFile(uintptr(fd), "route")
	go func() {
		buf := make([]byte, 1<<14)
		for {
			// ENOBUFS (we fell behind) still means something changed
			if _, err := f.Read(buf); err != nil && !errors.Is(err, unix.ENOBUFS) {
				return
			}
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	}()
	return f, nil
}
