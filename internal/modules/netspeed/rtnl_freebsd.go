// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package netspeed

import (
	"errors"
	"os"
)

type link struct {
	index  int
	name   string
	up     bool
	loop   bool
	rx, tx uint64
}

type rtnl struct{}

var errUnsupported = errors.New("netspeed does not work on FreeBSD yet")

func openRtnl() (*rtnl, error)                { return nil, errUnsupported }
func (*rtnl) Close() error                    { return nil }
func (*rtnl) links(int) ([]link, error)       { return nil, errUnsupported }
func (*rtnl) routeIface([]byte) (int, error)  { return 0, errUnsupported }
func watch(chan<- struct{}) (*os.File, error) { return nil, errUnsupported }
