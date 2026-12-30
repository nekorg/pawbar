// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package wifi

import (
	"net"
	"os"
	"runtime"
	"unsafe"

	"github.com/nekorg/pawbar/internal/services/ifnet"
	"golang.org/x/sys/unix"
)

type event = struct{}

// source is net80211, asked with the ioctls of ifconfig.
type source struct {
	sock   int
	route  *os.File
	events <-chan event
}

func open() (*source, error) {
	sock, err := unix.Socket(unix.AF_LOCAL, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	events := make(chan event, 1)
	route, err := ifnet.Watch(events)
	if err != nil {
		_ = unix.Close(sock)
		return nil, err
	}
	return &source{sock: sock, route: route, events: events}, nil
}

func (s *source) close() {
	_ = s.route.Close()
	_ = unix.Close(s.sock)
}

// the routing socket doesn't say what changed
func relevant(event) bool { return true }

// adapters lists the interfaces that answer to a wifi question.
func (s *source) adapters() ([]adapter, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []adapter
	for _, i := range ifs {
		var ssid [32]byte
		n, err := s.get(i.Name, iocSSID, ssid[:])
		if err != nil {
			continue
		}
		a := adapter{id: i.Name, iface: i.Name}
		// before that it is the network it looks for
		if s.connected(i.Name) {
			a.ssid = string(ssid[:min(n, len(ssid))])
			a.signal = func() (int, error) { return s.signal(i.Name) }
		}
		out = append(out, a)
	}
	return out, nil
}

// from net80211/ieee80211_ioctl.h
const (
	siocg80211 = 0xc02069eb
	iocSSID    = 1
	iocBSSID   = 15
	iocStaInfo = 78

	// struct ieee80211req_sta_req
	staRSSI  = 8 + 17
	staNoise = 8 + 18
)

type ieee80211req struct {
	name [unix.IFNAMSIZ]byte
	typ  uint16
	val  int16
	len  uint16
	data unsafe.Pointer
}

// from net/if_media.h
const (
	siocgifmedia = 0xc0306938
	ifmActive    = 2
)

type ifmediareq struct {
	name                          [unix.IFNAMSIZ]byte
	current, mask, status, active int32
	count                         int32
	list                          unsafe.Pointer
}

func (s *source) connected(iface string) bool {
	var r ifmediareq
	copy(r.name[:len(r.name)-1], iface)
	return s.ioctl(siocgifmedia, unsafe.Pointer(&r)) == nil && r.status&ifmActive != 0
}

func (s *source) ioctl(req uintptr, arg unsafe.Pointer) error {
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(s.sock), req, uintptr(arg)); errno != 0 {
		return errno
	}
	return nil
}

func (s *source) get(iface string, typ uint16, buf []byte) (int, error) {
	r := ieee80211req{typ: typ, len: uint16(len(buf)), data: unsafe.Pointer(&buf[0])}
	copy(r.name[:len(r.name)-1], iface)
	var pin runtime.Pinner
	pin.Pin(&buf[0])
	defer pin.Unpin()
	if err := s.ioctl(siocg80211, unsafe.Pointer(&r)); err != nil {
		return 0, err
	}
	return int(r.len), nil
}

func (s *source) signal(iface string) (int, error) {
	buf := make([]byte, 24<<10)
	if _, err := s.get(iface, iocBSSID, buf[:6]); err != nil {
		return 0, err
	}
	n, err := s.get(iface, iocStaInfo, buf)
	if err != nil || n <= staNoise {
		// ad hoc has no access point, take any station
		copy(buf, "\xff\xff\xff\xff\xff\xff")
		n, err = s.get(iface, iocStaInfo, buf)
	}
	if err != nil {
		return 0, err
	}
	if n <= staNoise {
		return 0, unix.ENOENT
	}
	return percent(int(int8(buf[staRSSI])), int(int8(buf[staNoise]))), nil
}

// percent is NetworkManager's scale, -90 dBm is 30 and -20 dBm is 100. rssi
// counts half dB above the noise.
func percent(rssi, noise int) int {
	if noise >= 0 {
		noise = -95 // the driver doesn't know
	}
	dbm := max(-90, min(noise+rssi/2, -20))
	return 100 + dbm + 20
}
