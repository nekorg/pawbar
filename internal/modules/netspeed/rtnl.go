// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package netspeed

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

type link struct {
	index  int
	name   string
	up     bool
	loop   bool
	rx, tx uint64
}

// rtnl is a request/response rtnetlink socket.
type rtnl struct {
	fd  int
	seq uint32
	buf []byte
}

func openRtnl() (*rtnl, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		return nil, fmt.Errorf("netlink socket: %w", err)
	}
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("netlink bind: %w", err)
	}
	return &rtnl{fd: fd, buf: make([]byte, 1<<16)}, nil
}

func (r *rtnl) Close() error { return unix.Close(r.fd) }

// links returns the link with index idx, or every link when idx is 0.
func (r *rtnl) links(idx int) ([]link, error) {
	flags := uint16(unix.NLM_F_REQUEST)
	if idx == 0 {
		flags |= unix.NLM_F_DUMP
	}
	body := make([]byte, unix.SizeofIfInfomsg)
	binary.NativeEndian.PutUint32(body[4:], uint32(idx))
	msgs, err := r.do(unix.RTM_GETLINK, flags, body)
	if err != nil {
		return nil, err
	}
	out := make([]link, 0, len(msgs))
	for i := range msgs {
		if l, ok := parseLink(&msgs[i]); ok {
			out = append(out, l)
		}
	}
	return out, nil
}

func parseLink(m *syscall.NetlinkMessage) (link, bool) {
	if m.Header.Type != unix.RTM_NEWLINK || len(m.Data) < unix.SizeofIfInfomsg {
		return link{}, false
	}
	ifFlags := binary.NativeEndian.Uint32(m.Data[8:])
	l := link{
		index: int(int32(binary.NativeEndian.Uint32(m.Data[4:]))),
		up:    ifFlags&unix.IFF_UP != 0 && ifFlags&unix.IFF_RUNNING != 0,
		loop:  ifFlags&unix.IFF_LOOPBACK != 0,
	}
	attrs, err := syscall.ParseNetlinkRouteAttr(m)
	if err != nil {
		return link{}, false
	}
	for _, a := range attrs {
		switch a.Attr.Type {
		case unix.IFLA_IFNAME:
			l.name = cstring(a.Value)
		case unix.IFLA_STATS64:
			// rtnl_link_stats64: rx_packets, tx_packets, rx_bytes, tx_bytes, ...
			if len(a.Value) >= 32 {
				l.rx = binary.NativeEndian.Uint64(a.Value[16:])
				l.tx = binary.NativeEndian.Uint64(a.Value[24:])
			}
		}
	}
	return l, true
}

// routeIface asks the kernel which interface a packet to dst would leave
// by, policy rules included, like `ip route get`. Nothing is sent.
func (r *rtnl) routeIface(dst []byte) (int, error) {
	family := unix.AF_INET
	if len(dst) == 16 {
		family = unix.AF_INET6
	}
	body := make([]byte, unix.SizeofRtMsg, unix.SizeofRtMsg+unix.SizeofRtAttr+16)
	body[0] = byte(family)
	body[1] = byte(len(dst) * 8)
	body = appendAttr(body, unix.RTA_DST, dst)
	msgs, err := r.do(unix.RTM_GETROUTE, unix.NLM_F_REQUEST, body)
	if err != nil {
		return 0, err
	}
	for i := range msgs {
		if msgs[i].Header.Type != unix.RTM_NEWROUTE {
			continue
		}
		attrs, err := syscall.ParseNetlinkRouteAttr(&msgs[i])
		if err != nil {
			return 0, err
		}
		for _, a := range attrs {
			if a.Attr.Type == unix.RTA_OIF && len(a.Value) >= 4 {
				return int(binary.NativeEndian.Uint32(a.Value)), nil
			}
		}
	}
	return 0, errors.New("route has no output interface")
}

func (r *rtnl) do(typ, flags uint16, body []byte) ([]syscall.NetlinkMessage, error) {
	r.seq++
	req := make([]byte, unix.NLMSG_HDRLEN, unix.NLMSG_HDRLEN+len(body))
	req = append(req, body...)
	binary.NativeEndian.PutUint32(req[0:], uint32(len(req)))
	binary.NativeEndian.PutUint16(req[4:], typ)
	binary.NativeEndian.PutUint16(req[6:], flags)
	binary.NativeEndian.PutUint32(req[8:], r.seq)
	if err := unix.Sendto(r.fd, req, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, fmt.Errorf("netlink send: %w", err)
	}
	var out []syscall.NetlinkMessage
	for {
		n, _, err := unix.Recvfrom(r.fd, r.buf, 0)
		if err != nil {
			return nil, fmt.Errorf("netlink recv: %w", err)
		}
		msgs, err := syscall.ParseNetlinkMessage(r.buf[:n])
		if err != nil {
			return nil, fmt.Errorf("netlink parse: %w", err)
		}
		for _, m := range msgs {
			if m.Header.Seq != r.seq {
				continue
			}
			switch m.Header.Type {
			case unix.NLMSG_DONE:
				return out, nil
			case unix.NLMSG_ERROR:
				if len(m.Data) < 4 {
					return nil, errors.New("netlink: short error")
				}
				if code := int32(binary.NativeEndian.Uint32(m.Data)); code != 0 {
					return nil, unix.Errno(-code)
				}
				return out, nil
			}
			// copy: the next recv reuses buf
			m.Data = append([]byte(nil), m.Data...)
			out = append(out, m)
			if m.Header.Flags&unix.NLM_F_MULTI == 0 {
				return out, nil
			}
		}
	}
}

func appendAttr(b []byte, typ uint16, val []byte) []byte {
	l := unix.SizeofRtAttr + len(val)
	var h [unix.SizeofRtAttr]byte
	binary.NativeEndian.PutUint16(h[0:], uint16(l))
	binary.NativeEndian.PutUint16(h[2:], typ)
	b = append(append(b, h[:]...), val...)
	for len(b)%unix.NLMSG_ALIGNTO != 0 {
		b = append(b, 0)
	}
	return b
}

func cstring(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

// watch opens a socket on the link and route multicast groups and pokes
// changed after each batch of notifications, coalesced. Closing the
// returned file ends it.
func watch(changed chan<- struct{}) (*os.File, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, unix.NETLINK_ROUTE)
	if err != nil {
		return nil, fmt.Errorf("netlink socket: %w", err)
	}
	groups := uint32(unix.RTMGRP_LINK | unix.RTMGRP_IPV4_ROUTE | unix.RTMGRP_IPV6_ROUTE)
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK, Groups: groups}); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("netlink bind: %w", err)
	}
	f := os.NewFile(uintptr(fd), "rtnetlink")
	go func() {
		buf := make([]byte, 1<<16)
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
