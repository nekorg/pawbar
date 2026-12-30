// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"os"

	"golang.org/x/sys/unix"
)

func openPtmx() (*os.File, error) {
	f, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	return f, unix.IoctlSetPointerInt(int(f.Fd()), unix.TIOCSPTLCK, 0)
}
