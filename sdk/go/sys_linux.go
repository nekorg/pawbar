// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package pawbar

import "syscall"

const (
	tcgets = syscall.TCGETS
	tcsets = syscall.TCSETS
)

func dup2(from, to int) error { return syscall.Dup3(from, to, 0) }
