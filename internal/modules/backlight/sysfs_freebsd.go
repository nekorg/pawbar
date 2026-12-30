// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package backlight

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"github.com/nekorg/pawbar/internal/module"
	"golang.org/x/sys/unix"
)

// FreeBSD has backlight(9) instead of sysfs: a device per backlight that
// takes percentages. The video group may write to it.
const backlightRoot = "/dev/backlight"

// the kernel sends no event when the brightness changes
const followTick = 2 * time.Second

// from sys/backlight.h
type backlightProps struct {
	brightness uint32
	nlevels    uint32
	levels     [100]uint32
}

type backlightInfo struct {
	name [64]byte
	kind uint32 // 0 is a panel, 1 a keyboard
}

const (
	iowr       = 0xc0000000 | 'G'<<8
	getStatus  = iowr | unsafe.Sizeof(backlightProps{})<<16 | 0
	setStatus  = iowr | unsafe.Sizeof(backlightProps{})<<16 | 1
	getInfo    = iowr | unsafe.Sizeof(backlightInfo{})<<16 | 2
	maxPercent = 100
)

func scanSysfs() []sysfsDevice {
	entries, err := os.ReadDir(backlightRoot)
	if err != nil {
		return nil
	}
	var out []sysfsDevice
	seen := map[string]bool{}
	for _, e := range entries {
		// a device has a second name, a link to backlight0 and so on
		path, err := filepath.EvalSymlinks(filepath.Join(backlightRoot, e.Name()))
		if err != nil || seen[path] {
			continue
		}
		seen[path] = true
		var info backlightInfo
		if err := ioctl(filepath.Base(path), getInfo, unsafe.Pointer(&info)); err != nil || info.kind != 0 {
			continue
		}
		out = append(out, sysfsDevice{Name: filepath.Base(path), Kind: "raw", Max: maxPercent})
	}
	return out
}

func ioctl(dev string, req uintptr, arg unsafe.Pointer) error {
	f, err := os.OpenFile(filepath.Join(backlightRoot, dev), os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, f.Fd(), req, uintptr(arg)); errno != 0 {
		return fmt.Errorf("%s: %w", f.Name(), errno)
	}
	return nil
}

func (b *sysfsBackend) brightness() (int, error) {
	var p backlightProps
	err := ioctl(b.dev.Name, getStatus, unsafe.Pointer(&p))
	return int(p.brightness), err
}

func (b *sysfsBackend) follow(ctx *module.Ctx[Options]) {
	module.On(ctx, module.Tick(followTick), func(time.Time) { b.read(ctx) })
}

func (b *sysfsBackend) writers() []writer {
	return []writer{{"backlight(9)", func(pct int) error {
		p := backlightProps{brightness: uint32(pct)}
		return ioctl(b.dev.Name, setStatus, unsafe.Pointer(&p))
	}}}
}
