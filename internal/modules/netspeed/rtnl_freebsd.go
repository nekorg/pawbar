// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package netspeed

import (
	"errors"
	"net"
	"net/netip"
	"os"

	"github.com/nekorg/pawbar/internal/services/ifnet"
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
	l, err := ifnet.Read(idx)
	if err != nil {
		return link{}, err
	}
	return link{
		index: idx,
		name:  l.Name,
		up:    l.Flags&unix.IFF_UP != 0 && l.Flags&unix.IFF_RUNNING != 0,
		loop:  l.Flags&unix.IFF_LOOPBACK != 0,
		rx:    l.Rx,
		tx:    l.Tx,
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

func watch(changed chan<- struct{}) (*os.File, error) { return ifnet.Watch(changed) }
