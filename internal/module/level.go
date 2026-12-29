// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Level is the argument of a verb that changes a percentage: "+5" and "-5"
// move it, "50" sets it.
type Level struct {
	Value    float64
	Relative bool
}

func ParseLevel(args []string) (Level, error) {
	const want = "+5 and -5 change the value, 50 sets it"
	switch {
	case len(args) == 0:
		return Level{}, errors.New("needs a number: " + want)
	case len(args) > 1:
		return Level{}, fmt.Errorf("takes one number, got %q", strings.Join(args, " "))
	}
	s := args[0]
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return Level{}, fmt.Errorf("%q is not a number: %s", s, want)
	}
	l := Level{Value: v, Relative: s[0] == '+' || s[0] == '-'}
	// written so that nan fails too
	if !(v >= -100 && v <= 100) {
		return Level{}, fmt.Errorf("%s is out of range, the value goes from 0 to 100", s)
	}
	return l, nil
}

// LevelArg makes a bad Level argument a config error.
func LevelArg(d *VerbDef) {
	d.CheckArgs = func(args []string) error { _, err := ParseLevel(args); return err }
}
