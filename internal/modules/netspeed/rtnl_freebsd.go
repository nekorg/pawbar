// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package netspeed

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

type link struct {
	index  int
	name   string
	up     bool
	loop   bool
	rx, tx uint64
}

// rtnl asks with sysctl, there is nothing to keep open.
type rtnl struct{}

func openRtnl() (*rtnl, error) { return &rtnl{}, nil }

func (*rtnl) Close() error { return nil }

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

// links returns the link with index idx, or every link when idx is 0.
func (r *rtnl) links(idx int) ([]link, error) {
	if idx != 0 {
		l, err := readLink(idx)
		if err != nil {
			return nil, err
		}
		return []link{l}, nil
	}
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]link, 0, len(ifs))
	for _, i := range ifs {
		l, err := readLink(i.Index)
		if errors.Is(err, unix.ENODEV) {
			continue // went away since
		} else if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

func readLink(idx int) (link, error) {
	const general = 1 // IFDATA_GENERAL
	b, err := unix.SysctlRaw("net.link.generic.ifdata", idx, general)
	if errors.Is(err, unix.ENOENT) {
		err = unix.ENODEV
	}
	if err != nil {
		return link{}, fmt.Errorf("interface %d: %w", idx, err)
	}
	var d ifmibdata
	if len(b) < int(unsafe.Sizeof(d)) {
		return link{}, fmt.Errorf("interface %d: short answer, %d bytes", idx, len(b))
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&d)), unsafe.Sizeof(d)), b)
	name, _, _ := strings.Cut(string(d.name[:]), "\x00")
	return link{
		index: idx,
		name:  name,
		up:    d.flags&unix.IFF_UP != 0 && d.flags&unix.IFF_RUNNING != 0,
		loop:  d.flags&unix.IFF_LOOPBACK != 0,
		rx:    d.data.rx,
		tx:    d.data.tx,
	}, nil
}

// routeIface finds the interface a packet to dst would leave by. Connecting
// a udp socket makes the kernel pick a route and sends nothing.
func (r *rtnl) routeIface(dst []byte) (int, error) {
	to, ok := netip.AddrFromSlice(dst)
	if !ok {
		return 0, errors.New("bad address")
	}
	c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(to, 53)))
	if err != nil {
		return 0, err
	}
	defer func() { _ = c.Close() }()
	from := c.LocalAddr().(*net.UDPAddr).IP
	ifs, err := net.Interfaces()
	if err != nil {
		return 0, err
	}
	for _, i := range ifs {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(from) {
				return i.Index, nil
			}
		}
	}
	return 0, errors.New("route has no output interface")
}

// watch reads the routing socket and pokes changed for every message,
// coalesced. Closing the returned file ends it.
func watch(changed chan<- struct{}) (*os.File, error) {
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
