// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import "fmt"

// WrapArg makes anything but `wrap` after a next or prev verb a config error.
func WrapArg(d *VerbDef) {
	d.CheckArgs = func(args []string) error { _, err := parseWrap(args); return err }
}

func parseWrap(args []string) (wrap bool, err error) {
	for _, arg := range args {
		if arg != "wrap" {
			return false, fmt.Errorf("unknown argument %q, the only one is wrap", arg)
		}
		wrap = true
	}
	return wrap, nil
}

// StepIn is where a next (dir 1) or prev (dir -1) verb goes from cur in a
// list of n, cur being -1 for nowhere. It is cur when there is nowhere to go.
func StepIn(a VerbArgs, cur, n, dir int) (int, error) {
	wrap, err := parseWrap(a.Args)
	if err != nil || n == 0 {
		return cur, err
	}
	i := cur + dir
	if cur < 0 && dir < 0 {
		i = n - 1
	}
	switch {
	case i >= 0 && i < n:
		return i, nil
	case !wrap:
		return cur, nil
	case i < 0:
		return n - 1, nil
	}
	return 0, nil
}
