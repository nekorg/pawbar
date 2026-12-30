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
	fd, _, errno := unix.Syscall(unix.SYS_POSIX_OPENPT, unix.O_RDWR|unix.O_NOCTTY, 0, 0)
	if errno != 0 {
		return nil, errno
	}
	return os.NewFile(fd, "ptmx"), nil
}
