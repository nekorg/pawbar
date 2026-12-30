// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package hold carries pawbar-hold, the program kitty runs in each panel to
// keep its terminal open. Built from native/hold by make.
package hold

import (
	_ "embed"
	"encoding/binary"
	"runtime"

	"github.com/nekorg/katnip"
)

//go:embed pawbar-hold
var image []byte

// machines maps GOARCH to the ELF e_machine the image must carry.
var machines = map[string]uint16{"amd64": 62, "arm64": 183}

// Holder is pawbar-hold when the embedded image runs on this machine, and
// katnip's shell holder otherwise, so a cross build with the wrong image
// still opens panels.
func Holder() katnip.Holder {
	if Native(image) {
		return katnip.Executable("pawbar-hold", image)
	}
	return katnip.DefaultHolder
}

// Native reports whether img is an ELF executable for this GOOS and GOARCH.
func Native(img []byte) bool {
	want, ok := machines[runtime.GOARCH]
	if !ok || len(img) < 20 || string(img[:4]) != "\x7fELF" {
		return false
	}
	// FreeBSD brands its executables, linux ones carry 0 or 3
	if (img[7] == 9) != (runtime.GOOS == "freebsd") {
		return false
	}
	return binary.LittleEndian.Uint16(img[18:20]) == want
}
