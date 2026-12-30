// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package uevent

import (
	"errors"
	"os"
)

func open() (*os.File, error) {
	return nil, errors.New("no device events on FreeBSD yet")
}
